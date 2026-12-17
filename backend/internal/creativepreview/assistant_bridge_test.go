package creativepreview

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
)

type previewAgentHostCall struct {
	Method string
	Path   string
	Header http.Header
	Body   []byte
}

type previewMockAgentHost struct {
	token string
	mu    sync.Mutex
	calls []previewAgentHostCall
	onReq func(*http.Request, []byte) (int, map[string]any)
	ws    http.Handler
	url   string
}

func (m *previewMockAgentHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if r.Header.Get("X-Beeftv-Agent-Token") != m.token {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":403,"reason":"invalid_agent_token"}`))
		return
	}
	m.mu.Lock()
	m.calls = append(m.calls, previewAgentHostCall{Method: r.Method, Path: r.URL.RequestURI(), Header: r.Header.Clone(), Body: body})
	m.mu.Unlock()
	status, payload := http.StatusOK, map[string]any{"ok": true}
	switch {
	case m.onReq != nil:
		status, payload = m.onReq(r, body)
	case r.URL.Path == "/health":
		payload = map[string]any{"ok": true, "multiTenant": true}
	case r.URL.Path == "/sessions" && r.Method == http.MethodGet:
		payload = map[string]any{"sessions": []any{}}
	case r.URL.Path == "/sessions" && r.Method == http.MethodPost:
		payload = map[string]any{"sessionId": "durable:test-session"}
	case r.URL.Path == "/history":
		payload = map[string]any{"turns": []any{}}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (m *previewMockAgentHost) snapshot() []previewAgentHostCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]previewAgentHostCall(nil), m.calls...)
}

func (m *previewMockAgentHost) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.calls)
}

func (m *previewMockAgentHost) last() (previewAgentHostCall, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.calls) == 0 {
		return previewAgentHostCall{}, false
	}
	return m.calls[len(m.calls)-1], true
}

func (m *previewMockAgentHost) reset() {
	m.mu.Lock()
	m.calls = nil
	m.mu.Unlock()
}

type previewStageVerifier struct{}

func (previewStageVerifier) Verify(context.Context, string, string, string) error { return nil }

type previewAssistantFixture struct {
	t          *testing.T
	ctx        context.Context
	origin     string
	secret     string
	store      *creativestudio.Store
	server     *Server
	host       *previewMockAgentHost
	agentToken string
	admin      *creativestudio.Account
	a          *creativestudio.Account
	b          *creativestudio.Account
	aToken     string
	bToken     string
	modelDir   string
}

