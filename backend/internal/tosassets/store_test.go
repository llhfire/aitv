package tosassets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/referencestorage"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeObjects struct {
	mu     sync.Mutex
	calls  int
	fail   bool
	owners map[string]string
}

func TestListResourcesPageBeyondOriginalLimitAndOwnerIsolation(t *testing.T) {
	store, _ := fixture(t)
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := make([]record, 0, 1003)
	for i := 0; i < 1001; i++ {
		rows = append(rows, record{ID: fmt.Sprintf("asset-%04d", i), Owner: "user-a", Status: model.ResourceStatusReady, CreatedAt: stamp})
	}
	rows = append(rows, record{ID: "private-b", Owner: "user-b", Status: model.ResourceStatusReady, CreatedAt: stamp})
	if err := store.db.CreateInBatches(rows, 100).Error; err != nil {
		t.Fatal(err)
	}
	last, err := store.ListResourcesPage(context.Background(), "user-a", 61, 960)
	if err != nil || len(last) != 41 || last[len(last)-1].ID != "asset-0000" {
		t.Fatalf("last page: %d, %v", len(last), err)
	}
	for _, item := range last {
		if item.UserID != "user-a" {
			t.Fatal("foreign resource exposed")
		}
	}
	other, err := store.ListResourcesPage(context.Background(), "user-b", 61, 0)
	if err != nil || len(other) != 1 || other[0].ID != "private-b" {
		t.Fatal("incorrect other-account page")
	}
	if _, err := store.ListResourcesPage(context.Background(), "user-a", 61, -1); err == nil {
		t.Fatal("negative offset accepted")
	}
}

func (f *fakeObjects) Put(_ context.Context, owner, path string) (referencestorage.OwnedObject, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return referencestorage.OwnedObject{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.fail {
		return referencestorage.OwnedObject{}, errors.New("injected upload failure")
	}
	sum := sha256.Sum256(b)
	digest := hex.EncodeToString(sum[:])
	key := owner + "/" + digest
	if f.owners == nil {
		f.owners = map[string]string{}
	}
	f.owners[key] = owner
	return referencestorage.OwnedObject{Key: key, SHA256: digest, Size: int64(len(b))}, nil
}
func (f *fakeObjects) SignedRead(_ context.Context, owner, key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.owners[key] != owner {
		return "", errors.New("wrong owner")
	}
	return "https://example.test/signed", nil
}
func fixture(t *testing.T) (*Store, *fakeObjects) {
	t.Helper()
	root := t.TempDir()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(root, "test.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { raw.Close() })
	temp := filepath.Join(root, "temp")
	if err = os.Mkdir(temp, 0700); err != nil {
		t.Fatal(err)
	}
	objects := &fakeObjects{}
	store, err := New(db, objects, temp)
	if err != nil {
		t.Fatal(err)
	}
	return store, objects
}
func put(s *Store, owner, key string, b []byte) (*string, error) {
	resource, _, err := s.StoreStream(context.Background(), owner, "image", "test.png", "image/png", int64(len(b)), 0, 0, 0, bytes.NewReader(b), &key)
	if err != nil {
		return nil, err
	}
	return &resource.ID, nil
}
func TestOwnerIsolationIdempotencyAndConflict(t *testing.T) {
	store, objects := fixture(t)
	ctx := context.Background()
	data := []byte("private image fixture")
	a, err := put(store, "user-a", "upload-1", data)
	if err != nil {
		t.Fatal(err)
	}
	again, err := put(store, "user-a", "upload-1", data)
	if err != nil || *a != *again {
		t.Fatalf("replay: %v", err)
	}
	if _, err = put(store, "user-a", "upload-1", []byte("different")); err == nil {
		t.Fatal("key reused for different bytes")
	}
	b, err := put(store, "user-b", "upload-1", data)
	if err != nil || *a == *b {
		t.Fatalf("other account: %v", err)
	}
	if objects.calls != 2 {
		t.Fatalf("unexpected uploads: %d", objects.calls)
	}
	if _, err = store.LookupResource(ctx, "user-b", *a); err == nil {
		t.Fatal("cross-account lookup succeeded")
	}
	if _, _, err = store.PresignDownloadURL(ctx, "user-b", *a, "inline"); err == nil {
		t.Fatal("cross-account signing succeeded")
	}
	own, link, err := store.PresignDownloadURL(ctx, "user-a", *a, "inline")
	if err != nil || link == "" || own.UserID != "user-a" {
		t.Fatalf("own signing: %v", err)
	}
	items, err := store.ListResources(ctx, "user-a", 100)
	if err != nil || len(items) != 1 || items[0].ID != *a {
		t.Fatalf("listing: %v", err)
	}
	if err = store.DeleteResourcesInSpace(ctx, "user-a", []string{*a}); err == nil {
		t.Fatal("unsafe delete was enabled")
	}
	if _, err = store.LookupResource(ctx, "user-a", *a); err != nil {
		t.Fatal("delete removed record")
	}
	entries, err := os.ReadDir(store.tempDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("temporary files remain: %v %v", entries, err)
	}
}
func TestFailedUploadCanRetryWithoutDuplicateMetadata(t *testing.T) {
	store, objects := fixture(t)
	data := []byte("retry fixture")
	objects.fail = true
	if _, err := put(store, "user-a", "retry-1", data); err == nil {
		t.Fatal("expected failure")
	}
	rows, err := store.ListResources(context.Background(), "user-a", 100)
	if err != nil || len(rows) != 0 {
		t.Fatal("failed upload was exposed")
	}
	objects.fail = false
	id, err := put(store, "user-a", "retry-1", data)
	if err != nil {
		t.Fatal(err)
	}
	rows, err = store.ListResources(context.Background(), "user-a", 100)
	if err != nil || len(rows) != 1 || rows[0].ID != *id {
		t.Fatal("retry failed")
	}
	var count int64
	if err = store.db.Model(&record{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("unexpected rows %d: %v", count, err)
	}
}
func TestRejectsWrongSizeAndUnsafeIdentity(t *testing.T) {
	store, objects := fixture(t)
	ctx := context.Background()
	data := []byte("x")
	_, _, err := store.StoreStream(ctx, "user-a", "image", "x", "image/png", 2, 0, 0, 0, bytes.NewReader(data), nil)
	if err == nil {
		t.Fatal("wrong size accepted")
	}
	if _, err = put(store, "../other", "key", data); err == nil {
		t.Fatal("invalid owner accepted")
	}
	if _, err = put(store, "user-a", strings.Repeat("k", 65), data); err == nil {
		t.Fatal("invalid key accepted")
	}
	if objects.calls != 0 {
		t.Fatal("invalid uploads reached storage")
	}
}
