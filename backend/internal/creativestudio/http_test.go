package creativestudio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPAuthenticationAdminAndCSRF(t *testing.T) {
	store, _ := fixture(t)
	ctx := context.Background()
	secret := "fixture-safe-secret-123"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	h, err := HTTPHandler(store, "http://127.0.0.1:8893", true)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path string, body any, cookie *http.Cookie, origin string) *httptest.ResponseRecorder {
		t.Helper()
		var data bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&data).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, "http://127.0.0.1:8893"+path, &data)
		req.RemoteAddr = "127.0.0.1:3000"
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	login := map[string]string{"username": "admin@example.test", "secret": secret}
	if res := request("POST", "/creative-auth/login", login, nil, "http://evil.example"); res.Code != 403 {
		t.Fatalf("cross-origin = %d", res.Code)
	}
	response := request("POST", "/creative-auth/login", login, nil, "http://127.0.0.1:8893")
	if response.Code != 200 {
		t.Fatalf("login = %d %s", response.Code, response.Body)
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("session cookie is not protected")
	}
	adminCookie := cookies[0]
	if bytes.Contains(response.Body.Bytes(), []byte(secret)) || bytes.Contains(response.Body.Bytes(), []byte(adminCookie.Value)) {
		t.Fatal("sensitive login data returned in JSON")
	}
	create := map[string]string{"username": "user@example.test", "secret": secret}
	if res := request("POST", "/creative-admin/accounts", create, adminCookie, "http://127.0.0.1:8893"); res.Code != 201 {
		t.Fatalf("create = %d %s", res.Code, res.Body)
	}
	userLogin := request("POST", "/creative-auth/login", map[string]string{"username": "user@example.test", "secret": secret}, nil, "http://127.0.0.1:8893")
	if userLogin.Code != 200 {
		t.Fatalf("user login = %d", userLogin.Code)
	}
	userCookie := userLogin.Result().Cookies()[0]
	if res := request("GET", "/creative-admin/accounts", nil, userCookie, ""); res.Code != 403 {
		t.Fatalf("user admin access = %d", res.Code)
	}
	if res := request("POST", "/creative-admin/credits", map[string]any{}, adminCookie, ""); res.Code != 403 {
		t.Fatalf("missing origin = %d", res.Code)
	}
	if res := request("POST", "/creative-auth/logout", nil, userCookie, "http://127.0.0.1:8893"); res.Code != 200 {
		t.Fatalf("logout = %d", res.Code)
	}
	if res := request("GET", "/creative-auth/me", nil, userCookie, ""); res.Code != 401 {
		t.Fatalf("revoked cookie = %d", res.Code)
	}
	if _, err := HTTPHandler(store, "http://public.example", true); !errorsIsInvalid(err) {
		t.Fatal("insecure public origin accepted")
	}
	if _, err := HTTPHandler(store, "http://creative.localhost:8897", true); err != nil {
		t.Fatal("isolated localhost preview rejected")
	}
	if _, err := HTTPHandler(store, "http://creative.localhost.evil.example:8897", true); !errorsIsInvalid(err) {
		t.Fatal("lookalike public origin accepted")
	}
}
func errorsIsInvalid(err error) bool { return err == ErrInvalid }
