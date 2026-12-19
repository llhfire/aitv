package creativepreview

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/legacyimport"
	"infinite-canvas/backend/internal/referencestorage"
	"infinite-canvas/backend/internal/tosassets"
)

const (
	canvasTaskTextKey          = "fixture-server-text-key-7a1"
	canvasTaskImageKey         = "fixture-server-image-key-8b2"
	canvasTaskVideoKey         = "fixture-server-video-key-9c3"
	canvasTaskAudioKey         = "fixture-server-audio-key-4d5"
	canvasTaskTextModel        = "workbuddy/deepseek-v4.1-flash"
	canvasTaskImageModel       = "gptfree-pool/gpt-image-2.6"
	canvasTaskVideoModel       = "doubao-seedance-2-5-flash"
	canvasTaskVideoSeriesModel = "doubao-seedance-2-5"
	canvasTaskAudioModel       = "qwen3-tts-flash"
	canvasTaskTextOutput       = "这是服务端返回的文本结果"
)

var (
	canvasTaskPNGOutput  = []byte("\x89PNG\r\n\x1a\ncanvas-task-image-output")
	canvasTaskEditedPNG  = []byte("\x89PNG\r\n\x1a\ncanvas-task-image-edited")
	canvasTaskRefPNG     = []byte("\x89PNG\r\n\x1a\ncanvas-task-image-ref")
	canvasTaskVideoBytes = []byte("canvas-task-video-fixture-stream")
	canvasTaskAudioBytes = []byte("RIFF\x24\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00data\x00\x00\x00\x00")
)

type canvasTaskObjectBackend struct {
	mu      sync.Mutex
	url     string
	server  *httptest.Server
	objects map[string][]byte
}

func newCanvasTaskObjectBackend(t *testing.T) *canvasTaskObjectBackend {
	t.Helper()
	b := &canvasTaskObjectBackend{objects: map[string][]byte{}}
	b.server = httptest.NewServer(http.HandlerFunc(b.serveHTTP))
	b.url = b.server.URL
	t.Cleanup(b.server.Close)
	return b
}
func (b *canvasTaskObjectBackend) ownerPrefix(owner string) string {
	sum := sha256.Sum256([]byte(owner))
	return "creative-studio/users/" + hex.EncodeToString(sum[:]) + "/objects/"
}
func (b *canvasTaskObjectBackend) Put(_ context.Context, owner, path string) (referencestorage.OwnedObject, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return referencestorage.OwnedObject{}, err
	}
	digest := sha256.Sum256(data)
	hexDigest := hex.EncodeToString(digest[:])
	key := b.ownerPrefix(owner) + hexDigest
	b.mu.Lock()
	b.objects[key] = append([]byte(nil), data...)
	b.mu.Unlock()
	return referencestorage.OwnedObject{Key: key, SHA256: hexDigest, Size: int64(len(data))}, nil
}
func (b *canvasTaskObjectBackend) SignedRead(_ context.Context, owner, key string) (string, error) {
	if !strings.HasPrefix(key, b.ownerPrefix(owner)) {
		return "", fmt.Errorf("owner mismatch")
	}
	b.mu.Lock()
	_, ok := b.objects[key]
	b.mu.Unlock()
	if !ok {
		return "", fmt.Errorf("missing object")
	}
	return b.url + "/objects/" + key, nil
}
func (b *canvasTaskObjectBackend) serveHTTP(w http.ResponseWriter, r *http.Request) {
	key, ok := strings.CutPrefix(r.URL.Path, "/objects/")
	if !ok || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	b.mu.Lock()
	data, found := b.objects[key]
	b.mu.Unlock()
	if !found {
		http.NotFound(w, r)
		return
	}
	writeCanvasTaskBytes(w, data)
}

type canvasTaskUpstreamCall struct {
	Method, Path, RawQuery, Authorization, ContentType string
	Body                                               []byte
}

type canvasTaskUpstream struct {
	mu                    sync.Mutex
	server                *httptest.Server
	url                   string
	calls                 []canvasTaskUpstreamCall
	videoPolls            map[string]int
	videoSeq              int
	videoFailure          map[string]any
	videoTransientFailure []map[string]any
	editOutput            []byte
	hang                  bool
}

