package creativepreview

import (
	"encoding/json"
	"net/http"
	"strings"
)

// workspaceLogout binds logout to the authenticated tab to avoid signing out a
// different account after a concurrent session change in another browser tab.
func (s *Server) workspaceLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "方法不允许", http.StatusMethodNotAllowed)
		return
	}
	if s.origin == "" || r.Header.Get("Origin") != s.origin || strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		previewError(w, 403, "origin_forbidden", "请求来源无效")
		return
	}
	account, err := s.store.AuthenticateRequest(r)
	if err != nil {
		previewError(w, 401, "unauthenticated", "请先登录")
		return
	}
	if r.Header.Get("X-Creative-Workspace-Id") != account.ID {
		previewError(w, 409, "workspace_session_changed", "账号会话已变化，请重新打开工作区")
		return
	}
	cookie, err := r.Cookie("creative_session")
	if err != nil || s.store.Logout(r.Context(), cookie.Value) != nil {
		previewError(w, 500, "logout_failed", "退出失败，请重试")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "creative_session", Path: "/", MaxAge: -1, HttpOnly: true, Secure: strings.HasPrefix(s.origin, "https://"), SameSite: http.SameSiteStrictMode})
	w.Header().Set("Cache-Control", "no-store")
	mediaOK(w, map[string]bool{"ok": true})
}

// workspaceBootstrap supplies only the authenticated identity and supported
// preview capabilities. Model calls and media remain disabled until their
// tenant boundaries are implemented, and no provider configuration is sent.
func (s *Server) workspaceBootstrap(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		http.Error(w, "请求来源无效", http.StatusForbidden)
		return
	}
	a, err := s.store.AuthenticateRequest(r)
	if err != nil {
		http.Error(w, "请先登录", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Vary", "Sec-Fetch-Site")
	_, logicalModels, _ := s.buildManagedModelConfig(r.Context())
	if logicalModels == nil {
		logicalModels = []any{}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "msg": "ok", "data": map[string]any{
		"contractVersion": 1, "profile": "web", "creativePreview": true,
		"authenticated": true, "capabilities": map[string]bool{"localAssets": false, "providerCalls": false},
		"user":        map[string]any{"id": a.ID, "username": a.Username, "displayName": a.Username, "role": a.Role, "status": "active"},
		"workspace":   map[string]string{"id": a.ID, "name": "创意工作台", "owner": a.Username, "storage": "cloud"},
		"membership":  map[string]any{"planCode": "preview", "planName": "本机演练", "planStatus": "active", "webAccessEnabled": true, "monthlyExportMinutes": 0},
		"storageMode": "cloud", "logicalModels": logicalModels,
		"runtimeLimits": map[string]int{"activeTaskLimit": 0, "resourceUploadMB": 0, "recycleBinRetentionDays": 0},
		"features":      map[string]bool{"shortDramaEnabled": false, "taskCenterEnabled": false, "customChannelsEnabled": false, "frontendModelsEnabled": false, "pluginCenterEnabled": false, "systemPluginsVisibleToUsers": false, "timelineTranscriptionEnabled": false, "cloudMediaEnabled": false},
	}})
}
