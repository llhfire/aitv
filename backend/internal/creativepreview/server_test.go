package creativepreview

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
)

func TestAccountAndCanvasRequestsAreIsolated(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(root, "accounts.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	store := creativestudio.NewStore(db)
	if err := store.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	secret := "example-only-password"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:8894"
	s, err := Open(ctx, store, origin, filepath.Join(root, "canvas"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close(context.Background()) })
	request := func(method, path string, body any, cookie *http.Cookie, reqOrigin string) *httptest.ResponseRecorder {
		t.Helper()
		var data bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&data).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, origin+path, &data)
		req.RemoteAddr = "127.0.0.1:12345"
		if reqOrigin != "" {
			req.Header.Set("Origin", reqOrigin)
		}
		if cookie != nil {
			req.AddCookie(cookie)
			if strings.HasPrefix(path, "/api/") {
				account, err := store.AuthenticateRequest(req)
				if err == nil {
					req.Header.Set("X-Creative-Workspace-Id", account.ID)
				}
			}
		}
		res := httptest.NewRecorder()
		s.ServeHTTP(res, req)
		return res
	}
	login := func(name string) *http.Cookie {
		t.Helper()
		res := request("POST", "/creative-auth/login", map[string]string{"username": name, "secret": secret}, nil, origin)
		if res.Code != 200 {
			t.Fatalf("login %s: %d %s", name, res.Code, res.Body)
		}
		return res.Result().Cookies()[0]
	}
	admin := login("admin@example.test")
	created := request("POST", "/creative-admin/accounts", map[string]string{"username": "user@example.test", "secret": secret}, admin, origin)
	if created.Code != 201 {
		t.Fatalf("create user: %d %s", created.Code, created.Body)
	}
	user := login("user@example.test")
	assets := fstest.MapFS{
		"index.html":     &fstest.MapFile{Data: []byte(`<!doctype html><html><head><script type="module" src="./static/app.js"></script><link rel="stylesheet" href="./static/app.css"></head></html>`)},
		"static/app.js":  &fstest.MapFile{Data: []byte(`export const loaded = true`)},
		"static/app.css": &fstest.MapFile{Data: []byte(`body { color: black }`)},
	}
	if err := s.MountCanvasUI(assets); err != nil {
		t.Fatal(err)
	}
	if res := request("GET", "/canvas", nil, nil, ""); res.Code != 303 || res.Header().Get("Location") != "/" {
		t.Fatalf("anonymous canvas page: %d", res.Code)
	}
	canvasPage := request("GET", "/canvas", nil, user, "")
	if canvasPage.Code != 200 || !strings.Contains(canvasPage.Body.String(), `/static/app.js`) || !strings.Contains(canvasPage.Header().Get("Content-Security-Policy"), "'strict-dynamic'") {
		t.Fatalf("canvas page: %d %s", canvasPage.Code, canvasPage.Body)
	}
	for _, path := range []string{"/studio/oneclick", "/studio/marketing", "/studio/drama", "/studio/skit", "/studio/reference", "/studio/reference/new", "/studio/reference/job-123", "/studio/marketing/new", "/studio/drama/job-123", "/studio/skit/new", "/studio/tools", "/studio/commerce", "/studio/commerce/demo-canvas", "/tasks", "/library", "/archive"} {
		if res := request("GET", path, nil, nil, ""); res.Code != 303 {
			t.Fatalf("anonymous workspace page %s: %d", path, res.Code)
		}
		if res := request("GET", path, nil, user, ""); res.Code != 200 {
			t.Fatalf("workspace page %s: %d", path, res.Code)
		}
	}
	if res := request("GET", "/operations", nil, user, ""); res.Code != 403 {
		t.Fatalf("user operations page: %d", res.Code)
	}
	if res := request("GET", "/operations", nil, admin, ""); res.Code != 200 {
		t.Fatalf("admin operations page: %d", res.Code)
	}
	if res := request("GET", "/static/app.js", nil, nil, ""); res.Code != 200 || !strings.Contains(res.Body.String(), "loaded") {
		t.Fatalf("frontend asset: %d", res.Code)
	}
	if res := request("GET", "/static/../../accounts.sqlite", nil, nil, ""); res.Code != 404 {
		t.Fatalf("path traversal: %d", res.Code)
	}
	if res := request("GET", "/api/workspace/settings", nil, user, ""); res.Code != 404 {
		t.Fatalf("local settings exposed: %d", res.Code)
	}
	if res := request("GET", "/api/workspace/bootstrap", nil, nil, ""); res.Code != 401 {
		t.Fatalf("anonymous bootstrap: %d", res.Code)
	}
	boot := request("GET", "/api/workspace/bootstrap", nil, user, "")
	var bootData struct {
		Data struct {
			User struct {
				ID string `json:"id"`
			} `json:"user"`
			CreativePreview bool `json:"creativePreview"`
			Capabilities    struct {
				ProviderCalls bool `json:"providerCalls"`
			} `json:"capabilities"`
		} `json:"data"`
	}
	if boot.Code != 200 || json.Unmarshal(boot.Body.Bytes(), &bootData) != nil || !bootData.Data.CreativePreview || bootData.Data.User.ID == "" || bootData.Data.Capabilities.ProviderCalls {
		t.Fatalf("bootstrap response: %d %s", boot.Code, boot.Body)
	}
	crossSite := httptest.NewRequest("GET", origin+"/api/workspace/bootstrap", nil)
	crossSite.AddCookie(user)
	crossSite.Header.Set("Sec-Fetch-Site", "cross-site")
	crossResult := httptest.NewRecorder()
	s.ServeHTTP(crossResult, crossSite)
	if crossResult.Code != 403 {
		t.Fatalf("cross-site bootstrap: %d", crossResult.Code)
	}
	if res := request("GET", "/creative-admin/accounts", nil, user, ""); res.Code != 403 {
		t.Fatalf("user admin access: %d", res.Code)
	}
	if res := request("GET", "/api/canvas-projects", nil, nil, ""); res.Code != 401 {
		t.Fatalf("anonymous canvas access: %d", res.Code)
	}
	canvas := map[string]any{"project": map[string]any{"id": "admin-canvas", "title": "admin-only-title", "revision": 0, "nodes": []any{}, "connections": []any{}}}
	res := request("PUT", "/api/canvas-projects/admin-canvas", canvas, admin, origin)
	if res.Code != 200 {
		t.Fatalf("save admin canvas: %d %s", res.Code, res.Body)
	}
	if res = request("GET", "/admin/data?category=canvases", nil, admin, ""); res.Code != 200 || !strings.Contains(res.Body.String(), "admin-only-title") {
		t.Fatalf("admin canvas overview: %d", res.Code)
	}
	if res = request("GET", "/admin/data?category=canvases", nil, user, ""); res.Code != 403 || strings.Contains(res.Body.String(), "admin-only-title") {
		t.Fatalf("user accessed admin canvas overview: %d", res.Code)
	}
	res = request("GET", "/api/canvas-projects/admin-canvas", nil, user, "")
	if res.Code != 404 || strings.Contains(res.Body.String(), "admin-only-title") {
		t.Fatalf("foreign canvas read: %d %s", res.Code, res.Body)
	}
	res = request("GET", "/api/canvas-projects", nil, user, "")
	if res.Code != 200 || strings.Contains(res.Body.String(), "admin-only-title") {
		t.Fatalf("foreign canvas listing: %d %s", res.Code, res.Body)
	}
	res = request("PUT", "/api/canvas-projects/admin-canvas", canvas, user, origin)
	if res.Code == 200 {
		t.Fatalf("foreign canvas overwrite: %d %s", res.Code, res.Body)
	}
	res = request("DELETE", "/api/canvas-projects/admin-canvas", nil, user, origin)
	// Deletion is intentionally idempotent; verify the owner's data remains.
	if res.Code != 200 {
		t.Fatalf("idempotent delete: %d %s", res.Code, res.Body)
	}
	res = request("GET", "/api/canvas-projects/admin-canvas", nil, admin, "")
	if res.Code != 200 || !strings.Contains(res.Body.String(), "admin-only-title") {
		t.Fatalf("admin data modified: %d %s", res.Code, res.Body)
	}
	updated := map[string]any{"project": map[string]any{"id": "admin-canvas", "title": "updated-title", "revision": 1, "nodes": []any{}, "connections": []any{}}}
	res = request("PUT", "/api/canvas-projects/admin-canvas", updated, admin, origin)
	if res.Code != 200 {
		t.Fatalf("update canvas: %d %s", res.Code, res.Body)
	}
	res = request("GET", "/api/canvas-projects/admin-canvas/history", nil, user, "")
	if res.Code != 404 || strings.Contains(res.Body.String(), "admin-only-title") {
		t.Fatalf("foreign history: %d %s", res.Code, res.Body)
	}
	res = request("GET", "/api/canvas-projects/admin-canvas/history", nil, admin, "")
	var history struct {
		Data struct {
			Snapshots []struct {
				ID string `json:"id"`
			} `json:"snapshots"`
		} `json:"data"`
	}
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &history) != nil || len(history.Data.Snapshots) != 1 {
		t.Fatalf("owner history: %d %s", res.Code, res.Body)
	}
	snapshotPath := "/api/canvas-projects/admin-canvas/history/" + history.Data.Snapshots[0].ID
	if res = request("GET", snapshotPath, nil, user, ""); res.Code != 404 {
		t.Fatalf("foreign snapshot: %d", res.Code)
	}
	if res = request("POST", snapshotPath+"/restore", map[string]int{"revision": 2}, user, origin); res.Code != 404 {
		t.Fatalf("foreign restore: %d %s", res.Code, res.Body)
	}
	if res = request("POST", snapshotPath+"/restore", map[string]int{"revision": 2}, admin, origin); res.Code != 200 {
		t.Fatalf("owner restore: %d %s", res.Code, res.Body)
	}
	if res = request("GET", "/api/canvas-projects/admin-canvas", nil, admin, ""); res.Code != 200 || !strings.Contains(res.Body.String(), "admin-only-title") {
		t.Fatalf("restore did not recover content: %d %s", res.Code, res.Body)
	}
	folder := map[string]any{"folder": map[string]any{"id": "admin-folder", "name": "private-folder"}}
	if res = request("PUT", "/api/canvas-folders/admin-folder", folder, admin, origin); res.Code != 200 {
		t.Fatalf("create folder: %d %s", res.Code, res.Body)
	}
	if res = request("GET", "/api/canvas-folders", nil, user, ""); res.Code != 200 || strings.Contains(res.Body.String(), "private-folder") {
		t.Fatalf("foreign folder listing: %d %s", res.Code, res.Body)
	}
	if res = request("DELETE", "/api/canvas-folders/admin-folder", nil, user, origin); res.Code != 404 {
		t.Fatalf("foreign folder delete: %d %s", res.Code, res.Body)
	}
	if res = request("GET", "/api/canvas-folders", nil, admin, ""); res.Code != 200 || !strings.Contains(res.Body.String(), "private-folder") {
		t.Fatalf("owner folder removed: %d %s", res.Code, res.Body)
	}
	drawing := map[string]any{"drawing": map[string]any{"drawingId": "drawing-1", "engine": "sketch", "revision": 0, "snapshot": map[string]any{"shapes": []any{}}, "shapeCount": 0, "pageCount": 1}}
	drawingPath := "/api/canvas-projects/admin-canvas/drawings/drawing-1"
	if res = request("PUT", drawingPath, drawing, admin, origin); res.Code != 200 {
		t.Fatalf("create drawing: %d %s", res.Code, res.Body)
	}
	if res = request("GET", drawingPath, nil, user, ""); res.Code != 404 {
		t.Fatalf("foreign drawing read: %d %s", res.Code, res.Body)
	}
	if res = request("DELETE", drawingPath, nil, user, origin); res.Code != 404 {
		t.Fatalf("foreign drawing delete: %d %s", res.Code, res.Body)
	}
	if res = request("GET", drawingPath, nil, admin, ""); res.Code != 200 {
		t.Fatalf("owner drawing removed: %d %s", res.Code, res.Body)
	}
	userCanvas := map[string]any{"project": map[string]any{"id": "user-canvas", "title": "user-only-title", "revision": 0, "nodes": []any{}, "connections": []any{}}}
	res = request("PUT", "/api/canvas-projects/user-canvas", userCanvas, user, origin)
	if res.Code != 200 {
		t.Fatalf("save user canvas: %d %s", res.Code, res.Body)
	}
	res = request("GET", "/api/canvas-projects/user-canvas", nil, admin, "")
	if res.Code != 404 || strings.Contains(res.Body.String(), "user-only-title") {
		t.Fatalf("admin sees user canvas through user API: %d %s", res.Code, res.Body)
	}
	commit := map[string]any{"opId": "commit-operation-1", "params": map[string]any{"canvasId": "user-canvas", "expectedRevision": 1, "document": map[string]any{"id": "user-canvas", "title": "user-edited", "nodes": []any{}, "connections": []any{}}}}
	if res = request("POST", "/api/ops/canvas.document.commit", commit, user, origin); res.Code != 200 {
		t.Fatalf("owner document commit: %d %s", res.Code, res.Body)
	}
	if res = request("POST", "/api/ops/canvas.document.commit", commit, user, origin); res.Code != 200 || !strings.Contains(res.Body.String(), `"replayed":true`) {
		t.Fatalf("operation replay: %d %s", res.Code, res.Body)
	}
	if res = request("POST", "/api/ops/canvas.document.commit", commit, admin, origin); res.Code == 200 {
		t.Fatalf("foreign document commit: %d %s", res.Code, res.Body)
	}
	patch := map[string]any{"opId": "patch-operation-1", "params": map[string]any{"canvasId": "user-canvas", "baseRevision": 2, "upsertNodes": []any{map[string]any{"id": "node-1", "type": "text", "title": "测试节点", "position": map[string]int{"x": 0, "y": 0}, "width": 200, "height": 120, "metadata": map[string]any{}}}}}
	if res = request("POST", "/api/ops/canvas.document.patch", patch, admin, origin); res.Code == 200 {
		t.Fatalf("foreign document patch: %d %s", res.Code, res.Body)
	}
	if res = request("POST", "/api/ops/canvas.document.patch", patch, user, origin); res.Code != 200 {
		t.Fatalf("owner document patch: %d %s", res.Code, res.Body)
	}
	if res = request("GET", "/api/canvas-projects/user-canvas", nil, user, ""); res.Code != 200 || !strings.Contains(res.Body.String(), "测试节点") {
		t.Fatalf("owner edit missing: %d %s", res.Code, res.Body)
	}
	lookup := httptest.NewRequest("GET", origin+"/", nil)
	lookup.AddCookie(user)
	userIdentity, err := store.AuthenticateRequest(lookup)
	if err != nil {
		t.Fatal(err)
	}
	stale := httptest.NewRequest("GET", origin+"/api/canvas-projects", nil)
	stale.AddCookie(admin)
	stale.Header.Set("X-Creative-Workspace-Id", userIdentity.ID)
	staleResponse := httptest.NewRecorder()
	s.ServeHTTP(staleResponse, stale)
	if staleResponse.Code != 409 || !strings.Contains(staleResponse.Body.String(), "workspace_session_changed") {
		t.Fatalf("stale tab session = %d", staleResponse.Code)
	}
	forged := httptest.NewRequest("POST", origin+"/api/ops/canvas.document.commit", strings.NewReader(`{}`))
	forged.AddCookie(user)
	forged.Header.Set("Origin", origin)
	forged.Header.Set("X-Creative-Workspace-Id", userIdentity.ID)
	forged.Header.Set("X-Beeftv-Owner", "untrusted")
	forgedResponse := httptest.NewRecorder()
	s.ServeHTTP(forgedResponse, forged)
	if forgedResponse.Code != 403 {
		t.Fatalf("desktop identity accepted: %d", forgedResponse.Code)
	}
	foreignSite := httptest.NewRequest("GET", origin+"/api/canvas-projects", nil)
	foreignSite.Header.Set("Sec-Fetch-Site", "cross-site")
	foreignResponse := httptest.NewRecorder()
	s.ServeHTTP(foreignResponse, foreignSite)
	if foreignResponse.Code != 403 {
		t.Fatalf("cross-site canvas request: %d", foreignResponse.Code)
	}
	if res = request("POST", "/api/ops/canvas.create", map[string]any{}, user, origin); res.Code != 404 {
		t.Fatalf("unreviewed operation: %d", res.Code)
	}
	if res = request("PUT", "/api/canvas-projects/other", canvas, admin, "http://evil.example"); res.Code != 403 {
		t.Fatalf("cross origin: %d", res.Code)
	}
	for _, path := range []string{"/api/workspace/settings", "/api/resources", "/media/anything", "/api/canvas-projects/admin-canvas/unreviewed", "/api/canvas-projects/admin-canvas/../settings"} {
		if res = request("GET", path, nil, admin, ""); res.Code != 404 {
			t.Fatalf("unreviewed route %s: %d", path, res.Code)
		}
	}
	badHost := httptest.NewRequest("GET", "http://outside.example/api/canvas-projects", nil)
	badHost.AddCookie(admin)
	hostResponse := httptest.NewRecorder()
	s.ServeHTTP(hostResponse, badHost)
	if hostResponse.Code != 403 {
		t.Fatalf("unexpected host accepted: %d", hostResponse.Code)
	}
	pageReq := httptest.NewRequest("GET", origin+"/", nil)
	pageRes := httptest.NewRecorder()
	s.ServeHTTP(pageRes, pageReq)
	if pageRes.Code != 200 || !strings.Contains(pageRes.Body.String(), "登录账号") {
		t.Fatalf("login page: %d %s", pageRes.Code, pageRes.Body)
	}
	var csrf *http.Cookie
	for _, c := range pageRes.Result().Cookies() {
		if c.Name == "creative_preview_csrf" {
			csrf = c
		}
	}
	if csrf == nil || !csrf.HttpOnly || csrf.SameSite != http.SameSiteStrictMode {
		t.Fatal("missing protected CSRF cookie")
	}
	postForm := func(path string, values url.Values, session *http.Cookie, source string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("POST", origin+path, strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", source)
		req.AddCookie(csrf)
		if session != nil {
			req.AddCookie(session)
		}
		out := httptest.NewRecorder()
		s.ServeHTTP(out, req)
		return out
	}
	formLogin := postForm("/form/login", url.Values{"csrf": {csrf.Value}, "username": {"admin@example.test"}, "secret": {secret}}, nil, origin)
	if formLogin.Code != 303 || formLogin.Header().Get("Location") != "/canvas" {
		t.Fatalf("form login: %d %s", formLogin.Code, formLogin.Body)
	}
	var formSession *http.Cookie
	for _, c := range formLogin.Result().Cookies() {
		if c.Name == "creative_session" {
			formSession = c
		}
	}
	if formSession == nil {
		t.Fatal("form login failed to issue session")
	}
	if home := request("GET", "/", nil, formSession, ""); home.Code != 303 || home.Header().Get("Location") != "/canvas" {
		t.Fatal("signed-in home did not enter workspace")
	}
	adminPage := httptest.NewRequest("GET", origin+"/?legacy=1", nil)
	adminPage.AddCookie(formSession)
	adminPage.AddCookie(csrf)
	adminPageRes := httptest.NewRecorder()
	s.ServeHTTP(adminPageRes, adminPage)
	if adminPageRes.Code != 200 || !strings.Contains(adminPageRes.Body.String(), "运营管理") || !strings.Contains(adminPageRes.Body.String(), "user@example.test") {
		t.Fatalf("admin page: %d", adminPageRes.Code)
	}
	if strings.Contains(adminPageRes.Body.String(), secret) {
		t.Fatal("secret leaked into page")
	}
	badCSRF := postForm("/form/accounts", url.Values{"csrf": {"wrong"}, "username": {"new@example.test"}, "secret": {secret}}, formSession, origin)
	if badCSRF.Code != 303 || badCSRF.Header().Get("Location") != "/?notice=expired" {
		t.Fatalf("csrf rejected: %d %s", badCSRF.Code, badCSRF.Body)
	}
	crossOrigin := postForm("/form/accounts", url.Values{"csrf": {csrf.Value}, "username": {"new@example.test"}, "secret": {secret}}, formSession, "http://evil.example")
	if crossOrigin.Code != 303 || crossOrigin.Header().Get("Location") != "/?notice=create" {
		t.Fatalf("cross origin rejected: %d %s", crossOrigin.Code, crossOrigin.Body)
	}
	createdForm := postForm("/form/accounts", url.Values{"csrf": {csrf.Value}, "username": {"new@example.test"}, "secret": {secret}}, formSession, origin)
	if createdForm.Code != 303 || createdForm.Header().Get("Location") != "/?notice=created" {
		t.Fatalf("form create: %d %s", createdForm.Code, createdForm.Body)
	}
	unauthGrant := postForm("/form/credits", url.Values{"csrf": {csrf.Value}, "accountId": {"test"}, "amount": {"5"}, "reason": {"test"}, "operationId": {"test-operation"}}, user, origin)
	if unauthGrant.Code != 303 || unauthGrant.Header().Get("Location") != "/?notice=credits" {
		t.Fatalf("user grant rejected: %d", unauthGrant.Code)
	}
	userRequest := httptest.NewRequest("GET", origin+"/", nil)
	userRequest.AddCookie(user)
	userAccount, err := store.AuthenticateRequest(userRequest)
	if err != nil {
		t.Fatal(err)
	}
	grant := url.Values{"csrf": {csrf.Value}, "accountId": {userAccount.ID}, "amount": {"5"}, "reason": {"演练"}, "operationId": {"grant-operation-1"}}
	for i := 0; i < 2; i++ {
		grantRes := postForm("/form/credits", grant, formSession, origin)
		if grantRes.Code != 303 || grantRes.Header().Get("Location") != "/?notice=granted" {
			t.Fatalf("admin grant: %d %s", grantRes.Code, grantRes.Body)
		}
	}
	userAccount, err = store.AuthenticateRequest(userRequest)
	if err != nil || userAccount.Credits != 5 {
		t.Fatalf("grant was duplicated: %+v %v", userAccount, err)
	}
	logout := func(binding, source string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", origin+"/api/workspace/logout", nil)
		r.AddCookie(user)
		r.Header.Set("Origin", source)
		r.Header.Set("X-Creative-Workspace-Id", binding)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	if res := logout(userAccount.ID, "http://evil.example"); res.Code != 403 {
		t.Fatal("foreign origin logged out")
	}
	if res := logout("wrong-user", origin); res.Code != 409 {
		t.Fatal("stale tab logged out current account")
	}
	if res := logout(userAccount.ID, origin); res.Code != 200 {
		t.Fatalf("workspace logout: %d", res.Code)
	}
	if _, err := store.AuthenticateRequest(userRequest); err == nil {
		t.Fatal("logout did not revoke session")
	}
}