func newCanvasTaskUpstream(t *testing.T) *canvasTaskUpstream {
	t.Helper()
	u := &canvasTaskUpstream{videoPolls: map[string]int{}}
	u.server = httptest.NewServer(http.HandlerFunc(u.serveHTTP))
	u.url = u.server.URL
	t.Cleanup(u.server.Close)
	return u
}
func (u *canvasTaskUpstream) setHang(hang bool) {
	u.mu.Lock()
	u.hang = hang
	u.mu.Unlock()
}
func (u *canvasTaskUpstream) setVideoFailure(failure map[string]any) {
	u.mu.Lock()
	u.videoFailure = failure
	u.mu.Unlock()
}
func (u *canvasTaskUpstream) setTransientVideoFailures(failures ...map[string]any) {
	u.mu.Lock()
	u.videoTransientFailure = append([]map[string]any(nil), failures...)
	u.mu.Unlock()
}
func (u *canvasTaskUpstream) setEditOutput(output []byte) {
	u.mu.Lock()
	u.editOutput = append([]byte(nil), output...)
	u.mu.Unlock()
}
func (u *canvasTaskUpstream) callsSnapshot() []canvasTaskUpstreamCall {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]canvasTaskUpstreamCall(nil), u.calls...)
}
func (u *canvasTaskUpstream) pollCount(prefix string) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	total := 0
	for id, count := range u.videoPolls {
		if strings.HasPrefix(id, prefix) {
			total += count
		}
	}
	return total
}
func writeCanvasTaskBytes(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
func writeCanvasTaskJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
func (u *canvasTaskUpstream) serveHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	u.mu.Lock()
	u.calls = append(u.calls, canvasTaskUpstreamCall{Method: r.Method, Path: r.URL.Path, RawQuery: r.URL.RawQuery,
		Authorization: r.Header.Get("Authorization"), ContentType: r.Header.Get("Content-Type"), Body: body})
	u.mu.Unlock()
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions":
		writeCanvasTaskJSON(w, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": canvasTaskTextOutput}}}})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/images/generations":
		writeCanvasTaskJSON(w, map[string]any{"data": []any{map[string]any{"b64_json": base64.StdEncoding.EncodeToString(canvasTaskPNGOutput)}}})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/images/edits":
		u.mu.Lock()
		output := u.editOutput
		u.mu.Unlock()
		if output == nil {
			output = canvasTaskEditedPNG
		}
		writeCanvasTaskJSON(w, map[string]any{"data": []any{map[string]any{"b64_json": base64.StdEncoding.EncodeToString(output)}}})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/contents/generations/tasks":
		u.mu.Lock()
		u.videoSeq++
		id := fmt.Sprintf("vid-up-%d", u.videoSeq)
		if u.hang {
			id = fmt.Sprintf("vid-cancel-%d", u.videoSeq)
		}
		u.videoPolls[id] = 0
		u.mu.Unlock()
		writeCanvasTaskJSON(w, map[string]any{"id": id})
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/contents/generations/tasks/"):
		id := strings.TrimPrefix(r.URL.Path, "/v1/contents/generations/tasks/")
		u.mu.Lock()
		u.videoPolls[id]++
		polls := u.videoPolls[id]
		failure := u.videoFailure
		if failure == nil && len(u.videoTransientFailure) > 0 {
			failure = u.videoTransientFailure[0]
			u.videoTransientFailure = u.videoTransientFailure[1:]
		}
		u.mu.Unlock()
		if failure != nil {
			writeCanvasTaskJSON(w, failure)
			return
		}
		if strings.HasPrefix(id, "vid-cancel-") || polls == 1 {
			writeCanvasTaskJSON(w, map[string]any{"status": "running"})
			return
		}
		writeCanvasTaskJSON(w, map[string]any{"status": "succeeded", "content": map[string]any{"video_url": u.url + "/media/video.mp4"}})
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/services/aigc/multimodal-generation/generation":
		writeCanvasTaskJSON(w, map[string]any{"output": map[string]any{"audio": map[string]any{"url": u.url + "/media/audio.wav"}}})
	case r.Method == http.MethodGet && r.URL.Path == "/media/video.mp4":
		writeCanvasTaskBytes(w, canvasTaskVideoBytes)
	case r.Method == http.MethodGet && r.URL.Path == "/media/audio.wav":
		writeCanvasTaskBytes(w, canvasTaskAudioBytes)
	default:
		http.NotFound(w, r)
	}
}

type canvasTaskFixture struct {
	t         *testing.T
	ctx       context.Context
	origin    string
	store     *creativestudio.Store
	server    *Server
	a, b      *creativestudio.Account
	at, bt    string
	modelDir  string
	tasksPath string
	tos       *tosassets.Store
	objects   *canvasTaskObjectBackend
	upstream  *canvasTaskUpstream
}

