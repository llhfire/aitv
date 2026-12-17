package creativestudio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakeStageVerifier struct {
	fn func(string, string, string) error
}

func (f fakeStageVerifier) Verify(_ context.Context, endpoint, model, secret string) error {
	return f.fn(endpoint, model, secret)
}
func TestStageModelsRequireAdminVerificationAndNeverExposeKeys(t *testing.T) {
	store, db := fixture(t)
	ctx := context.Background()
	secret := "example-fixture-login-value"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	_, admin, err := store.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.CreateAccount(ctx, admin.ID, "user@example.test", secret); err != nil {
		t.Fatal(err)
	}
	_, user, err := store.Login(ctx, "user@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	keyDir := t.TempDir()
	apiKey := "fixture-secret-api-key"
	input := StageInput{Stage: "video_generate", Model: "seedance-2.5-flash", Endpoint: "https://api.example.test/v1", Key: apiKey}
	if err = store.SaveStageModel(ctx, user.ID, keyDir, input); !errors.Is(err, ErrForbidden) {
		t.Fatal("non-admin configured model")
	}
	if _, err = store.ListStageModels(ctx, user.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal("non-admin listed models")
	}
	for _, bad := range []string{"http://api.example.test/v1", "https://localhost/v1", "https://127.0.0.1/v1", "https://192.168.1.3/v1", "https://service.local/v1", "https://user:pass@api.example.test/v1", "https://api.example.test/v1?secret=x"} {
		in := input
		in.Endpoint = bad
		if err = store.SaveStageModel(ctx, admin.ID, keyDir, in); err == nil {
			t.Fatalf("bad endpoint accepted: %s", bad)
		}
	}
	if err = store.SaveStageModel(ctx, admin.ID, keyDir, input); err != nil {
		t.Fatal(err)
	}
	var row StageModel
	if err = db.First(&row, "stage = ?", input.Stage).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row.EncryptedKey, apiKey) || row.Verified {
		t.Fatal("plaintext key or premature verification")
	}
	if _, err = store.ResolveStageModel(ctx, keyDir, input.Stage); !errors.Is(err, ErrModelUnverified) {
		t.Fatal("unverified model resolved")
	}
	view, err := store.ListStageModels(ctx, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(view)
	if strings.Contains(string(encoded), apiKey) || strings.Contains(string(encoded), row.EncryptedKey) {
		t.Fatal("key exposed in admin view")
	}
	verifier := fakeStageVerifier{fn: func(endpoint, model, key string) error {
		if endpoint != input.Endpoint || model != input.Model || key != apiKey {
			t.Fatal("wrong model credentials")
		}
		return nil
	}}
	if err = store.VerifyStageModel(ctx, user.ID, keyDir, input.Stage, verifier); !errors.Is(err, ErrForbidden) {
		t.Fatal("user verified model")
	}
	if err = store.VerifyStageModel(ctx, admin.ID, keyDir, input.Stage, verifier); err != nil {
		t.Fatal(err)
	}
	resolved, err := store.ResolveStageModel(ctx, keyDir, input.Stage)
	if err != nil || resolved.Secret != apiKey || resolved.Version != 1 {
		t.Fatal("verified model unavailable")
	}
	serialized, _ := json.Marshal(resolved)
	if strings.Contains(string(serialized), apiKey) || strings.Contains(string(serialized), input.Endpoint) {
		t.Fatal("runtime secrets serialized")
	}
	changed := input
	changed.Model = "new-video-model"
	changed.Key = ""
	if err = store.SaveStageModel(ctx, admin.ID, keyDir, changed); err != nil {
		t.Fatal(err)
	}
	if _, err = store.ResolveStageModel(ctx, keyDir, input.Stage); !errors.Is(err, ErrModelUnverified) {
		t.Fatal("updated model retained verification")
	}
	changed.Endpoint = "https://other.example.test/v1"
	if err = store.SaveStageModel(ctx, admin.ID, keyDir, changed); !errors.Is(err, ErrInvalid) {
		t.Fatal("old key reused at another endpoint")
	}
}
func TestModelVerificationDoesNotApproveConcurrentChange(t *testing.T) {
	store, _ := fixture(t)
	ctx := context.Background()
	secret := "example-fixture-login-value"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	_, admin, err := store.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	input := StageInput{Stage: "general_text", Model: "model-one", Endpoint: "https://api.example.test/v1", Key: "fixture-secret-api-key"}
	if err = store.SaveStageModel(ctx, admin.ID, dir, input); err != nil {
		t.Fatal(err)
	}
	verifier := fakeStageVerifier{fn: func(_, _, _ string) error {
		input.Model = "model-two"
		input.Key = ""
		return store.SaveStageModel(ctx, admin.ID, dir, input)
	}}
	if err = store.VerifyStageModel(ctx, admin.ID, dir, input.Stage, verifier); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale verification accepted: %v", err)
	}
	if _, err = store.ResolveStageModel(ctx, dir, input.Stage); !errors.Is(err, ErrModelUnverified) {
		t.Fatal("new version resolved")
	}
}

func TestLoopbackModelEndpointRequiresExplicitOptIn(t *testing.T) {
	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "")
	store, _ := fixture(t)
	ctx := context.Background()
	secret := "example-fixture-login-value"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	_, admin, err := store.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	keyDir := t.TempDir()
	input := StageInput{Stage: "general_text", Model: "workbuddy/deepseek-v4.1-flash", Endpoint: "http://127.0.0.1:3425/v1", Key: "fixture-secret-api-key"}
	if err = store.SaveStageModel(ctx, admin.ID, keyDir, input); !errors.Is(err, ErrInvalid) {
		t.Fatalf("loopback endpoint accepted without opt-in: %v", err)
	}
}

