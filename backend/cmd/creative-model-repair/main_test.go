package main

import (
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
	"os"
	"path/filepath"
	"testing"
)

func TestRepairOnlyExactMatchesWithPrivateBackup(t *testing.T) {
	root := t.TempDir()
	os.Chmod(root, 0700)
	os.WriteFile(filepath.Join(root, ".creative-preview-only"), []byte("creative-preview-v1\n"), 0600)
	db, e := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(root, "accounts.sqlite")})
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := db.DB()
	defer raw.Close()
	if e = creativestudio.NewStore(db).Migrate(); e != nil {
		t.Fatal(e)
	}
	admin := creativestudio.Account{ID: "admin-1", Username: "admin@admin.com", PasswordHash: "hash", Role: "admin", Version: 1}
	if e = db.Create(&admin).Error; e != nil {
		t.Fatal(e)
	}
	rows := []creativestudio.StageModel{{Stage: "video_generate", Model: "doubao-seedance-2-5-flash", Endpoint: "https://example.test/v1", EncryptedKey: "ciphertext", Version: 3, Verified: true, UpdatedBy: admin.ID}, {Stage: "video_edit", Model: "custom-model", Endpoint: "https://example.test/v1", EncryptedKey: "other", Version: 5, Verified: true, UpdatedBy: admin.ID}}
	if e = db.Create(&rows).Error; e != nil {
		t.Fatal(e)
	}
	if e = run(root, "https://example.test/v1"); e == nil {
		t.Fatal("unmarked root accepted")
	}
	os.WriteFile(filepath.Join(root, ".creative-model-repair-only"), []byte("model-endpoint-repair-v1\n"), 0600)
	if e = run(root, "https://example.test/v1"); e != nil {
		t.Fatal(e)
	}
	var got creativestudio.StageModel
	if e = db.Where("stage=?", "video_generate").Take(&got).Error; e != nil || got.Endpoint != "https://example.test/api/v3" || got.EncryptedKey != "ciphertext" || got.Version != 4 || got.Verified {
		t.Fatalf("bad repair %#v %v", got, e)
	}
	got = creativestudio.StageModel{}
	if e = db.Where("stage=?", "video_edit").Take(&got).Error; e != nil || got.Model != "custom-model" || got.Endpoint != "https://example.test/v1" || !got.Verified {
		t.Fatal("custom config changed")
	}
	info, e := os.Stat(filepath.Join(root, "model-endpoint-before-repair.json"))
	if e != nil || info.Mode().Perm() != 0600 {
		t.Fatal("backup missing or not private")
	}
	if e = run(root, "https://example.test/v1"); e != nil {
		t.Fatal(e)
	}
}
