package handler

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"path"
	"strings"

	"infinite-canvas/backend/internal/assistantruntime"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/workspace"

	"github.com/gin-gonic/gin"
)

const creativeSessionCookie = "creative_session"

// CreativeAuthMiddleware bridges creative account sessions to BeefTV's existing
// request identity. It must only be mounted on routes whose storage and
// background work have separately been verified to enforce this owner scope.
// In particular, it does not make the desktop runtime safe for multiple users.
func CreativeAuthMiddleware(store *creativestudio.Store, origin, dataDir string, allowLoopbackHTTP bool) (gin.HandlerFunc, error) {
	return CreativeAuthMiddlewareWithAgentToken(store, origin, dataDir, "", allowLoopbackHTTP)
}

// CreativeAuthMiddlewareWithAgentToken additionally accepts verified internal
// agent-host callbacks carrying X-Beeftv-Agent-Token plus a forwarded creative
// session cookie for the claimed user.
func CreativeAuthMiddlewareWithAgentToken(store *creativestudio.Store, origin, dataDir, agentHostToken string, allowLoopbackHTTP bool) (gin.HandlerFunc, error) {
	if store == nil || strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("创意工作台账号存储或数据目录未配置")
	}
	// Share the account API's HTTPS / explicitly local HTTP origin validation.
	if _, err := creativestudio.HTTPHandler(store, origin, allowLoopbackHTTP); err != nil {
		return nil, err
	}
	agentHostToken = strings.TrimSpace(agentHostToken)
	bindCreativePrincipal := func(c *gin.Context, a *creativestudio.Account, rawToken string, isAgentHostCallback bool) {
		role := model.UserRoleUser
		if a.Role == "admin" {
			role = model.UserRoleAdmin
		}
		tenantKey := "creative:" + a.ID
		WithWebPrincipal(c, &WebPrincipal{
			User:                &model.User{ID: a.ID, Username: a.Username, DisplayName: a.Username, Role: role, Status: model.UserStatusActive},
			RawSessionToken:     rawToken,
			TenantKey:           tenantKey,
			IsAgentHostCallback: isAgentHostCallback,
		})
		c.Set(workspaceContextKey, workspace.Context{ID: a.ID, DataDir: dataDir})
		ctx := assistantruntime.WithTenantForwardContext(c.Request.Context(), assistantruntime.TenantForwardContext{
			TenantKey:       tenantKey,
			UserID:          a.ID,
			WebSessionToken: rawToken,
		})
		c.Request = c.Request.WithContext(ctx)
	}
	return func(c *gin.Context) {
		cleanPath := path.Clean("/" + strings.TrimSpace(c.Request.URL.Path))
		// 1. Internal agent-host callbacks on ops/runtime paths.
		if agentHostToken != "" && isAgentHostCallbackPath(cleanPath) && strings.TrimSpace(c.GetHeader(agentHostTokenHeader)) != "" {
			if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(c.GetHeader(agentHostTokenHeader))), []byte(agentHostToken)) != 1 {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": http.StatusForbidden, "reason": "invalid_agent_token", "msg": "助手宿主凭据无效"})
				return
			}
			rawToken := strings.TrimSpace(c.GetHeader(assistantruntime.ForwardWebSessionTokenHeader))
			claimedUserID := strings.TrimSpace(c.GetHeader(assistantruntime.ForwardUserIDHeader))
			if rawToken == "" || claimedUserID == "" {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": http.StatusForbidden, "reason": "missing_tenant_session", "msg": "缺少多租户会话转发凭据"})
				return
			}
			synthReq, reqErr := http.NewRequestWithContext(c.Request.Context(), http.MethodGet, "http://creative.internal/", nil)
			if reqErr != nil {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": http.StatusUnauthorized, "reason": "unauthenticated", "msg": "请先登录"})
				return
			}
			synthReq.AddCookie(&http.Cookie{Name: creativeSessionCookie, Value: rawToken})
			a, err := store.AuthenticateRequest(synthReq)
			if err != nil {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": http.StatusUnauthorized, "reason": "unauthenticated", "msg": "请先登录"})
				return
			}
			if a.ID != claimedUserID {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": http.StatusForbidden, "reason": "invalid_tenant_session", "msg": "租户会话校验失败"})
				return
			}
			bindCreativePrincipal(c, a, rawToken, true)
			c.Next()
			return
		}

		// 2. Browser session requests.
		if isMutatingHTTPMethod(c.Request.Method) && (c.GetHeader("Origin") != origin || strings.EqualFold(c.GetHeader("Sec-Fetch-Site"), "cross-site")) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"reason": "origin_forbidden", "msg": "请求来源无效"})
			return
		}
		a, err := store.AuthenticateRequest(c.Request)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"reason": "unauthenticated", "msg": "请先登录"})
			return
		}
		rawToken, _ := c.Cookie(creativeSessionCookie)
		bindCreativePrincipal(c, a, strings.TrimSpace(rawToken), false)
		c.Next()
	}, nil
}