func newCanvasTaskFixture(t *testing.T) *canvasTaskFixture {
	t.Helper()
	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "1")
	gin.SetMode(gin.TestMode)
	root := t.TempDir()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(root, "accounts.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	ctx := context.Background()
	store := creativestudio.NewStore(db)
	if err := store.Migrate(); err != nil {
		t.Fatal(err)
	}
	const secret = "canvas-task-fixture-pass-2026"
	if err := store.BootstrapAdmin(ctx, "a@example.test", secret); err != nil {
		t.Fatal(err)
	}
	at, a, err := store.Login(ctx, "a@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateAccount(ctx, a.ID, "b@example.test", secret); err != nil {
		t.Fatal(err)
	}
	bt, b, err := store.Login(ctx, "b@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&legacyimport.ArchivedRow{}, &legacyimport.MediaMapping{}); err != nil {
		t.Fatal(err)
	}
	objects := newCanvasTaskObjectBackend(t)
	tempDir := filepath.Join(root, "tos-temp")
	if err := os.Mkdir(tempDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tempDir, 0o700); err != nil {
		t.Fatal(err)
	}
	tos, err := tosassets.New(db, objects, tempDir)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:8894"
	server, err := Open(ctx, store, origin, filepath.Join(root, "canvas"))
	if err != nil {
		t.Fatal(err)
	}
	if err := server.MountLegacy(db, tos); err != nil {
		t.Fatal(err)
	}
	server.tasks.mu.Lock()
	server.tasks.pollInterval = 10 * time.Millisecond
	server.tasks.retryBackoff = 10 * time.Millisecond
	server.tasks.mu.Unlock()
	t.Cleanup(func() { _ = server.Close(context.Background()) })
	upstream := newCanvasTaskUpstream(t)
	return &canvasTaskFixture{t: t, ctx: ctx, origin: origin, store: store, server: server, a: a, b: b,
		at: at, bt: bt, modelDir: filepath.Join(root, "model-keys"), tasksPath: filepath.Join(root, "canvas-tasks.sqlite"), tos: tos, objects: objects, upstream: upstream}
}
func (f *canvasTaskFixture) verifyStage(stage, model, endpoint, key string) {
	f.t.Helper()
	input := creativestudio.StageInput{Stage: stage, Model: model, Endpoint: endpoint, Key: key}
	if err := f.store.SaveStageModel(f.ctx, f.a.ID, f.modelDir, input); err != nil {
		f.t.Fatalf("save stage %s: %v", stage, err)
	}
	if err := f.store.VerifyStageModel(f.ctx, f.a.ID, f.modelDir, stage, previewStageVerifier{}); err != nil {
		f.t.Fatalf("verify stage %s: %v", stage, err)
	}
}
func (f *canvasTaskFixture) request(method, path, token, workspace string, body any) *httptest.ResponseRecorder {
	f.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			f.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, f.origin+path, reader)
	req.RemoteAddr = "127.0.0.1:12345"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		req.Header.Set("Origin", f.origin)
	}
	if workspace != "" {
		req.Header.Set("X-Creative-Workspace-Id", workspace)
	}
	rec := httptest.NewRecorder()
	f.server.ServeHTTP(rec, req)
	return rec
}
func decodeCanvasTaskData(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var envelope struct {
		Code   int            `json:"code"`
		Msg    string         `json:"msg"`
		Reason string         `json:"reason"`
		Data   map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response %d: %v body=%s", rec.Code, err, rec.Body)
	}
	if envelope.Code != 0 {
		t.Fatalf("response failed: code=%d reason=%s msg=%s body=%s", envelope.Code, envelope.Reason, envelope.Msg, rec.Body)
	}
	return envelope.Data
}
func (f *canvasTaskFixture) createTask(token, workspace string, body map[string]any) string {
	f.t.Helper()
	rec := f.request(http.MethodPost, "/api/tasks", token, workspace, body)
	if rec.Code != http.StatusOK {
		f.t.Fatalf("create task: %d %s", rec.Code, rec.Body)
	}
	view := decodeCanvasTaskData(f.t, rec)
	id, _ := view["id"].(string)
	if id == "" {
		f.t.Fatalf("create task missing id: %#v", view)
	}
	return id
}
func (f *canvasTaskFixture) waitTask(token, workspace, taskID string, done func(map[string]any) bool) map[string]any {
	f.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var last map[string]any
	for {
		rec := f.request(http.MethodGet, "/api/tasks/"+taskID, token, workspace, nil)
		if rec.Code != http.StatusOK {
			f.t.Fatalf("get task %s: %d %s", taskID, rec.Code, rec.Body)
		}
		last = decodeCanvasTaskData(f.t, rec)
		if done(last) {
			return last
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("timed out waiting for task %s: %#v", taskID, last)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
func (f *canvasTaskFixture) waitTerminal(token, workspace, taskID string) map[string]any {
	f.t.Helper()
	return f.waitTask(token, workspace, taskID, func(view map[string]any) bool {
		status, _ := view["status"].(string)
		return status == "succeeded" || status == "failed" || status == "cancelled"
	})
}
func canvasTaskResult(t *testing.T, view map[string]any) map[string]any {
	t.Helper()
	raw, _ := view["resultJson"].(string)
	var result map[string]any
	if raw == "" || json.Unmarshal([]byte(raw), &result) != nil {
		t.Fatalf("invalid resultJson %q in %#v", raw, view)
	}
	return result
}
func canvasTaskResourceID(t *testing.T, view map[string]any, mediaType string) string {
	t.Helper()
	outputs, ok := view["outputs"].([]any)
	if !ok || len(outputs) != 1 {
		t.Fatalf("outputs = %#v", view["outputs"])
	}
	first, ok := outputs[0].(map[string]any)
	if !ok || first["mediaType"] != mediaType || first["outputIndex"] != float64(0) {
		t.Fatalf("output[0] = %#v", outputs[0])
	}
	id, _ := first["resourceId"].(string)
	if id == "" {
		t.Fatalf("missing resourceId in %#v", first)
	}
	return id
}
func (f *canvasTaskFixture) assertResourceBytes(id string, want []byte) {
	f.t.Helper()
	rec := f.request(http.MethodGet, "/api/resources/"+id+"/file", f.at, f.a.ID, nil)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), want) {
		f.t.Fatalf("resource %s file: %d got %d bytes want %d", id, rec.Code, rec.Body.Len(), len(want))
	}
}
func (f *canvasTaskFixture) seedImageResource(owner, fileName string, data []byte) string {
	f.t.Helper()
	res, _, err := f.tos.StoreStream(f.ctx, owner, "image", fileName, "image/png", int64(len(data)), 0, 0, 0, bytes.NewReader(data), nil)
	if err != nil || res == nil || res.ID == "" {
		f.t.Fatalf("seed image resource: %v %#v", err, res)
	}
	return res.ID
}
func canvasTaskCallsByPath(calls []canvasTaskUpstreamCall, method, path string) []canvasTaskUpstreamCall {
	var out []canvasTaskUpstreamCall
	for _, call := range calls {
		if call.Method == method && call.Path == path {
			out = append(out, call)
		}
	}
	return out
}
func canvasTaskTime(t *testing.T, view map[string]any, key string) time.Time {
	t.Helper()
	raw, _ := view[key].(string)
	if raw == "" {
		t.Fatalf("%s missing in %#v", key, view)
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t.Fatalf("parse %s %q: %v", key, raw, err)
	}
	return parsed
}

func TestCanvasTaskTextExecutionPersistsResultAndStreams(t *testing.T) {
	f := newCanvasTaskFixture(t)
	f.verifyStage("general_text", canvasTaskTextModel, f.upstream.url+"/v1", canvasTaskTextKey)
	var forgedHits atomic.Int32
	forged := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		forgedHits.Add(1)
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
	t.Cleanup(forged.Close)
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-text", "nodeId": "node-text-1", "type": "canvas_text",
		"prompt": "写一个短剧开场", "model": "creative-managed::" + canvasTaskTextModel,
		"input": map[string]any{
			"mode": "text", "systemPrompt": "你是短剧编剧",
			"textHistory": []any{
				map[string]any{"role": "user", "content": "上一轮问题"},
				map[string]any{"role": "assistant", "content": "上一轮回答"},
			},
			"config": map[string]any{
				"baseUrl": forged.URL + "/v1", "apiKey": "forged-api-key", "secretKey": "forged-secret-key",
				"headers": map[string]any{"Authorization": "Bearer forged", "X-Upstream-Token": "forged"},
			},
		},
	})
	view := f.waitTerminal(f.at, f.a.ID, taskID)
	if view["status"] != "succeeded" {
		t.Fatalf("text task status = %v error=%v", view["status"], view["error"])
	}
	if forgedHits.Load() != 0 {
		t.Fatalf("forged upstream received %d requests", forgedHits.Load())
	}
	chatCalls := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/chat/completions")
	if len(chatCalls) != 1 {
		t.Fatalf("chat calls = %d", len(chatCalls))
	}
	call := chatCalls[0]
	if call.Authorization != "Bearer "+canvasTaskTextKey {
		t.Fatalf("upstream authorization = %q", call.Authorization)
	}
	var payload struct {
		Model    string `json:"model"`
		Stream   bool   `json:"stream"`
		Messages []struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(call.Body, &payload); err != nil {
		t.Fatalf("decode chat payload: %v", err)
	}
	roles := []string{"system", "user", "assistant", "user"}
	contents := []string{"你是短剧编剧", "上一轮问题", "上一轮回答", "写一个短剧开场"}
	if payload.Model != canvasTaskTextModel || payload.Stream || len(payload.Messages) != len(roles) {
		t.Fatalf("chat payload = %s", call.Body)
	}
	for index, role := range roles {
		if payload.Messages[index].Role != role || payload.Messages[index].Content != contents[index] {
			t.Fatalf("message[%d] = %#v", index, payload.Messages[index])
		}
	}
	if view["textDraft"] != canvasTaskTextOutput || view["resultState"] != "READY" {
		t.Fatalf("text view = %#v", view)
	}
	result := canvasTaskResult(t, view)
	if result["mode"] != "text" || result["text"] != canvasTaskTextOutput {
		t.Fatalf("text result = %#v", result)
	}
	outcome, _ := view["outcome"].(map[string]any)
	if outcome["phase"] != "ready" || outcome["reason"] != "result_ready" {
		t.Fatalf("text outcome = %#v", view["outcome"])
	}
	deltasRec := f.request(http.MethodGet, "/api/tasks/"+taskID+"/text-deltas", f.at, f.a.ID, nil)
	if deltasRec.Code != http.StatusOK {
		t.Fatalf("text-deltas: %d %s", deltasRec.Code, deltasRec.Body)
	}
	deltasData := decodeCanvasTaskData(t, deltasRec)
	deltas, _ := deltasData["deltas"].([]any)
	if deltasData["finalText"] != canvasTaskTextOutput || deltasData["textDraft"] != canvasTaskTextOutput || deltasData["complete"] != true || len(deltas) != 1 {
		t.Fatalf("text-deltas data = %#v", deltasData)
	}
	if first, _ := deltas[0].(map[string]any); first["content"] != canvasTaskTextOutput {
		t.Fatalf("text delta = %#v", deltas[0])
	}
	sseRec := f.request(http.MethodGet, "/api/tasks/"+taskID+"/text-events", f.at, f.a.ID, nil)
	if sseRec.Code != http.StatusOK || !strings.HasPrefix(sseRec.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("text-events: %d %s", sseRec.Code, sseRec.Header().Get("Content-Type"))
	}
	sseBody := sseRec.Body.String()
	for _, want := range []string{"event: delta", "event: terminal", canvasTaskTextOutput} {
		if !strings.Contains(sseBody, want) {
			t.Fatalf("text-events missing %q: %s", want, sseBody)
		}
	}
}

