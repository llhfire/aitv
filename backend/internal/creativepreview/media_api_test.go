package creativepreview

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/model"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeMedia struct {
	owner string
	data  []byte
	calls int
}

type pagedFakeMedia struct{ fakeMedia }

func (f *pagedFakeMedia) ListResourcesPage(_ context.Context, owner string, limit, offset int) ([]model.Resource, error) {
	if owner != f.owner || offset >= 61 {
		return []model.Resource{}, nil
	}
	rows := make([]model.Resource, 0, limit)
	for i := offset; i < 61 && len(rows) < limit; i++ {
		rows = append(rows, model.Resource{ID: fmt.Sprintf("res-%d", i), UserID: owner})
	}
	return rows, nil
}

func (f *fakeMedia) PresignDownloadURL(context.Context, string, string, string) (*model.Resource, string, error) {
	return nil, "", nil
}
func (f *fakeMedia) ListResources(_ context.Context, owner string, _ int) ([]model.Resource, error) {
	if owner != f.owner {
		return []model.Resource{}, nil
	}
	return []model.Resource{{ID: "res-a", UserID: owner}}, nil
}
func (f *fakeMedia) LookupResource(_ context.Context, owner, id string) (*model.Resource, error) {
	if owner != f.owner || id != "res-a" {
		return nil, fmt.Errorf("missing")
	}
	return &model.Resource{ID: id, UserID: owner}, nil
}
func (f *fakeMedia) StoreStream(_ context.Context, owner, kind, name, mime string, size int64, w, h int, d int64, body io.Reader, key *string) (*model.Resource, bool, error) {
	f.calls++
	f.owner = owner
	f.data, _ = io.ReadAll(body)
	return &model.Resource{ID: "res-a", UserID: owner, MimeType: mime, Size: size}, true, nil
}
func (f *fakeMedia) OpenRange(_ context.Context, owner, id, r string) (*model.Resource, io.ReadCloser, int, int64, string, error) {
	if owner != f.owner || id != "res-a" {
		return nil, nil, 0, 0, "", fmt.Errorf("missing")
	}
	return &model.Resource{ID: id, UserID: owner, MimeType: "image/png"}, io.NopCloser(bytes.NewReader(f.data)), 200, int64(len(f.data)), "", nil
}
func (f *fakeMedia) OpenThumbnail(_ context.Context, owner, id string) (*model.Resource, io.ReadCloser, int64, string, error) {
	if owner != f.owner || id != "res-a" {
		return nil, nil, 0, "", fmt.Errorf("missing")
	}
	thumb := []byte("\xff\xd8\xffthumb")
	return &model.Resource{ID: id, UserID: owner, MimeType: "image/png"}, io.NopCloser(bytes.NewReader(thumb)), int64(len(thumb)), "image/jpeg", nil
}
func TestMediaAPIIsolationAndOrigin(t *testing.T) {
	db, e := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "accounts.db")})
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := db.DB()
	defer raw.Close()
	store := creativestudio.NewStore(db)
	if e = store.Migrate(); e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	secret := "example-login-2026"
	if e = store.BootstrapAdmin(ctx, "a@example.test", secret); e != nil {
		t.Fatal(e)
	}
	at, a, e := store.Login(ctx, "a@example.test", secret, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.CreateAccount(ctx, a.ID, "b@example.test", secret); e != nil {
		t.Fatal(e)
	}
	bt, b, e := store.Login(ctx, "b@example.test", secret, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	f := &pagedFakeMedia{}
	s := &Server{store: store, host: "localhost:8897", origin: "http://localhost:8897", legacy: &legacyCatalog{signer: f}}
	request := func(method, path, token, identity, origin string, body io.Reader, ctype string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://localhost:8897"+path, body)
		req.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		req.Header.Set("X-Creative-Workspace-Id", identity)
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", ctype)
		out := httptest.NewRecorder()
		if !s.ServeMediaAPI(out, req) {
			t.Fatal("unhandled")
		}
		return out
	}
	var data bytes.Buffer
	form := multipart.NewWriter(&data)
	_ = form.WriteField("kind", "image")
	part, _ := form.CreateFormFile("file", "image.png")
	part.Write([]byte("\x89PNG\r\n\x1a\nfixture"))
	form.Close()
	payload := data.Bytes()
	ctype := form.FormDataContentType()
	if r := request("POST", "/api/resources", at, a.ID, "http://evil.test", bytes.NewReader(payload), ctype); r.Code != 403 || f.calls != 0 {
		t.Fatal("cross-origin upload allowed")
	}
	if r := request("POST", "/api/resources", at, b.ID, "http://localhost:8897", bytes.NewReader(payload), ctype); r.Code != 409 || f.calls != 0 {
		t.Fatal("stale workspace allowed")
	}
	if r := request("POST", "/api/resources", at, a.ID, "http://localhost:8897", bytes.NewReader(payload), ctype); r.Code != 200 || f.calls != 1 {
		t.Fatalf("upload %d %s", r.Code, r.Body)
	}
	if r := request("GET", "/api/resources/res-a/file", bt, b.ID, "", nil, ""); r.Code != 404 {
		t.Fatal("foreign file exposed")
	}
	if r := request("GET", "/api/resources/res-a/file", at, a.ID, "", nil, ""); r.Code != 200 || !bytes.Equal(r.Body.Bytes(), f.data) || r.Header().Get("Content-Disposition") != "" {
		t.Fatal("owner file missing")
	}
	if r := request("GET", "/api/resources/res-a/file?download=1", at, a.ID, "", nil, ""); r.Code != 200 || r.Header().Get("Content-Disposition") != "attachment" {
		t.Fatalf("download disposition missing: %d %q", r.Code, r.Header().Get("Content-Disposition"))
	}
	if r := request("GET", "/api/resources/res-a/thumbnail", bt, b.ID, "", nil, ""); r.Code != 404 {
		t.Fatal("foreign thumbnail exposed")
	}
	if r := request("GET", "/api/resources/res-a/thumbnail", at, a.ID, "", nil, ""); r.Code != 200 || r.Header().Get("Content-Type") != "image/jpeg" || !bytes.Equal(r.Body.Bytes(), []byte("\xff\xd8\xffthumb")) {
		t.Fatalf("owner thumbnail invalid: %d %s", r.Code, r.Header().Get("Content-Type"))
	}
	if r := request("GET", "/api/resources", bt, b.ID, "", nil, ""); r.Code != 200 || strings.Contains(r.Body.String(), "res-a") {
		t.Fatal("foreign list exposed")
	}
	if r := request("GET", "/api/resources?page=1", at, a.ID, "", nil, ""); r.Code != 200 || !strings.Contains(r.Body.String(), `"hasNext":true`) || strings.Contains(r.Body.String(), `"res-60"`) {
		t.Fatalf("first page: %d %s", r.Code, r.Body)
	}
	if r := request("GET", "/api/resources?page=2", at, a.ID, "", nil, ""); r.Code != 200 || !strings.Contains(r.Body.String(), `"res-60"`) || !strings.Contains(r.Body.String(), `"hasNext":false`) {
		t.Fatalf("second page: %d %s", r.Code, r.Body)
	}
	if r := request("GET", "/api/resources?page=1", bt, b.ID, "", nil, ""); r.Code != 200 || strings.Contains(r.Body.String(), `"res-0"`) {
		t.Fatal("foreign paged resources exposed")
	}
	if r := request("GET", "/api/resources?page=0", at, a.ID, "", nil, ""); r.Code != 400 {
		t.Fatal("invalid page accepted")
	}
	if r := request("GET", "/api/resources/res-a", at, a.ID, "", nil, ""); r.Code != 200 || !json.Valid(r.Body.Bytes()) {
		t.Fatal("owner metadata missing")
	}
	var audio bytes.Buffer
	af := multipart.NewWriter(&audio)
	_ = af.WriteField("kind", "audio")
	h := textproto.MIMEHeader{"Content-Disposition": {`form-data; name="file"; filename="audio.m4a"`}, "Content-Type": {"audio/mp4"}}
	ap, _ := af.CreatePart(h)
	_, _ = ap.Write([]byte("\x00\x00\x00\x18ftypM4A \x00\x00\x00\x00isom"))
	_ = af.Close()
	if r := request("POST", "/api/resources", at, a.ID, "http://localhost:8897", &audio, af.FormDataContentType()); r.Code != 200 {
		t.Fatalf("audio/mp4 upload: %d", r.Code)
	}
}