func newPreviewAssistantFixture(t *testing.T) *previewAssistantFixture {
	t.Helper()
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
	store := creativestudio.NewStore(db)
	if err := store.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	secret := "fixture-login-secret"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	_, admin, err := store.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	accounts := map[string]*creativestudio.Account{}
	tokens := map[string]string{}
	for _, name := range []string{"a@example.test", "b@example.test"} {
		if err := store.CreateAccount(ctx, admin.ID, name, secret); err != nil {
			t.Fatal(err)
		}
		token, account, err := store.Login(ctx, name, secret, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		accounts[name], tokens[name] = account, token
	}
	const origin = "http://127.0.0.1:8894"
	agentToken := "fixture-agent-host-token"
	mock := &previewMockAgentHost{token: agentToken}
	mockServer := httptest.NewServer(mock)
	t.Cleanup(mockServer.Close)
	mock.url = mockServer.URL
	canvasDir := filepath.Join(root, "canvas")
	server, err := OpenWithOptions(ctx, store, origin, canvasDir, PreviewOptions{
		EnableCanvasAgent:    true,
		AgentHostRemoteURL:   mockServer.URL,
		AgentHostRemoteToken: agentToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close(context.Background()) })
	f := &previewAssistantFixture{
		t: t, ctx: ctx, origin: origin, secret: secret, store: store, server: server, host: mock,
		agentToken: agentToken, admin: admin,
		a: accounts["a@example.test"], b: accounts["b@example.test"],
		aToken: tokens["a@example.test"], bToken: tokens["b@example.test"],
		modelDir: filepath.Join(filepath.Dir(canvasDir), "model-keys"),
	}
	f.saveVerifiedStage("general_text", "creative-managed-text", "https://llm.example.test/v1", "sk-fixture-model-key")
	f.createCanvas(f.aToken, f.a.ID, "canvas-a", "a-canvas-title")
	f.createCanvas(f.bToken, f.b.ID, "canvas-b", "b-canvas-title")
	return f
}

func (f *previewAssistantFixture) request(method, path string, body any, token, workspace string, extra map[string]string) *httptest.ResponseRecorder {
	f.t.Helper()
	var data bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&data).Encode(body); err != nil {
			f.t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, f.origin+path, &data)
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
	for key, value := range extra {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	f.server.ServeHTTP(rec, req)
	return rec
}

func (f *previewAssistantFixture) createCanvas(token, workspace, id, title string) {
	f.t.Helper()
	body := map[string]any{"project": map[string]any{"id": id, "title": title, "revision": 0, "nodes": []any{}, "connections": []any{}}}
	rec := f.request(http.MethodPut, "/api/canvas-projects/"+id, body, token, workspace, nil)
	if rec.Code != http.StatusOK {
		f.t.Fatalf("create canvas %s: %d %s", id, rec.Code, rec.Body)
	}
}

func (f *previewAssistantFixture) saveVerifiedStage(stage, model, endpoint, key string) {
	f.t.Helper()
	input := creativestudio.StageInput{Stage: stage, Model: model, Endpoint: endpoint, Key: key}
	if err := f.store.SaveStageModel(f.ctx, f.admin.ID, f.modelDir, input); err != nil {
		f.t.Fatalf("save stage model: %v", err)
	}
	if err := f.store.VerifyStageModel(f.ctx, f.admin.ID, f.modelDir, stage, previewStageVerifier{}); err != nil {
		f.t.Fatalf("verify stage model: %v", err)
	}
}

func (f *previewAssistantFixture) startTurn(token, workspace, canvasID string) string {
	f.t.Helper()
	rec := f.request(http.MethodPost, "/api/assistant/turns", map[string]any{
		"canvasId": canvasID, "message": "整理这一镜的剧情", "permissionMode": "full-access",
	}, token, workspace, nil)
	if rec.Code != http.StatusOK {
		f.t.Fatalf("start turns: %d %s", rec.Code, rec.Body)
	}
	call, ok := f.host.last()
	if !ok || call.Path != "/turns" {
		f.t.Fatalf("missing /turns host call: %+v", call)
	}
	var payload struct {
		TurnID string `json:"turnId"`
	}
	if err := json.Unmarshal(call.Body, &payload); err != nil || payload.TurnID == "" {
		f.t.Fatalf("missing turnId in forwarded body: %s %v", call.Body, err)
	}
	return payload.TurnID
}

func assertGuardrailRejected(t *testing.T, status int, body, label string) {
	t.Helper()
	if status != http.StatusForbidden || !strings.Contains(body, `"reason":"creative_preview_generation_disabled"`) {
		t.Fatalf("%s: want 403 creative_preview_generation_disabled, got %d %s", label, status, body)
	}
}

func TestPreviewCanvasAssistantMultiTenantIsolation(t *testing.T) {
	f := newPreviewAssistantFixture(t)

	rec := f.request(http.MethodGet, "/api/assistant/sessions?canvasId=canvas-a", nil, f.aToken, f.a.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("A sessions: %d %s", rec.Code, rec.Body)
	}
	call, ok := f.host.last()
	if !ok || call.Header.Get("X-Beeftv-Tenant-Key") != "creative:"+f.a.ID {
		t.Fatalf("A sessions tenant forward = %+v", call.Header)
	}

	rec = f.request(http.MethodPost, "/api/assistant/sessions", map[string]any{"canvasId": "canvas-a"}, f.aToken, f.a.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("A create session: %d %s", rec.Code, rec.Body)
	}
	call, _ = f.host.last()
	if call.Header.Get("X-Beeftv-Tenant-Key") != "creative:"+f.a.ID {
		t.Fatalf("A create session tenant = %q", call.Header.Get("X-Beeftv-Tenant-Key"))
	}

	turnA := f.startTurn(f.aToken, f.a.ID, "canvas-a")
	call, _ = f.host.last()
	if call.Header.Get("X-Beeftv-Tenant-Key") != "creative:"+f.a.ID {
		t.Fatalf("A turns tenant = %q", call.Header.Get("X-Beeftv-Tenant-Key"))
	}

	rec = f.request(http.MethodGet, "/api/assistant/history?canvasId=canvas-a", nil, f.aToken, f.a.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("A history: %d %s", rec.Code, rec.Body)
	}
	call, _ = f.host.last()
	if call.Header.Get("X-Beeftv-Tenant-Key") != "creative:"+f.a.ID {
		t.Fatalf("A history tenant = %q", call.Header.Get("X-Beeftv-Tenant-Key"))
	}

	rec = f.request(http.MethodGet, "/api/assistant/sessions?canvasId=canvas-b", nil, f.bToken, f.b.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("B sessions: %d %s", rec.Code, rec.Body)
	}
	call, _ = f.host.last()
	if call.Header.Get("X-Beeftv-Tenant-Key") != "creative:"+f.b.ID {
		t.Fatalf("B sessions tenant = %q", call.Header.Get("X-Beeftv-Tenant-Key"))
	}

	before := f.host.count()
	if rec = f.request(http.MethodPost, "/api/assistant/sessions", map[string]any{"canvasId": "canvas-a"}, f.bToken, f.b.ID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("B foreign sessions: %d %s", rec.Code, rec.Body)
	}
	if rec = f.request(http.MethodPost, "/api/assistant/turns", map[string]any{
		"canvasId": "canvas-a", "message": "越权", "permissionMode": "full-access",
	}, f.bToken, f.b.ID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("B foreign turns: %d %s", rec.Code, rec.Body)
	}
	if rec = f.request(http.MethodPost, "/api/assistant/turns/"+turnA+"/undo", map[string]any{"canvasId": "canvas-a"}, f.bToken, f.b.ID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("B foreign undo: %d %s", rec.Code, rec.Body)
	}
	if rec = f.request(http.MethodGet, "/api/assistant/history?canvasId=canvas-a", nil, f.bToken, f.b.ID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("B foreign history: %d %s", rec.Code, rec.Body)
	}
	if f.host.count() != before {
		t.Fatalf("foreign canvas requests forwarded to agent-host: %d -> %d", before, f.host.count())
	}
}

func TestPreviewAssistantRuntimeAuthInjectionAndNoSecretLeak(t *testing.T) {
	f := newPreviewAssistantFixture(t)
	const secretKey = "sk-super-secret-xyz"
	const endpoint = "https://llm.example.test/v1"
	f.saveVerifiedStage("general_text", "creative-managed-text", endpoint, secretKey)

	body := map[string]any{
		"canvasId": "canvas-a", "message": "帮我写分镜", "permissionMode": "full-access", "model": "forged-model",
		"runtimeAuth": map[string]any{
			"modelId": "forged-model", "baseUrl": "https://forged.example.test/v1", "apiKey": "forged-key", "isRawBaseUrl": true,
		},
		"opsForwardHeaders": map[string]any{
			"X-Beeftv-User-Id": f.b.ID, "X-Beeftv-Web-Session-Token": "forged-session",
		},
	}
	rec := f.request(http.MethodPost, "/api/assistant/turns", body, f.aToken, f.a.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("A turns: %d %s", rec.Code, rec.Body)
	}
	call, ok := f.host.last()
	if !ok || call.Path != "/turns" {
		t.Fatalf("missing /turns forward: %+v", call)
	}
	var forwarded struct {
		RuntimeAuth       map[string]any `json:"runtimeAuth"`
		OpsForwardHeaders map[string]any `json:"opsForwardHeaders"`
	}
	if err := json.Unmarshal(call.Body, &forwarded); err != nil {
		t.Fatalf("decode forwarded body: %v %s", err, call.Body)
	}
	if forwarded.RuntimeAuth["modelId"] != "creative-managed-text" ||
		forwarded.RuntimeAuth["baseUrl"] != endpoint ||
		forwarded.RuntimeAuth["apiKey"] != secretKey ||
		forwarded.RuntimeAuth["isRawBaseUrl"] != false {
		t.Fatalf("runtimeAuth not server-authoritative: %#v", forwarded.RuntimeAuth)
	}
	if forwarded.OpsForwardHeaders["X-Beeftv-User-Id"] != f.a.ID ||
		forwarded.OpsForwardHeaders["X-Beeftv-Web-Session-Token"] != f.aToken {
		t.Fatalf("opsForwardHeaders not server-authoritative: %#v", forwarded.OpsForwardHeaders)
	}
	if forwarded.OpsForwardHeaders["X-Beeftv-User-Id"] == f.b.ID {
		t.Fatal("forged ops identity leaked to host")
	}

	for _, path := range []string{"/api/workspace/bootstrap", "/api/assistant/status"} {
		res := f.request(http.MethodGet, path, nil, f.aToken, f.a.ID, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, res.Code, res.Body)
		}
		text := res.Body.String()
		if strings.Contains(text, secretKey) || strings.Contains(text, endpoint) {
			t.Fatalf("%s leaked model endpoint or secret: %s", path, text)
		}
		if !strings.Contains(text, "creative-managed-text") {
			t.Fatalf("%s missing sanitized model summary: %s", path, text)
		}
	}
}

