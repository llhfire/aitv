package creativepreview

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"infinite-canvas/backend/internal/creativestudio"
)

// serveOperationsMetrics exposes a strict administrator-only operational
// snapshot: in-process task/HTTP counters plus runtime gauges.
func (s *Server) serveOperationsMetrics(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet {
		previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
		return true
	}
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		previewError(w, 403, "origin_forbidden", "请求来源无效")
		return true
	}
	actor, err := s.store.AuthenticateRequest(r)
	if err != nil {
		previewError(w, 401, "unauthenticated", "请先登录")
		return true
	}
	if actor.Role != "admin" {
		previewError(w, 403, "forbidden", "无权访问")
		return true
	}
	if r.Header.Get("X-Creative-Workspace-Id") != actor.ID {
		previewError(w, 409, "workspace_session_changed", "账号会话已变化，请重新打开工作区")
		return true
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	active := 0
	if s.tasks != nil {
		active = s.tasks.activeCount()
	}
	mediaOK(w, metrics.snapshot(active))
	return true
}

// serveOperationsAPI exposes the same administrator-only stores used by the
// existing operations pages, with tab binding and same-origin write checks.
func (s *Server) serveOperationsAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path == "/api/operations/metrics" {
		return s.serveOperationsMetrics(w, r)
	}
	if !strings.HasPrefix(r.URL.Path, "/api/creative-operations/") || r.URL.Path == "/api/creative-operations/data" {
		return false
	}
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		previewError(w, 403, "origin_forbidden", "请求来源无效")
		return true
	}
	actor, err := s.store.AuthenticateRequest(r)
	if err != nil {
		previewError(w, 401, "unauthenticated", "请先登录")
		return true
	}
	if actor.Role != "admin" {
		previewError(w, 403, "forbidden", "无权访问")
		return true
	}
	if r.Header.Get("X-Creative-Workspace-Id") != actor.ID {
		previewError(w, 409, "workspace_session_changed", "账号会话已变化，请重新打开工作区")
		return true
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	path := strings.TrimPrefix(r.URL.Path, "/api/creative-operations/")
	if r.Method == http.MethodGet {
		switch path {
		case "models":
			models, e := s.store.ListStageModels(r.Context(), actor.ID)
			if e != nil {
				break
			}
			prices, e := s.store.ListStagePrices(r.Context(), actor.ID)
			if e != nil {
				break
			}
			mediaOK(w, map[string]any{"models": models, "prices": prices})
			return true
		case "accounts":
			page := 1
			if raw := r.URL.Query().Get("page"); raw != "" {
				page, err = strconv.Atoi(raw)
			}
			if err != nil || page < 1 || page > 100000 {
				previewError(w, 400, "invalid_page", "页码无效")
				return true
			}
			accounts, total, e := s.store.ListAccountsPage(r.Context(), actor.ID, page, 30)
			if e != nil {
				break
			}
			mediaOK(w, map[string]any{"accounts": accounts, "total": total, "page": page})
			return true
		default:
			http.NotFound(w, r)
			return true
		}
		previewError(w, 503, "operations_unavailable", "运营数据暂不可用")
		return true
	}
	if r.Method != http.MethodPost {
		http.Error(w, "方法不允许", http.StatusMethodNotAllowed)
		return true
	}
	if s.origin == "" || r.Header.Get("Origin") != s.origin {
		previewError(w, 403, "origin_forbidden", "请求来源无效")
		return true
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	defer r.Body.Close()
	decode := func(v any) bool {
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
	}
	switch path {
	case "models/save":
		var in struct {
			Stage    string `json:"stage"`
			Model    string `json:"model"`
			Endpoint string `json:"endpoint"`
			Key      string `json:"key"`
		}
		if !decode(&in) {
			err = creativestudio.ErrInvalid
			break
		}
		err = s.store.SaveStageModel(r.Context(), actor.ID, s.modelKeyDir, creativestudio.StageInput{Stage: in.Stage, Model: in.Model, Endpoint: in.Endpoint, Key: in.Key})
	case "models/verify":
		var in struct {
			Stage string `json:"stage"`
		}
		if !decode(&in) {
			err = creativestudio.ErrInvalid
			break
		}
		err = s.store.VerifyStageModel(r.Context(), actor.ID, s.modelKeyDir, in.Stage, creativestudio.HTTPModelVerifier{})
	case "models/price":
		var in struct {
			Stage  string `json:"stage"`
			Amount *int64 `json:"amount"`
		}
		if !decode(&in) || in.Amount == nil {
			err = creativestudio.ErrInvalid
			break
		}
		err = s.store.SaveStagePrice(r.Context(), actor.ID, in.Stage, *in.Amount)
	case "accounts/create":
		var in struct {
			Username string `json:"username"`
			Secret   string `json:"secret"`
		}
		if !decode(&in) {
			err = creativestudio.ErrInvalid
			break
		}
		err = s.store.CreateAccount(r.Context(), actor.ID, in.Username, in.Secret)
	case "accounts/grant":
		var in struct {
			AccountID   string `json:"accountId"`
			OperationID string `json:"operationId"`
			Reason      string `json:"reason"`
			Amount      *int64 `json:"amount"`
		}
		if !decode(&in) || in.Amount == nil {
			err = creativestudio.ErrInvalid
			break
		}
		err = s.store.Grant(r.Context(), actor.ID, in.AccountID, in.OperationID, in.Reason, *in.Amount)
	default:
		http.NotFound(w, r)
		return true
	}
	if err != nil {
		previewError(w, 400, "operation_failed", "操作未完成，请检查输入与配置后重试")
		return true
	}
	mediaOK(w, map[string]bool{"ok": true})
	return true
}
