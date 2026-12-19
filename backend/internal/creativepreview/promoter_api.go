package creativepreview

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
)

func promoterAssignmentDTO(assignment creativestudio.PromotionAssignment) map[string]any {
	return map[string]any{
		"id":             assignment.ID,
		"promoterUserId": assignment.PromoterUserID,
		"productId":      assignment.ProductID,
		"productTitle":   assignment.ProductTitle,
		"shortTitle":     assignment.ShortTitle,
		"category":       assignment.Category,
		"shopName":       assignment.ShopName,
		"coverUrl":       assignment.CoverURL,
		"salePrice":      assignment.SalePrice,
		"note":           assignment.Note,
		"assignedBy":     assignment.AssignedBy,
		"createdAt":      assignment.CreatedAt,
		"updatedAt":      assignment.UpdatedAt,
	}
}

// servePromoterAPI exposes the promoter's own workbench data. The account is
// always taken from the authenticated session; no caller-supplied promoter ID
// is accepted, so promoters cannot read each other's assignments or stats.
func (s *Server) servePromoterAPI(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	if path != "/api/promoter" && !strings.HasPrefix(path, "/api/promoter/") {
		return false
	}
	account, ok := s.authorizePreviewAccount(w, r)
	if !ok {
		return true
	}
	if account.Role != "promoter" {
		previewError(w, http.StatusForbidden, "forbidden", "当前账号不是推广员账号")
		return true
	}
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
		return true
	}
	switch path {
	case "/api/promoter/assignments":
		views, err := s.store.ListPromoterAssignments(r.Context(), account.ID)
		if err != nil {
			s.writePromoterError(w, err)
			return true
		}
		items := make([]map[string]any, 0, len(views))
		for _, view := range views {
			item := promoterAssignmentDTO(view.PromotionAssignment)
			item["relatedProjectCount"] = view.RelatedProjectCount
			item["relatedVideoCount"] = view.RelatedVideoCount
			items = append(items, item)
		}
		mediaOK(w, map[string]any{"assignments": items, "total": len(items)})
	case "/api/promoter/stats":
		stats, err := s.store.PromoterStats(r.Context(), account.ID)
		if err != nil {
			s.writePromoterError(w, err)
			return true
		}
		mediaOK(w, stats)
	default:
		adminNotFound(w)
	}
	return true
}

func (s *Server) writePromoterError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, creativestudio.ErrForbidden):
		previewError(w, http.StatusForbidden, "forbidden", "当前账号不是推广员账号")
	case errors.Is(err, creativestudio.ErrInvalid):
		previewError(w, http.StatusBadRequest, "invalid_input", "请求参数无效")
	default:
		previewError(w, http.StatusInternalServerError, "promoter_unavailable", "推广数据暂时无法读取")
	}
}

type adminPromotionAssignmentDTO struct {
	ID             string    `json:"id"`
	PromoterUserID string    `json:"promoterUserId"`
	PromoterName   string    `json:"promoterName,omitempty"`
	ProductID      string    `json:"productId"`
	ProductTitle   string    `json:"productTitle"`
	ShortTitle     string    `json:"shortTitle"`
	Category       string    `json:"category"`
	ShopName       string    `json:"shopName"`
	CoverURL       string    `json:"coverUrl"`
	SalePrice      float64   `json:"salePrice"`
	Note           string    `json:"note"`
	AssignedBy     string    `json:"assignedBy"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

func (s *Server) adminPromotionDTOs(r *http.Request, rows []creativestudio.PromotionAssignment) ([]adminPromotionAssignmentDTO, error) {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.PromoterUserID)
	}
	names := map[string]string{}
	if len(ids) > 0 {
		var accounts []creativestudio.Account
		if err := s.store.DB().WithContext(r.Context()).Select("id", "username, display_name").Where("id IN ?", ids).Find(&accounts).Error; err != nil {
			return nil, err
		}
		for _, account := range accounts {
			if account.DisplayName != "" {
				names[account.ID] = account.DisplayName + "（" + account.Username + "）"
			} else {
				names[account.ID] = account.Username
			}
		}
	}
	items := make([]adminPromotionAssignmentDTO, 0, len(rows))
	for _, row := range rows {
		items = append(items, adminPromotionAssignmentDTO{
			ID:             row.ID,
			PromoterUserID: row.PromoterUserID,
			PromoterName:   names[row.PromoterUserID],
			ProductID:      row.ProductID,
			ProductTitle:   row.ProductTitle,
			ShortTitle:     row.ShortTitle,
			Category:       row.Category,
			ShopName:       row.ShopName,
			CoverURL:       row.CoverURL,
			SalePrice:      row.SalePrice,
			Note:           row.Note,
			AssignedBy:     row.AssignedBy,
			CreatedAt:      row.CreatedAt,
			UpdatedAt:      row.UpdatedAt,
		})
	}
	return items, nil
}

func (s *Server) handleAdminListPromotionAssignments(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	page, size, err := adminQueryPaging(r, 20)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	query := r.URL.Query()
	rows, total, err := s.store.ListPromotionAssignments(r.Context(), actor.ID, strings.TrimSpace(query.Get("promoterUserId")), strings.TrimSpace(query.Get("query")), page, size)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	items, err := s.adminPromotionDTOs(r, rows)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, map[string]any{"assignments": items, "total": total, "page": page})
}

func (s *Server) handleAdminCreatePromotionAssignment(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	var payload creativestudio.CreatePromotionAssignmentInput
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	row, err := s.store.CreatePromotionAssignment(r.Context(), actor.ID, payload)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	items, err := s.adminPromotionDTOs(r, []creativestudio.PromotionAssignment{*row})
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, map[string]any{"assignment": items[0]})
}

func (s *Server) handleAdminDeletePromotionAssignment(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, assignmentID string) {
	if err := s.store.DeletePromotionAssignment(r.Context(), actor.ID, assignmentID); err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, map[string]any{"deleted": true})
}

type adminSetRoleRequest struct {
	Role string `json:"role"`
}

func (s *Server) handleAdminSetUserRole(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, userID string) {
	var payload adminSetRoleRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	if err := s.store.SetAccountRole(r.Context(), actor.ID, userID, payload.Role); err != nil {
		writeAdminDomainError(w, err)
		return
	}
	item, _, err := s.loadAdminAccountItem(r.Context(), actor.ID, userID)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, map[string]any{"account": item, "user": item})
}
