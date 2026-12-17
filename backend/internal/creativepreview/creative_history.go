package creativepreview

import (
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) serveCreativeHistory(w http.ResponseWriter, r *http.Request) bool {
	prefix := "/api/creative-history/tasks/"
	isDetail := strings.HasPrefix(r.URL.Path, prefix) && strings.HasSuffix(r.URL.Path, "/detail")
	if r.URL.Path != "/api/creative-history/tasks" && !isDetail {
		return false
	}
	if r.Method != http.MethodGet {
		http.Error(w, "方法不允许", http.StatusMethodNotAllowed)
		return true
	}
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		previewError(w, 403, "origin_forbidden", "请求来源无效")
		return true
	}
	a, err := s.store.AuthenticateRequest(r)
	if err != nil {
		previewError(w, 401, "unauthenticated", "请先登录")
		return true
	}
	if r.Header.Get("X-Creative-Workspace-Id") != a.ID {
		previewError(w, 409, "workspace_session_changed", "账号会话已变化，请重新打开工作区")
		return true
	}
	if isDetail {
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, prefix), "/detail")
		if !canvasID.MatchString(id) {
			http.NotFound(w, r)
			return true
		}
		data, err := s.store.CreativeHistoryDetails(r.Context(), s.modelKeyDir, a.ID, id)
		if err != nil {
			http.NotFound(w, r)
			return true
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mediaOK(w, data)
		return true
	}
	page, size := 1, 30
	if v := r.URL.Query().Get("page"); v != "" {
		page, err = strconv.Atoi(v)
		if err != nil {
			previewError(w, 400, "invalid_page", "页码无效")
			return true
		}
	}
	if v := r.URL.Query().Get("pageSize"); v != "" {
		size, err = strconv.Atoi(v)
		if err != nil {
			previewError(w, 400, "invalid_page", "页码无效")
			return true
		}
	}
	if page < 1 || page > 100000 || size < 1 || size > 100 {
		previewError(w, 400, "invalid_page", "页码无效")
		return true
	}
	rows, more, err := s.store.ListCreativeHistory(r.Context(), a.ID, page, size)
	if err != nil {
		previewError(w, 500, "history_unavailable", "历史任务暂不可用")
		return true
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	mediaOK(w, map[string]any{"tasks": rows, "hasMore": more, "page": page})
	return true
}
