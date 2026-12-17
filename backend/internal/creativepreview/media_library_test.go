package creativepreview

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/model"
)

type libraryStore struct {
	fakeMedia
	rows       []model.Resource
	wrongOwner bool
}

func (f *libraryStore) ListResources(_ context.Context, owner string, _ int) ([]model.Resource, error) {
	var out []model.Resource
	for _, r := range f.rows {
		if r.UserID == owner || f.wrongOwner {
			out = append(out, r)
		}
	}
	return out, nil
}
func (f *libraryStore) LookupResource(_ context.Context, owner, id string) (*model.Resource, error) {
	for _, r := range f.rows {
		if r.ID == id && r.UserID == owner {
			copy := r
			return &copy, nil
		}
	}
	return nil, context.Canceled
}
func TestMediaLibraryScopesAndSafelyRendersContent(t *testing.T) {
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "accounts.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	raw.SetMaxOpenConns(1)
	defer raw.Close()
	store := creativestudio.NewStore(db)
	if err = store.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	secret := "library-fixture-secret-01"
	if err = store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	adminToken, admin, err := store.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.CreateAccount(ctx, admin.ID, "user@example.test", secret); err != nil {
		t.Fatal(err)
	}
	userToken, user, err := store.Login(ctx, "user@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	resources := &libraryStore{rows: []model.Resource{{ID: "image-a", UserID: admin.ID, MimeType: "image/png"}, {ID: "video-a", UserID: admin.ID, MimeType: "video/mp4"}, {ID: "audio-a", UserID: admin.ID, MimeType: "audio/mpeg"}, {ID: "svg-a", UserID: admin.ID, MimeType: "image/svg+xml"}, {ID: "private-b", UserID: user.ID, MimeType: "image/jpeg"}}}
	if err = db.Exec(`CREATE TABLE creative_media_tags (owner TEXT NOT NULL, resource_id TEXT NOT NULL, tag TEXT NOT NULL, PRIMARY KEY(owner, resource_id, tag))`).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(`CREATE TABLE creative_media_versions (owner TEXT NOT NULL, root_id TEXT NOT NULL, resource_id TEXT NOT NULL, sequence INTEGER NOT NULL, created_at DATETIME NOT NULL, PRIMARY KEY(owner, root_id, sequence), UNIQUE(owner, resource_id))`).Error; err != nil {
		t.Fatal(err)
	}
	server := &Server{store: store, host: "localhost:8899", origin: "http://localhost:8899", legacy: &legacyCatalog{db: db, signer: resources}}
	request := func(token, site string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "http://localhost:8899/materials", nil)
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		}
		if site != "" {
			req.Header.Set("Sec-Fetch-Site", site)
		}
		res := httptest.NewRecorder()
		if !server.ServeMediaLibrary(res, req) {
			t.Fatal("unhandled")
		}
		return res
	}
	if r := request("", ""); r.Code != 303 {
		t.Fatalf("anonymous %d", r.Code)
	}
	r := request(adminToken, "")
	body := r.Body.String()
	if r.Code != 200 || !strings.Contains(body, `<img src="/api/resources/image-a/file"`) || !strings.Contains(body, `<video controls`) || !strings.Contains(body, `<audio controls`) {
		t.Fatalf("preview not rendered: %d", r.Code)
	}
	if strings.Contains(body, "private-b") || strings.Contains(body, `<img src="/api/resources/svg-a/file"`) || strings.Contains(body, "X-Amz-") {
		t.Fatal("foreign or unsafe media shown")
	}
	if r := request(userToken, ""); r.Code != 200 || strings.Contains(r.Body.String(), "image-a") || !strings.Contains(r.Body.String(), "private-b") {
		t.Fatal("cross-account list")
	}
	if r := request(adminToken, "cross-site"); r.Code != 403 {
		t.Fatal("cross-site request accepted")
	}
	post := func(token, owner, resource, tag, csrf, origin string) *httptest.ResponseRecorder {
		values := url.Values{"owner": {owner}, "resource": {resource}, "tag": {tag}, "action": {"add"}, "csrf": {csrf}}
		req := httptest.NewRequest("POST", "http://localhost:8899/materials/tags", strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", origin)
		req.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		res := httptest.NewRecorder()
		server.ServeMediaLibrary(res, req)
		return res
	}
	csrfReq := httptest.NewRequest("GET", "http://localhost:8899/materials", nil)
	csrfReq.AddCookie(&http.Cookie{Name: "creative_session", Value: adminToken})
	csrf := mediaTagCSRF(csrfReq, admin.ID)
	if res := post(adminToken, admin.ID, "image-a", "<测试>", csrf, "http://localhost:8899"); res.Code != 303 {
		t.Fatalf("tag add: %d", res.Code)
	}
	if res := request(adminToken, ""); !strings.Contains(res.Body.String(), "&lt;测试&gt;") {
		t.Fatal("tag escaped or missing")
	}
	if res := request(userToken, ""); strings.Contains(res.Body.String(), "测试") {
		t.Fatal("foreign tag visible")
	}
	if res := post(userToken, user.ID, "image-a", "x", csrf, "http://localhost:8899"); res.Code != 409 {
		t.Fatal("cross session csrf accepted")
	}
	if res := post(adminToken, admin.ID, "private-b", "x", csrf, "http://localhost:8899"); res.Code != 404 {
		t.Fatal("foreign resource tagged")
	}
	if res := post(adminToken, admin.ID, "image-a", "x", csrf, "http://evil.test"); res.Code != 403 {
		t.Fatal("cross origin tagged")
	}
	values := url.Values{"owner": {admin.ID}, "resource": {"image-a"}, "tag": {"<测试>"}, "action": {"remove"}, "csrf": {csrf}}
	del := httptest.NewRequest("POST", "http://localhost:8899/materials/tags", strings.NewReader(values.Encode()))
	del.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	del.Header.Set("Origin", "http://localhost:8899")
	del.AddCookie(&http.Cookie{Name: "creative_session", Value: adminToken})
	delResult := httptest.NewRecorder()
	server.ServeMediaLibrary(delResult, del)
	if delResult.Code != 303 || !strings.Contains(request(adminToken, "").Body.String(), "/api/resources/image-a/file") {
		t.Fatal("tag removal affected resource")
	}
	resources.rows = append(resources.rows, model.Resource{ID: "image-next", UserID: admin.ID, MimeType: "image/png"})
	versionPost := func(token, owner, root, next, formCSRF string) *httptest.ResponseRecorder {
		form := url.Values{"owner": {owner}, "resource": {next}, "csrf": {formCSRF}}
		r := httptest.NewRequest("POST", "http://localhost:8899/materials/versions/"+root, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", "http://localhost:8899")
		r.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		w := httptest.NewRecorder()
		server.ServeMediaLibrary(w, r)
		return w
	}
	responses := make(chan int, 6)
	for i := 0; i < 6; i++ {
		go func() { responses <- versionPost(adminToken, admin.ID, "image-a", "image-next", csrf).Code }()
	}
	for i := 0; i < 6; i++ {
		if status := <-responses; status != 303 {
			t.Fatalf("concurrent versions: %d", status)
		}
	}
	var versions int64
	if err := db.Model(&mediaVersion{}).Where("owner=?", admin.ID).Count(&versions).Error; err != nil || versions != 2 {
		t.Fatal("duplicate version association")
	}
	if res := versionPost(adminToken, admin.ID, "image-a", "private-b", csrf); res.Code != 404 {
		t.Fatal("foreign version accepted")
	}
	if res := versionPost(userToken, user.ID, "image-a", "private-b", csrf); res.Code != 404 {
		t.Fatal("foreign root visible")
	}
	readVersion := func(token, binding, id string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://localhost:8899/api/materials/lineage/"+id, nil)
		r.Header.Set("X-Creative-Workspace-Id", binding)
		r.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		w := httptest.NewRecorder()
		server.ServeMediaLibrary(w, r)
		return w
	}
	if res := readVersion(adminToken, admin.ID, "image-a"); res.Code != 200 || !strings.Contains(res.Body.String(), "image-next") {
		t.Fatal("version API missing owned version")
	}
	if res := readVersion(userToken, user.ID, "image-a"); res.Code != 404 {
		t.Fatal("foreign version API exposed")
	}
	if res := readVersion(adminToken, user.ID, "image-a"); res.Code != 409 {
		t.Fatal("stale version API session accepted")
	}
	api := func(method, path, token, binding, origin, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://localhost:8899"+path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		r.Header.Set("X-Creative-Workspace-Id", binding)
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.ServeMediaLibrary(w, r)
		return w
	}
	tagsPath := "/api/materials/tags/image-a"
	if res := api("POST", tagsPath, adminToken, admin.ID, "http://evil.test", `{"action":"add","tag":"运营"}`); res.Code != 403 {
		t.Fatalf("foreign origin tag: %d", res.Code)
	}
	if res := api("POST", tagsPath, adminToken, user.ID, "http://localhost:8899", `{"action":"add","tag":"运营"}`); res.Code != 409 {
		t.Fatalf("stale tag binding: %d", res.Code)
	}
	if res := api("POST", tagsPath, userToken, user.ID, "http://localhost:8899", `{"action":"add","tag":"运营"}`); res.Code != 404 {
		t.Fatalf("foreign tagged: %d", res.Code)
	}
	if res := api("POST", tagsPath, adminToken, admin.ID, "http://localhost:8899", `{"action":"add","tag":"运营"}`); res.Code != 200 {
		t.Fatalf("tag create: %d %s", res.Code, res.Body)
	}
	if res := api("GET", tagsPath, adminToken, admin.ID, "", ""); res.Code != 200 || !strings.Contains(res.Body.String(), `"运营"`) {
		t.Fatalf("tag read: %d %s", res.Code, res.Body)
	}
	if res := api("GET", tagsPath, userToken, user.ID, "", ""); res.Code != 404 {
		t.Fatalf("foreign tags read: %d", res.Code)
	}
	if res := api("POST", tagsPath, adminToken, admin.ID, "http://localhost:8899", `{"action":"remove","tag":"运营"}`); res.Code != 200 {
		t.Fatalf("tag remove: %d", res.Code)
	}
	versionPath := "/api/materials/lineage/image-a"
	if res := api("POST", versionPath, adminToken, admin.ID, "http://evil.test", `{"resourceId":"image-next"}`); res.Code != 403 {
		t.Fatalf("foreign origin version: %d", res.Code)
	}
	if res := api("POST", versionPath, adminToken, user.ID, "http://localhost:8899", `{"resourceId":"image-next"}`); res.Code != 409 {
		t.Fatalf("stale version binding: %d", res.Code)
	}
	if res := api("POST", versionPath, adminToken, admin.ID, "http://localhost:8899", `{"resourceId":"private-b"}`); res.Code != 404 {
		t.Fatalf("foreign version: %d", res.Code)
	}
	if res := api("POST", versionPath, adminToken, admin.ID, "http://localhost:8899", `{"resourceId":"video-a"}`); res.Code != 400 {
		t.Fatalf("different media type: %d", res.Code)
	}
	if res := api("POST", versionPath, adminToken, admin.ID, "http://localhost:8899", `{"resourceId":"image-next"}`); res.Code != 200 {
		t.Fatalf("idempotent version: %d %s", res.Code, res.Body)
	}
	if err := db.Model(&mediaVersion{}).Where("owner=?", admin.ID).Count(&versions).Error; err != nil || versions != 2 {
		t.Fatal("version history modified unexpectedly")
	}
	resources.rows = append(resources.rows, model.Resource{ID: "image-b", UserID: admin.ID, MimeType: "image/png"}, model.Resource{ID: "image-c", UserID: admin.ID, MimeType: "image/png"})
	if res := api("POST", "/api/materials/lineage/image-b", adminToken, admin.ID, "http://localhost:8899", `{"resourceId":"image-c"}`); res.Code != 200 {
		t.Fatalf("second version group: %d", res.Code)
	}
	if res := api("POST", versionPath, adminToken, admin.ID, "http://localhost:8899", `{"resourceId":"image-c"}`); res.Code != 409 {
		t.Fatalf("existing group merged: %d", res.Code)
	}
	if err := db.Model(&mediaVersion{}).Where("owner=?", admin.ID).Count(&versions).Error; err != nil || versions != 4 {
		t.Fatal("conflict changed version history")
	}
	for i := 0; i < 70; i++ {
		resources.rows = append(resources.rows, model.Resource{ID: fmt.Sprintf("page-item-%02d", i), UserID: admin.ID, MimeType: "image/png"})
	}
	first := request(adminToken, "")
	if !strings.Contains(first.Body.String(), `href="/materials?page=2"`) || strings.Contains(first.Body.String(), "page-item-69") {
		t.Fatal("first page incorrect")
	}
	secondRequest := httptest.NewRequest("GET", "http://localhost:8899/materials?page=2", nil)
	secondRequest.AddCookie(&http.Cookie{Name: "creative_session", Value: adminToken})
	second := httptest.NewRecorder()
	server.ServeMediaLibrary(second, secondRequest)
	if second.Code != 200 || !strings.Contains(second.Body.String(), "page-item-69") || !strings.Contains(second.Body.String(), `href="/materials?page=1"`) || strings.Contains(second.Body.String(), "private-b") {
		t.Fatal("second page or account isolation incorrect")
	}
	resources.wrongOwner = true
	if r := request(adminToken, ""); r.Code != 500 {
		t.Fatal("wrong owner returned by store accepted")
	}
}
