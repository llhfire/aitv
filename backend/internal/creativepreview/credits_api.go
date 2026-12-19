package creativepreview

import (
	"net/http"
	"strconv"
	"strings"

	"infinite-canvas/backend/internal/creativestudio"
)

// serveCreditsLedger exposes the signed-in account's own credit statement.
// Only the session account is read; there is no target account parameter.
func (s *Server) serveCreditsLedger(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/api/credits/ledger" {
		return false
	}
	account, ok := s.authorizePreviewAccount(w, r)
	if !ok {
		return true
	}
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
		return true
	}
	page, pageSize := 1, 20
	if raw := strings.TrimSpace(r.URL.Query().Get("page")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100000 {
			previewError(w, http.StatusBadRequest, "invalid_params", "页码无效")
			return true
		}
		page = parsed
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("pageSize")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			previewError(w, http.StatusBadRequest, "invalid_params", "每页条数无效")
			return true
		}
		pageSize = parsed
	}
	result, err := s.store.ListOwnLedger(r.Context(), account.ID, page, pageSize)
	if err != nil {
		switch err {
		case creativestudio.ErrNotFound:
			previewError(w, http.StatusNotFound, "not_found", "账号不存在")
		case creativestudio.ErrInvalid:
			previewError(w, http.StatusBadRequest, "invalid_params", "请求参数无效")
		default:
			previewError(w, http.StatusInternalServerError, "ledger_unavailable", "积分流水暂时无法读取")
		}
		return true
	}
	mediaOK(w, result)
	return true
}
