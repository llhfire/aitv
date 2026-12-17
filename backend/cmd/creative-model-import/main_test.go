package main

import (
	"context"
	"encoding/json"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/localcrypto"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestImportStagesWithoutOverwriting(t *testing.T) {
	root := t.TempDir()
	source := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".creative-preview-only"), []byte("creative-preview-v1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(root, "accounts.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	store := creativestudio.NewStore(db)
	if err = store.Migrate(); err != nil {
		t.Fatal(err)
	}
	secret := "fixture-admin-secret-2026"
	if err = store.BootstrapAdmin(context.Background(), "admin@admin.com", secret); err != nil {
		t.Fatal(err)
	}
	_, admin, err := store.Login(context.Background(), "admin@admin.com", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	config := map[string]any{"config": map[string]any{"channels": []any{
		map[string]any{"id": "research-sub2api-video", "baseUrl": "https://video.example.test", "apiKey": "fixture-video-api-secret", "enabled": true},
		map[string]any{"id": "research-sub2api-image", "baseUrl": "https://video.example.test/api/v3", "apiKey": "fixture-video-api-secret", "enabled": true},
		map[string]any{"id": "research-qwen4", "baseUrl": "https://text.example.test/compatible-mode/v1", "apiKey": "fixture-text-api-secret", "enabled": true},
		map[string]any{"id": "research-deepseek", "baseUrl": "https://review.example.test/v1", "apiKey": "fixture-review-api-secret", "enabled": true},
	}}}
	data, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := localcrypto.Encrypt(source, string(data))
	if err != nil {
		t.Fatal(err)
	}
	file, _ := json.Marshal(map[string]string{"encryptedConfig": encrypted})
	if err = os.WriteFile(filepath.Join(source, "local-model-config.json"), file, 0600); err != nil {
		t.Fatal(err)
	}
	if err = run(root, source); err != nil {
		t.Fatal(err)
	}
	stages, err := store.ListStageModels(context.Background(), admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, s := range stages {
		if s.Model != "" {
			n++
			if s.Verified {
				t.Fatal("unverified model enabled")
			}
			if (s.Stage == "video_generate" || s.Stage == "video_edit") && s.Endpoint != "https://video.example.test/api/v3" {
				t.Fatalf("incorrect video task endpoint: %s", s.Endpoint)
			}
		}
	}
	if n != 11 {
		t.Fatalf("staged %d", n)
	}
	if err = run(root, source); err != nil {
		t.Fatal(err)
	}
	var records int64
	if err = db.Model(&creativestudio.StageModel{}).Count(&records).Error; err != nil || records != 11 {
		t.Fatalf("idempotency %d: %v", records, err)
	}
}