func TestPreviewAssistantPublicForgeryAndInternalCallbackDualFactor(t *testing.T) {
	f := newPreviewAssistantFixture(t)
	base := f.server.InternalOpsBaseURL()
	if !strings.HasPrefix(base, "http://127.0.0.1:") {
		t.Fatalf("internal ops base URL = %q", base)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	callInternal := func(path, body string, headers map[string]string) (*http.Response, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, base+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("internal %s: %v", path, err)
		}
		defer resp.Body.Close()
		payload, _ := io.ReadAll(resp.Body)
		return resp, string(payload)
	}

	// Public entry rejects forged agent identity headers.
	rec := f.request(http.MethodPost, "/api/assistant/sessions", map[string]any{"canvasId": "canvas-a"}, f.aToken, f.a.ID, map[string]string{
		"X-Beeftv-Agent-Token": f.agentToken,
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("public forged agent token: %d %s", rec.Code, rec.Body)
	}

	// Internal callback requires the exact agent-host token.
	if resp, body := callInternal("/api/ops/canvas.get", `{"params":{"canvasId":"canvas-a"}}`, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("internal missing token: %d %s", resp.StatusCode, body)
	}
	if resp, body := callInternal("/api/ops/canvas.get", `{"params":{"canvasId":"canvas-a"}}`, map[string]string{
		"X-Beeftv-Agent-Token": "wrong-token",
	}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("internal wrong token: %d %s", resp.StatusCode, body)
	}
	// Valid agent token + valid session but forged user id must fail.
	if resp, body := callInternal("/api/ops/canvas.get", `{"params":{"canvasId":"canvas-a"}}`, map[string]string{
		"X-Beeftv-Agent-Token":          f.agentToken,
		"X-Beeftv-Web-Session-Token":    f.aToken,
		"X-Beeftv-User-Id":              f.b.ID,
	}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("internal forged user id: %d %s", resp.StatusCode, body)
	}

	turnA := f.startTurn(f.aToken, f.a.ID, "canvas-a")
	validHeaders := map[string]string{
		"X-Beeftv-Agent-Token":       f.agentToken,
		"X-Beeftv-Web-Session-Token": f.aToken,
		"X-Beeftv-User-Id":           f.a.ID,
		"X-Beeftv-Agent-Turn":        turnA,
	}
	resp, body := callInternal("/api/ops/canvas.get", `{"params":{"canvasId":"canvas-a"}}`, validHeaders)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "a-canvas-title") {
		t.Fatalf("internal owner canvas.get: %d %s", resp.StatusCode, body)
	}
	resp, body = callInternal("/api/ops/canvas.get", `{"params":{"canvasId":"canvas-b"}}`, validHeaders)
	if resp.StatusCode == http.StatusOK || strings.Contains(body, "b-canvas-title") {
		t.Fatalf("internal foreign canvas read succeeded: %d %s", resp.StatusCode, body)
	}
}

