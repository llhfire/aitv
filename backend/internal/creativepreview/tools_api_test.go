package creativepreview

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"infinite-canvas/backend/internal/mediatools"
)

func requireCreativeToolFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
}

// creativeToolsTestVideo synthesizes a 2-second 16:9 MP4 with an audio track.
func creativeToolsTestVideo(t *testing.T) []byte {
	t.Helper()
	requireCreativeToolFFmpeg(t)
	out := filepath.Join(t.TempDir(), "clip.mp4")
	base := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=duration=2:size=320x180:rate=10",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
	}
	attempts := [][]string{
		append(append([]string{}, base...), "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "64k", "-shortest", out),
		append(append([]string{}, base...), "-c:v", "mpeg4", "-q:v", "5", "-c:a", "aac", "-b:a", "64k", "-shortest", out),
	}
	var lastErr error
	for _, args := range attempts {
		cmd := exec.Command("ffmpeg", args...)
		if output, err := cmd.CombinedOutput(); err != nil {
			lastErr = fmt.Errorf("%v: %s", err, strings.TrimSpace(string(output)))
			continue
		}
		lastErr = nil
		break
	}
	if lastErr != nil {
		t.Fatalf("synthesize test video: %v", lastErr)
	}
	data, err := os.ReadFile(out)
	if err != nil || len(data) == 0 {
		t.Fatalf("read test video: %v", err)
	}
	return data
}

func creativeToolsSeedVideo(t *testing.T, f *canvasTaskFixture, owner string, data []byte) string {
	t.Helper()
	res, _, err := f.tos.StoreStream(f.ctx, owner, "video", "clip.mp4", "video/mp4", int64(len(data)), 320, 180, 2000, bytes.NewReader(data), nil)
	if err != nil || res == nil || res.ID == "" {
		t.Fatalf("seed video resource: %v %#v", err, res)
	}
	return res.ID
}

func TestCreativeToolsCapabilities(t *testing.T) {
	f := newCanvasTaskFixture(t)
	t.Setenv("CREATIVE_ASR_ENDPOINT", "")

	rec := f.request(http.MethodGet, "/api/creative-tools/capabilities", f.at, f.a.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("capabilities: %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" ||
		rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("security headers missing: %#v", rec.Header())
	}
	data := decodeCanvasTaskData(t, rec)
	if data["ffmpeg"] != true {
		t.Fatalf("ffmpeg capability = %#v", data["ffmpeg"])
	}
	if data["asrConfigured"] != false {
		t.Fatalf("asrConfigured = %#v", data["asrConfigured"])
	}
	if data["asrModel"] != "" || data["asrSource"] != "" {
		t.Fatalf("unexpected unconfigured asr fields: model=%#v source=%#v", data["asrModel"], data["asrSource"])
	}
	if data["visionConfigured"] != false {
		t.Fatalf("visionConfigured = %#v", data["visionConfigured"])
	}

	f.verifyStage("vision", "vision-model-cap", f.upstream.url+"/v1", "vision-key-cap")
	rec = f.request(http.MethodGet, "/api/creative-tools/capabilities", f.at, f.a.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("capabilities after vision verify: %d %s", rec.Code, rec.Body)
	}
	if data = decodeCanvasTaskData(t, rec); data["visionConfigured"] != true {
		t.Fatalf("visionConfigured after verify = %#v", data["visionConfigured"])
	}

	t.Setenv("CREATIVE_ASR_ENDPOINT", "https://asr.example.test/v1")
	rec = f.request(http.MethodGet, "/api/creative-tools/capabilities", f.at, f.a.ID, nil)
	if data = decodeCanvasTaskData(t, rec); data["asrConfigured"] != true {
		t.Fatalf("asrConfigured with endpoint = %#v", data["asrConfigured"])
	}
	if data = decodeCanvasTaskData(t, rec); data["asrSource"] != "env" || data["asrModel"] != "whisper-1" {
		t.Fatalf("env asr fields = %#v", data)
	}

	unauth := f.request(http.MethodGet, "/api/creative-tools/capabilities", "", "", nil)
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated capabilities: %d %s", unauth.Code, unauth.Body)
	}
}