func TestLoopbackModelEndpointOptInNormalizesLocalHosts(t *testing.T) {
	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "1")
	for _, endpoint := range []string{"http://127.0.0.1:3425/v1/", "http://localhost:3425/v1", "http://[::1]:3425/v1"} {
		got, err := normalizeModelEndpoint(endpoint)
		if err != nil || strings.HasSuffix(got, "/") {
			t.Fatalf("loopback endpoint rejected: %s -> %q (%v)", endpoint, got, err)
		}
	}
}

func TestLoopbackModelEndpointVerification(t *testing.T) {
	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "1")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer fixture-secret-api-key" {
			http.Error(w, "unexpected request", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"workbuddy/deepseek-v4.1-flash"},{"id":"gptfree-pool/gpt-image-2.6"}]}`))
	}))
	defer server.Close()
	store, _ := fixture(t)
	ctx := context.Background()
	secret := "example-fixture-login-value"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	_, admin, err := store.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	keyDir := t.TempDir()
	endpoint := server.URL + "/v1"
	for _, tc := range []struct{ stage, model string }{
		{"general_text", "workbuddy/deepseek-v4.1-flash"},
		{"image_edit", "gptfree-pool/gpt-image-2.6"},
	} {
		input := StageInput{Stage: tc.stage, Model: tc.model, Endpoint: endpoint, Key: "fixture-secret-api-key"}
		if err = store.SaveStageModel(ctx, admin.ID, keyDir, input); err != nil {
			t.Fatalf("save loopback %s: %v", tc.stage, err)
		}
		if err = store.VerifyStageModel(ctx, admin.ID, keyDir, tc.stage, HTTPModelVerifier{}); err != nil {
			t.Fatalf("verify loopback %s: %v", tc.stage, err)
		}
		resolved, resolveErr := store.ResolveStageModel(ctx, keyDir, tc.stage)
		if resolveErr != nil || resolved.Endpoint != endpoint || resolved.Model != tc.model {
			t.Fatalf("resolve loopback %s: %#v %v", tc.stage, resolved, resolveErr)
		}
	}
}

func TestLoopbackOptInStillRejectsUnsafeEndpoints(t *testing.T) {
	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "1")
	store, _ := fixture(t)
	ctx := context.Background()
	secret := "example-fixture-login-value"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	_, admin, err := store.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	keyDir := t.TempDir()
	for _, bad := range []string{
		"http://169.254.169.254/v1",
		"http://10.0.0.1/v1",
		"http://172.16.0.1/v1",
		"http://192.168.1.10/v1",
		"http://example.com/v1",
		"http://sub.localhost:3425/v1",
		"http://127.0.0.2:3425/v1",
		"http://u:p@127.0.0.1:3425/v1",
		"http://127.0.0.1:3425/v1?token=x",
		"http://127.0.0.1:3425/v1#fragment",
		"http://127.0.0.1:3425/../v1",
		"http://127.0.0.1",
		"https://127.0.0.1:3425/v1",
	} {
		in := StageInput{Stage: "general_text", Model: "workbuddy/deepseek-v4.1-flash", Endpoint: bad, Key: "fixture-secret-api-key"}
		if err := store.SaveStageModel(ctx, admin.ID, keyDir, in); !errors.Is(err, ErrInvalid) {
			t.Fatalf("unsafe endpoint accepted under opt-in: %s (%v)", bad, err)
		}
	}
}

func TestVoiceTranscribeStageIsListedAndResolvable(t *testing.T) {
	found := false
	for _, def := range StageDefinitions() {
		if def.ID == "voice_transcribe" {
			found = def.Label == "语音转写" && def.Kind == "audio" && def.DefaultModel == ""
		}
	}
	if !found {
		t.Fatal("voice_transcribe stage definition missing or malformed")
	}
	store, _ := fixture(t)
	ctx := context.Background()
	const secret = "voice-transcribe-admin-secret-2026"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	_, admin, err := store.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	keyDir := t.TempDir()
	input := StageInput{Stage: "voice_transcribe", Model: "qwen3-asr-flash", Endpoint: "https://asr.example.test/compatible-mode/v1", Key: "voice-transcribe-api-key"}
	if err = store.SaveStageModel(ctx, admin.ID, keyDir, input); err != nil {
		t.Fatalf("save voice_transcribe: %v", err)
	}
	if err = store.VerifyStageModel(ctx, admin.ID, keyDir, input.Stage, fakeStageVerifier{fn: func(endpoint, model, key string) error {
		if endpoint != input.Endpoint || model != input.Model || key != input.Key {
			t.Fatal("wrong voice_transcribe credentials")
		}
		return nil
	}}); err != nil {
		t.Fatalf("verify voice_transcribe: %v", err)
	}
	resolved, err := store.ResolveStageModel(ctx, keyDir, input.Stage)
	if err != nil || resolved.Model != input.Model || resolved.Endpoint != input.Endpoint || resolved.Secret != input.Key {
		t.Fatalf("resolve voice_transcribe: %#v %v", resolved, err)
	}
	view, err := store.ListStageModels(ctx, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range view {
		if row.Stage == "voice_transcribe" {
			if row.Label != "语音转写" || row.Kind != "audio" || !row.Verified || row.Model != input.Model {
				t.Fatalf("voice_transcribe admin view = %#v", row)
			}
			return
		}
	}
	t.Fatal("voice_transcribe missing from admin stage list")
}