func TestCanvasTaskImageGenerationAndReferenceEdit(t *testing.T) {
	f := newCanvasTaskFixture(t)
	endpoint := f.upstream.url + "/v1"
	f.verifyStage("image_generate", canvasTaskImageModel, endpoint, canvasTaskImageKey)
	f.verifyStage("image_edit", canvasTaskImageModel, endpoint, canvasTaskImageKey)
	genID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-image", "nodeId": "node-image-1", "type": "canvas_image",
		"prompt": "海边的落日", "model": "creative-managed::" + canvasTaskImageModel,
		"input": map[string]any{"mode": "image", "config": map[string]any{"size": "16:9", "baseUrl": "http://127.0.0.1:1/forged", "apiKey": "forged"}},
	})
	genView := f.waitTerminal(f.at, f.a.ID, genID)
	if genView["status"] != "succeeded" {
		t.Fatalf("image task status = %v error=%v", genView["status"], genView["error"])
	}
	genResourceID := canvasTaskResourceID(t, genView, "image")
	genResult := canvasTaskResult(t, genView)
	genImages, _ := genResult["images"].([]any)
	if genResult["mode"] != "image" || len(genImages) != 1 {
		t.Fatalf("image result = %#v", genResult)
	}
	genEntry, _ := genImages[0].(map[string]any)
	if genEntry["storageKey"] != "resource:"+genResourceID || genEntry["url"] != "/api/resources/"+genResourceID+"/file" ||
		genEntry["mimeType"] != "image/png" || genEntry["dataUrl"] != "" || int(genEntry["bytes"].(float64)) != len(canvasTaskPNGOutput) {
		t.Fatalf("image entry = %#v", genEntry)
	}
	f.assertResourceBytes(genResourceID, canvasTaskPNGOutput)
	genCalls := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/images/generations")
	if len(genCalls) != 1 {
		t.Fatalf("generation calls = %d", len(genCalls))
	}
	var genPayload struct {
		Model          string `json:"model"`
		Prompt         string `json:"prompt"`
		Size           string `json:"size"`
		ResponseFormat string `json:"response_format"`
	}
	if err := json.Unmarshal(genCalls[0].Body, &genPayload); err != nil {
		t.Fatalf("decode generation payload: %v", err)
	}
	if genCalls[0].Authorization != "Bearer "+canvasTaskImageKey || genPayload.Model != canvasTaskImageModel ||
		genPayload.Prompt != "海边的落日" || genPayload.Size != "1536x1024" || genPayload.ResponseFormat != "" {
		t.Fatalf("generation call = %q %s", genCalls[0].Authorization, genCalls[0].Body)
	}

	refID := f.seedImageResource(f.a.ID, "reference.png", canvasTaskRefPNG)
	editID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-image", "nodeId": "node-image-edit", "type": "canvas_image",
		"prompt": "把背景换成雪山", "model": "creative-managed::" + canvasTaskImageModel,
		"input": map[string]any{
			"mode": "image", "referenceImages": []any{map[string]any{"storageKey": "resource:" + refID}},
			"config": map[string]any{"size": "1:1", "apiKey": "forged"},
		},
	})
	editView := f.waitTerminal(f.at, f.a.ID, editID)
	if editView["status"] != "succeeded" {
		t.Fatalf("edit task status = %v error=%v", editView["status"], editView["error"])
	}
	editResourceID := canvasTaskResourceID(t, editView, "image")
	f.assertResourceBytes(editResourceID, canvasTaskEditedPNG)
	editCalls := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/images/edits")
	if len(editCalls) != 1 || editCalls[0].Authorization != "Bearer "+canvasTaskImageKey {
		t.Fatalf("edit calls = %#v", editCalls)
	}
	mediaType, params, err := mime.ParseMediaType(editCalls[0].ContentType)
	if err != nil || mediaType != "multipart/form-data" {
		t.Fatalf("edit content type = %q err=%v", editCalls[0].ContentType, err)
	}
	form, err := multipart.NewReader(bytes.NewReader(editCalls[0].Body), params["boundary"]).ReadForm(24 << 20)
	if err != nil {
		t.Fatalf("decode edit multipart: %v", err)
	}
	defer form.RemoveAll()
	if model := form.Value["model"]; len(model) != 1 || model[0] != canvasTaskImageModel {
		t.Fatalf("edit model = %#v", form.Value["model"])
	}
	if prompt := form.Value["prompt"]; len(prompt) != 1 || prompt[0] != "把背景换成雪山" {
		t.Fatalf("edit prompt = %#v", form.Value["prompt"])
	}
	if size := form.Value["size"]; len(size) != 1 || size[0] != "1024x1024" {
		t.Fatalf("edit size = %#v", form.Value["size"])
	}
	files := form.File["image"]
	if len(files) != 1 || files[0].Filename != "ref-1.png" {
		t.Fatalf("edit files = %#v", files)
	}
	file, err := files[0].Open()
	if err != nil {
		t.Fatalf("open edit image: %v", err)
	}
	refBytes, _ := io.ReadAll(file)
	_ = file.Close()
	if !bytes.Equal(refBytes, canvasTaskRefPNG) {
		t.Fatalf("edit image bytes = %q", refBytes)
	}
}

