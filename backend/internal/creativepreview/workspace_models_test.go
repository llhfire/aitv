package creativepreview

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
)

func TestWorkspaceModelConfigProfilesExposeDisplayNameAndCanonicalProtocols(t *testing.T) {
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
	const adminSecret = "fixture-workspace-models-admin-secret"
	if err = store.BootstrapAdmin(ctx, "models@example.test", adminSecret); err != nil {
		t.Fatal(err)
	}
	token, account, err := store.Login(ctx, "models@example.test", adminSecret, time.Hour)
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

	fixtures := []struct {
		stage, model, endpoint, key string
	}{
		{"general_text", "workbuddy/deepseek-v4.1-flash", "https://text-fixture.example.test/v1", "fixture-key-text"},
		{"image_generate", "gptfree-pool/gpt-image-2.6", "https://image-fixture.example.test/v1", "fixture-key-image"},
		{"video_generate", "doubao-seedance-2-5-flash", "https://video-fixture.example.test/v1", "fixture-key-video"},
		{"voice_generate", "qwen3-tts-flash", "https://audio-fixture.example.test/v1", "fixture-key-audio"},
	}
	for _, fixture := range fixtures {
		input := creativestudio.StageInput{Stage: fixture.stage, Model: fixture.model, Endpoint: fixture.endpoint, Key: fixture.key}
		if err = store.SaveStageModel(ctx, account.ID, modelKeyDir, input); err != nil {
			t.Fatalf("save stage %s: %v", fixture.stage, err)
		}
		if err = store.VerifyStageModel(ctx, account.ID, modelKeyDir, fixture.stage, previewStageVerifier{}); err != nil {
			t.Fatalf("verify stage %s: %v", fixture.stage, err)
		}
	}

	req := httptest.NewRequest(http.MethodGet, origin+"/api/web/model-config", nil)
	req.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
	req.Header.Set("X-Creative-Workspace-Id", account.ID)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("model-config: %d %s", rec.Code, rec.Body)
	}
	var envelope struct {
		Code int `json:"code"`
		Data struct {
			Config struct {
				Channels []struct {
					ModelProfiles []map[string]any `json:"modelProfiles"`
				} `json:"channels"`
			} `json:"config"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode model-config: %v %s", err, rec.Body)
	}
	if envelope.Code != 0 || len(envelope.Data.Config.Channels) != 1 {
		t.Fatalf("unexpected model-config: %s", rec.Body)
	}
	profiles := envelope.Data.Config.Channels[0].ModelProfiles
	if len(profiles) != 5 {
		t.Fatalf("modelProfiles = %#v", profiles)
	}
	expectedProtocols := map[string]string{
		"text":  "chat-completion",
		"image": "openai-image",
		"video": "volcengine-ark-video",
		"audio": "openai-audio",
	}
	seenByCapability := map[string]int{}
	for _, profile := range profiles {
		model, _ := profile["model"].(string)
		capability, _ := profile["capability"].(string)
		if model == "" || profile["displayName"] != model {
			t.Fatalf("profile displayName = %#v, want model %q", profile["displayName"], model)
		}
		want, ok := expectedProtocols[capability]
		if !ok || profile["protocol"] != want {
			t.Fatalf("profile %s capability %q protocol = %#v, want %q", model, capability, profile["protocol"], want)
		}
		seenByCapability[capability]++
	}
	for capability := range expectedProtocols {
		if seenByCapability[capability] == 0 {
			t.Fatalf("missing %s profile in %#v", capability, profiles)
		}
	}
}
