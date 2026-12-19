package creativestudio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/protocol"
)

func setupVideoProtocolAdmin(t *testing.T) (*Store, string) {
	t.Helper()
	store, _ := fixture(t)
	ctx := context.Background()
	const adminSecret = "example-fixture-login-value"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", adminSecret); err != nil {
		t.Fatal(err)
	}
	_, admin, err := store.Login(ctx, "admin@example.test", adminSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return store, admin.ID
}

func TestStageModelVideoProtocolValidationPersistsAndPropagates(t *testing.T) {
	store, adminID := setupVideoProtocolAdmin(t)
	ctx := context.Background()
	keyDir := t.TempDir()
	sub2api := protocol.Sub2APIVideoProtocol
	unknown := "other"
	base := StageInput{Stage: "video_generate", Model: "opaque-video-model", Endpoint: "https://api.example.test/v1", Key: "fixture-secret-api-key"}

	bad := base
	bad.VideoProtocol = &unknown
	if err := store.SaveStageModel(ctx, adminID, keyDir, bad); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown video protocol accepted: %v", err)
	}
	for _, stage := range []string{"general_text", "lip_sync", "motion_transfer", "image_generate"} {
		bad = base
		bad.Stage, bad.Model = stage, "opaque-"+stage
		bad.VideoProtocol = &sub2api
		if err := store.SaveStageModel(ctx, adminID, keyDir, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("video protocol accepted for %s: %v", stage, err)
		}
	}
	for _, stage := range []string{"video_generate", "video_edit"} {
		in := base
		in.Stage, in.Model = stage, "opaque-"+stage
		in.VideoProtocol = &sub2api
		if err := store.SaveStageModel(ctx, adminID, keyDir, in); err != nil {
			t.Fatalf("save %s declaration: %v", stage, err)
		}
		if err := store.VerifyStageModel(ctx, adminID, keyDir, stage, fakeStageVerifier{fn: func(string, string, string) error { return nil }}); err != nil {
			t.Fatalf("verify %s: %v", stage, err)
		}
		resolved, err := store.ResolveStageModel(ctx, keyDir, stage)
		if err != nil || resolved.VideoProtocol != sub2api {
			t.Fatalf("resolve %s: %#v %v", stage, resolved, err)
		}
		encoded, _ := json.Marshal(resolved)
		if strings.Contains(string(encoded), sub2api) {
			t.Fatalf("runtime video protocol serialized: %s", encoded)
		}
	}
	view, err := store.ListStageModels(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range view {
		if row.Stage == "video_generate" && row.VideoProtocol != sub2api {
			t.Fatalf("admin summary video protocol = %q", row.VideoProtocol)
		}
	}
}

