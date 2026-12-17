package creativepreview

import (
	"context"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestModelAdminRequiresAdminOriginAndCSRF(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(root, "accounts.sqlite")})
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
	token, admin, err := store.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.CreateAccount(ctx, admin.ID, "user@example.test", secret); err != nil {
		t.Fatal(err)
	}
	user, _, err := store.Login(ctx, "user@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store, host: "localhost:8896", origin: "http://localhost:8896", modelKeyDir: filepath.Join(root, "keys")}
	csrf := strings.Repeat("a", 64)
	request := func(method, path, auth, origin string, values url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://localhost:8896"+path, strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if auth != "" {
			req.AddCookie(&http.Cookie{Name: "creative_session", Value: auth})
		}
		req.AddCookie(&http.Cookie{Name: "creative_preview_csrf", Value: csrf})
		rec := httptest.NewRecorder()
		if !s.serveModelAdmin(rec, req) {
			t.Fatal("not handled")
		}
		return rec
	}
	if r := request("GET", "/admin/models", user, "", nil); r.Code != 403 {
		t.Fatal("user saw admin models")
	}
	if r := request("GET", "/admin/models", token, "", nil); r.Code != 200 || !strings.Contains(r.Body.String(), "视频生成") || !strings.Contains(r.Body.String(), "语音转写") {
		t.Fatal("admin view unavailable")
	}
	form := url.Values{"csrf": {csrf}, "stage": {"video_generate"}, "model": {"doubao-seedance-2-5-flash"}, "endpoint": {"https://api.example.test/v1"}, "key": {"fixture-api-token-value"}}
	if r := request("POST", "/admin/models/save", token, "http://evil.example", form); r.Code != 403 {
		t.Fatal("foreign origin accepted")
	}
	bad := url.Values{}
	for k, v := range form {
		bad[k] = v
	}
	bad.Set("csrf", strings.Repeat("b", 64))
	if r := request("POST", "/admin/models/save", token, "http://localhost:8896", bad); r.Code != 303 || !strings.Contains(r.Header().Get("Location"), "expired") {
		t.Fatal("bad csrf accepted")
	}
	if r := request("POST", "/admin/models/save", token, "http://localhost:8896", form); r.Code != 303 || !strings.Contains(r.Header().Get("Location"), "saved") {
		t.Fatal("save failed")
	}
	if r := request("GET", "/admin/models", token, "", nil); strings.Contains(r.Body.String(), "fixture-api-token-value") {
		t.Fatal("key exposed")
	}
	price := url.Values{"csrf": {csrf}, "stage": {"local_compose"}, "amount": {"0"}}
	if r := request("POST", "/admin/models/price", user, "http://localhost:8896", price); r.Code != 403 {
		t.Fatal("user set price")
	}
	if r := request("POST", "/admin/models/price", token, "http://localhost:8896", price); r.Code != 303 || !strings.Contains(r.Header().Get("Location"), "priced") {
		t.Fatal("price save failed")
	}
	if n, err := store.StagePrice(ctx, "local_compose"); err != nil || n != 0 {
		t.Fatal("explicit zero price not saved")
	}
	// Behind a TLS terminator, only the configured external origin is trusted;
	// incoming HTTP or forwarded headers must not determine the security policy.
	s.origin = "https://studio.example.test"
	if r := request("POST", "/admin/models/price", token, "http://studio.example.test", price); r.Code != http.StatusForbidden {
		t.Fatal("insecure origin accepted for HTTPS deployment")
	}
	if r := request("POST", "/admin/models/price", token, "https://studio.example.test", price); r.Code != http.StatusSeeOther || !strings.Contains(r.Header().Get("Location"), "priced") {
		t.Fatal("configured HTTPS origin rejected")
	}
	secureReq := httptest.NewRequest("GET", "https://studio.example.test/admin/models", nil)
	secureReq.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
	secureRes := httptest.NewRecorder()
	s.serveModelAdmin(secureRes, secureReq)
	secure := false
	for _, cookie := range secureRes.Result().Cookies() {
		if cookie.Name == "creative_preview_csrf" {
			secure = cookie.Secure && cookie.HttpOnly && cookie.SameSite == http.SameSiteStrictMode
		}
	}
	if !secure {
		t.Fatal("HTTPS CSRF cookie lacks secure attributes")
	}
	s.origin = "http://localhost:8896"
	api := func(method, path, session, binding, origin, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://localhost:8896/api/creative-operations/"+path, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: "creative_session", Value: session})
		req.Header.Set("X-Creative-Workspace-Id", binding)
		req.Header.Set("Origin", origin)
		res := httptest.NewRecorder()
		if !s.serveOperationsAPI(res, req) {
			t.Fatal("unhandled operations api")
		}
		return res
	}
	if r := api("GET", "models", user, admin.ID, "", ""); r.Code != 403 {
		t.Fatal("user read model api")
	}
	if r := api("GET", "models", token, "wrong-workspace", "", ""); r.Code != 409 {
		t.Fatal("stale workspace read model api")
	}
	if r := api("GET", "models", token, admin.ID, "", ""); r.Code != 200 || strings.Contains(r.Body.String(), "fixture-api-token-value") || !strings.Contains(r.Body.String(), "video_generate") {
		t.Fatal("model api missing or exposed key")
	}
	if r := api("POST", "models/price", token, admin.ID, "http://evil.example", `{"stage":"local_compose","amount":4}`); r.Code != 403 {
		t.Fatal("foreign origin changed price")
	}
	if r := api("POST", "models/price", token, admin.ID, "http://localhost:8896", `{"stage":"local_compose","amount":4}`); r.Code != 200 {
		t.Fatalf("price api failed: %d %s", r.Code, r.Body)
	}
	if n, err := store.StagePrice(ctx, "local_compose"); err != nil || n != 4 {
		t.Fatal("price api did not save")
	}
}

