package creativepreview

import (
	"crypto/subtle"
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
)

type enterpriseApplicationDTO struct {
	ID           string     `json:"id"`
	CompanyName  string     `json:"companyName"`
	ContactName  string     `json:"contactName"`
	ContactPhone string     `json:"contactPhone"`
	ContactEmail string     `json:"contactEmail"`
	Note         string     `json:"note"`
	Status       string     `json:"status"`
	ReviewNote   string     `json:"reviewNote"`
	ReviewedBy   string     `json:"reviewedBy"`
	ReviewedAt   *time.Time `json:"reviewedAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

func enterpriseApplicationDTOFrom(row creativestudio.EnterpriseApplication) enterpriseApplicationDTO {
	return enterpriseApplicationDTO{
		ID:           row.ID,
		CompanyName:  row.CompanyName,
		ContactName:  row.ContactName,
		ContactPhone: row.ContactPhone,
		ContactEmail: row.ContactEmail,
		Note:         row.Note,
		Status:       row.Status,
		ReviewNote:   row.ReviewNote,
		ReviewedBy:   row.ReviewedBy,
		ReviewedAt:   row.ReviewedAt,
		CreatedAt:    row.CreatedAt,
		UpdatedAt:    row.UpdatedAt,
	}
}

// authPublicMutationAllowed shares the cross-site and Origin guards used by
// registration for unauthenticated public mutation endpoints.
func (s *Server) authPublicMutationAllowed(w http.ResponseWriter, r *http.Request) bool {
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		previewError(w, http.StatusForbidden, "origin_forbidden", "请求来源无效")
		return false
	}
	if s.origin != "" {
		if origin := r.Header.Get("Origin"); origin != "" && origin != s.origin {
			previewError(w, http.StatusForbidden, "origin_forbidden", "请求来源无效")
			return false
		}
	}
	return true
}

func (s *Server) authSubmitEnterpriseApplication(w http.ResponseWriter, r *http.Request) {
	setPublicAuthHeaders(w)
	if !s.authPublicMutationAllowed(w, r) {
		return
	}
	if !s.registrationLimiter().allow(registerClientIP(r)) {
		previewError(w, http.StatusTooManyRequests, "rate_limited", "提交过于频繁，请稍后再试")
		return
	}
	var payload creativestudio.EnterpriseApplicationInput
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	row, err := s.store.SubmitEnterpriseApplication(r.Context(), payload)
	if err != nil {
		switch {
		case errors.Is(err, creativestudio.ErrOrgNameTaken):
			previewError(w, http.StatusConflict, "org_name_taken", "该公司名称已有企业空间，请联系公司管理员邀请加入")
		case errors.Is(err, creativestudio.ErrConflict):
			previewError(w, http.StatusConflict, "application_exists", "该公司已有待审核的入驻申请，请耐心等待运营人员联系")
		case errors.Is(err, creativestudio.ErrInvalid):
			previewError(w, http.StatusBadRequest, "invalid_input", "请完整填写公司名称、联系人、联系电话，并核对格式")
		default:
			previewError(w, http.StatusInternalServerError, "application_failed", "提交失败，请稍后重试")
		}
		return
	}
	mediaOK(w, map[string]any{
		"id":          row.ID,
		"companyName": row.CompanyName,
		"status":      row.Status,
		"createdAt":   row.CreatedAt,
	})
}

func (s *Server) handleAdminListEnterpriseApplications(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	page, size, err := adminQueryPaging(r, 20)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	query := r.URL.Query()
	rows, total, err := s.store.ListEnterpriseApplications(r.Context(), actor.ID, strings.TrimSpace(query.Get("status")), strings.TrimSpace(query.Get("query")), page, size)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	items := make([]enterpriseApplicationDTO, 0, len(rows))
	for _, row := range rows {
		items = append(items, enterpriseApplicationDTOFrom(row))
	}
	mediaOK(w, map[string]any{"applications": items, "total": total, "page": page})
}

type adminReviewEnterpriseApplicationRequest struct {
	Decision string `json:"decision"`
	Note     string `json:"note"`
}

func (s *Server) handleAdminReviewEnterpriseApplication(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, applicationID string) {
	var payload adminReviewEnterpriseApplicationRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	row, org, invite, err := s.store.ReviewEnterpriseApplication(r.Context(), actor.ID, applicationID, payload.Decision, payload.Note)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	data := map[string]any{
		"application": enterpriseApplicationDTOFrom(*row),
	}
	if org != nil {
		if dto, mapErr := s.loadAdminOrgDTO(r.Context(), org.ID); mapErr == nil {
			data["organization"] = dto
		}
	}
	if invite != nil {
		data["inviteCode"] = map[string]any{
			"code":      invite.Code,
			"kind":      invite.Kind,
			"orgId":     invite.OrgID,
			"maxUses":   invite.MaxUses,
			"usedCount": invite.UsedCount,
			"note":      invite.Note,
			"createdAt": invite.CreatedAt,
		}
	}
	mediaOK(w, data)
}

// submitEnterpriseApplicationForm handles the no-JS enterprise application
// flow with the same CSRF, origin and rate-limit rules as the JSON API.
func (s *Server) submitEnterpriseApplicationForm(w http.ResponseWriter, r *http.Request) {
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
		http.Redirect(w, r, "/?notice=expired#enterprise", http.StatusSeeOther)
		return
	}
	readField := func(name string) (string, bool) {
		values := r.PostForm[name]
		if len(values) == 0 {
			return "", true
		}
		if len(values) != 1 {
			return "", false
		}
		return values[0], true
	}
	companyName, ok0 := readField("companyName")
	contactName, ok1 := readField("contactName")
	contactPhone, ok2 := readField("contactPhone")
	contactEmail, ok3 := readField("contactEmail")
	note, ok4 := readField("note")
	if !(ok0 && ok1 && ok2 && ok3 && ok4) {
		http.Redirect(w, r, "/?notice=enterprise_failed#enterprise", http.StatusSeeOther)
		return
	}
	if !s.registrationLimiter().allow(registerClientIP(r)) {
		http.Redirect(w, r, "/?notice=rate_limited#enterprise", http.StatusSeeOther)
		return
	}
	_, err = s.store.SubmitEnterpriseApplication(r.Context(), creativestudio.EnterpriseApplicationInput{
		CompanyName: companyName, ContactName: contactName, ContactPhone: contactPhone,
		ContactEmail: contactEmail, Note: note,
	})
	if err != nil {
		notice := "enterprise_failed"
		switch {
		case errors.Is(err, creativestudio.ErrOrgNameTaken):
			notice = "org_name_taken"
		case errors.Is(err, creativestudio.ErrConflict):
			notice = "application_exists"
		case errors.Is(err, creativestudio.ErrInvalid):
			notice = "invalid_input"
		}
		http.Redirect(w, r, "/?notice="+notice+"#enterprise", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/?notice=enterprise_submitted#enterprise", http.StatusSeeOther)
}