func TestStageModelVideoProtocolOmittedAndBindingChangeSemantics(t *testing.T) {
	store, adminID := setupVideoProtocolAdmin(t)
	ctx := context.Background()
	keyDir := t.TempDir()
	sub2api := protocol.Sub2APIVideoProtocol
	base := StageInput{Stage: "video_generate", Model: "opaque-video-model", Endpoint: "https://api.example.test/v1", Key: "fixture-secret-api-key", VideoProtocol: &sub2api}
	if err := store.SaveStageModel(ctx, adminID, keyDir, base); err != nil {
		t.Fatal(err)
	}
	resolve := func() RuntimeModel {
		t.Helper()
		if err := store.VerifyStageModel(ctx, adminID, keyDir, "video_generate", fakeStageVerifier{fn: func(string, string, string) error { return nil }}); err != nil {
			t.Fatal(err)
		}
		row, err := store.ResolveStageModel(ctx, keyDir, "video_generate")
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	if got := resolve(); got.VideoProtocol != sub2api {
		t.Fatalf("initial protocol = %q", got.VideoProtocol)
	}

	// Same model and endpoint with omitted declaration preserves it and keeps old key.
	same := StageInput{Stage: base.Stage, Model: base.Model, Endpoint: base.Endpoint}
	if err := store.SaveStageModel(ctx, adminID, keyDir, same); err != nil {
		t.Fatal(err)
	}
	if got := resolve(); got.VideoProtocol != sub2api || got.Version != 2 {
		t.Fatalf("same binding omitted declaration: %#v", got)
	}

	// Explicit empty clears even on the same binding.
	empty := ""
	same.VideoProtocol = &empty
	if err := store.SaveStageModel(ctx, adminID, keyDir, same); err != nil {
		t.Fatal(err)
	}
	if got := resolve(); got.VideoProtocol != "" || got.Version != 3 {
		t.Fatalf("explicit clear: %#v", got)
	}

	// Re-declare, then switch model with omitted declaration: reset to "".
	if err := store.SaveStageModel(ctx, adminID, keyDir, base); err != nil {
		t.Fatal(err)
	}
	if got := resolve(); got.VideoProtocol != sub2api {
		t.Fatalf("redeclare: %#v", got)
	}
	otherModel := StageInput{Stage: base.Stage, Model: "another-video-model", Endpoint: base.Endpoint}
	if err := store.SaveStageModel(ctx, adminID, keyDir, otherModel); err != nil {
		t.Fatal(err)
	}
	if got := resolve(); got.Model != "another-video-model" || got.VideoProtocol != "" {
		t.Fatalf("model change should clear protocol: %#v", got)
	}

	// Declare again, then switch endpoint with omitted declaration: reset to "".
	if err := store.SaveStageModel(ctx, adminID, keyDir, StageInput{Stage: base.Stage, Model: otherModel.Model, Endpoint: base.Endpoint, VideoProtocol: &sub2api}); err != nil {
		t.Fatal(err)
	}
	if got := resolve(); got.VideoProtocol != sub2api {
		t.Fatalf("redeclare before endpoint change: %#v", got)
	}
	otherEndpoint := StageInput{Stage: base.Stage, Model: otherModel.Model, Endpoint: "https://other.example.test/v1", Key: base.Key}
	if err := store.SaveStageModel(ctx, adminID, keyDir, otherEndpoint); err != nil {
		t.Fatal(err)
	}
	if got := resolve(); got.Endpoint != otherEndpoint.Endpoint || got.VideoProtocol != "" {
		t.Fatalf("endpoint change should clear protocol: %#v", got)
	}
	// Explicit declaration on a changed binding is accepted.
	if err := store.SaveStageModel(ctx, adminID, keyDir, StageInput{Stage: base.Stage, Model: "third-video-model", Endpoint: otherEndpoint.Endpoint, Key: base.Key, VideoProtocol: &sub2api}); err != nil {
		t.Fatal(err)
	}
	if got := resolve(); got.VideoProtocol != sub2api || got.Model != "third-video-model" {
		t.Fatalf("explicit declaration on changed binding: %#v", got)
	}
}

func TestBindCatalogModelPreservesVideoProtocolOnlyOnSameBinding(t *testing.T) {
	store, adminID := setupVideoProtocolAdmin(t)
	ctx := context.Background()
	keyDir := t.TempDir()
	channel, err := store.SaveModelChannel(ctx, adminID, keyDir, ModelChannelInput{
		Name: "video gateway", Protocol: "openai-compatible", BaseURL: "https://api.example.test/v1", Key: "fixture-channel-key-2026",
	})
	if err != nil {
		t.Fatal(err)
	}
	model, err := store.SaveCatalogModel(ctx, adminID, CatalogModelInput{
		ChannelID: channel.ID, ModelID: "video-model-1", Capability: "video", Enabled: true, Verified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sub2api := protocol.Sub2APIVideoProtocol
	if err := store.SaveStageModel(ctx, adminID, keyDir, StageInput{
		Stage: "video_generate", Model: model.ModelID, Endpoint: channel.BaseURL, Key: "fixture-secret-api-key", VideoProtocol: &sub2api,
	}); err != nil {
		t.Fatal(err)
	}
	// Rebind the same catalog model/channel: existing declaration and constraints survive.
	if err := store.BindCatalogModelToStage(ctx, adminID, keyDir, "video_generate", model.ID); err != nil {
		t.Fatal(err)
	}
	row, err := store.ResolveStageModel(ctx, keyDir, "video_generate")
	if err != nil || row.VideoProtocol != sub2api || row.Version != 2 {
		t.Fatalf("same catalog binding: %#v %v", row, err)
	}
	// Bind a different catalog model on the same endpoint: old declaration resets.
	otherChannel, err := store.SaveModelChannel(ctx, adminID, keyDir, ModelChannelInput{
		Name: "video gateway 2", Protocol: "openai-compatible", BaseURL: channel.BaseURL, Key: "fixture-second-key-2026",
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.SaveCatalogModel(ctx, adminID, CatalogModelInput{
		ChannelID: otherChannel.ID, ModelID: "video-model-2", Capability: "video", Enabled: true, Verified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.BindCatalogModelToStage(ctx, adminID, keyDir, "video_generate", second.ID); err != nil {
		t.Fatal(err)
	}
	row, err = store.ResolveStageModel(ctx, keyDir, "video_generate")
	if err != nil || row.Model != "video-model-2" || row.VideoProtocol != "" || row.Version != 3 {
		t.Fatalf("changed catalog binding: %#v %v", row, err)
	}
}

func TestModelEndpointRootNormalizesToAPIV3OnlyForSub2APIAndPreservesCustomPaths(t *testing.T) {
	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "")
	for raw, want := range map[string]string{
		"https://api.example.test":            "https://api.example.test",
		"https://api.example.test/":           "https://api.example.test",
		"https://api.example.test/api/v3":     "https://api.example.test/api/v3",
		"https://api.example.test/api/v3/":    "https://api.example.test/api/v3",
		"https://api.example.test/custom/api": "https://api.example.test/custom/api",
		"https://api.example.test/v1/":        "https://api.example.test/v1",
	} {
		got, err := normalizeModelEndpoint(raw)
		if err != nil || got != want {
			t.Fatalf("normalize generic stage %q = %q, %v; want %q", raw, got, err, want)
		}
	}
	for raw, want := range map[string]string{
		"https://api.example.test":            "https://api.example.test/api/v3",
		"https://api.example.test/":           "https://api.example.test/api/v3",
		"https://api.example.test/api/v3":     "https://api.example.test/api/v3",
		"https://api.example.test/custom/api": "https://api.example.test/custom/api",
		"https://api.example.test/v1/":        "https://api.example.test/v1",
	} {
		normalized, err := normalizeModelEndpoint(raw)
		got := ""
		if err == nil {
			got = promoteSub2APIEndpoint(normalized)
		}
		if err != nil || got != want {
			t.Fatalf("normalize Sub2API stage %q = %q, %v; want %q", raw, got, err, want)
		}
	}
	if got, err := normalizeModelEndpoint("https://api.example.test"); err != nil || got != "https://api.example.test" {
		t.Fatalf("generic root changed: %q, %v", got, err)
	}
	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "1")
	normalized, err := normalizeModelEndpoint("http://127.0.0.1:3425")
	got := ""
	if err == nil {
		got = promoteSub2APIEndpoint(normalized)
	}
	if err != nil || got != "http://127.0.0.1:3425/api/v3" {
		t.Fatalf("loopback Sub2API root normalize = %q, %v", got, err)
	}
	if got, err := normalizeModelEndpoint("http://127.0.0.1:3425"); err != nil || got != "http://127.0.0.1:3425" {
		t.Fatalf("loopback generic root normalize = %q, %v", got, err)
	}
	if _, err := normalizeModelEndpoint("http://127.0.0.1"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("portless loopback root accepted: %v", err)
	}
}

func TestModelCatalogForAPIV3PrefersV1AndFallsBackOnSameOriginOnly(t *testing.T) {
	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "1")
	const secret = "fixture-secret-api-key"
	var paths []string
	response404 := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/v1/models" && response404 {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/models" || r.URL.Path == "/v1/models" || r.URL.Path == "/api/v3/models" || r.URL.Path == "/custom/models" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"doubao-seedance-2-5"}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	models, err := fetchModelCatalog(context.Background(), server.URL+"/api/v3", secret)
	if err != nil || len(models) != 1 || models[0] != "doubao-seedance-2-5" {
		t.Fatalf("v1 preferred catalogue = %#v, %v", models, err)
	}
	if !reflect.DeepEqual(paths, []string{"/v1/models"}) {
		t.Fatalf("v1 preferred paths = %#v", paths)
	}

	paths = nil
	response404 = true
	models, err = fetchModelCatalog(context.Background(), server.URL+"/api/v3", secret)
	if err != nil || len(models) != 1 || models[0] != "doubao-seedance-2-5" {
		t.Fatalf("fallback catalogue = %#v, %v", models, err)
	}
	if !reflect.DeepEqual(paths, []string{"/v1/models", "/api/v3/models"}) {
		t.Fatalf("fallback paths = %#v", paths)
	}

	paths = nil
	response404 = false
	// A stored ordinary site root stays root and probes /models directly.
	if models, err = fetchModelCatalog(context.Background(), server.URL, secret); err != nil || len(models) != 1 {
		t.Fatalf("root catalogue = %#v, %v", models, err)
	}
	if !reflect.DeepEqual(paths, []string{"/models"}) {
		t.Fatalf("root paths = %#v", paths)
	}

	paths = nil
	// Existing custom reverse-proxy path stays untouched and probes only its own models path.
	if models, err = fetchModelCatalog(context.Background(), server.URL+"/custom", secret); err != nil || len(models) != 1 {
		t.Fatalf("custom catalogue = %#v, %v", models, err)
	}
	if !reflect.DeepEqual(paths, []string{"/custom/models"}) {
		t.Fatalf("custom paths = %#v", paths)
	}
}

func TestSaveStageModelConditionalRootNormalizationAndBindingSemantics(t *testing.T) {
	store, adminID := setupVideoProtocolAdmin(t)
	ctx := context.Background()
	keyDir := t.TempDir()
	sub2api := protocol.Sub2APIVideoProtocol
	empty := ""
	str := func(v string) *string { return &v }
	resolve := func(stage string) RuntimeModel {
		t.Helper()
		row, err := store.ResolveStageModel(ctx, keyDir, stage)
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	verify := func(stage string) RuntimeModel {
		t.Helper()
		if err := store.VerifyStageModel(ctx, adminID, keyDir, stage, fakeStageVerifier{fn: func(string, string, string) error { return nil }}); err != nil {
			t.Fatal(err)
		}
		return resolve(stage)
	}

	// Ordinary text/image/direct Ark roots remain untouched.
	for _, stage := range []string{"general_text", "image_generate", "video_generate"} {
		if err := store.SaveStageModel(ctx, adminID, keyDir, StageInput{
			Stage: stage, Model: "plain-" + stage, Endpoint: "https://api.example.test/", Key: "fixture-secret-api-key",
		}); err != nil {
			t.Fatal(err)
		}
		got := verify(stage)
		if got.Endpoint != "https://api.example.test" || got.VideoProtocol != "" {
			t.Fatalf("ordinary root %s = %#v", stage, got)
		}
	}

	// Explicit Sub2API declaration promotes a validated bare root.
	if err := store.SaveStageModel(ctx, adminID, keyDir, StageInput{
		Stage: "video_generate", Model: "sub2api-model", Endpoint: "https://sub.example.test", Key: "fixture-secret-api-key", VideoProtocol: &sub2api,
	}); err != nil {
		t.Fatal(err)
	}
	got := verify("video_generate")
	if got.Endpoint != "https://sub.example.test/api/v3" || got.VideoProtocol != sub2api {
		t.Fatalf("explicit sub2api root = %#v", got)
	}

	// Same declared binding with omitted protocol, raw root and no key:
	// promotes to the stored /api/v3, preserves protocol and reuses the key.
	if err := store.SaveStageModel(ctx, adminID, keyDir, StageInput{
		Stage: "video_generate", Model: "sub2api-model", Endpoint: "https://sub.example.test/",
	}); err != nil {
		t.Fatalf("same binding omitted protocol without key: %v", err)
	}
	got = verify("video_generate")
	if got.Endpoint != "https://sub.example.test/api/v3" || got.VideoProtocol != sub2api || got.Version != 3 {
		t.Fatalf("same binding omitted raw root = %#v", got)
	}

	// Explicit clear on the same binding keeps protocol clear and does not promote root.
	if err := store.SaveStageModel(ctx, adminID, keyDir, StageInput{
		Stage: "video_generate", Model: "sub2api-model", Endpoint: "https://sub.example.test", VideoProtocol: &empty,
	}); err != nil {
		t.Fatal(err)
	}
	got = verify("video_generate")
	if got.Endpoint != "https://sub.example.test" || got.VideoProtocol != "" || got.Version != 4 {
		t.Fatalf("explicit clear root = %#v", got)
	}

	// Re-declare then switch model with omitted protocol and raw root:
	// declaration resets and the root stays a root.
	if err := store.SaveStageModel(ctx, adminID, keyDir, StageInput{
		Stage: "video_generate", Model: "sub2api-model", Endpoint: "https://sub.example.test", Key: "fixture-secret-api-key", VideoProtocol: &sub2api,
	}); err != nil {
		t.Fatal(err)
	}
	if got = verify("video_generate"); got.Endpoint != "https://sub.example.test/api/v3" || got.VideoProtocol != sub2api {
		t.Fatalf("redeclare = %#v", got)
	}
	if err := store.SaveStageModel(ctx, adminID, keyDir, StageInput{
		Stage: "video_generate", Model: "changed-video-model", Endpoint: "https://sub.example.test", Key: "fixture-secret-api-key",
	}); err != nil {
		t.Fatal(err)
	}
	got = verify("video_generate")
	if got.Endpoint != "https://sub.example.test" || got.VideoProtocol != "" || got.Model != "changed-video-model" {
		t.Fatalf("changed model root = %#v", got)
	}

	// Unknown stages and non-video declarations are rejected.
	if err := store.SaveStageModel(ctx, adminID, keyDir, StageInput{
		Stage: "unknown_stage", Model: "x", Endpoint: "https://api.example.test", Key: "fixture-secret-api-key", VideoProtocol: str(sub2api),
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown stage accepted: %v", err)
	}
	if err := store.SaveStageModel(ctx, adminID, keyDir, StageInput{
		Stage: "image_generate", Model: "x", Endpoint: "https://api.example.test", Key: "fixture-secret-api-key", VideoProtocol: str(sub2api),
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("image stage sub2api accepted: %v", err)
	}
}

func TestBindCatalogModelConditionalRootNormalization(t *testing.T) {
	store, adminID := setupVideoProtocolAdmin(t)
	ctx := context.Background()
	keyDir := t.TempDir()
	sub2api := protocol.Sub2APIVideoProtocol

	// An ordinary catalog channel with a bare root binds strictly to that root.
	ordinaryChannel, err := store.SaveModelChannel(ctx, adminID, keyDir, ModelChannelInput{
		Name: "ordinary root", Protocol: "openai-compatible", BaseURL: "https://root.example.test", Key: "fixture-channel-key-2026",
	})
	if err != nil {
		t.Fatal(err)
	}
	ordinaryModel, err := store.SaveCatalogModel(ctx, adminID, CatalogModelInput{
		ChannelID: ordinaryChannel.ID, ModelID: "ordinary-model", Capability: "video", Enabled: true, Verified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.BindCatalogModelToStage(ctx, adminID, keyDir, "video_generate", ordinaryModel.ID); err != nil {
		t.Fatal(err)
	}
	row, err := store.ResolveStageModel(ctx, keyDir, "video_generate")
	if err != nil || row.Endpoint != "https://root.example.test" || row.VideoProtocol != "" {
		t.Fatalf("ordinary catalog root = %#v %v", row, err)
	}

	// Current Sub2API binding normalized to /api/v3 keeps it only for the
	// original same-model binding.
	subChannel, err := store.SaveModelChannel(ctx, adminID, keyDir, ModelChannelInput{
		Name: "sub2api root", Protocol: "openai-compatible", BaseURL: "https://subroot.example.test", Key: "fixture-channel-key-2026",
	})
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.SaveCatalogModel(ctx, adminID, CatalogModelInput{
		ChannelID: subChannel.ID, ModelID: "sub-model-1", Capability: "video", Enabled: true, Verified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.SaveCatalogModel(ctx, adminID, CatalogModelInput{
		ChannelID: subChannel.ID, ModelID: "sub-model-2", Capability: "video", Enabled: true, Verified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveStageModel(ctx, adminID, keyDir, StageInput{
		Stage: "video_generate", Model: first.ModelID, Endpoint: subChannel.BaseURL, Key: "fixture-secret-api-key", VideoProtocol: &sub2api,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.VerifyStageModel(ctx, adminID, keyDir, "video_generate", fakeStageVerifier{fn: func(string, string, string) error { return nil }}); err != nil {
		t.Fatal(err)
	}
	if row, err := store.ResolveStageModel(ctx, keyDir, "video_generate"); err != nil || row.Endpoint != "https://subroot.example.test/api/v3" || row.VideoProtocol != sub2api {
		t.Fatalf("setup sub2api binding = %#v %v", row, err)
	}
	if err := store.BindCatalogModelToStage(ctx, adminID, keyDir, "video_generate", first.ID); err != nil {
		t.Fatal(err)
	}
	row, err = store.ResolveStageModel(ctx, keyDir, "video_generate")
	if err != nil || row.Endpoint != "https://subroot.example.test/api/v3" || row.VideoProtocol != sub2api || row.Version != 3 {
		t.Fatalf("same sub2api binding preserve = %#v %v", row, err)
	}
	if err := store.BindCatalogModelToStage(ctx, adminID, keyDir, "video_generate", second.ID); err != nil {
		t.Fatal(err)
	}
	row, err = store.ResolveStageModel(ctx, keyDir, "video_generate")
	if err != nil || row.Endpoint != "https://subroot.example.test" || row.VideoProtocol != "" || row.Model != "sub-model-2" || row.Version != 4 {
		t.Fatalf("changed catalog model root = %#v %v", row, err)
	}
}
