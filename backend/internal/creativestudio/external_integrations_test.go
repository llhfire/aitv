package creativestudio

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func externalFixture(t *testing.T) (*Store, context.Context, string, string) {
	t.Helper()
	store, _ := fixture(t)
	ctx := context.Background()
	if err := store.BootstrapAdmin(ctx, "admin@example.test", "example-only-password"); err != nil {
		t.Fatal(err)
	}
	_, admin, err := store.Login(ctx, "admin@example.test", "example-only-password", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateAccount(ctx, admin.ID, "user@example.test", "example-only-password"); err != nil {
		t.Fatal(err)
	}
	_, user, err := store.Login(ctx, "user@example.test", "example-only-password", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return store, ctx, admin.ID, user.ID
}

func TestExternalConfigsRequireAdminAndNeverExposeKeys(t *testing.T) {
	t.Setenv("TIKHUB_TOKEN", "")
	t.Setenv("JUSTONE_TOKEN", "")
	store, ctx, adminID, userID := externalFixture(t)
	keyDir := t.TempDir()

	if _, err := store.ListExternalConfigs(ctx, userID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin list = %v", err)
	}
	if err := store.SaveExternalConfig(ctx, userID, keyDir, "tikhub", "", "secret-token"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin save = %v", err)
	}

	list, err := store.ListExternalConfigs(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[2].Provider != "mediakit" || list[0].Provider != "tikhub" || list[1].Provider != "justone" {
		t.Fatalf("unexpected provider definitions: %#v", list)
	}
	for _, item := range list {
		if item.HasKey || item.Source != "" || item.Endpoint != item.DefaultEndpoint || item.Label == "" {
			t.Fatalf("unexpected unconfigured summary: %#v", item)
		}
	}

	for _, bad := range []struct{ provider, endpoint, key string }{
		{"unknown", "", "secret"},
		{"tikhub", "http://api.example.test", "secret"},
		{"tikhub", "https://127.0.0.1/v1", "secret"},
		{"tikhub", "https://api.example.test/v1", ""},
		{"tikhub", "", "secret\nline"},
	} {
		if err := store.SaveExternalConfig(ctx, adminID, keyDir, bad.provider, bad.endpoint, bad.key); err == nil {
			t.Fatalf("invalid config accepted: %#v", bad)
		}
	}

	const token = "tikhub-secret-token-value"
	if err := store.SaveExternalConfig(ctx, adminID, keyDir, "tikhub", "https://api.example.test/v1/", token); err != nil {
		t.Fatal(err)
	}
	var row ExternalConfig
	if err := store.db.Where("provider = ?", "tikhub").Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.EncryptedKey == "" || strings.Contains(row.EncryptedKey, token) {
		t.Fatal("token stored without encryption")
	}
	if row.Endpoint != "https://api.example.test/v1" || row.Version != 1 || row.UpdatedBy != adminID {
		t.Fatalf("unexpected stored row: %#v", row)
	}

	list, err = store.ListExternalConfigs(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(list)
	if strings.Contains(string(encoded), token) || strings.Contains(string(encoded), row.EncryptedKey) {
		t.Fatal("secret leaked in list response")
	}
	tikhub := list[0]
	if tikhub.Provider != "tikhub" || !tikhub.HasKey || tikhub.Source != "db" || tikhub.Endpoint != "https://api.example.test/v1" || tikhub.DefaultEndpoint != "https://api.tikhub.io" {
		t.Fatalf("unexpected configured summary: %#v", tikhub)
	}
	if list[1].HasKey || list[1].Endpoint != "https://api.justoneapi.com" {
		t.Fatalf("unexpected justone summary: %#v", list[1])
	}
	var auditCount int64
	store.db.Model(&Audit{}).Where("action = ? AND target_id = ?", "external_config_save", "tikhub").Count(&auditCount)
	if auditCount != 1 {
		t.Fatalf("audit count = %d", auditCount)
	}

	runtime, err := store.ResolveExternalConfig(ctx, keyDir, "tikhub")
	if err != nil {
		t.Fatal(err)
	}
	if runtime.Token != token || runtime.Endpoint != "https://api.example.test/v1" || runtime.Source != "db" || runtime.Version != 1 {
		t.Fatalf("unexpected runtime config: %#v", runtime)
	}
	serializedRuntime, _ := json.Marshal(runtime)
	if strings.Contains(string(serializedRuntime), token) {
		t.Fatal("runtime token serialized")
	}

	// Empty key keeps the stored credential while allowing endpoint edits.
	if err = store.SaveExternalConfig(ctx, adminID, keyDir, "tikhub", "", ""); err != nil {
		t.Fatal(err)
	}
	runtime, err = store.ResolveExternalConfig(ctx, keyDir, "tikhub")
	if err != nil {
		t.Fatal(err)
	}
	if runtime.Token != token || runtime.Endpoint != "https://api.tikhub.io" || runtime.Version != 2 {
		t.Fatalf("key not preserved on update: %#v", runtime)
	}
}

func TestExternalConfigsFallbackToEnvironment(t *testing.T) {
	t.Setenv("TIKHUB_TOKEN", "")
	t.Setenv("JUSTONE_TOKEN", "")
	store, ctx, adminID, _ := externalFixture(t)
	keyDir := t.TempDir()

	if _, err := store.ResolveExternalConfig(ctx, keyDir, "justone"); !errors.Is(err, ErrExternalConfigMissing) {
		t.Fatalf("missing config = %v", err)
	}
	if _, err := store.ResolveExternalConfig(ctx, keyDir, "unknown"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown provider = %v", err)
	}

	t.Setenv("JUSTONE_TOKEN", "env-justone-token")
	list, err := store.ListExternalConfigs(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	justone := list[1]
	if justone.Provider != "justone" || !justone.HasKey || justone.Source != "env" {
		t.Fatalf("env summary: %#v", justone)
	}
	runtime, err := store.ResolveExternalConfig(ctx, keyDir, "justone")
	if err != nil {
		t.Fatal(err)
	}
	if runtime.Token != "env-justone-token" || runtime.Endpoint != "https://api.justoneapi.com" || runtime.Source != "env" {
		t.Fatalf("env runtime: %#v", runtime)
	}

	// Database value wins over environment fallback.
	if err = store.SaveExternalConfig(ctx, adminID, keyDir, "justone", "https://justone.example.test", "db-justone-token"); err != nil {
		t.Fatal(err)
	}
	runtime, err = store.ResolveExternalConfig(ctx, keyDir, "justone")
	if err != nil {
		t.Fatal(err)
	}
	if runtime.Token != "db-justone-token" || runtime.Source != "db" || runtime.Endpoint != "https://justone.example.test" {
		t.Fatalf("db should win over env: %#v", runtime)
	}
}

func TestMediaProcessingEndpointAndPrice(t *testing.T) {
	store, ctx, adminID, _ := externalFixture(t)
	dir := t.TempDir()
	if err := store.SaveExternalConfig(ctx, adminID, dir, "mediakit", "", "mock-media-token"); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveExternalConfig(ctx, adminID, dir, "mediakit", "https://service.example.test/api/v1", ""); !errors.Is(err, ErrInvalid) {
		t.Fatal("must not forward old credential")
	}
	cfg, err := store.ResolveExternalConfig(ctx, dir, "mediakit")
	if err != nil || cfg.Version != 1 || cfg.Token != "mock-media-token" || !strings.HasSuffix(cfg.Endpoint, "/api/v1") {
		t.Fatal(err)
	}
	price := ScenarioPriceInput{ScenarioKey: "mediakit.video-ocr", Credits: 4}
	saved, err := store.SaveScenarioPrice(ctx, adminID, price)
	if err != nil || saved.Enabled {
		t.Fatal("accidental activation", err)
	}
	yes := true
	price.Enabled = &yes
	saved, err = store.SaveScenarioPrice(ctx, adminID, price)
	if err != nil || !saved.Enabled || saved.Version != 2 || saved.BillingUnit != "per_call" {
		t.Fatal("enable", err)
	}
}