func TestCanvasTaskVideoGenerationAndCancellation(t *testing.T) {
	f := newCanvasTaskFixture(t)
	endpoint := f.upstream.url + "/v1"
	f.verifyStage("video_generate", canvasTaskVideoModel, endpoint, canvasTaskVideoKey)
	flashID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-video", "nodeId": "node-video-1", "type": "canvas_video",
		"prompt": "镜头推进，海面日出", "model": "creative-managed::" + canvasTaskVideoModel,
		"input": map[string]any{"mode": "video", "config": map[string]any{
			"size": "9:16", "videoSeconds": float64(8), "videoGenerateAudio": "false",
			"baseUrl": "http://127.0.0.1:1/forged", "apiKey": "forged",
		}},
	})
	flashView := f.waitTerminal(f.at, f.a.ID, flashID)
	if flashView["status"] != "succeeded" {
		t.Fatalf("video task status = %v error=%v", flashView["status"], flashView["error"])
	}
	flashResourceID := canvasTaskResourceID(t, flashView, "video")
	flashResult := canvasTaskResult(t, flashView)
	flashVideo, _ := flashResult["video"].(map[string]any)
	if flashResult["mode"] != "video" || flashVideo["url"] != "/api/resources/"+flashResourceID+"/file" ||
		flashVideo["storageKey"] != "resource:"+flashResourceID || flashVideo["resourceId"] != flashResourceID ||
		flashVideo["mimeType"] != "video/mp4" || flashVideo["dataUrl"] != "" || int(flashVideo["bytes"].(float64)) != len(canvasTaskVideoBytes) {
		t.Fatalf("video result = %#v", flashResult)
	}
	f.assertResourceBytes(flashResourceID, canvasTaskVideoBytes)

	refID := f.seedImageResource(f.a.ID, "video-ref.png", canvasTaskRefPNG)
	seriesID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-video", "nodeId": "node-video-series", "type": "canvas_video",
		"prompt": "角色转身", "model": "creative-managed::" + canvasTaskVideoSeriesModel,
		"input": map[string]any{
			"mode": "video", "referenceImages": []any{map[string]any{"storageKey": "resource:" + refID}},
			"config": map[string]any{"size": "4:3", "videoSeconds": float64(10)},
		},
	})
	seriesView := f.waitTerminal(f.at, f.a.ID, seriesID)
	if seriesView["status"] != "succeeded" {
		t.Fatalf("series video task status = %v error=%v", seriesView["status"], seriesView["error"])
	}
	_ = canvasTaskResourceID(t, seriesView, "video")

	type videoSubmit struct {
		Model         string           `json:"model"`
		Ratio         string           `json:"ratio"`
		Duration      int              `json:"duration"`
		GenerateAudio bool             `json:"generate_audio"`
		Watermark     bool             `json:"watermark"`
		Content       []map[string]any `json:"content"`
	}
	submissions := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/contents/generations/tasks")
	if len(submissions) != 2 {
		t.Fatalf("video submissions = %d", len(submissions))
	}
	var first videoSubmit
	if err := json.Unmarshal(submissions[0].Body, &first); err != nil {
		t.Fatalf("decode first video submit: %v", err)
	}
	if submissions[0].Authorization != "Bearer "+canvasTaskVideoKey || first.Model != canvasTaskVideoModel ||
		first.Ratio != "9:16" || first.Duration != 8 || first.GenerateAudio || first.Watermark || len(first.Content) != 1 {
		t.Fatalf("first video submit = %q %s", submissions[0].Authorization, submissions[0].Body)
	}
	if first.Content[0]["type"] != "text" || first.Content[0]["text"] != "镜头推进，海面日出" {
		t.Fatalf("first video content = %#v", first.Content)
	}
	var second videoSubmit
	if err := json.Unmarshal(submissions[1].Body, &second); err != nil {
		t.Fatalf("decode second video submit: %v", err)
	}
	if submissions[1].Authorization != "Bearer "+canvasTaskVideoKey || second.Model != canvasTaskVideoSeriesModel ||
		second.Ratio != "4:3" || second.Duration != 10 || !second.GenerateAudio || second.Watermark || len(second.Content) != 2 {
		t.Fatalf("second video submit = %q %s", submissions[1].Authorization, submissions[1].Body)
	}
	imagePart, _ := second.Content[1]["image_url"].(map[string]any)
	link, _ := imagePart["url"].(string)
	if second.Content[1]["type"] != "image_url" || second.Content[1]["role"] != "first_frame" || !strings.HasPrefix(link, f.objects.url+"/objects/") {
		t.Fatalf("second video reference = %#v", second.Content[1])
	}

	f.upstream.setHang(true)
	cancelID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-video", "nodeId": "node-video-cancel", "type": "canvas_video",
		"prompt": "等待取消的视频", "model": "creative-managed::" + canvasTaskVideoModel,
		"input": map[string]any{"mode": "video"},
	})
	deadline := time.Now().Add(5 * time.Second)
	for f.upstream.pollCount("vid-cancel-") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("cancel task was never polled")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancelRec := f.request(http.MethodPost, "/api/tasks/"+cancelID+"/cancel", f.at, f.a.ID, nil)
	if cancelRec.Code != http.StatusOK {
		t.Fatalf("cancel task: %d %s", cancelRec.Code, cancelRec.Body)
	}
	cancelView := decodeCanvasTaskData(t, cancelRec)
	if cancelView["status"] != "cancelled" {
		t.Fatalf("cancel response = %#v", cancelView)
	}
	finalView := f.waitTerminal(f.at, f.a.ID, cancelID)
	if finalView["status"] != "cancelled" || finalView["resultJson"] != "" {
		t.Fatalf("cancelled task = %#v", finalView)
	}
	time.Sleep(80 * time.Millisecond)
	afterView := decodeCanvasTaskData(t, f.request(http.MethodGet, "/api/tasks/"+cancelID, f.at, f.a.ID, nil))
	if afterView["status"] != "cancelled" || afterView["resultJson"] != "" {
		t.Fatalf("cancelled task was overwritten = %#v", afterView)
	}
}

