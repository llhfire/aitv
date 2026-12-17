package legacyimport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"gorm.io/gorm"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/model"
	"io"
	"path/filepath"
	"testing"
	"testing/fstest"
)

type memoryMedia struct {
	rows  map[string]model.Resource
	bytes map[string][]byte
	puts  int
}

func (m *memoryMedia) StoreStream(_ context.Context, owner, _, _, _ string, size int64, _, _ int, _ int64, body io.Reader, key *string) (*model.Resource, bool, error) {
	b, err := io.ReadAll(body)
	if err != nil {
		return nil, false, err
	}
	sum := sha256.Sum256(b)
	id := owner + ":" + *key
	r := model.Resource{ID: id, UserID: owner, Size: size, ETag: hex.EncodeToString(sum[:])}
	m.rows[id] = r
	m.bytes[id] = b
	m.puts++
	return &r, true, nil
}
func (m *memoryMedia) OpenStream(_ context.Context, owner, id string, _ int64) (*model.Resource, io.ReadCloser, int64, error) {
	r, ok := m.rows[id]
	if !ok || r.UserID != owner {
		return nil, nil, 0, errors.New("missing")
	}
	return &r, io.NopCloser(bytes.NewReader(m.bytes[id])), r.Size, nil
}
func databaseFixture(t *testing.T) (*sql.DB, *sql.DB, *gorm.DB) {
	t.Helper()
	root := t.TempDir()
	var out []*sql.DB
	var target *gorm.DB
	for _, name := range []string{"source", "accounts", "target"} {
		db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(root, name+".sqlite")})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { raw.Close() })
		out = append(out, raw)
		if name == "target" {
			target = db
		}
	}
	if _, err := out[0].Exec(`CREATE TABLE MediaAsset (key TEXT,userId TEXT,contentType TEXT,displayName TEXT,size INTEGER,sha256 TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := out[1].Exec(`CREATE TABLE creative_accounts (id TEXT PRIMARY KEY); INSERT INTO creative_accounts VALUES ('user-a'),('user-b')`); err != nil {
		t.Fatal(err)
	}
	return out[0], out[1], target
}
func addMedia(t *testing.T, db *sql.DB, key, owner string, b []byte) {
	t.Helper()
	sum := sha256.Sum256(b)
	_, err := db.Exec(`INSERT INTO MediaAsset VALUES (?,?,?,?,?,?)`, key, owner, "image/png", key, len(b), hex.EncodeToString(sum[:]))
	if err != nil {
		t.Fatal(err)
	}
}
func TestMediaImportVerifiesAndReplaysWithoutReupload(t *testing.T) {
	src, accounts, target := databaseFixture(t)
	data := []byte("source image")
	addMedia(t, src, "image.png", "user-a", data)
	files := fstest.MapFS{"image.png": {Data: data}}
	store := &memoryMedia{rows: map[string]model.Resource{}, bytes: map[string][]byte{}}
	report, err := ImportMedia(context.Background(), src, accounts, files, target, store)
	if err != nil || report.Imported != 1 {
		t.Fatalf("initial %v %#v", err, report)
	}
	again, err := ImportMedia(context.Background(), src, accounts, files, target, store)
	if err != nil || again.AlreadyImported != 1 || store.puts != 1 {
		t.Fatalf("replay %v %#v", err, again)
	}
	for id := range store.bytes {
		store.bytes[id] = []byte("corrupt")
	}
	if _, err = ImportMedia(context.Background(), src, accounts, files, target, store); err == nil {
		t.Fatal("corrupt remote object accepted")
	}
	var n int
	if err = src.QueryRow(`SELECT COUNT(*) FROM MediaAsset`).Scan(&n); err != nil || n != 1 {
		t.Fatal("source modified")
	}
}
func TestMediaImportPreflightStopsBeforeAnyWrites(t *testing.T) {
	src, accounts, target := databaseFixture(t)
	data := []byte("correct")
	addMedia(t, src, "a.png", "user-a", data)
	addMedia(t, src, "b.png", "user-b", data)
	files := fstest.MapFS{"a.png": {Data: data}, "b.png": {Data: []byte("incorrect")}}
	store := &memoryMedia{rows: map[string]model.Resource{}, bytes: map[string][]byte{}}
	if _, err := ImportMedia(context.Background(), src, accounts, files, target, store); err == nil || store.puts != 0 {
		t.Fatal("bad snapshot was partially uploaded")
	}
}
func TestMediaImportRejectsMissingOwner(t *testing.T) {
	src, accounts, target := databaseFixture(t)
	data := []byte("image")
	addMedia(t, src, "image.png", "missing-user", data)
	store := &memoryMedia{rows: map[string]model.Resource{}, bytes: map[string][]byte{}}
	if _, err := ImportMedia(context.Background(), src, accounts, fstest.MapFS{"image.png": {Data: data}}, target, store); err == nil || store.puts != 0 {
		t.Fatal("missing owner accepted")
	}
}
