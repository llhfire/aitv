package creativepreview

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
)

func TestWorkspaceModelConfigSyncsVerifiedStageModelsOnly(t *testing.T) {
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
	if err = store.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	bootstrapSecret := "bootstrap-fixture-secret-01"
	if err = store.BootstrapAdmin(ctx, "admin@example.test", bootstrapSecret); err != nil {
		t.Fatal(err)
	}
	token, account, err := store.Login(ctx, "admin@example.test", bootstrapSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:8894"
	canvasDir := filepath.Join(root, "canvas")
	server, err := Open(ctx, store, origin, canvasDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close(context.Background()) })
	modelKeyDir := filepath.Join(filepath.Dir(canvasDir), "model-keys")

	type stageFixture struct {
		stage, model, endpoint, key string
		verify                      bool
	}
	fixtures := []stageFixture{
		{"general_text", "workbuddy/deepseek-v4.1-flash", "https://text-fixture.example.test/v1", "fixture-key-general-91a", true},
		{"drama_review", "workbuddy/deepseek-v4-pro", "https://review-fixture.example.test/v1", "fixture-key-review-72b", true},
		{"image_generate", "gptfree-pool/gpt-image-2.6", "https://image-fixture.example.test/v1", "fixture-key-image-53c", true},
		{"video_generate", "doubao-seedance-2-5-flash", "https://video-fixture.example.test/v1", "fixture-key-video-64d", true},
		{"voice_generate", "qwen3-tts-flash", "https://audio-fixture.example.test/v1", "fixture-key-audio-75e", true},
		{"skit_draft", "unverified-skit-draft-model", "https://skit-fixture.example.test/v1", "fixture-key-skit-86f", false},
	}
	for _, fixture := range fixtures {
		input := creativestudio.StageInput{Stage: fixture.stage, Model: fixture.model, Endpoint: fixture.endpoint, Key: fixture.key}
		if err = store.SaveStageModel(ctx, account.ID, modelKeyDir, input); err != nil {
			t.Fatalf("save stage %s: %v", fixture.stage, err)
		}
		if fixture.verify {
			if err = store.VerifyStageModel(ctx, account.ID, modelKeyDir, fixture.stage, previewStageVerifier{}); err != nil {
				t.Fatalf("verify stage %s: %v", fixture.stage, err)
			}
		}
	}

	request := func(cookie bool, workspaceID string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, origin+"/api/web/model-config", nil)
		if cookie {
			req.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		}
		if workspaceID != "" {
			req.Header.Set("X-Creative-Workspace-Id", workspaceID)
		}
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec
	}

	if res := request(false, account.ID); res.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous model-config: %d %s", res.Code, res.Body)
	}
	if res := request(true, "another-account"); res.Code != http.StatusConflict {
		t.Fatalf("stale workspace model-config: %d %s", res.Code, res.Body)
	}

	res := request(true, account.ID)
	if res.Code != http.StatusOK {
		t.Fatalf("model-config: %d %s", res.Code, res.Body)
	}
	var envelope struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Config    map[string]any `json:"config"`
			Revision  int64          `json:"revision"`
			Health    string         `json:"health"`
			Source    string         `json:"source"`
			Logical   []any          `json:"-"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode model-config: %v %s", err, res.Body)
	}
	if envelope.Code != 0 || envelope.Data.Health != "ready" || envelope.Data.Source != "creative-managed" || envelope.Data.Revision < 1 {
		t.Fatalf("unexpected envelope: %+v", envelope)
	}
	cfg := envelope.Data.Config
	channels, ok := cfg["channels"].([]any)
	if !ok || len(channels) != 1 {
		t.Fatalf("expected single managed channel: %#v", cfg["channels"])
	}
	channel, ok := channels[0].(map[string]any)
	if !ok {
		t.Fatalf("channel shape: %#v", channels[0])
	}
	if channel["id"] != "creative-managed" || channel["name"] != "平台托管模型" || channel["scope"] != "system" ||
		channel["enabled"] != true || channel["pinned"] != true || channel["hasApiKey"] != true ||
		channel["baseUrl"] != "" || channel["apiKey"] != "" || channel["secretKey"] != "" {
		t.Fatalf("unexpected managed channel: %#v", channel)
	}
	models, ok := channel["models"].([]any)
	if !ok {
		t.Fatalf("models shape: %#v", channel["models"])
	}
	modelSet := map[string]bool{}
	for _, item := range models {
		if text, ok := item.(string); ok {
			modelSet[text] = true
		}
	}
	for _, expected := range []string{
		"workbuddy/deepseek-v4.1-flash", "workbuddy/deepseek-v4-pro", "gptfree-pool/gpt-image-2.6",
		"doubao-seedance-2-5-flash", "doubao-seedance-2-5", "qwen3-tts-flash",
	} {
		if !modelSet[expected] {
			t.Fatalf("missing model %q in %#v", expected, models)
		}
	}
	if modelSet["unverified-skit-draft-model"] {
		t.Fatalf("unverified stage model leaked: %#v", models)
	}
	profiles, ok := channel["modelProfiles"].([]any)
	if !ok {
		t.Fatalf("modelProfiles shape: %#v", channel["modelProfiles"])
	}
	profileByModel := map[string]map[string]any{}
	for _, raw := range profiles {
		if profile, ok := raw.(map[string]any); ok {
			if model, ok := profile["model"].(string); ok {
				profileByModel[model] = profile
			}
		}
	}
	if profileByModel["workbuddy/deepseek-v4.1-flash"]["capability"] != "text" ||
		profileByModel["workbuddy/deepseek-v4.1-flash"]["protocol"] != "chat-completion" ||
		profileByModel["gptfree-pool/gpt-image-2.6"]["capability"] != "image" ||
		profileByModel["gptfree-pool/gpt-image-2.6"]["protocol"] != "openai-image" ||
		profileByModel["doubao-seedance-2-5-flash"]["capability"] != "video" ||
		profileByModel["doubao-seedance-2-5-flash"]["protocol"] != "volcengine-ark-video" ||
		profileByModel["doubao-seedance-2-5"]["capability"] != "video" ||
		profileByModel["doubao-seedance-2-5"]["protocol"] != "volcengine-ark-video" ||
		profileByModel["qwen3-tts-flash"]["capability"] != "audio" ||
		profileByModel["qwen3-tts-flash"]["protocol"] != "openai-audio" {
		t.Fatalf("unexpected profiles: %#v", profiles)
	}
	for model, profile := range profileByModel {
		if profile["displayName"] != model {
			t.Fatalf("profile %s displayName = %#v, want %q", model, profile["displayName"], model)
		}
	}
	if profileByModel["unverified-skit-draft-model"] != nil {
		t.Fatalf("unverified stage profile leaked: %#v", profiles)
	}
	expectedDefaults := map[string]string{
		"textModel":      "creative-managed::workbuddy/deepseek-v4.1-flash",
		"assistantModel": "creative-managed::workbuddy/deepseek-v4.1-flash",
		"imageModel":     "creative-managed::gptfree-pool/gpt-image-2.6",
		"videoModel":     "creative-managed::doubao-seedance-2-5-flash",
		"audioModel":     "creative-managed::qwen3-tts-flash",
	}
	for key, want := range expectedDefaults {
		if cfg[key] != want {
			t.Fatalf("%s = %#v, want %q", key, cfg[key], want)
		}
	}

	bootReq := httptest.NewRequest(http.MethodGet, origin+"/api/workspace/bootstrap", nil)
	bootReq.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
	bootReq.Header.Set("X-Creative-Workspace-Id", account.ID)
	bootRes := httptest.NewRecorder()
	server.ServeHTTP(bootRes, bootReq)
	if bootRes.Code != http.StatusOK {
		t.Fatalf("bootstrap: %d %s", bootRes.Code, bootRes.Body)
	}
	for name, body := range map[string]string{"model-config": res.Body.String(), "bootstrap": bootRes.Body.String()} {
		for _, fixture := range fixtures {
			if strings.Contains(body, fixture.key) {
				t.Fatalf("%s leaked API key for %s: %s", name, fixture.stage, body)
			}
			if strings.Contains(body, fixture.endpoint) {
				t.Fatalf("%s leaked endpoint for %s: %s", name, fixture.stage, body)
			}
		}
	}
	if strings.Contains(res.Body.String(), "unverified-skit-draft-model") {
		t.Fatalf("unverified model leaked in response: %s", res.Body)
	}
}
