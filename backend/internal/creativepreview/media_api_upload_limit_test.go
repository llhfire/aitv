package creativepreview

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/model"
)

func TestMaxConcurrentUploadsConfig(t *testing.T) {
	old, had := os.LookupEnv("CREATIVE_MAX_CONCURRENT_UPLOADS")
	t.Cleanup(func() {
		if had {
			_ = os.Setenv("CREATIVE_MAX_CONCURRENT_UPLOADS", old)
		} else {
			_ = os.Unsetenv("CREATIVE_MAX_CONCURRENT_UPLOADS")
		}
	})
	cases := []struct {
		value   string
		present bool
		want    int
	}{
		{"", false, 4},
		{"1", true, 1},
		{"4", true, 4},
		{"16", true, 16},
		{"8", true, 8},
		{" 6 ", true, 6},
		{"0", true, 4},
		{"17", true, 4},
		{"-1", true, 4},
		{"abc", true, 4},
		{"", true, 4},
		{"4.5", true, 4},
	}
	for _, tc := range cases {
		if tc.present {
			if err := os.Setenv("CREATIVE_MAX_CONCURRENT_UPLOADS", tc.value); err != nil {
				t.Fatal(err)
			}
		} else if err := os.Unsetenv("CREATIVE_MAX_CONCURRENT_UPLOADS"); err != nil {
			t.Fatal(err)
		}
		if got := maxConcurrentUploads(); got != tc.want {
			t.Errorf("value=%q present=%v: got %d want %d", tc.value, tc.present, got, tc.want)
		}
	}
}

type blockingMedia struct {
	fakeMedia
	started chan struct{}
	release chan struct{}
}

func (b *blockingMedia) StoreStream(ctx context.Context, owner, kind, name, mime string, size int64, w, h int, d int64, body io.Reader, key *string) (*model.Resource, bool, error) {
	select {
	case b.started <- struct{}{}:
	default:
	}
	<-b.release
	return b.fakeMedia.StoreStream(ctx, owner, kind, name, mime, size, w, h, d, body, key)
}

func TestMediaUploadConcurrencyHonorsConfiguredLimit(t *testing.T) {
	t.Setenv("CREATIVE_MAX_CONCURRENT_UPLOADS", "1")
	oldLimiter := activeMediaUploads
	activeMediaUploads = make(chan struct{}, maxConcurrentUploads())
	t.Cleanup(func() { activeMediaUploads = oldLimiter })

	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "accounts.db")})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	store := creativestudio.NewStore(db)
	if err = store.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	secret := "upload-limit-fixture"
	if err = store.BootstrapAdmin(ctx, "a@example.test", secret); err != nil {
		t.Fatal(err)
	}
	token, account, err := store.Login(ctx, "a@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	media := &blockingMedia{fakeMedia: fakeMedia{owner: account.ID}, started: make(chan struct{}, 1), release: make(chan struct{})}
	s := &Server{store: store, host: "localhost:8897", origin: "http://localhost:8897", legacy: &legacyCatalog{signer: media}}

	var payload bytes.Buffer
	form := multipart.NewWriter(&payload)
	_ = form.WriteField("kind", "image")
	part, _ := form.CreateFormFile("file", "image.png")
	_, _ = part.Write([]byte("\x89PNG\r\n\x1a\nfixture"))
	_ = form.Close()
	ctype := form.FormDataContentType()

	upload := func(body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "http://localhost:8897/api/resources", bytes.NewReader(body))
		req.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		req.Header.Set("X-Creative-Workspace-Id", account.ID)
		req.Header.Set("Origin", "http://localhost:8897")
		req.Header.Set("Content-Type", ctype)
		out := httptest.NewRecorder()
		if !s.ServeMediaAPI(out, req) {
			t.Fatal("unhandled")
		}
		return out
	}

	firstDone := make(chan *httptest.ResponseRecorder, 1)
	go func() { firstDone <- upload(payload.Bytes()) }()
	select {
	case <-media.started:
	case <-time.After(5 * time.Second):
		t.Fatal("first upload did not reach storage")
	}
	second := upload(payload.Bytes())
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second concurrent upload = %d, want 429: %s", second.Code, second.Body)
	}
	close(media.release)
	first := <-firstDone
	if first.Code != http.StatusOK {
		t.Fatalf("first upload = %d: %s", first.Code, first.Body)
	}
	if media.calls != 1 {
		t.Fatalf("storage calls = %s, want 1", strconv.Itoa(media.calls))
	}
}
