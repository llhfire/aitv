package mediabackup

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"infinite-canvas/backend/internal/asset"
	"infinite-canvas/backend/internal/referencestorage"
)

func TestBackupResumesBothSourcesAndPreservesLocalFiles(t *testing.T) {
	dir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "media.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(`CREATE TABLE resources (id text, object_key text, size integer, status text, mime_type text, provider text, kind text)`).Error; err != nil {
		t.Fatal(err)
	}
	key := "users/owner/image.png"
	store := asset.NewFileStore(dir)
	if err = store.Write(key, strings.NewReader("image bytes")); err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(`INSERT INTO resources VALUES (?,?,?,?,?,?,?)`, "id1", key, 11, "ready", "image/png", "local", "image").Error; err != nil {
		t.Fatal(err)
	}
	r2 := filepath.Join(dir, "r2.sqlite")
	raw, err := sql.Open("sqlite3", r2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = raw.Exec(`CREATE TABLE _mf_objects (key text,blob_id text,size integer,http_metadata text); INSERT INTO _mf_objects VALUES ('video','abcdef',11,'{"contentType":"video/mp4"}')`); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	blobs := filepath.Join(dir, "blobs")
	if err = os.Mkdir(blobs, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(blobs, "abcdef"), []byte("video bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Enabled: true, R2Database: r2, R2Blobs: blobs}
	body, _ := json.Marshal(cfg)
	if err = os.WriteFile(filepath.Join(dir, "media-backup.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	_, err = referencestorage.Save(dir, referencestorage.Config{Enabled: true, Endpoint: "http://127.0.0.1:1234", PublicBaseURL: "http://127.0.0.1:1234", Bucket: "test-bucket", Region: "test", AccessKeyID: "fake", SecretAccessKey: "fake", SignedRead: true})
	if err != nil {
		t.Fatal(err)
	}
	w := New(dir, db)
	calls := 0
	w.upload = func(_ context.Context, _ referencestorage.Config, path string) (string, error) {
		calls++
		if strings.HasSuffix(path, "abcdef") && calls == 2 {
			return "", errors.New("offline")
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("https://example.test/beeftv/references/%x?signature=secret", sha256.Sum256(body)), nil
	}
	if err = w.Sync(context.Background()); err == nil {
		t.Fatal("failed upload was reported as complete")
	}
	state, err := w.load()
	if err != nil || len(state.Entries) != 1 {
		t.Fatalf("partial progress not saved: %v %d", err, len(state.Entries))
	}
	if err = w.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	state, err = w.load()
	if err != nil || len(state.Entries) != 2 || calls != 3 {
		t.Fatalf("retry should upload only missing item: %v %d %d", err, len(state.Entries), calls)
	}
	if err = w.Sync(context.Background()); err != nil || calls != 3 {
		t.Fatalf("unchanged media uploaded again: %v %d", err, calls)
	}
	studioDB := filepath.Join(dir, "studio.sqlite")
	studio, err := sql.Open("sqlite3", studioDB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = studio.Exec(`CREATE TABLE MediaAsset (key text, contentType text); INSERT INTO MediaAsset VALUES ('copy.mp4','video/mp4')`); err != nil {
		t.Fatal(err)
	}
	studioDir := filepath.Join(dir, "studio-media")
	if err = os.Mkdir(studioDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(studioDir, "copy.mp4"), []byte("video bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg.StudioDatabase, cfg.StudioMedia = studioDB, studioDir
	body, _ = json.Marshal(cfg)
	if err = os.WriteFile(filepath.Join(dir, "media-backup.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	if err = w.Sync(context.Background()); err != nil || calls != 3 {
		t.Fatalf("identical media was not reused: %v %d", err, calls)
	}
	if _, err = studio.Exec(`INSERT INTO MediaAsset VALUES ('new.wav','audio/wav')`); err != nil {
		t.Fatal(err)
	}
	studio.Close()
	if err = os.WriteFile(filepath.Join(studioDir, "new.wav"), []byte("new audio"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = w.Sync(context.Background()); err != nil || calls != 4 {
		t.Fatalf("new media was not backed up: %v %d", err, calls)
	}
	state, err = w.load()
	if err != nil || len(state.Entries) != 4 {
		t.Fatalf("new media missing from manifest: %v %d", err, len(state.Entries))
	}
	if _, err = store.Open(key); err != nil {
		t.Fatal("local media removed", err)
	}
	if got, err := os.ReadFile(filepath.Join(blobs, "abcdef")); err != nil || string(got) != "video bytes" {
		t.Fatal("R2 media changed", err)
	}
	manifestBytes, _ := os.ReadFile(filepath.Join(dir, "media-backup-manifest.json"))
	if strings.Contains(string(manifestBytes), "signature") {
		t.Fatal("signed URL persisted")
	}
}
