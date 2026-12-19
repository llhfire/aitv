// Package creativepreview provides a fail-closed local integration harness.
// It is not a complete or publicly deployable SaaS runtime.
package creativepreview

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"

	"infinite-canvas/backend/internal/bootstrap"
	"infinite-canvas/backend/internal/commerce"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/oneclick"
)

var canvasID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type Server struct {
	accounts           http.Handler
	store              *creativestudio.Store
	canvas             *bootstrap.Runtime
	canvasRuntime      atomic.Pointer[bootstrap.Runtime]
	host               string
	origin             string
	ui                 *canvasUI
	legacy             *legacyCatalog
	modelKeyDir        string
	oneclick           http.Handler
	oneclickQueue      *oneclick.Queue
	agentHostToken     string
	internalOpsBaseURL string
	internalOpsServer  *http.Server
	agentHost          *canvasAgentHost
	tasks              *canvasTaskManager
	archiveDir         string
	taskUpstreamClient *http.Client
	taskMediaClient    *http.Client
	commerceStore      *commerce.Store
	commerceHTTPClient *http.Client
	registerMu         sync.Mutex
	registerLimiter    *registerRateLimiter
}

// Open mounts only the verified canvas-document endpoints on an isolated
// BeefTV data directory. It does not start any task worker or media endpoint.
func Open(ctx context.Context, store *creativestudio.Store, origin, canvasDir string) (*Server, error) {
	return OpenWithOptions(ctx, store, origin, canvasDir, PreviewOptions{})
}

// currentCanvas returns the mounted canvas runtime via the atomic pointer so
// concurrent callbacks (for example the internal ops listener) never observe a
// partially-initialized Server.
func (s *Server) currentCanvas() *bootstrap.Runtime {
	if s == nil {
		return nil
	}
	return s.canvasRuntime.Load()
}

func (s *Server) Close(ctx context.Context) error {
	if s.tasks != nil {
		s.tasks.Close()
	}
	if s.agentHost != nil {
		s.agentHost.close(ctx)
	}
	s.stopInternalOps(ctx)
	if s.canvas == nil {
		return nil
	}
	return s.canvas.Close(ctx)
}

// MountOneClick accepts a handler that has its own session, origin and tenant
// checks; callers must fail closed when workers or providers are unavailable.
func (s *Server) MountOneClick(handler http.Handler) error {
	if handler == nil {
		return errors.New("后台任务服务不可用")
	}
	s.oneclick = handler
	return nil
}

// MountOneClickQueue exposes the task queue used by operator recovery and
// refund actions so admin handlers reuse the queue's own validation rules.
func (s *Server) MountOneClickQueue(queue *oneclick.Queue) error {
	if queue == nil {
		return errors.New("后台任务队列不可用")
	}
	s.oneclickQueue = queue
	return nil
}

func allowedCanvasRequest(r *http.Request) bool {
	parts := strings.Split(r.URL.Path, "/")
	if r.Method == http.MethodPost && (r.URL.Path == "/api/ops/canvas.document.commit" || r.URL.Path == "/api/ops/canvas.document.patch") {
		return true
	}
	if len(parts) == 3 && parts[0] == "" && parts[1] == "api" && parts[2] == "canvas-folders" {
		return r.Method == http.MethodGet
	}
	if len(parts) == 4 && parts[0] == "" && parts[1] == "api" && parts[2] == "canvas-folders" && canvasID.MatchString(parts[3]) {
		return r.Method == http.MethodPut || r.Method == http.MethodDelete
	}
	if len(parts) == 3 && parts[0] == "" && parts[1] == "api" && parts[2] == "canvas-projects" {
		return r.Method == http.MethodGet
	}
	if len(parts) == 4 && parts[0] == "" && parts[1] == "api" && parts[2] == "canvas-projects" && canvasID.MatchString(parts[3]) {
		return r.Method == http.MethodGet || r.Method == http.MethodPut || r.Method == http.MethodDelete
	}
	if len(parts) == 5 && parts[0] == "" && parts[1] == "api" && parts[2] == "canvas-projects" && canvasID.MatchString(parts[3]) && parts[4] == "events" {
		return r.Method == http.MethodGet
	}
	if len(parts) >= 5 && parts[0] == "" && parts[1] == "api" && parts[2] == "canvas-projects" && canvasID.MatchString(parts[3]) && parts[4] == "history" {
		if len(parts) == 5 {
			return r.Method == http.MethodGet
		}
		if len(parts) == 6 && canvasID.MatchString(parts[5]) {
			return r.Method == http.MethodGet
		}
		if len(parts) == 7 && canvasID.MatchString(parts[5]) && parts[6] == "restore" {
			return r.Method == http.MethodPost
		}
	}
	if len(parts) >= 5 && parts[0] == "" && parts[1] == "api" && parts[2] == "canvas-projects" && canvasID.MatchString(parts[3]) && parts[4] == "drawings" {
		if len(parts) == 5 {
			return r.Method == http.MethodGet
		}
		if len(parts) == 6 && canvasID.MatchString(parts[5]) {
			return r.Method == http.MethodGet || r.Method == http.MethodPut || r.Method == http.MethodDelete
		}
	}
	return false
}

