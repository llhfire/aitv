package creativepreview

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"html/template"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"infinite-canvas/backend/internal/creativestudio"
)

//go:embed ui/index.html ui/legacy.html ui/models.html ui/preview.css ui/preview.js ui/logo.svg
var pageFiles embed.FS

var pageTemplate = template.Must(template.ParseFS(pageFiles, "ui/index.html"))

type pageData struct {
	User                         *creativestudio.Account
	Accounts                     []creativestudio.Account
	IsAdmin                      bool
	CanvasAvailable              bool
	LegacyAvailable              bool
	OneClickAvailable            bool
	CSRF, OperationID, Notice    string
	Page, PreviousPage, NextPage int
	HasPrevious, HasNext         bool
	Total                        int64
	RegistrationMode             string
	RegisterNotice               bool
	EnterpriseNotice             bool
}

func randomHex() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *Server) csrfCookie(w http.ResponseWriter, r *http.Request) (string, error) {
	if cookie, err := r.Cookie("creative_preview_csrf"); err == nil && len(cookie.Value) == 64 {
		if _, err := hex.DecodeString(cookie.Value); err == nil {
			return cookie.Value, nil
		}
	}
	token, err := randomHex()
	if err != nil {
		return "", err
	}
	http.SetCookie(w, &http.Cookie{Name: "creative_preview_csrf", Value: token, Path: "/", HttpOnly: true, Secure: strings.HasPrefix(s.origin, "https://"), SameSite: http.SameSiteStrictMode, MaxAge: 3600})
	return token, nil
}

