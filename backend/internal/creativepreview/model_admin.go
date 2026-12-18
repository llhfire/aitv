package creativepreview

import (
	"crypto/subtle"
	"html/template"
	"infinite-canvas/backend/internal/creativestudio"
	"mime"
	"net/http"
	"strconv"
	"strings"
)

var modelTemplate = template.Must(template.ParseFS(pageFiles, "ui/models.html"))

type modelPageData struct {
	CSRF, Notice string
	Stages       []creativestudio.StageSummary
	Prices       []creativestudio.PriceSummary
	External     []creativestudio.ExternalConfigSummary
}

func (s *Server) serveModelAdmin(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/admin/models" && r.URL.Path != "/admin/models/save" && r.URL.Path != "/admin/models/verify" && r.URL.Path != "/admin/models/price" && r.URL.Path != "/admin/models/external" {
		return false
	}
	// With a mounted React workspace, /admin/models is a client-side console
	// route. Keep the legacy form page reachable via ?legacy=1 and keep the
	// legacy POST endpoints serving every existing form.
	if r.URL.Path == "/admin/models" && r.Method == http.MethodGet && s.ui != nil && r.URL.Query().Get("legacy") != "1" {
		return false
	}
	if s.modelKeyDir == "" {
		http.NotFound(w, r)
		return true
	}
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		http.Error(w, "请求来源无效", http.StatusForbidden)
		return true
	}
	account, err := s.store.AuthenticateRequest(r)
	if err != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return true
	}
	if account.Role != "admin" {
		http.Error(w, "无权访问", http.StatusForbidden)
		return true
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Vary", "Sec-Fetch-Site")
	if r.URL.Path == "/admin/models" && r.Method == http.MethodGet {
		csrf, err := s.csrfCookie(w, r)
		if err != nil {
			http.Error(w, "页面暂不可用", 500)
			return true
		}
		stages, err := s.store.ListStageModels(r.Context(), account.ID)
		if err != nil {
			http.Error(w, "配置暂不可用", 500)
			return true
		}
		prices, err := s.store.ListStagePrices(r.Context(), account.ID)
		if err != nil {
			http.Error(w, "配置暂不可用", 500)
			return true
		}
		external, err := s.store.ListExternalConfigs(r.Context(), account.ID)
		if err != nil {
			http.Error(w, "配置暂不可用", 500)
			return true
		}
		notices := map[string]string{"saved": "配置已保存，请验证模型后再使用。", "verified": "模型验证成功。", "priced": "阶段积分已保存。", "price-failed": "积分设置失败，请检查金额。", "save-failed": "保存失败，请检查阶段、模型、HTTPS 地址与密钥。", "verify-failed": "验证失败，请检查服务地址、密钥和模型目录。", "external-saved": "外部数据接口配置已保存。", "external-failed": "保存失败，请检查接口类型、HTTPS 地址与密钥。", "expired": "页面已过期，请刷新后重试。"}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		w.Header().Set("X-Frame-Options", "DENY")
		_ = modelTemplate.Execute(w, modelPageData{CSRF: csrf, Notice: notices[r.URL.Query().Get("notice")], Stages: stages, Prices: prices, External: external})
		return true
	}
	if r.Method != http.MethodPost || r.URL.Path == "/admin/models" {
		http.Error(w, "请求方法不支持", http.StatusMethodNotAllowed)
		return true
	}
	if s.origin == "" || r.Header.Get("Origin") != s.origin {
		http.Error(w, "请求来源无效", http.StatusForbidden)
		return true
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/x-www-form-urlencoded" {
		http.Error(w, "请求格式错误", http.StatusBadRequest)
		return true
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err = r.ParseForm(); err != nil {
		http.Error(w, "请求格式错误", http.StatusBadRequest)
		return true
	}
	cookie, err := r.Cookie("creative_preview_csrf")
	token := r.PostForm["csrf"]
	if err != nil || len(cookie.Value) != 64 || len(token) != 1 || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(token[0])) != 1 {
		http.Redirect(w, r, "/admin/models?notice=expired", http.StatusSeeOther)
		return true
	}
	if r.URL.Path == "/admin/models/external" {
		provider := r.PostForm["provider"]
		if len(provider) != 1 {
			http.Error(w, "请求格式错误", http.StatusBadRequest)
			return true
		}
		err = s.store.SaveExternalConfig(r.Context(), account.ID, s.modelKeyDir, strings.TrimSpace(provider[0]), r.PostForm.Get("endpoint"), r.PostForm.Get("key"))
		notice := "external-saved"
		if err != nil {
			notice = "external-failed"
		}
		http.Redirect(w, r, "/admin/models?notice="+notice, http.StatusSeeOther)
		return true
	}
	stage := r.PostForm["stage"]
	if len(stage) != 1 {
		http.Error(w, "请求格式错误", http.StatusBadRequest)
		return true
	}
	if r.URL.Path == "/admin/models/price" {
		amount, parseErr := strconv.ParseInt(r.PostForm.Get("amount"), 10, 64)
		notice := "priced"
		if len(r.PostForm["amount"]) != 1 || parseErr != nil || s.store.SaveStagePrice(r.Context(), account.ID, stage[0], amount) != nil {
			notice = "price-failed"
		}
		http.Redirect(w, r, "/admin/models?notice="+notice, http.StatusSeeOther)
		return true
	}
	if r.URL.Path == "/admin/models/verify" {
		err = s.store.VerifyStageModel(r.Context(), account.ID, s.modelKeyDir, stage[0], creativestudio.HTTPModelVerifier{})
		notice := "verified"
		if err != nil {
			notice = "verify-failed"
		}
		http.Redirect(w, r, "/admin/models?notice="+notice, http.StatusSeeOther)
		return true
	}
	if len(r.PostForm["model"]) != 1 || len(r.PostForm["endpoint"]) != 1 || len(r.PostForm["key"]) != 1 {
		http.Error(w, "请求格式错误", http.StatusBadRequest)
		return true
	}
	err = s.store.SaveStageModel(r.Context(), account.ID, s.modelKeyDir, creativestudio.StageInput{Stage: stage[0], Model: r.PostForm.Get("model"), Endpoint: r.PostForm.Get("endpoint"), Key: r.PostForm.Get("key")})
	notice := "saved"
	if err != nil {
		notice = "save-failed"
	}
	http.Redirect(w, r, "/admin/models?notice="+notice, http.StatusSeeOther)
	return true
}
