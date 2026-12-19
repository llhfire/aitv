package creativepreview

import (
	"errors"
	"net/http"
	"strings"

	"infinite-canvas/backend/internal/commerce"
)

const commerceSharePrefix = "/api/commerce/share/"

func validCommerceShareToken(token string) bool {
	token = strings.TrimSpace(token)
	if len(token) < 16 || len(token) > 64 || token != strings.TrimSpace(token) {
		return false
	}
	for _, r := range token {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func (s *Server) commerceShareProject(w http.ResponseWriter, r *http.Request, owner, projectID string) {
	project, found := s.loadCommerceProject(w, r, owner, projectID)
	if !found {
		return
	}
	switch r.Method {
	case http.MethodPost:
		if strings.TrimSpace(project.ShareToken) == "" {
			project.ShareToken = commerceRandomID("")
		}
	case http.MethodDelete:
		project.ShareToken = ""
	default:
		previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
		return
	}
	saved, err := s.commerceStore.UpdateProject(r.Context(), owner, project)
	if err != nil {
		writeCommerceStoreError(w, err)
		return
	}
	mediaOK(w, commerceProjectToDTO(saved))
}

func (s *Server) commercePublicShare(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if s.commerceStore == nil {
		previewError(w, http.StatusServiceUnavailable, "commerce_unavailable", "带货工作台服务不可用")
		return
	}
	token := strings.TrimPrefix(r.URL.Path, commerceSharePrefix)
	token = strings.TrimSuffix(token, "/")
	if !validCommerceShareToken(token) {
		previewError(w, http.StatusNotFound, "share_not_found", "分享链接不存在或已失效")
		return
	}
	project, err := s.commerceStore.GetProjectByShareToken(r.Context(), token)
	if err != nil {
		switch {
		case errors.Is(err, commerce.ErrNotFound), errors.Is(err, commerce.ErrInvalid):
			previewError(w, http.StatusNotFound, "share_not_found", "分享链接不存在或已失效")
		default:
			previewError(w, http.StatusInternalServerError, "commerce_store_failed", "数据读取失败")
		}
		return
	}
	mediaOK(w, commerceProjectToShareDTO(project))
}