var assistantPathID = regexp.MustCompile(`^[A-Za-z0-9_:-]{1,128}$`)

// allowedAssistantRequest classifies phase-one canvas assistant routes. blocked
// reports explicit paid-generation or local-script endpoints refused by the
// preview guardrail; everything else not listed stays a 404.
func allowedAssistantRequest(r *http.Request) (allowed bool, blockedGuardrail bool) {
	path := strings.TrimRight(r.URL.Path, "/")
	parts := strings.Split(path, "/")
	if len(parts) < 4 || parts[0] != "" || parts[1] != "api" || parts[2] != "assistant" {
		return false, false
	}
	seg := parts[3:]
	get := r.Method == http.MethodGet
	post := r.Method == http.MethodPost
	del := r.Method == http.MethodDelete
	exact := len(seg) == 1
	validID := func(value string) bool { return assistantPathID.MatchString(value) }
	if exact {
		switch seg[0] {
		case "status", "health", "active-summary", "history", "generation-orders", "mandates", "settings", "personalization", "continuations":
			if get {
				return true, false
			}
		case "ui-session", "chat", "cancel", "steer", "compact", "session-config":
			if post {
				return true, false
			}
		}
		if seg[0] == "mandates" && post {
			return false, true
		}
	}
	switch seg[0] {
	case "sessions":
		if exact && (get || post) {
			return true, false
		}
		if len(seg) == 2 {
			if seg[1] == "activate" || seg[1] == "fork" {
				return post, false
			}
			if del && validID(seg[1]) {
				return true, false
			}
		}
	case "turns":
		if exact && post {
			return true, false
		}
		if len(seg) >= 3 && validID(seg[1]) {
			if len(seg) == 3 && seg[2] == "stream" && get {
				return true, false
			}
			if len(seg) == 3 && seg[2] == "undo" && post {
				return true, false
			}
			if len(seg) == 5 && post && validID(seg[3]) {
				if seg[2] == "proposals" && (seg[4] == "production" || seg[4] == "auto-confirm" || seg[4] == "run") {
					return false, true
				}
				if seg[2] == "script-proposals" && seg[4] == "run" {
					return false, true
				}
			}
		}
	case "generation-orders":
		if len(seg) == 3 && seg[2] == "approve" && post && validID(seg[1]) {
			return false, true
		}
	case "approvals":
		if len(seg) == 3 && seg[2] == "decide" && post && validID(seg[1]) {
			return false, true
		}
	case "mandates":
		if len(seg) == 3 && seg[2] == "revoke" && post && validID(seg[1]) {
			return false, true
		}
	case "continuations":
		if len(seg) == 2 && seg[1] == "cancel" && post {
			return true, false
		}
	}
	return false, false
}

// authorizePreviewRequest shares the browser-tab identity gate between canvas
// and assistant routes, refusing cross-site, stale workspace and forged
// desktop/agent identities.
func (s *Server) authorizePreviewRequest(w http.ResponseWriter, r *http.Request) bool {
	_, ok := s.authorizePreviewAccount(w, r)
	return ok
}