func (s *Server) servePages(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet && (r.URL.Path == "/creative-preview.css" || r.URL.Path == "/creative-preview.js" || r.URL.Path == "/creative-preview-logo.svg") {
		name, contentType := "ui/preview.css", "text/css; charset=utf-8"
		if r.URL.Path == "/creative-preview.js" {
			name, contentType = "ui/preview.js", "text/javascript; charset=utf-8"
		}
		if r.URL.Path == "/creative-preview-logo.svg" {
			name, contentType = "ui/logo.svg", "image/svg+xml"
		}
		data, err := pageFiles.ReadFile(name)
		if err != nil {
			http.NotFound(w, r)
			return true
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
		return true
	}
	if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/form/") {
		s.submitForm(w, r)
		return true
	}
	if r.Method != http.MethodGet || r.URL.Path != "/" {
		return false
	}
	// Once authenticated, the workspace is the product home. Keep the prior
	// account page reachable for existing operational forms and their notices.
	if s.ui != nil && r.URL.Query().Get("legacy") != "1" && r.URL.Query().Get("notice") == "" {
		if account, err := s.store.AuthenticateRequest(r); err == nil && account != nil {
			http.Redirect(w, r, "/canvas", http.StatusSeeOther)
			return true
		}
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; img-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	csrf, err := s.csrfCookie(w, r)
	if err != nil {
		http.Error(w, "暂时无法加载页面", http.StatusInternalServerError)
		return true
	}
	data := pageData{CSRF: csrf, CanvasAvailable: s.ui != nil, LegacyAvailable: s.legacy != nil, OneClickAvailable: s.oneclick != nil, RegistrationMode: "invite_only"}
	if settings, settingsErr := s.store.GetRegistrationSettings(r.Context()); settingsErr == nil && settings.Mode != "" {
		data.RegistrationMode = settings.Mode
	}
	data.User, _ = s.store.AuthenticateRequest(r)
	if data.User != nil && data.User.Role == "admin" {
		data.IsAdmin = true
		data.Page = 1
		if raw := r.URL.Query().Get("page"); raw != "" {
			data.Page, err = strconv.Atoi(raw)
			if err != nil || data.Page < 1 || data.Page > 100000 {
				http.Error(w, "页码无效", http.StatusBadRequest)
				return true
			}
		}
		data.Accounts, data.Total, err = s.store.ListAccountsPage(r.Context(), data.User.ID, data.Page, 50)
		data.PreviousPage, data.NextPage = data.Page-1, data.Page+1
		data.HasPrevious, data.HasNext = data.Page > 1, int64(data.Page)*50 < data.Total
		if err == nil {
			data.OperationID, err = randomHex()
		}
		if err != nil {
			http.Error(w, "无法加载账号列表", http.StatusInternalServerError)
			return true
		}
	}
	notices := map[string]string{
		"login": "用户名或密码不正确，或登录次数过多。", "create": "创建账号失败，请检查用户名和密码。",
		"credits": "积分调整失败，请检查输入后重试。", "expired": "页面已过期，请重新提交。",
		"created": "账号已创建。", "granted": "积分已增加。",
		"registration_closed": "当前暂未开放自主注册，请联系运营人员开通。",
		"invite_code_invalid": "邀请码无效、已过期或已用尽。",
		"org_name_taken":      "该公司名称已被注册，请核对或联系公司管理员邀请加入。",
		"username_taken":      "该用户名已被占用。", "org_seat_limit": "该企业席位已满。",
		"invalid_input": "注册信息不完整或格式不正确。", "register_failed": "注册失败，请稍后重试。",
		"rate_limited":         "注册请求过于频繁，请稍后再试。",
		"enterprise_submitted": "企业入驻申请已提交，运营人员审核后会联系您并提供企业邀请码。",
		"application_exists":   "该公司已有待审核的入驻申请，请耐心等待运营人员处理。",
		"enterprise_failed":    "企业入驻申请提交失败，请稍后重试。",
	}
	noticeKey := r.URL.Query().Get("notice")
	data.Notice = notices[noticeKey]
	switch noticeKey {
	case "registration_closed", "invite_code_invalid", "org_name_taken", "username_taken", "org_seat_limit", "invalid_input", "register_failed", "rate_limited":
		data.RegisterNotice = true
	}
	if noticeKey == "enterprise_submitted" || noticeKey == "application_exists" || noticeKey == "enterprise_failed" {
		data.EnterpriseNotice = true
	}
	if err := pageTemplate.Execute(w, data); err != nil {
		return true
	}
	return true
}

type capturedResponse struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func (c *capturedResponse) Header() http.Header { return c.header }
func (c *capturedResponse) WriteHeader(code int) {
	if c.status == 0 {
		c.status = code
	}
}
func (c *capturedResponse) Write(p []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	return c.body.Write(p)
}

func (s *Server) submitForm(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/form/register" {
		s.submitRegisterForm(w, r)
		return
	}
	if r.URL.Path == "/form/enterprise-application" {
		s.submitEnterpriseApplicationForm(w, r)
		return
	}
	paths := map[string]string{"/form/login": "/creative-auth/login", "/form/logout": "/creative-auth/logout", "/form/accounts": "/creative-admin/accounts", "/form/credits": "/creative-admin/credits"}
	target, ok := paths[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/x-www-form-urlencoded" {
		http.Error(w, "请求格式错误", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "请求格式错误", http.StatusBadRequest)
		return
	}
	cookie, err := r.Cookie("creative_preview_csrf")
	if err != nil || len(cookie.Value) != 64 || len(r.PostForm["csrf"]) != 1 || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(r.PostForm.Get("csrf"))) != 1 {
		http.Redirect(w, r, "/?notice=expired", http.StatusSeeOther)
		return
	}
	values := map[string]any{}
	fields := map[string][]string{"/form/login": {"username", "secret"}, "/form/accounts": {"username", "secret"}, "/form/credits": {"accountId", "amount", "reason", "operationId"}}
	for _, key := range fields[r.URL.Path] {
		v := r.PostForm[key]
		if len(v) != 1 {
			http.Error(w, "请求格式错误", http.StatusBadRequest)
			return
		}
		values[key] = v[0]
	}
	if r.URL.Path == "/form/credits" {
		amount, err := strconv.ParseInt(values["amount"].(string), 10, 64)
		if err != nil {
			http.Redirect(w, r, "/?notice=credits", http.StatusSeeOther)
			return
		}
		values["amount"] = amount
	}
	body, err := json.Marshal(values)
	if err != nil {
		http.Error(w, "请求格式错误", http.StatusBadRequest)
		return
	}
	req := r.Clone(r.Context())
	u := *r.URL
	u.Path, u.RawPath, u.RawQuery = target, "", ""
	req.URL = &u
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	req.Header = r.Header.Clone()
	req.Header.Set("Content-Type", "application/json")
	result := &capturedResponse{header: make(http.Header)}
	s.accounts.ServeHTTP(result, req)
	if result.status >= 200 && result.status < 300 {
		for _, value := range result.header.Values("Set-Cookie") {
			w.Header().Add("Set-Cookie", value)
		}
		next := "/"
		if r.URL.Path == "/form/login" && s.ui != nil {
			next = "/canvas"
		}
		if r.URL.Path == "/form/accounts" {
			next = "/?notice=created"
		}
		if r.URL.Path == "/form/credits" {
			next = "/?notice=granted"
		}
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	notice := "login"
	if r.URL.Path == "/form/accounts" {
		notice = "create"
	}
	if r.URL.Path == "/form/credits" {
		notice = "credits"
	}
	if r.URL.Path == "/form/logout" {
		http.Error(w, "退出失败，请重试", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/?notice="+notice, http.StatusSeeOther)
}