func TestCanvasTaskReferenceVideoUsesSeedanceReferenceParams(t *testing.T) {
	f := newCanvasTaskFixture(t)
	f.verifyStage("video_generate", canvasTaskVideoModel, f.upstream.url+"/v1", canvasTaskVideoKey)
	refBytes := []byte("canvas-task-reference-video")
	ref, _, err := f.tos.StoreStream(f.ctx, f.a.ID, "video", "reference.mp4", "video/mp4", int64(len(refBytes)), 0, 0, 0, bytes.NewReader(refBytes), nil)
	if err != nil || ref == nil || ref.ID == "" {
		t.Fatalf("seed reference video: %v %#v", err, ref)
	}
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-video-ref", "nodeId": "node-video-ref", "type": "canvas_video",
		"prompt": "参考视频中的人物动作", "model": "creative-managed::" + canvasTaskVideoModel,
		"input": map[string]any{
			"mode": "video", "operation": "reference_to_video",
			"referenceVideos": []any{map[string]any{"storageKey": "resource:" + ref.ID}},
			"config":          map[string]any{"size": "16:9", "videoSeconds": float64(5)},
		},
	})
	view := f.waitTerminal(f.at, f.a.ID, taskID)
	if view["status"] != "succeeded" {
		t.Fatalf("reference video task status = %v error=%v", view["status"], view["error"])
	}
	submissions := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/contents/generations/tasks")
	if len(submissions) != 1 {
		t.Fatalf("video submissions = %d", len(submissions))
	}
	var payload struct {
		OmniReferenceTaskType string           `json:"omni_reference_task_type"`
		Resolution            string           `json:"resolution"`
		Content               []map[string]any `json:"content"`
	}
	if err := json.Unmarshal(submissions[0].Body, &payload); err != nil {
		t.Fatalf("decode reference video payload: %v", err)
	}
	if payload.OmniReferenceTaskType != "reference" || payload.Resolution != "720p" {
		t.Fatalf("reference video payload = %s", submissions[0].Body)
	}
	if len(payload.Content) != 2 || payload.Content[1]["type"] != "video_url" || payload.Content[1]["role"] != "reference_video" {
		t.Fatalf("reference video content = %#v", payload.Content)
	}
}

