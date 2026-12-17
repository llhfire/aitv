package tosassets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/referencestorage"
)

type httpMemoryBackend struct {
	server  *httptest.Server
	mu      sync.Mutex
	files   map[string][]byte
	readLog []string
	reads   atomic.Int32
	failPut atomic.Bool
}

func newHTTPMemoryBackend(t *testing.T) *httpMemoryBackend {
	t.Helper()
	b := &httpMemoryBackend{files: map[string][]byte{}}
	b.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.Query().Get("key")
		b.mu.Lock()
		data, ok := b.files[key]
		if ok {
			b.readLog = append(b.readLog, key)
		}
		b.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		b.reads.Add(1)
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(data)
	}))
	t.Cleanup(b.server.Close)
	return b
}

func (b *httpMemoryBackend) Put(_ context.Context, owner, path string) (referencestorage.OwnedObject, error) {
	if b.failPut.Load() {
		return referencestorage.OwnedObject{}, errors.New("injected thumbnail upload failure")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return referencestorage.OwnedObject{}, err
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	key := owner + "/" + digest
	b.mu.Lock()
	b.files[key] = raw
	b.mu.Unlock()
	return referencestorage.OwnedObject{Key: key, Size: int64(len(raw)), SHA256: digest}, nil
}

func (b *httpMemoryBackend) SignedRead(_ context.Context, _, key string) (string, error) {
	return b.server.URL + "/?key=" + key, nil
}

func (b *httpMemoryBackend) readKeys() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.readLog...)
}

func (b *httpMemoryBackend) file(key string) ([]byte, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	raw, ok := b.files[key]
	return append([]byte(nil), raw...), ok
}

