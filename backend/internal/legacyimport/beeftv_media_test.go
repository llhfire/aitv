package legacyimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"infinite-canvas/backend/internal/model"
	"testing"
	"testing/fstest"
)

func TestBeefTVMediaReusesVerifiedSameOwnerContent(t *testing.T) {
	src, accounts, target := databaseFixture(t)
	data := []byte("sample image")
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	if _, err := src.Exec(`CREATE TABLE resources(id TEXT,user_id TEXT,object_key TEXT,size INTEGER,kind TEXT,mime_type TEXT,status TEXT,provider TEXT);INSERT INTO resources VALUES ('original','old-owner','users/a.png',?,'image','image/png','ready','local')`, len(data)); err != nil {
		t.Fatal(err)
	}
	if err := target.Exec(`CREATE TABLE creative_tos_resources(id TEXT,owner TEXT,sha256 TEXT,size INTEGER,status TEXT);INSERT INTO creative_tos_resources VALUES ('existing','user-a',?,?,'ready')`, sha, len(data)).Error; err != nil {
		t.Fatal(err)
	}
	manifest, _ := json.Marshal(map[string]any{"media": []any{map[string]any{"path": "users/a.png", "size": len(data), "sha256": sha}}})
	store := &memoryMedia{rows: map[string]model.Resource{"existing": {ID: "existing", UserID: "user-a", Size: int64(len(data)), ETag: sha}}, bytes: map[string][]byte{"existing": data}}
	report, mapping, err := ImportBeefTVMedia(context.Background(), src, accounts, fstest.MapFS{"users/a.png": {Data: data}}, manifest, "old-owner", "user-a", target, store)
	if err != nil || report.AlreadyImported != 1 || store.puts != 0 || mapping["original"] != "existing" {
		t.Fatalf("reuse %#v: %v", report, err)
	}
}