func (s *Server) authorizePreviewAccount(w http.ResponseWriter, r *http.Request) (*creativestudio.Account, bool) {
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Vary", "Sec-Fetch-Site")
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		previewError(w, http.StatusForbidden, "origin_forbidden", "请求来源无效")
		return nil, false
	}
	// A cookie can change in another browser tab. Require the identity used
	// to load this tab to still match the authenticated session, so a stale
	// tab cannot read or save another account's workspace.
	account, err := s.store.AuthenticateRequest(r)
	if err != nil {
		previewError(w, http.StatusUnauthorized, "unauthenticated", "请先登录")
		return nil, false
	}
	if r.Header.Get("X-Creative-Workspace-Id") != account.ID {
		previewError(w, http.StatusConflict, "workspace_session_changed", "账号会话已变化，请重新打开工作区")
		return nil, false
	}
	// The local operation dispatcher also supports desktop and agent
	// credentials. Do not allow those identities through the preview gate.
	for _, h := range []string{"X-Beeftv-Client", "X-Beeftv-Owner", "X-Beeftv-Agent-Token", "X-Beeftv-Agent-Turn", "X-Desktop-Token", "Authorization"} {
		if r.Header.Get(h) != "" {
			http.Error(w, "不支持此调用身份", http.StatusForbidden)
			return nil, false
		}
	}
	return account, true
}

// Unknown routes are refused before they can reach BeefTV's local-only APIs.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	metrics.httpRequestsTotal.Add(1)
	tracked := &metricsResponseWriter{ResponseWriter: w}
	defer func() {
		if tracked.status >= http.StatusInternalServerError {
			metrics.httpErrors5xx.Add(1)
		}
	}()
	w = tracked
	w.Header().Set("Cache-Control", "no-store")
	if s.serveHealth(w, r) {
		return
	}
	if r.Host != s.host {
		http.Error(w, "invalid host", http.StatusForbidden)
		return
	}
	if s.serveCommerceSharePage(w, r) {
		return
	}
	if s.servePages(w, r) {
		return
	}
	if s.serveAuthAPI(w, r) {
		return
	}
	if s.serveCreditsLedger(w, r) {
		return
	}
	if s.servePromoterAPI(w, r) {
		return
	}
	if s.serveAdminAPI(w, r) {
		return
	}
	if s.serveLegacy(w, r) {
		return
	}
	if s.ServeMediaLibrary(w, r) {
		return
	}
	if s.oneclick != nil && s.ServeOneclickPage(w, r) {
		return
	}
	if s.serveModelAdmin(w, r) {
		return
	}
	if s.serveOperations(w, r) {
		return
	}
	if s.serveOperationsAPI(w, r) {
		return
	}
	if s.ServeMediaAPI(w, r) {
		return
	}
	if s.serveCreativeHistory(w, r) {
		return
	}
	if s.oneclick != nil && (r.URL.Path == "/api/oneclick/jobs" || strings.HasPrefix(r.URL.Path, "/api/oneclick/jobs/")) {
		s.oneclick.ServeHTTP(w, r)
		return
	}
	if s.serveCanvasUI(w, r) {
		return
	}
	if strings.HasPrefix(r.URL.Path, "/creative-auth/") || strings.HasPrefix(r.URL.Path, "/creative-admin/") {
		s.accounts.ServeHTTP(w, r)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/workspace/bootstrap" {
		s.workspaceBootstrap(w, r)
		return
	}
	if r.URL.Path == "/api/web/model-config" {
		s.serveWorkspaceModelConfigRoute(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/ai/custom") {
		s.serveBlockedCustomModelRelay(w, r)
		return
	}
	if r.URL.Path == "/api/workspace/logout" {
		s.workspaceLogout(w, r)
		return
	}
	if s.serveCanvasTasks(w, r) {
		return
	}
	if s.serveCanvasAssets(w, r) {
		return
	}
	if s.serveCanvasTaskBind(w, r) {
		return
	}
	if s.serveCreativeTools(w, r) {
		return
	}
	if s.serveCommerce(w, r) {
		return
	}
	if allowedCanvasRequest(r) {
		if !s.authorizePreviewRequest(w, r) {
			return
		}
		s.canvas.Handler().ServeHTTP(w, r)
		return
	}
	if allowed, blocked := allowedAssistantRequest(r); allowed || blocked {
		if !s.authorizePreviewRequest(w, r) {
			return
		}
		if blocked {
			previewError(w, http.StatusForbidden, previewGuardrailReason, previewGuardrailMessage)
			return
		}
		s.canvas.Handler().ServeHTTP(w, r)
		return
	}
	http.NotFound(w, r)
}

func previewError(w http.ResponseWriter, status int, reason, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": status, "reason": reason, "msg": message})
}
