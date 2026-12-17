package creativepreview

import (
	"context"
	"encoding/json"
	"errors"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/legacyimport"
	"infinite-canvas/backend/internal/model"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeLegacySigner struct{ owner string }

func (f fakeLegacySigner) PresignDownloadURL(_ context.Context, owner, id, mode string) (*model.Resource, string, error) {
	if owner != f.owner || id != "media-a" {
		return nil, "", errors.New("missing")
	}
	return &model.Resource{ID: id, UserID: owner}, "https://example.test/private", nil
}
func legacyPayload(t *testing.T, values map[string]string) []byte {
	t.Helper()
	var cells []map[string]any
	for k, v := range values {
		cells = append(cells, map[string]any{"name": k, "type": "text", "value": []byte(v)})
	}
	b, err := json.Marshal(cells)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func TestLegacyRoutesEnforceOwnerAndEscapeContent(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(root, "test.sqlite")})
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
	secret := "fixture-login-secret-2026"
	if err = store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	adminToken, admin, err := store.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.CreateAccount(ctx, admin.ID, "other@example.test", secret); err != nil {
		t.Fatal(err)
	}
	otherToken, otherAccount, err := store.Login(ctx, "other@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&legacyimport.ArchivedRow{}, &legacyimport.MediaMapping{}); err != nil {
		t.Fatal(err)
	}
	rows := []legacyimport.ArchivedRow{
		{Table: "Creation", SourceKey: "work-a", Owner: admin.ID, Digest: "x", Payload: legacyPayload(t, map[string]string{"prompt": "<script>private</script>", "templateId": "ad-skit", "secretField": "internal-only-value", "outputs": `["/api/marketing-studio/media/a.png"]`})},
		{Table: "MediaAsset", SourceKey: "asset-a", Owner: admin.ID, Digest: "x", Payload: legacyPayload(t, map[string]string{"key": "a.png", "displayName": "private.png"})},
	}
	if err = db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&legacyimport.MediaMapping{SourceKey: "a.png", Owner: admin.ID, SHA256: "x", ResourceID: "media-a"}).Error; err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store}
	if err = s.MountLegacy(db, fakeLegacySigner{owner: admin.ID}); err != nil {
		t.Fatal(err)
	}
	request := func(path, token, site string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "http://localhost:8896"+path, nil)
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		}
		if site != "" {
			req.Header.Set("Sec-Fetch-Site", site)
		}
		res := httptest.NewRecorder()
		if !s.serveLegacy(res, req) {
			t.Fatal("route not handled")
		}
		return res
	}
	if r := request("/legacy", "", ""); r.Code != 303 {
		t.Fatalf("anonymous %d", r.Code)
	}
	owner := request("/legacy", adminToken, "")
	if owner.Code != 200 || !strings.Contains(owner.Body.String(), "&lt;script&gt;private&lt;/script&gt;") || strings.Contains(owner.Body.String(), "<script>private") || !strings.Contains(owner.Body.String(), "/legacy/media/media-a") {
		t.Fatal("owner listing missing data or unescaped")
	}
	other := request("/legacy", otherToken, "")
	if other.Code != 200 || strings.Contains(other.Body.String(), "private") || strings.Contains(other.Body.String(), "media-a") {
		t.Fatal("cross-account listing")
	}
	if r := request("/legacy/media/media-a", otherToken, ""); r.Code != 404 {
		t.Fatalf("cross-account media %d", r.Code)
	}
	if r := request("/legacy/media/media-a", adminToken, ""); r.Code != 307 || r.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("owner media %d", r.Code)
	}
	api := func(token, binding, site string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://localhost:8896/api/creative-legacy", nil)
		if token != "" {
			r.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		}
		r.Header.Set("X-Creative-Workspace-Id", binding)
		r.Header.Set("Sec-Fetch-Site", site)
		w := httptest.NewRecorder()
		if !s.serveLegacy(w, r) {
			t.Fatal("API not handled")
		}
		return w
	}
	if r := api("", "", ""); r.Code != 401 {
		t.Fatalf("anonymous API: %d", r.Code)
	}
	if r := api(adminToken, otherAccount.ID, ""); r.Code != 409 {
		t.Fatalf("stale identity API: %d", r.Code)
	}
	if r := api(adminToken, admin.ID, "cross-site"); r.Code != 403 {
		t.Fatalf("cross-site API: %d", r.Code)
	}
	if r := api(otherToken, otherAccount.ID, ""); r.Code != 200 || strings.Contains(r.Body.String(), "private") || strings.Contains(r.Body.String(), "media-a") {
		t.Fatal("foreign legacy API leaked")
	}
	r := api(adminToken, admin.ID, "")
	var envelope struct {
		Data struct {
			Works    []legacyWork `json:"works"`
			Media    []legacyLink `json:"media"`
			Canvases int          `json:"canvases"`
		} `json:"data"`
	}
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &envelope) != nil || len(envelope.Data.Works) != 1 || len(envelope.Data.Media) != 1 || len(envelope.Data.Works[0].Files) != 1 || envelope.Data.Works[0].Files[0].ID != "media-a" {
		t.Fatalf("invalid projection %d %s", r.Code, r.Body)
	}
	if strings.Contains(r.Body.String(), "internal-only-value") || strings.Contains(r.Body.String(), "a.png") || strings.Contains(r.Body.String(), "example.test/private") || strings.Contains(r.Body.String(), "payload") {
		t.Fatal("legacy projection exposed unselected fields or storage links")
	}
	if r := request("/legacy", adminToken, "cross-site"); r.Code != 403 {
		t.Fatalf("cross-site %d", r.Code)
	}
}