func TestModelAdminExternalConfigSavesEncryptedKeyWithoutEcho(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(root, "accounts.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	ctx := context.Background()
	store := creativestudio.NewStore(db)
	if err = store.Migrate(); err != nil {
		t.Fatal(err)
	}
	if err = store.BootstrapAdmin(ctx, "admin@example.test", "canvas-task-fixture-pass-2026"); err != nil {
		t.Fatal(err)
	}
	token, admin, err := store.Login(ctx, "admin@example.test", "canvas-task-fixture-pass-2026", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.CreateAccount(ctx, admin.ID, "user@example.test", "{{SECRET_k3fxqj7m}}"); err != nil {
		t.Fatal(err)
	}
	user, _, err := store.Login(ctx, "user@example.test", "{{SECRET_k3fxqj7m}}", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TIKHUB_TOKEN", "")
	t.Setenv("JUSTONE_TOKEN", "")
	s := &Server{store: store, host: "localhost:8896", origin: "http://localhost:8896", modelKeyDir: filepath.Join(root, "keys")}
	csrf := strings.Repeat("c", 64)
	request := func(method, path, auth, origin string, values url.Values) *httptest.ResponseRecorder {
		body := ""
		if values != nil {
			body = values.Encode()
		}
		req := httptest.NewRequest(method, "http://localhost:8896"+path, strings.NewReader(body))
		if values != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if auth != "" {
			req.AddCookie(&http.Cookie{Name: "creative_session", Value: auth})
		}
		req.AddCookie(&http.Cookie{Name: "creative_preview_csrf", Value: csrf})
		rec := httptest.NewRecorder()
		if !s.serveModelAdmin(rec, req) {
			t.Fatal("not handled")
		}
		return rec
	}
	page := request("GET", "/admin/models", token, "", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "外部数据接口配置（带货选品）") ||
		!strings.Contains(page.Body.String(), "TikHub") || !strings.Contains(page.Body.String(), "JustOneAPI") ||
		!strings.Contains(page.Body.String(), "未配置") {
		t.Fatalf("external panel missing: %d %s", page.Code, page.Body)
	}
	const tikhubSecret = "tikhub-admin-secret-value"
	form := url.Values{"csrf": {csrf}, "provider": {"tikhub"}, "endpoint": {"https://api.example.test"}, "key": {tikhubSecret}}
	if r := request("POST", "/admin/models/external", user, "http://localhost:8896", form); r.Code != http.StatusForbidden {
		t.Fatal("non-admin saved external config")
	}
	if r := request("POST", "/admin/models/external", token, "http://evil.example", form); r.Code != http.StatusForbidden {
		t.Fatal("foreign origin saved external config")
	}
	badCSRF := url.Values{}
	for key, values := range form {
		badCSRF[key] = append([]string(nil), values...)
	}
	badCSRF.Set("csrf", strings.Repeat("d", 64))
	if r := request("POST", "/admin/models/external", token, "http://localhost:8896", badCSRF); r.Code != http.StatusSeeOther || !strings.Contains(r.Header().Get("Location"), "expired") {
		t.Fatal("bad csrf accepted for external config")
	}
	if r := request("POST", "/admin/models/external", token, "http://localhost:8896", url.Values{"csrf": {csrf}, "provider": {"tikhub"}, "endpoint": {""}, "key": {""}}); r.Code != http.StatusSeeOther || !strings.Contains(r.Header().Get("Location"), "external-failed") {
		t.Fatal("missing initial key accepted")
	}
	if r := request("POST", "/admin/models/external", token, "http://localhost:8896", url.Values{"csrf": {csrf}, "provider": {"unknown"}, "endpoint": {""}, "key": {"some-key"}}); r.Code != http.StatusSeeOther || !strings.Contains(r.Header().Get("Location"), "external-failed") {
		t.Fatal("unknown provider accepted")
	}
	if r := request("POST", "/admin/models/external", token, "http://localhost:8896", form); r.Code != http.StatusSeeOther || !strings.Contains(r.Header().Get("Location"), "external-saved") {
		t.Fatalf("external save failed: %d %s", r.Code, r.Body)
	}
	page = request("GET", "/admin/models", token, "", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "已配置（数据库）") || !strings.Contains(page.Body.String(), "https://api.example.test") {
		t.Fatalf("external saved state missing: %s", page.Body)
	}
	if strings.Contains(page.Body.String(), tikhubSecret) {
		t.Fatal("external secret echoed in admin page")
	}
	resolved, err := store.ResolveExternalConfig(ctx, s.modelKeyDir, "tikhub")
	if err != nil || resolved.Token != tikhubSecret || resolved.Endpoint != "https://api.example.test" {
		t.Fatalf("external config not persisted: %#v %v", resolved, err)
	}
	t.Setenv("JUSTONE_TOKEN", "justone-env-secret-value")
	page = request("GET", "/admin/models", token, "", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "已配置（环境变量）") {
		t.Fatalf("env source state missing: %s", page.Body)
	}
	if strings.Contains(page.Body.String(), "justone-env-secret-value") {
		t.Fatal("env external secret echoed in admin page")
	}
	keepKey := url.Values{"csrf": {csrf}, "provider": {"tikhub"}, "endpoint": {"https://proxy.example.test"}, "key": {""}}
	if r := request("POST", "/admin/models/external", token, "http://localhost:8896", keepKey); r.Code != http.StatusSeeOther || !strings.Contains(r.Header().Get("Location"), "external-saved") {
		t.Fatal("empty key did not preserve existing credential")
	}
	resolved, err = store.ResolveExternalConfig(ctx, s.modelKeyDir, "tikhub")
	if err != nil || resolved.Token != tikhubSecret || resolved.Endpoint != "https://proxy.example.test" {
		t.Fatalf("empty key overwrote credential or endpoint: %#v %v", resolved, err)
	}
}
