package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"infinite-canvas/backend/internal/assistantruntime"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"

	"github.com/gin-gonic/gin"
)

func TestCreativePrincipalDerivesWorkspaceFromSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "test.sqlite")})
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
	password := "example-only-password"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", password); err != nil {
		t.Fatal(err)
	}
	adminToken, admin, err := store.Login(ctx, "admin@example.test", password, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateAccount(ctx, admin.ID, "member@example.test", password); err != nil {
		t.Fatal(err)
	}
	userToken, user, err := store.Login(ctx, "member@example.test", password, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	middleware, err := CreativeAuthMiddleware(store, "http://127.0.0.1:8893", t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.Use(middleware)
	handle := func(c *gin.Context) {
		principal, ok := WebPrincipalFromContext(c)
		scope, e := CurrentWorkspace(c)
		if !ok || e != nil {
			c.AbortWithStatus(500)
			return
		}
		c.JSON(200, gin.H{"principal": principal.User.ID, "role": principal.User.Role, "workspace": scope.ID, "tenant": principal.TenantKey})
	}
	router.GET("/workspace", handle)
	router.POST("/workspace", handle)
	request := func(method, token, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://127.0.0.1:8893/workspace?userId="+admin.ID, nil)
		req.Header.Set("X-Beeftv-Team-Id", admin.ID)
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	if res := request("GET", "", ""); res.Code != 401 {
		t.Fatalf("anonymous = %d", res.Code)
	}
	res := request("GET", userToken, "")
	var got map[string]string
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &got) != nil {
		t.Fatalf("user request = %d %s", res.Code, res.Body)
	}
	if got["principal"] != user.ID || got["workspace"] != user.ID || got["tenant"] != "creative:"+user.ID || got["role"] != "user" {
		t.Fatalf("identity incorrectly scoped: %v", got)
	}
	if res = request("POST", adminToken, "http://evil.example"); res.Code != 403 {
		t.Fatalf("cross origin = %d", res.Code)
	}
	if res = request("POST", adminToken, "http://127.0.0.1:8893"); res.Code != 200 {
		t.Fatalf("admin write = %d", res.Code)
	}
	if err := store.Logout(ctx, userToken); err != nil {
		t.Fatal(err)
	}
	if res = request("GET", userToken, ""); res.Code != 401 {
		t.Fatalf("revoked = %d", res.Code)
	}
	if _, err := CreativeAuthMiddleware(store, "http://public.example", t.TempDir(), true); err == nil {
		t.Fatal("insecure public origin accepted")
	}
}

type creativeAuthTestFixture struct {
	store                 *creativestudio.Store
	admin                 *creativestudio.Account
	user                  *creativestudio.Account
	adminToken            string
	userToken             string
	creativeSessionCookie string
}

func newCreativeAuthTestFixture(t *testing.T) creativeAuthTestFixture {
	t.Helper()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "test.sqlite")})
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
	password := "example-only-password"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", password); err != nil {
		t.Fatal(err)
	}
	adminToken, admin, err := store.Login(ctx, "admin@example.test", password, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateAccount(ctx, admin.ID, "member@example.test", password); err != nil {
		t.Fatal(err)
	}
	userToken, user, err := store.Login(ctx, "member@example.test", password, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return creativeAuthTestFixture{
		store:                 store,
		admin:                 admin,
		user:                  user,
		adminToken:            adminToken,
		userToken:             userToken,
		creativeSessionCookie: "creative_session",
	}
}

func creativePrincipalInspectHandler(c *gin.Context) {
	principal, ok := WebPrincipalFromContext(c)
	if !ok {
		c.AbortWithStatus(http.StatusInternalServerError)
		return
	}
	forward, hasForward := assistantruntime.TenantForwardContextFromContext(c.Request.Context())
	c.JSON(http.StatusOK, gin.H{
		"principal":     principal.User.ID,
		"rawToken":      principal.RawSessionToken,
		"tenant":        principal.TenantKey,
		"callback":      principal.IsAgentHostCallback,
		"hasForward":    hasForward,
		"forwardTenant": forward.TenantKey,
		"forwardUser":   forward.UserID,
		"forwardToken":  forward.WebSessionToken,
	})
}

func TestCreativeAuthBrowserInjectsTenantForwardContext(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fixture := newCreativeAuthTestFixture(t)
	middleware, err := CreativeAuthMiddleware(fixture.store, "http://127.0.0.1:8893", t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.Use(middleware)
	router.GET("/workspace", creativePrincipalInspectHandler)

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8893/workspace", nil)
	req.AddCookie(&http.Cookie{Name: fixture.creativeSessionCookie, Value: fixture.userToken})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("browser request = %d %s", rec.Code, rec.Body)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	wantTenant := "creative:" + fixture.user.ID
	if got["principal"] != fixture.user.ID || got["rawToken"] != fixture.userToken || got["tenant"] != wantTenant {
		t.Fatalf("principal binding = %v", got)
	}
	if got["callback"] != false || got["hasForward"] != true {
		t.Fatalf("callback/forward flags = %v", got)
	}
	if got["forwardTenant"] != wantTenant || got["forwardUser"] != fixture.user.ID || got["forwardToken"] != fixture.userToken {
		t.Fatalf("tenant forward context = %v", got)
	}
}

func TestCreativeAuthAgentHostCallbackVerifiesSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fixture := newCreativeAuthTestFixture(t)
	const agentToken = "creative-agent-host-token-value"
	middleware, err := CreativeAuthMiddlewareWithAgentToken(fixture.store, "http://127.0.0.1:8893", t.TempDir(), agentToken, true)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.Use(middleware)
	router.POST("/api/assistant/runtime/ping", creativePrincipalInspectHandler)

	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8893/api/assistant/runtime/ping", nil)
	req.Header.Set(agentHostTokenHeader, agentToken)
	req.Header.Set(assistantruntime.ForwardWebSessionTokenHeader, fixture.userToken)
	req.Header.Set(assistantruntime.ForwardUserIDHeader, fixture.user.ID)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("callback request = %d %s", rec.Code, rec.Body)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	wantTenant := "creative:" + fixture.user.ID
	if got["principal"] != fixture.user.ID || got["rawToken"] != fixture.userToken || got["tenant"] != wantTenant {
		t.Fatalf("callback principal binding = %v", got)
	}
	if got["callback"] != true || got["hasForward"] != true {
		t.Fatalf("callback flags = %v", got)
	}
	if got["forwardTenant"] != wantTenant || got["forwardUser"] != fixture.user.ID || got["forwardToken"] != fixture.userToken {
		t.Fatalf("callback tenant forward context = %v", got)
	}
}

func TestCreativeAuthAgentHostCallbackRejectsInvalidCredentials(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fixture := newCreativeAuthTestFixture(t)
	const agentToken = "creative-agent-host-token-value"
	middleware, err := CreativeAuthMiddlewareWithAgentToken(fixture.store, "http://127.0.0.1:8893", t.TempDir(), agentToken, true)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.Use(middleware)
	router.POST("/api/assistant/runtime/ping", creativePrincipalInspectHandler)

	do := func(agentHeader, sessionToken, userID string) int {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8893/api/assistant/runtime/ping", nil)
		if agentHeader != "" {
			req.Header.Set(agentHostTokenHeader, agentHeader)
		}
		if sessionToken != "" {
			req.Header.Set(assistantruntime.ForwardWebSessionTokenHeader, sessionToken)
		}
		if userID != "" {
			req.Header.Set(assistantruntime.ForwardUserIDHeader, userID)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := do("wrong-agent-token", fixture.userToken, fixture.user.ID); code != http.StatusForbidden {
		t.Fatalf("wrong agent token = %d, want 403", code)
	}
	if code := do(agentToken, fixture.userToken, fixture.admin.ID); code != http.StatusForbidden {
		t.Fatalf("forged user id = %d, want 403", code)
	}
	if code := do(agentToken, "", fixture.user.ID); code != http.StatusForbidden {
		t.Fatalf("missing session header = %d, want 403", code)
	}
	if code := do(agentToken, "not-a-valid-session", fixture.user.ID); code != http.StatusUnauthorized {
		t.Fatalf("invalid session token = %d, want 401", code)
	}
	if code := do(agentToken, fixture.userToken, ""); code != http.StatusForbidden {
		t.Fatalf("missing user id header = %d, want 403", code)
	}
}
