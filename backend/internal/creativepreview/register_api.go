package creativepreview

import (
	"container/list"
	"context"
	"crypto/subtle"
	"errors"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
)

const (
	registerRateLimitMax        = 30
	registerRateLimitWindow     = 10 * time.Minute
	registerRateLimitMaxEntries = 4096
	registerSessionTTL          = 12 * time.Hour
)

type registerRateEntry struct {
	ip   string
	hits []time.Time
}

// registerRateLimiter is a bounded per-IP sliding window limiter for public
// self-registration attempts. It never stores usernames or passwords.
type registerRateLimiter struct {
	mu      sync.Mutex
	window  time.Duration
	max     int
	entries map[string]*list.Element
	order   *list.List
	now     func() time.Time
}

func newRegisterRateLimiter(max int, window time.Duration) *registerRateLimiter {
	if max <= 0 {
		max = registerRateLimitMax
	}
	if window <= 0 {
		window = registerRateLimitWindow
	}
	return &registerRateLimiter{
		window:  window,
		max:     max,
		entries: map[string]*list.Element{},
		order:   list.New(),
		now:     func() time.Time { return time.Now() },
	}
}

func (l *registerRateLimiter) pruneLocked(entry *registerRateEntry, now time.Time) {
	cutoff := now.Add(-l.window)
	kept := entry.hits[:0]
	for _, hit := range entry.hits {
		if hit.After(cutoff) {
			kept = append(kept, hit)
		}
	}
	entry.hits = kept
}

func (l *registerRateLimiter) allow(ip string) bool {
	if l == nil || ip == "" {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if element, ok := l.entries[ip]; ok {
		entry := element.Value.(*registerRateEntry)
		l.pruneLocked(entry, now)
		if len(entry.hits) >= l.max {
			return false
		}
		entry.hits = append(entry.hits, now)
		l.order.MoveToFront(element)
		return true
	}
	for l.order.Len() >= registerRateLimitMaxEntries {
		back := l.order.Back()
		if back == nil {
			break
		}
		old := back.Value.(*registerRateEntry)
		delete(l.entries, old.ip)
		l.order.Remove(back)
	}
	entry := &registerRateEntry{ip: ip, hits: []time.Time{now}}
	l.entries[ip] = l.order.PushFront(entry)
	return true
}

func (s *Server) registrationLimiter() *registerRateLimiter {
	s.registerMu.Lock()
	defer s.registerMu.Unlock()
	if s.registerLimiter == nil {
		s.registerLimiter = newRegisterRateLimiter(registerRateLimitMax, registerRateLimitWindow)
	}
	return s.registerLimiter
}

// registerClientIP mirrors the login throttling rule: forwarded addresses are
// trusted only when the direct peer is a loopback or private reverse proxy.
func registerClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	peer := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(peer); err == nil {
		peer = host
	}
	peer = strings.Trim(peer, "[]")
	peerIP := net.ParseIP(peer)
	if peerIP != nil && (peerIP.IsLoopback() || peerIP.IsPrivate()) {
		if raw := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); raw != "" {
			parts := strings.Split(raw, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				if ip := net.ParseIP(strings.TrimSpace(parts[i])); ip != nil {
					return ip.String()
				}
			}
		}
	}
	if peerIP != nil {
		return peerIP.String()
	}
	return peer
}