func TestPreviewAssistantPhaseOneGuardrails(t *testing.T) {
	f := newPreviewAssistantFixture(t)
	before := f.host.count()
	blocked := []string{
		"/api/assistant/turns/t1/proposals/p1/production",
		"/api/assistant/turns/t1/proposals/p1/auto-confirm",
		"/api/assistant/turns/t1/proposals/p1/run",
		"/api/assistant/turns/t1/script-proposals/p1/run",
		"/api/assistant/generation-orders/p1/approve",
		"/api/assistant/approvals/p1/decide",
		"/api/assistant/mandates",
		"/api/assistant/mandates/m1/revoke",
	}
	for _, path := range blocked {
		rec := f.request(http.MethodPost, path, map[string]any{}, f.aToken, f.a.ID, nil)
		assertGuardrailRejected(t, rec.Code, rec.Body.String(), path)
	}
	if f.host.count() != before {
		t.Fatalf("blocked public requests reached agent-host: %d -> %d", before, f.host.count())
	}

	base := f.server.InternalOpsBaseURL()
	client := &http.Client{Timeout: 5 * time.Second}
	internalBlocked := []struct{ path, body string }{
		{"/api/ops/canvas.generation.propose", `{"params":{}}`},
		{"/api/ops/canvas.generation.submit", `{"params":{}}`},
		{"/api/ops/canvas.generation.regenerate", `{"params":{}}`},
		{"/api/ops/canvas.timeline.render", `{"params":{}}`},
		{"/api/ops/business.call", `{"params":{}}`},
		{"/api/ops/skill.script.run", `{"params":{}}`},
		{"/api/assistant/runtime/tool-precheck", `{"opName":"canvas.generation.propose"}`},
		{"/api/assistant/runtime/tool-precheck", `{"toolName":"skill.script.run"}`},
	}
	for _, tc := range internalBlocked {
		req, err := http.NewRequest(http.MethodPost, base+tc.path, strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Beeftv-Agent-Token", f.agentToken)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		payload, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		assertGuardrailRejected(t, resp.StatusCode, string(payload), tc.path)
	}
}

func TestCanvasAssistantContinuationsReadAndCancel(t *testing.T) {
	f := newPreviewAssistantFixture(t)

	rec := f.request(http.MethodGet, "/api/assistant/continuations?canvasId=canvas-a&sessionId=session-a", nil, f.aToken, f.a.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET continuations: %d %s", rec.Code, rec.Body)
	}
	var list struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode continuations: %v %s", err, rec.Body)
	}
	if list.Code != 0 {
		t.Fatalf("GET continuations code = %d, body = %s", list.Code, rec.Body)
	}
	if strings.TrimSpace(string(list.Data)) != "[]" {
		t.Fatalf("GET continuations want empty array, got %s", list.Data)
	}

	rec = f.request(http.MethodPost, "/api/assistant/continuations/cancel", map[string]any{
		"canvasId": "canvas-a", "sessionId": "session-a",
	}, f.aToken, f.a.ID, map[string]string{"X-Beeftv-Ui-Session": "preview-ui-session"})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST continuations cancel: %d %s", rec.Code, rec.Body)
	}
	var cancelled struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cancelled); err != nil {
		t.Fatalf("decode cancel: %v %s", err, rec.Body)
	}
	if cancelled.Code != 0 {
		t.Fatalf("POST continuations cancel code = %d, body = %s", cancelled.Code, rec.Body)
	}

	rec = f.request(http.MethodPost, "/api/assistant/continuations", map[string]any{
		"canvasId": "canvas-a", "sessionId": "session-a",
	}, f.aToken, f.a.ID, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("POST continuations should remain refused: %d %s", rec.Code, rec.Body)
	}

	rec = f.request(http.MethodGet, "/api/assistant/continuations?canvasId=canvas-a&sessionId=session-a", nil, "", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET continuations: %d %s", rec.Code, rec.Body)
	}
}