func TestCanvasTaskVideoFailureSanitizesUpstreamReason(t *testing.T) {
	f := newCanvasTaskFixture(t)
	f.verifyStage("video_generate", canvasTaskVideoModel, f.upstream.url+"/v1", canvasTaskVideoKey)
	f.upstream.setVideoFailure(map[string]any{
		"status": "failed",
		"error": map[string]any{
			"code":    "OutputVideoSensitiveContentDetected",
			"message": "blocked at https://secret.internal sk-123456",
		},
	})
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-video-failed", "nodeId": "node-video-failed", "type": "canvas_video",
		"prompt": "镜头测试", "model": "creative-managed::" + canvasTaskVideoModel,
		"input": map[string]any{"mode": "video"},
	})
	view := f.waitTerminal(f.at, f.a.ID, taskID)
	if view["status"] != "failed" {
		t.Fatalf("failed video task status = %v", view["status"])
	}
	errText, _ := view["error"].(string)
	if !strings.Contains(errText, "OutputVideoSensitiveContentDetected") || !strings.Contains(errText, "安全审核") {
		t.Fatalf("video failure lost upstream safety reason: %q", errText)
	}
	if strings.Contains(errText, "https://secret.internal") || strings.Contains(errText, "secret.internal") || strings.Contains(errText, "sk-123456") {
		t.Fatalf("video failure leaked sensitive upstream details: %q", errText)
	}
}

func TestCanvasTaskAudioGeneration(t *testing.T) {
	f := newCanvasTaskFixture(t)
	f.verifyStage("voice_generate", canvasTaskAudioModel, f.upstream.url+"/v1", canvasTaskAudioKey)
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-audio", "nodeId": "node-audio-1", "type": "canvas_audio",
		"prompt": "配音测试台词", "model": "creative-managed::" + canvasTaskAudioModel,
		"input": map[string]any{"mode": "audio", "config": map[string]any{"audioVoice": "Ethan"}},
	})
	view := f.waitTerminal(f.at, f.a.ID, taskID)
	if view["status"] != "succeeded" {
		t.Fatalf("audio task status = %v error=%v", view["status"], view["error"])
	}
	resourceID := canvasTaskResourceID(t, view, "audio")
	result := canvasTaskResult(t, view)
	audio, _ := result["audio"].(map[string]any)
	if result["mode"] != "audio" || audio["url"] != "/api/resources/"+resourceID+"/file" ||
		audio["storageKey"] != "resource:"+resourceID || audio["resourceId"] != resourceID ||
		audio["mimeType"] != "audio/wav" || audio["dataUrl"] != "" || int(audio["bytes"].(float64)) != len(canvasTaskAudioBytes) {
		t.Fatalf("audio result = %#v", result)
	}
	f.assertResourceBytes(resourceID, canvasTaskAudioBytes)
	calls := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/api/v1/services/aigc/multimodal-generation/generation")
	if len(calls) != 1 || calls[0].Authorization != "Bearer "+canvasTaskAudioKey {
		t.Fatalf("audio calls = %#v", calls)
	}
	var payload struct {
		Model string `json:"model"`
		Input struct {
			Text         string `json:"text"`
			Voice        string `json:"voice"`
			LanguageType string `json:"language_type"`
		} `json:"input"`
	}
	if err := json.Unmarshal(calls[0].Body, &payload); err != nil {
		t.Fatalf("decode audio payload: %v", err)
	}
	if payload.Model != canvasTaskAudioModel || payload.Input.Text != "配音测试台词" || payload.Input.Voice != "Ethan" || payload.Input.LanguageType != "Chinese" {
		t.Fatalf("audio payload = %s", calls[0].Body)
	}
}

func TestCanvasTaskIsolationAcrossAccounts(t *testing.T) {
	f := newCanvasTaskFixture(t)
	endpoint := f.upstream.url + "/v1"
	f.verifyStage("image_generate", canvasTaskImageModel, endpoint, canvasTaskImageKey)
	f.verifyStage("image_edit", canvasTaskImageModel, endpoint, canvasTaskImageKey)
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-isolation", "nodeId": "node-owner", "type": "canvas_image",
		"prompt": "属于账号 A 的图片", "model": "creative-managed::" + canvasTaskImageModel,
		"input": map[string]any{"mode": "image"},
	})
	ownerView := f.waitTerminal(f.at, f.a.ID, taskID)
	if ownerView["status"] != "succeeded" {
		t.Fatalf("owner task status = %v error=%v", ownerView["status"], ownerView["error"])
	}
	ownerResourceID := canvasTaskResourceID(t, ownerView, "image")
	if rec := f.request(http.MethodGet, "/api/tasks/"+taskID, "", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous task read: %d %s", rec.Code, rec.Body)
	}
	if rec := f.request(http.MethodGet, "/api/tasks/"+taskID, f.at, f.b.ID, nil); rec.Code != http.StatusConflict {
		t.Fatalf("wrong workspace task read: %d %s", rec.Code, rec.Body)
	}
	for _, path := range []struct{ method, path string }{
		{http.MethodGet, "/api/tasks/" + taskID},
		{http.MethodPost, "/api/tasks/" + taskID + "/cancel"},
		{http.MethodPost, "/api/tasks/" + taskID + "/retry"},
	} {
		rec := f.request(path.method, path.path, f.bt, f.b.ID, nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("foreign %s %s: %d %s", path.method, path.path, rec.Code, rec.Body)
		}
	}
	foreignTaskID := f.createTask(f.bt, f.b.ID, map[string]any{
		"projectId": "canvas-isolation", "nodeId": "node-foreign-ref", "type": "canvas_image",
		"prompt": "盗用 A 的资源", "model": "creative-managed::" + canvasTaskImageModel,
		"input": map[string]any{"mode": "image", "referenceImages": []any{map[string]any{"storageKey": "resource:" + ownerResourceID}}},
	})
	foreignView := f.waitTerminal(f.bt, f.b.ID, foreignTaskID)
	if foreignView["status"] != "failed" {
		t.Fatalf("foreign ref task status = %v error=%v", foreignView["status"], foreignView["error"])
	}
	errText, _ := foreignView["error"].(string)
	if errText == "" || strings.Contains(errText, ownerResourceID) || strings.Contains(errText, "/api/resources/") ||
		strings.Contains(errText, f.objects.url) || strings.Contains(errText, f.upstream.url) {
		t.Fatalf("foreign ref task leaked error: %q", errText)
	}
	if outputs, _ := foreignView["outputs"].([]any); len(outputs) != 0 {
		t.Fatalf("foreign ref task outputs = %#v", foreignView["outputs"])
	}
	if edits := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/images/edits"); len(edits) != 0 {
		t.Fatalf("foreign resource reached upstream: %#v", edits)
	}
}