func TestCreativeToolsKeyframes(t *testing.T) {
	f := newCanvasTaskFixture(t)
	video := creativeToolsTestVideo(t)
	resourceID := creativeToolsSeedVideo(t, f, f.a.ID, video)
	body := map[string]any{"resourceId": resourceID, "mode": "interval", "maxFrames": 4, "intervalSeconds": 0.5}

	rec := f.request(http.MethodPost, "/api/creative-tools/keyframes", f.at, f.a.ID, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("keyframes: %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" ||
		rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("security headers missing: %#v", rec.Header())
	}
	data := decodeCanvasTaskData(t, rec)
	source, _ := data["source"].(map[string]any)
	if source["width"] != float64(320) || source["height"] != float64(180) {
		t.Fatalf("source metadata = %#v", source)
	}
	if duration, _ := source["durationMs"].(float64); duration < 1500 {
		t.Fatalf("source durationMs = %#v", source["durationMs"])
	}
	frames, _ := data["frames"].([]any)
	if len(frames) == 0 || len(frames) > 4 {
		t.Fatalf("expected 1..4 frames, got %d: %s", len(frames), rec.Body)
	}
	for index, raw := range frames {
		frame, _ := raw.(map[string]any)
		frameID, _ := frame["resourceId"].(string)
		if frameID == "" {
			t.Fatalf("frame %d missing resourceId: %#v", index, frame)
		}
		if frame["index"] != float64(index+1) ||
			frame["url"] != "/api/resources/"+frameID+"/file" ||
			frame["storageKey"] != "resource:"+frameID {
			t.Fatalf("frame %d contract = %#v", index, frame)
		}
		if frame["width"] != float64(320) || frame["height"] != float64(180) {
			t.Fatalf("frame %d dimensions = %#v", index, frame)
		}
		if bytesValue, _ := frame["bytes"].(float64); bytesValue <= 0 {
			t.Fatalf("frame %d bytes = %#v", index, frame["bytes"])
		}
		stored, err := f.tos.LookupResource(f.ctx, f.a.ID, frameID)
		if err != nil || stored == nil || stored.Kind != "image" || stored.MimeType != "image/jpeg" || stored.Size <= 0 {
			t.Fatalf("frame %d not stored in owner TOS: %v %#v", index, err, stored)
		}
		fileRec := f.request(http.MethodGet, "/api/resources/"+frameID+"/file", f.at, f.a.ID, nil)
		if fileRec.Code != http.StatusOK || fileRec.Body.Len() < 2 || fileRec.Body.Bytes()[0] != 0xFF || fileRec.Body.Bytes()[1] != 0xD8 {
			t.Fatalf("frame %d file: %d len=%d", index, fileRec.Code, fileRec.Body.Len())
		}
		foreignFile := f.request(http.MethodGet, "/api/resources/"+frameID+"/file", f.bt, f.b.ID, nil)
		if foreignFile.Code != http.StatusNotFound {
			t.Fatalf("foreign frame file access = %d", foreignFile.Code)
		}
	}

	foreign := f.request(http.MethodPost, "/api/creative-tools/keyframes", f.bt, f.b.ID, body)
	if foreign.Code != http.StatusNotFound {
		t.Fatalf("foreign keyframes access = %d %s", foreign.Code, foreign.Body)
	}
	noOrigin := canvasBindRequestWithoutOrigin(f, http.MethodPost, "/api/creative-tools/keyframes", f.at, f.a.ID, body)
	if noOrigin.Code != http.StatusForbidden || canvasBindErrorReason(t, noOrigin) != "origin_forbidden" {
		t.Fatalf("missing origin = %d %s", noOrigin.Code, noOrigin.Body)
	}
}

func TestCreativeToolsReframe(t *testing.T) {
	f := newCanvasTaskFixture(t)
	video := creativeToolsTestVideo(t)
	resourceID := creativeToolsSeedVideo(t, f, f.a.ID, video)

	rec := f.request(http.MethodPost, "/api/creative-tools/reframe", f.at, f.a.ID, map[string]any{
		"resourceId": resourceID, "ratio": "9:16", "fit": "pad_blur",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("reframe: %d %s", rec.Code, rec.Body)
	}
	data := decodeCanvasTaskData(t, rec)
	outID, _ := data["resourceId"].(string)
	if outID == "" || outID == resourceID {
		t.Fatalf("reframe resourceId = %#v", data["resourceId"])
	}
	if data["url"] != "/api/resources/"+outID+"/file" || data["storageKey"] != "resource:"+outID {
		t.Fatalf("reframe links = %#v", data)
	}
	width, _ := data["width"].(float64)
	height, _ := data["height"].(float64)
	if width <= 0 || height <= 0 || width >= height {
		t.Fatalf("expected portrait dimensions, got %vx%v", width, height)
	}
	if duration, _ := data["durationMs"].(float64); duration <= 0 {
		t.Fatalf("durationMs = %#v", data["durationMs"])
	}
	if size, _ := data["bytes"].(float64); size <= 0 {
		t.Fatalf("bytes = %#v", data["bytes"])
	}
	stored, err := f.tos.LookupResource(f.ctx, f.a.ID, outID)
	if err != nil || stored == nil || stored.Kind != "video" || stored.MimeType != "video/mp4" || stored.Width >= stored.Height {
		t.Fatalf("reframed resource not stored in owner TOS: %v %#v", err, stored)
	}
	if foreign, foreignErr := f.tos.LookupResource(f.ctx, f.b.ID, outID); foreignErr == nil || foreign != nil {
		t.Fatalf("foreign account can read reframed resource: %#v", foreign)
	}
	fileRec := f.request(http.MethodGet, "/api/resources/"+outID+"/file", f.at, f.a.ID, nil)
	if fileRec.Code != http.StatusOK || fileRec.Body.Len() == 0 {
		t.Fatalf("reframed file: %d len=%d", fileRec.Code, fileRec.Body.Len())
	}
	outPath := filepath.Join(t.TempDir(), "out.mp4")
	if err := os.WriteFile(outPath, fileRec.Body.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	meta, err := mediatools.ProbeVideo(f.ctx, outPath)
	if err != nil || !meta.HasVideo || meta.Width >= meta.Height {
		t.Fatalf("reframed output probe: %v %+v", err, meta)
	}

	invalid := f.request(http.MethodPost, "/api/creative-tools/reframe", f.at, f.a.ID, map[string]any{
		"resourceId": resourceID, "ratio": "5:4", "fit": "pad_blur",
	})
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid ratio accepted: %d %s", invalid.Code, invalid.Body)
	}
}

func TestCreativeToolsTranscribe(t *testing.T) {
	f := newCanvasTaskFixture(t)
	video := creativeToolsTestVideo(t)
	resourceID := creativeToolsSeedVideo(t, f, f.a.ID, video)

	t.Setenv("CREATIVE_ASR_ENDPOINT", "")
	unconfigured := f.request(http.MethodPost, "/api/creative-tools/transcribe", f.at, f.a.ID, map[string]any{"resourceId": resourceID})
	if unconfigured.Code != http.StatusServiceUnavailable || canvasBindErrorReason(t, unconfigured) != "asr_not_configured" {
		t.Fatalf("unconfigured transcribe = %d %s", unconfigured.Code, unconfigured.Body)
	}
	if !strings.Contains(unconfigured.Body.String(), "请在「模型配置」中配置并验证「语音转写」模型") {
		t.Fatalf("unconfigured message = %s", unconfigured.Body)
	}

	var hits atomic.Int32
	asr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/audio/transcriptions" {
			http.Error(w, "unexpected route", http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer asr-secret-key" {
			http.Error(w, "bad auth", http.StatusUnauthorized)
			return
		}
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			http.Error(w, "bad multipart", http.StatusBadRequest)
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "missing file", http.StatusBadRequest)
			return
		}
		data, _ := io.ReadAll(file)
		_ = file.Close()
		if len(data) == 0 || header.Filename == "" {
			http.Error(w, "empty file", http.StatusBadRequest)
			return
		}
		if r.FormValue("model") != "whisper-1" || r.FormValue("language") != "zh" || r.FormValue("response_format") != "verbose_json" {
			http.Error(w, "bad fields", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"text":"你好世界","language":"zh","duration":2.0,"segments":[{"start":0,"end":1,"text":"你好"},{"start":1,"end":2,"text":"世界"}]}`))
	}))
	defer asr.Close()
	t.Setenv("CREATIVE_ASR_ENDPOINT", asr.URL+"/v1/audio/transcriptions")
	t.Setenv("CREATIVE_ASR_API_KEY", "asr-secret-key")
	t.Setenv("CREATIVE_ASR_MODEL", "")

	rec := f.request(http.MethodPost, "/api/creative-tools/transcribe", f.at, f.a.ID, map[string]any{"resourceId": resourceID, "language": "zh"})
	if rec.Code != http.StatusOK {
		t.Fatalf("transcribe: %d %s", rec.Code, rec.Body)
	}
	data := decodeCanvasTaskData(t, rec)
	if data["text"] != "你好世界" || data["language"] != "zh" || data["durationSeconds"] != float64(2) {
		t.Fatalf("transcribe result = %#v", data)
	}
	srt, _ := data["srt"].(string)
	if !strings.Contains(srt, "00:00:00,000 --> 00:00:01,000") || !strings.Contains(srt, "你好") {
		t.Fatalf("transcribe srt = %q", srt)
	}
	segments, _ := data["segments"].([]any)
	if len(segments) != 2 {
		t.Fatalf("transcribe segments = %#v", data["segments"])
	}
	if hits.Load() != 1 {
		t.Fatalf("expected one ASR call, got %d", hits.Load())
	}

	foreign := f.request(http.MethodPost, "/api/creative-tools/transcribe", f.bt, f.b.ID, map[string]any{"resourceId": resourceID, "language": "zh"})
	if foreign.Code != http.StatusNotFound {
		t.Fatalf("foreign transcribe access = %d %s", foreign.Code, foreign.Body)
	}
	if hits.Load() != 1 {
		t.Fatalf("foreign request reached ASR: hits=%d", hits.Load())
	}
}

func TestCreativeToolsTranscribeUsesStageModel(t *testing.T) {
	f := newCanvasTaskFixture(t)
	t.Setenv("CREATIVE_ASR_ENDPOINT", "")
	t.Setenv("CREATIVE_ASR_MODEL", "")
	const stageKey = "fixture-voice-transcribe-key"
	f.verifyStage("voice_transcribe", "qwen3-asr-flash", f.upstream.url+"/v1", stageKey)

	rec := f.request(http.MethodGet, "/api/creative-tools/capabilities", f.at, f.a.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("capabilities: %d %s", rec.Code, rec.Body)
	}
	data := decodeCanvasTaskData(t, rec)
	if data["asrConfigured"] != true || data["asrModel"] != "qwen3-asr-flash" || data["asrSource"] != "stage_model" {
		t.Fatalf("stage asr capabilities = %#v", data)
	}
	if strings.Contains(rec.Body.String(), f.upstream.url) || strings.Contains(rec.Body.String(), stageKey) {
		t.Fatalf("capabilities leaked asr endpoint or key: %s", rec.Body)
	}

	audio := []byte("RIFF\x24\x00\x00\x00WAVEfmt fake-audio")
	seeded, _, err := f.tos.StoreStream(f.ctx, f.a.ID, "audio", "clip.wav", "audio/wav", int64(len(audio)), 0, 0, 0, bytes.NewReader(audio), nil)
	if err != nil || seeded == nil || seeded.ID == "" {
		t.Fatalf("seed audio resource: %v %#v", err, seeded)
	}

	// An env endpoint must not override a verified voice_transcribe stage model.
	t.Setenv("CREATIVE_ASR_ENDPOINT", "https://asr.example.test/v1")
	rec = f.request(http.MethodPost, "/api/creative-tools/transcribe", f.at, f.a.ID, map[string]any{
		"resourceId": seeded.ID,
		"language":   "zh",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("stage transcribe: %d %s", rec.Code, rec.Body)
	}
	data = decodeCanvasTaskData(t, rec)
	if data["text"] != canvasTaskTextOutput || data["language"] != "zh" {
		t.Fatalf("stage transcribe result = %#v", data)
	}
	srt, _ := data["srt"].(string)
	if !strings.Contains(srt, canvasTaskTextOutput) {
		t.Fatalf("stage transcribe srt = %q", srt)
	}

	calls := f.upstream.callsSnapshot()
	var transcribeCall *canvasTaskUpstreamCall
	for index := range calls {
		if calls[index].Method == http.MethodPost && calls[index].Path == "/v1/chat/completions" {
			transcribeCall = &calls[index]
		}
	}
	if transcribeCall == nil {
		t.Fatalf("voice_transcribe stage call not found in upstream calls: %#v", calls)
	}
	if transcribeCall.Authorization != "Bearer "+stageKey {
		t.Fatalf("voice_transcribe authorization = %q", transcribeCall.Authorization)
	}
	var payload struct {
		Model    string `json:"model"`
		Stream   bool   `json:"stream"`
		Messages []struct {
			Role    string `json:"role"`
			Content []struct {
				Type       string `json:"type"`
				InputAudio struct {
					Data string `json:"data"`
				} `json:"input_audio"`
			} `json:"content"`
		} `json:"messages"`
		ExtraBody struct {
			ASROptions map[string]any `json:"asr_options"`
		} `json:"extra_body"`
	}
	if err := json.Unmarshal(transcribeCall.Body, &payload); err != nil {
		t.Fatalf("decode voice_transcribe payload: %v body=%s", err, transcribeCall.Body)
	}
	if payload.Model != "qwen3-asr-flash" || payload.Stream || len(payload.Messages) != 1 ||
		len(payload.Messages[0].Content) != 1 || payload.Messages[0].Content[0].Type != "input_audio" ||
		!strings.HasPrefix(payload.Messages[0].Content[0].InputAudio.Data, "data:audio/wav;base64,") {
		t.Fatalf("voice_transcribe payload = %#v", payload)
	}
	if payload.ExtraBody.ASROptions["enable_itn"] != false || payload.ExtraBody.ASROptions["language"] != "zh" {
		t.Fatalf("voice_transcribe asr options = %#v", payload.ExtraBody.ASROptions)
	}
}

func TestCreativeToolsScriptBreakdown(t *testing.T) {
	for _, stage := range []string{"vision", "general_text"} {
		t.Run(stage, func(t *testing.T) {
			testCreativeToolsScriptBreakdown(t, stage)
		})
	}
}

func testCreativeToolsScriptBreakdown(t *testing.T, stage string) {
	f := newCanvasTaskFixture(t)
	t.Setenv("CREATIVE_ASR_ENDPOINT", "")
	video := creativeToolsTestVideo(t)
	resourceID := creativeToolsSeedVideo(t, f, f.a.ID, video)

	var calls atomic.Int32
	var mu sync.Mutex
	var captured []byte
	vlm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			http.Error(w, "unexpected route", http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer vision-key" {
			http.Error(w, "bad auth", http.StatusUnauthorized)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		captured = raw
		mu.Unlock()
		content := "```json\n" +
			`{"title":"逆风翻盘","summary":"新人逆转职场困局","hook":"方案被撕碎的那一刻",` +
			`"characters":[{"name":"林晓","description":"新人策划"}],` +
			`"scenes":[{"index":1,"timeRange":"0-1s","visual":"会议室全景","dialogue":"这方案不行","camera":"推近"},` +
			`{"index":2,"timeRange":"1-2s","visual":"主角亮出证据","dialogue":"","camera":"切近景"}]}` +
			"\n```"
		writeCanvasTaskJSON(w, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}}})
	}))
	defer vlm.Close()
	if stage == "vision" {
		f.verifyStage("general_text", "other-model", vlm.URL+"/v1", "other-key")
	}
	f.verifyStage(stage, "vision-model-x", vlm.URL+"/v1", "vision-key")

	rec := f.request(http.MethodPost, "/api/creative-tools/script-breakdown", f.at, f.a.ID, map[string]any{
		"resourceId": resourceID, "style": "短剧反转", "maxFrames": 3,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("script-breakdown: %d %s", rec.Code, rec.Body)
	}
	data := decodeCanvasTaskData(t, rec)
	if data["title"] != "逆风翻盘" || data["summary"] != "新人逆转职场困局" || data["hook"] != "方案被撕碎的那一刻" {
		t.Fatalf("breakdown header = %#v", data)
	}
	characters, _ := data["characters"].([]any)
	if len(characters) != 1 {
		t.Fatalf("breakdown characters = %#v", data["characters"])
	}
	character, _ := characters[0].(map[string]any)
	if character["name"] != "林晓" || character["description"] != "新人策划" {
		t.Fatalf("breakdown character = %#v", character)
	}
	scenes, _ := data["scenes"].([]any)
	if len(scenes) != 2 {
		t.Fatalf("breakdown scenes = %#v", data["scenes"])
	}
	frames, _ := data["frames"].([]any)
	if len(frames) == 0 || len(frames) > 3 {
		t.Fatalf("breakdown frames = %#v", data["frames"])
	}
	firstFrame, _ := frames[0].(map[string]any)
	frameID, _ := firstFrame["resourceId"].(string)
	if frameID == "" || firstFrame["url"] != "/api/resources/"+frameID+"/file" {
		t.Fatalf("breakdown frame = %#v", firstFrame)
	}
	firstScene, _ := scenes[0].(map[string]any)
	if firstScene["frameResourceId"] != frameID ||
		firstScene["timeRange"] != "0-1s" || firstScene["visual"] != "会议室全景" ||
		firstScene["dialogue"] != "这方案不行" || firstScene["camera"] != "推近" {
		t.Fatalf("breakdown first scene = %#v", firstScene)
	}
	if len(frames) >= 2 {
		secondFrame, _ := frames[1].(map[string]any)
		secondScene, _ := scenes[1].(map[string]any)
		if secondScene["frameResourceId"] != secondFrame["resourceId"] {
			t.Fatalf("second scene frame mapping = %#v frames=%#v", secondScene, frames)
		}
	}
	for index, raw := range frames {
		frame, _ := raw.(map[string]any)
		id, _ := frame["resourceId"].(string)
		stored, err := f.tos.LookupResource(f.ctx, f.a.ID, id)
		if err != nil || stored == nil || stored.Kind != "image" || stored.MimeType != "image/jpeg" {
			t.Fatalf("breakdown frame %d not stored in owner TOS: %v %#v", index, err, stored)
		}
	}

	mu.Lock()
	payloadRaw := append([]byte(nil), captured...)
	mu.Unlock()
	var payload struct {
		Model    string `json:"model"`
		Stream   bool   `json:"stream"`
		Messages []struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(payloadRaw, &payload); err != nil {
		t.Fatalf("decode VLM payload: %v body=%s", err, payloadRaw)
	}
	if payload.Model != "vision-model-x" || payload.Stream || len(payload.Messages) == 0 {
		t.Fatalf("VLM payload = %#v", payload)
	}
	if !strings.Contains(string(payloadRaw), "data:image/jpeg;base64,") {
		t.Fatalf("VLM payload missing keyframe data URL: %s", payloadRaw)
	}
	if !strings.Contains(string(payloadRaw), "短剧反转") {
		t.Fatalf("VLM payload missing style hint: %s", payloadRaw)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected one VLM call, got %d", calls.Load())
	}

	foreign := f.request(http.MethodPost, "/api/creative-tools/script-breakdown", f.bt, f.b.ID, map[string]any{"resourceId": resourceID})
	if foreign.Code != http.StatusNotFound {
		t.Fatalf("foreign breakdown access = %d %s", foreign.Code, foreign.Body)
	}
	if calls.Load() != 1 {
		t.Fatalf("foreign request reached VLM: calls=%d", calls.Load())
	}
}