func newThumbnailTestEnv(t *testing.T) (*Store, *httpMemoryBackend, string, *model.Resource) {
	t.Helper()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "media.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })

	tempDir := filepath.Join(t.TempDir(), "priv")
	if err := os.Mkdir(tempDir, 0700); err != nil {
		t.Fatal(err)
	}
	backend := newHTTPMemoryBackend(t)
	store, err := New(db, backend, tempDir)
	if err != nil {
		t.Fatal(err)
	}
	store.client = backend.server.Client()

	// Create a 1200x800 PNG image.
	img := image.NewRGBA(image.Rect(0, 0, 1200, 800))
	for y := 0; y < 800; y++ {
		for x := 0; x < 1200; x++ {
			img.Set(x, y, color.RGBA{R: 40, G: 120, B: 220, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	res, _, err := store.StoreStream(context.Background(), "owner-a", "image", "hero.png", "image/png", int64(pngBuf.Len()), 1200, 800, 0, bytes.NewReader(pngBuf.Bytes()), nil)
	if err != nil {
		t.Fatal(err)
	}
	return store, backend, tempDir, res
}

func readThumbnail(t *testing.T, store *Store, owner, id string) []byte {
	t.Helper()
	_, body, size, mime, err := store.OpenThumbnail(context.Background(), owner, id)
	if err != nil {
		t.Fatalf("OpenThumbnail(%s, %s) failed: %v", owner, id, err)
	}
	defer body.Close()
	raw, err := io.ReadAll(body)
	if err != nil {
		t.Fatalf("read thumbnail body: %v", err)
	}
	if mime != "image/jpeg" || int64(len(raw)) != size || len(raw) == 0 {
		t.Fatalf("unexpected thumbnail mime=%s len=%d size=%d", mime, len(raw), size)
	}
	return raw
}

func storedThumbnailKey(t *testing.T, store *Store, owner, id string) string {
	t.Helper()
	var row record
	if err := store.db.Where("owner = ? AND id = ?", owner, id).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	return row.ThumbnailKey
}

func TestOpenThumbnailScalesImageCachesAndEnforcesOwner(t *testing.T) {
	store, backend, _, res := newThumbnailTestEnv(t)
	ctx := context.Background()

	// Foreign owner must be rejected before touching cache.
	if _, _, _, _, err := store.OpenThumbnail(ctx, "owner-b", res.ID); err == nil {
		t.Fatal("expected foreign owner thumbnail request to fail")
	}

	// First request generates JPEG thumbnail scaled down to max 480px.
	thumbBytes := readThumbnail(t, store, "owner-a", res.ID)
	decoded, err := jpeg.DecodeConfig(bytes.NewReader(thumbBytes))
	if err != nil {
		t.Fatalf("thumbnail not valid jpeg: %v", err)
	}
	if decoded.Width != 480 || decoded.Height != 320 {
		t.Fatalf("expected 480x320 thumbnail, got %dx%d", decoded.Width, decoded.Height)
	}
	if backend.reads.Load() != 1 {
		t.Fatalf("expected 1 backend read, got %d", backend.reads.Load())
	}

	// Generated thumbnail must be uploaded to TOS and recorded in metadata.
	thumbKey := storedThumbnailKey(t, store, "owner-a", res.ID)
	if thumbKey == "" || thumbKey == res.ObjectKey {
		t.Fatalf("expected persisted thumbnail key, got %q", thumbKey)
	}
	stored, ok := backend.file(thumbKey)
	if !ok || !bytes.Equal(stored, thumbBytes) {
		t.Fatal("uploaded thumbnail object does not match served thumbnail")
	}

	// Second request must serve from private disk cache with zero upstream reads.
	readThumbnail(t, store, "owner-a", res.ID)
	if backend.reads.Load() != 1 {
		t.Fatalf("expected cached thumbnail to avoid upstream reads, got %d", backend.reads.Load())
	}

	// Foreign owner still rejected even after cache file exists on disk and a
	// persisted thumbnail key is recorded in metadata.
	if _, _, _, _, err := store.OpenThumbnail(ctx, "owner-b", res.ID); err == nil {
		t.Fatal("expected cached thumbnail to stay isolated from foreign owner")
	}
}

func TestOpenThumbnailReadsPersistedTOSAfterLocalCacheLoss(t *testing.T) {
	store, backend, tempDir, res := newThumbnailTestEnv(t)

	first := readThumbnail(t, store, "owner-a", res.ID)
	thumbKey := storedThumbnailKey(t, store, "owner-a", res.ID)
	if thumbKey == "" {
		t.Fatal("expected thumbnail key to be persisted after generation")
	}

	// Simulate another instance or a container restart: local L1 cache is gone.
	thumbsRoot := filepath.Join(tempDir, "thumbs")
	if err := os.RemoveAll(thumbsRoot); err != nil {
		t.Fatal(err)
	}
	beforeReads := len(backend.readKeys())

	served := readThumbnail(t, store, "owner-a", res.ID)
	if !bytes.Equal(served, first) {
		t.Fatal("persisted TOS thumbnail differs from originally generated thumbnail")
	}
	keys := backend.readKeys()[beforeReads:]
	if len(keys) != 1 || keys[0] != thumbKey {
		t.Fatalf("expected only persisted thumbnail object read, got %v", keys)
	}
	for _, key := range keys {
		if key == res.ObjectKey {
			t.Fatal("original image object must not be read when persisted thumbnail exists")
		}
	}

	// The TOS read must have populated the local L1 cache again.
	cachePath, err := store.thumbnailCachePath("owner-a", res)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := openPrivateRegularFile(cachePath); !ok {
		t.Fatal("expected TOS thumbnail read to repopulate local L1 cache")
	}
	readThumbnail(t, store, "owner-a", res.ID)
	if len(backend.readKeys()) != beforeReads+1 {
		t.Fatalf("expected local L1 cache hit without upstream reads, got %v", backend.readKeys()[beforeReads:])
	}
}

func TestOpenThumbnailRejectsForeignOwnerWithPersistedThumbnail(t *testing.T) {
	store, backend, tempDir, res := newThumbnailTestEnv(t)
	ctx := context.Background()

	_ = readThumbnail(t, store, "owner-a", res.ID)
	if storedThumbnailKey(t, store, "owner-a", res.ID) == "" {
		t.Fatal("expected thumbnail key to be persisted")
	}
	beforeReads := len(backend.readKeys())

	// Present local cache and persisted metadata: foreign owner must still fail.
	if _, _, _, _, err := store.OpenThumbnail(ctx, "owner-b", res.ID); err == nil {
		t.Fatal("expected foreign owner request to fail with cached thumbnail")
	}

	// Without local cache, foreign owner must fail at ownership check and never
	// reach the TOS thumbnail object.
	if err := os.RemoveAll(filepath.Join(tempDir, "thumbs")); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := store.OpenThumbnail(ctx, "owner-b", res.ID); err == nil {
		t.Fatal("expected foreign owner request to fail with persisted TOS thumbnail")
	}
	if got := backend.readKeys(); len(got) != beforeReads {
		t.Fatalf("foreign owner request reached object storage: %v", got[beforeReads:])
	}
}

func TestOpenThumbnailSucceedsWhenThumbnailUploadFails(t *testing.T) {
	store, backend, tempDir, res := newThumbnailTestEnv(t)
	ctx := context.Background()

	backend.failPut.Store(true)
	thumbBytes := readThumbnail(t, store, "owner-a", res.ID)
	if _, err := jpeg.DecodeConfig(bytes.NewReader(thumbBytes)); err != nil {
		t.Fatalf("thumbnail not valid jpeg: %v", err)
	}
	if key := storedThumbnailKey(t, store, "owner-a", res.ID); key != "" {
		t.Fatalf("expected no thumbnail key after failed upload, got %q", key)
	}

	// Recovering after the transient upload failure persists the key once the
	// local cache is regenerated.
	backend.failPut.Store(false)
	if err := os.RemoveAll(filepath.Join(tempDir, "thumbs")); err != nil {
		t.Fatal(err)
	}
	regenerated := readThumbnail(t, store, "owner-a", res.ID)
	if !bytes.Equal(regenerated, thumbBytes) {
		t.Fatal("regenerated thumbnail differs after upload failure")
	}
	thumbKey := storedThumbnailKey(t, store, "owner-a", res.ID)
	if thumbKey == "" {
		t.Fatal("expected thumbnail key after successful retry upload")
	}
	if stored, ok := backend.file(thumbKey); !ok || !bytes.Equal(stored, regenerated) {
		t.Fatal("retried thumbnail object missing or mismatched")
	}
	if _, _, _, _, err := store.OpenThumbnail(ctx, "owner-b", res.ID); err == nil {
		t.Fatal("expected foreign owner failure")
	}
}