func TestCanvasTaskRetryRefreshesStartedAt(t *testing.T) {
	f := newCanvasTaskFixture(t)
	f.verifyStage("video_generate", canvasTaskVideoModel, f.upstream.url+"/v1", canvasTaskVideoKey)
	f.upstream.setVideoFailure(map[string]any{
		"status": "failed",
		"error":  map[string]any{"code": "UpstreamTemporaryFailure", "message": "upstream temporary failure"},
	})
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-retry", "nodeId": "node-retry", "type": "canvas_video",
		"prompt": "重试耗时测试", "model": "creative-managed::" + canvasTaskVideoModel,
		"input": map[string]any{"mode": "video"},
	})
	firstView := f.waitTerminal(f.at, f.a.ID, taskID)
	if firstView["status"] != "failed" {
		t.Fatalf("first attempt status = %v error=%v", firstView["status"], firstView["error"])
	}
	firstStartedAt := canvasTaskTime(t, firstView, "startedAt")
	firstCompletedAt := canvasTaskTime(t, firstView, "completedAt")
	if oldError, _ := firstView["error"].(string); oldError == "" {
		t.Fatalf("first attempt lost failure reason: %#v", firstView)
	}
	f.upstream.setVideoFailure(nil)
	time.Sleep(20 * time.Millisecond)
	retryRec := f.request(http.MethodPost, "/api/tasks/"+taskID+"/retry", f.at, f.a.ID, nil)
	if retryRec.Code != http.StatusOK {
		t.Fatalf("retry task: %d %s", retryRec.Code, retryRec.Body)
	}
	retryView := decodeCanvasTaskData(t, retryRec)
	if retryView["status"] != "queued" {
		t.Fatalf("retry response status = %#v", retryView)
	}
	if retryView["error"] != "" || retryView["errorCode"] != "" || retryView["completedAt"] != nil {
		t.Fatalf("retry response did not clear stale failure: %#v", retryView)
	}
	retryStartedAt := canvasTaskTime(t, retryView, "startedAt")
	if !retryStartedAt.After(firstStartedAt) {
		t.Fatalf("retry response did not refresh startedAt: first=%s retry=%s", firstStartedAt, retryStartedAt)
	}
	finalView := f.waitTerminal(f.at, f.a.ID, taskID)
	if finalView["status"] != "succeeded" {
		t.Fatalf("retry task status = %v error=%v", finalView["status"], finalView["error"])
	}
	_ = canvasTaskResourceID(t, finalView, "video")
	finalStartedAt := canvasTaskTime(t, finalView, "startedAt")
	finalCompletedAt := canvasTaskTime(t, finalView, "completedAt")
	if !finalStartedAt.After(firstStartedAt) {
		t.Fatalf("retried task startedAt not refreshed: first=%s final=%s", firstStartedAt, finalStartedAt)
	}
	if finalStartedAt.After(finalCompletedAt) {
		t.Fatalf("retried task startedAt %s after completedAt %s", finalStartedAt, finalCompletedAt)
	}
	if finalCompletedAt.Before(firstCompletedAt) {
		t.Fatalf("retried task completedAt %s before first completedAt %s", finalCompletedAt, firstCompletedAt)
	}
}

func TestCanvasTaskVideoRateLimitBackoffSucceeds(t *testing.T) {
	f := newCanvasTaskFixture(t)
	f.verifyStage("video_generate", canvasTaskVideoModel, f.upstream.url+"/v1", canvasTaskVideoKey)
	f.upstream.setTransientVideoFailures(map[string]any{
		"status": "failed",
		"error":  map[string]any{"code": "710022004", "message": "rate limited"},
	})
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-rate-limit", "nodeId": "node-rate-limit-retry", "type": "canvas_video",
		"prompt": "限流后自动退避重试", "model": "creative-managed::" + canvasTaskVideoModel,
		"input": map[string]any{"mode": "video"},
	})
	view := f.waitTerminal(f.at, f.a.ID, taskID)
	if view["status"] != "succeeded" {
		t.Fatalf("rate limited video task status = %v error=%v", view["status"], view["error"])
	}
	_ = canvasTaskResourceID(t, view, "video")
	submissions := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/contents/generations/tasks")
	if len(submissions) != 2 {
		t.Fatalf("video submissions = %d, want 2", len(submissions))
	}
}

func TestCanvasTaskVideoRateLimitExhaustionFriendlyError(t *testing.T) {
	f := newCanvasTaskFixture(t)
	f.verifyStage("video_generate", canvasTaskVideoModel, f.upstream.url+"/v1", canvasTaskVideoKey)
	f.upstream.setVideoFailure(map[string]any{
		"status": "failed",
		"error":  map[string]any{"code": "710022004", "message": "rate limited"},
	})
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-rate-limit", "nodeId": "node-rate-limit-exhausted", "type": "canvas_video",
		"prompt": "持续限流", "model": "creative-managed::" + canvasTaskVideoModel,
		"input": map[string]any{"mode": "video"},
	})
	view := f.waitTerminal(f.at, f.a.ID, taskID)
	if view["status"] != "failed" {
		t.Fatalf("rate limited video task status = %v error=%v", view["status"], view["error"])
	}
	errText, _ := view["error"].(string)
	if !strings.Contains(errText, "上游算力当前触发限流") || !strings.Contains(errText, "710022004") || !strings.Contains(errText, "请稍等 1–2 分钟") {
		t.Fatalf("rate limit failure reason not friendly: %q", errText)
	}
	submissions := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/contents/generations/tasks")
	if len(submissions) != 3 {
		t.Fatalf("video submissions = %d, want 3", len(submissions))
	}
}