func setPublicAuthHeaders(w http.ResponseWriter) {
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Vary", "Sec-Fetch-Site")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func (s *Server) serveAuthAPI(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/api/auth/config":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		setPublicAuthHeaders(w)
		settings, err := s.store.GetRegistrationSettings(r.Context())
		if err != nil {
			previewError(w, http.StatusInternalServerError, "config_unavailable", "注册配置暂不可用")
			return true
		}
		mediaOK(w, map[string]any{
			"registrationMode":             settings.Mode,
			"defaultBonusCredits":          settings.DefaultBonusCredits,
			"enterpriseApplicationEnabled": true,
			// External SMS/WeChat providers are not configured in this build;
			// clients must render these honestly as unavailable instead of
			// displaying fake login controls.
			"loginMethods": map[string]bool{
				"password": true,
				"phoneSms": false,
				"wechat":   false,
			},
		})
		return true
	case "/api/auth/enterprise-applications":
		if r.Method != http.MethodPost {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		s.authSubmitEnterpriseApplication(w, r)
		return true
	case "/api/auth/register":
		if r.Method != http.MethodPost {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		s.authRegister(w, r)
		return true
	default:
		return false
	}
}

type registerRequest struct {
	AccountType string `json:"accountType"`
	Username    string `json:"username"`
	Password    string `json:"password"`
	InviteCode  string `json:"inviteCode"`
	CompanyName string `json:"companyName"`
	DisplayName string `json:"displayName"`
}

func registerFailure(err error) (int, string, string) {
	switch {
	case errors.Is(err, creativestudio.ErrRegistrationClosed):
		return http.StatusForbidden, "registration_closed", "当前暂未开放自主注册，请联系运营人员开通"
	case errors.Is(err, creativestudio.ErrInviteCodeInvalid):
		return http.StatusBadRequest, "invite_code_invalid", "邀请码无效、已过期或已用尽"
	case errors.Is(err, creativestudio.ErrOrgNameTaken):
		return http.StatusConflict, "org_name_taken", "该公司名称已被注册，请核对或联系公司管理员邀请加入"
	case errors.Is(err, creativestudio.ErrUsernameTaken):
		return http.StatusConflict, "username_taken", "该用户名已被占用"
	case errors.Is(err, creativestudio.ErrOrgSeatLimit):
		return http.StatusConflict, "org_seat_limit", "该企业席位已满"
	case errors.Is(err, creativestudio.ErrInvalid):
		return http.StatusBadRequest, "invalid_input", "注册信息不完整或格式不正确"
	case errors.Is(err, creativestudio.ErrConflict):
		return http.StatusConflict, "conflict", "注册冲突，请重试"
	default:
		return http.StatusInternalServerError, "registration_failed", "注册失败，请稍后重试"
	}
}

func (s *Server) authRegister(w http.ResponseWriter, r *http.Request) {
	setPublicAuthHeaders(w)
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		previewError(w, http.StatusForbidden, "origin_forbidden", "请求来源无效")
		return
	}
	if s.origin != "" {
		if origin := r.Header.Get("Origin"); origin != "" && origin != s.origin {
			previewError(w, http.StatusForbidden, "origin_forbidden", "请求来源无效")
			return
		}
	}
	clientIP := registerClientIP(r)
	if !s.registrationLimiter().allow(clientIP) {
		previewError(w, http.StatusTooManyRequests, "rate_limited", "注册请求过于频繁，请稍后再试")
		return
	}
	var payload registerRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	input := creativestudio.RegisterInput{
		Username:    payload.Username,
		Secret:      payload.Password,
		AccountType: payload.AccountType,
		CompanyName: payload.CompanyName,
		DisplayName: payload.DisplayName,
		InviteCode:  payload.InviteCode,
		ClientIP:    clientIP,
	}
	account, token, err := s.registerAndIssueSession(r.Context(), input)
	if err != nil {
		status, reason, message := registerFailure(err)
		previewError(w, status, reason, message)
		return
	}
	s.setSessionCookie(w, token)
	orgID := ""
	if orgs, listErr := s.store.ListUserOrganizations(r.Context(), account.ID); listErr == nil && len(orgs) > 0 {
		orgID = orgs[0].Organization.ID
	}
	data := map[string]any{
		"userId":      account.ID,
		"id":          account.ID,
		"username":    account.Username,
		"accountType": account.AccountType,
		"role":        account.Role,
		"credits":     account.Credits,
	}
	if orgID != "" {
		data["orgId"] = orgID
	}
	mediaOK(w, data)
}

func (s *Server) registerAndIssueSession(ctx context.Context, input creativestudio.RegisterInput) (*creativestudio.Account, string, error) {
	if s == nil || s.store == nil {
		return nil, "", creativestudio.ErrInvalid
	}
	account, err := s.store.RegisterUser(ctx, input)
	if err != nil {
		return nil, "", err
	}
	token, err := s.store.IssueSession(ctx, account.ID, registerSessionTTL)
	if err != nil {
		return nil, "", err
	}
	return account, token, nil
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string) {
	secure := strings.HasPrefix(s.origin, "https://")
	http.SetCookie(w, &http.Cookie{
		Name: "creative_session", Value: token, Path: "/", MaxAge: 43200,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode,
	})
}

// submitRegisterForm handles the no-JS form flow with the same CSRF, origin,
// validation and session semantics as POST /api/auth/register.
func (s *Server) submitRegisterForm(w http.ResponseWriter, r *http.Request) {
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/x-www-form-urlencoded" {
		http.Error(w, "请求格式错误", http.StatusBadRequest)
		return
	}
	if s.origin == "" || r.Header.Get("Origin") != s.origin {
		http.Error(w, "请求来源无效", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "请求格式错误", http.StatusBadRequest)
		return
	}
	cookie, err := r.Cookie("creative_preview_csrf")
	if err != nil || len(cookie.Value) != 64 || len(r.PostForm["csrf"]) != 1 ||
		subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(r.PostForm.Get("csrf"))) != 1 {
		http.Redirect(w, r, "/?notice=expired", http.StatusSeeOther)
		return
	}
	readField := func(name string, required bool) (string, bool) {
		values := r.PostForm[name]
		if len(values) == 0 {
			return "", !required
		}
		if len(values) != 1 {
			return "", false
		}
		return values[0], true
	}
	accountType, ok0 := readField("accountType", false)
	username, ok1 := readField("username", true)
	password, ok2 := readField("password", true)
	inviteCode, ok3 := readField("inviteCode", false)
	companyName, ok4 := readField("companyName", false)
	displayName, ok5 := readField("displayName", false)
	if !(ok0 && ok1 && ok2 && ok3 && ok4 && ok5) {
		http.Redirect(w, r, "/?notice=register_failed", http.StatusSeeOther)
		return
	}
	clientIP := registerClientIP(r)
	if !s.registrationLimiter().allow(clientIP) {
		http.Redirect(w, r, "/?notice=rate_limited", http.StatusSeeOther)
		return
	}
	_, token, err := s.registerAndIssueSession(r.Context(), creativestudio.RegisterInput{
		Username: username, Secret: password, AccountType: accountType,
		CompanyName: companyName, DisplayName: displayName, InviteCode: inviteCode, ClientIP: clientIP,
	})
	if err != nil {
		_, reason, _ := registerFailure(err)
		switch reason {
		case "registration_closed", "invite_code_invalid", "org_name_taken", "username_taken", "org_seat_limit":
			http.Redirect(w, r, "/?notice="+reason, http.StatusSeeOther)
		default:
			http.Redirect(w, r, "/?notice=register_failed", http.StatusSeeOther)
		}
		return
	}
	s.setSessionCookie(w, token)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