func locateRealAgentHostDir(t *testing.T) (string, bool) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		return "", false
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", false
	}
	for {
		candidate := filepath.Join(dir, "agent-host")
		serverInfo, serverErr := os.Stat(filepath.Join(candidate, "server.mjs"))
		modulesInfo, modulesErr := os.Stat(filepath.Join(candidate, "node_modules"))
		if serverErr == nil && serverInfo.Mode().IsRegular() && modulesErr == nil && modulesInfo.IsDir() {
			return candidate, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

func TestPreviewCanvasAssistantRealSubprocessStatus(t *testing.T) {
	agentHostDir, ok := locateRealAgentHostDir(t)
	if !ok {
		t.Skip("agent-host/server.mjs、node_modules 或本机 node 不可用，跳过真实子进程冒烟测试")
	}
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
	store := creativestudio.NewStore(db)
	if err := store.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	secret := "{{SECRET_8b6m2q1z}}"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	adminToken, admin, err := store.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:8894"
	canvasDir := filepath.Join(root, "canvas")
	modelDir := filepath.Join(filepath.Dir(canvasDir), "model-keys")
	server, err := OpenWithOptions(ctx, store, origin, canvasDir, PreviewOptions{
		EnableCanvasAgent: true,
		AgentHostDir:      agentHostDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	t.Cleanup(func() {
		if !closed {
			_ = server.Close(context.Background())
		}
	})
	host := server.agentHost
	if host == nil {
		t.Fatal("expected local agent-host subprocess to be started")
	}
	if server.canvas == nil {
		t.Fatal("canvas runtime was not mounted")
	}

	const modelID = "creative-managed-text"
	const endpoint = "https://llm.example.test/v1"
	if err := store.SaveStageModel(ctx, admin.ID, modelDir, creativestudio.StageInput{
		Stage: "general_text", Model: modelID, Endpoint: endpoint, Key: "sk-fixture-model-key",
	}); err != nil {
		t.Fatalf("save stage model: %v", err)
	}
	if err := store.VerifyStageModel(ctx, admin.ID, modelDir, "general_text", previewStageVerifier{}); err != nil {
		t.Fatalf("verify stage model: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, origin+"/api/assistant/status", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	req.AddCookie(&http.Cookie{Name: "creative_session", Value: adminToken})
	req.Header.Set("Origin", origin)
	req.Header.Set("X-Creative-Workspace-Id", admin.ID)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("assistant status: %d %s", rec.Code, rec.Body)
	}
	var envelope struct {
		Code int `json:"code"`
		Data struct {
			Available   bool `json:"available"`
			MultiTenant bool `json:"multiTenant"`
			Model       struct {
				ID string `json:"id"`
			} `json:"model"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode status: %v %s", err, rec.Body)
	}
	if envelope.Code != 0 || !envelope.Data.Available || !envelope.Data.MultiTenant || envelope.Data.Model.ID != modelID {
		t.Fatalf("unexpected assistant status: %s", rec.Body)
	}

	if err := server.Close(context.Background()); err != nil {
		t.Fatalf("close preview server: %v", err)
	}
	closed = true
	select {
	case <-host.done:
	default:
		t.Fatal("agent-host subprocess did not exit after Close")
	}
}
