package creativepreview

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	"infinite-canvas/backend/internal/creativestudio"
)

type adminOrganizationDTO struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Status           string    `json:"status"`
	SeatLimit        int       `json:"seatLimit"`
	MemberCount      int64     `json:"memberCount"`
	Credits          int64     `json:"credits"`
	DiscountBps      int       `json:"discountBps"`
	ConcurrencyLimit int       `json:"concurrencyLimit"`
	ContactName      string    `json:"contactName"`
	OwnerUserID      string    `json:"ownerUserId"`
	OwnerUsername    string    `json:"ownerUsername"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

type adminOrgMemberDTO struct {
	OrgID        string    `json:"orgId"`
	UserID       string    `json:"userId"`
	Username     string    `json:"username"`
	DisplayName  string    `json:"displayName"`
	OrgRole      string    `json:"orgRole"`
	MonthlyQuota int64     `json:"monthlyQuota"`
	MonthlyUsed  int64     `json:"monthlyUsed"`
	Status       string    `json:"status"`
	Disabled     bool      `json:"disabled"`
	JoinedAt     time.Time `json:"joinedAt"`
}

type adminInviteDTO struct {
	Code         string     `json:"code"`
	Kind         string     `json:"kind"`
	OrgID        string     `json:"orgId"`
	OrgName      string     `json:"orgName,omitempty"`
	MaxUses      int        `json:"maxUses"`
	UsedCount    int        `json:"usedCount"`
	BonusCredits int64      `json:"bonusCredits"`
	ExpiresAt    *time.Time `json:"expiresAt,omitempty"`
	Disabled     bool       `json:"disabled"`
	Note         string     `json:"note"`
	CreatedBy    string     `json:"createdBy"`
	CreatedAt    time.Time  `json:"createdAt"`
}

// ---------- Organization & invite mappers ----------

type adminOrgMemberCount struct {
	OrgID string
	Count int64
}

func (s *Server) buildAdminOrgDTOs(ctx context.Context, rows []creativestudio.Organization) ([]adminOrganizationDTO, error) {
	result := make([]adminOrganizationDTO, 0, len(rows))
	if len(rows) == 0 {
		return result, nil
	}
	ids := make([]string, 0, len(rows))
	ownerIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
		if row.OwnerUserID != "" {
			ownerIDs = append(ownerIDs, row.OwnerUserID)
		}
	}
	var counts []adminOrgMemberCount
	if err := s.store.DB().WithContext(ctx).Model(&creativestudio.OrgMember{}).
		Select("org_id, COUNT(*) AS count").Where("org_id IN ?", ids).Group("org_id").Scan(&counts).Error; err != nil {
		return nil, err
	}
	countByOrg := make(map[string]int64, len(counts))
	for _, row := range counts {
		countByOrg[row.OrgID] = row.Count
	}
	owners := map[string]string{}
	if len(ownerIDs) > 0 {
		var accounts []creativestudio.Account
		if err := s.store.DB().WithContext(ctx).Select("id", "username").Where("id IN ?", ownerIDs).Find(&accounts).Error; err != nil {
			return nil, err
		}
		for _, a := range accounts {
			owners[a.ID] = a.Username
		}
	}
	for _, row := range rows {
		result = append(result, adminOrganizationDTO{
			ID: row.ID, Name: row.Name, Status: row.Status, SeatLimit: row.SeatLimit,
			MemberCount: countByOrg[row.ID], Credits: row.Credits, DiscountBps: row.DiscountBps,
			ConcurrencyLimit: row.ConcurrencyLimit, ContactName: row.ContactName,
			OwnerUserID: row.OwnerUserID, OwnerUsername: owners[row.OwnerUserID],
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
	}
	return result, nil
}

func (s *Server) loadAdminOrgDTO(ctx context.Context, orgID string) (*adminOrganizationDTO, error) {
	var org creativestudio.Organization
	if err := s.store.DB().WithContext(ctx).Where("id = ?", orgID).Take(&org).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, creativestudio.ErrNotFound
		}
		return nil, err
	}
	items, err := s.buildAdminOrgDTOs(ctx, []creativestudio.Organization{org})
	if err != nil {
		return nil, err
	}
	return &items[0], nil
}

func adminOrgMemberItems(rows []creativestudio.OrgMemberView) []adminOrgMemberDTO {
	result := make([]adminOrgMemberDTO, 0, len(rows))
	for _, row := range rows {
		result = append(result, adminOrgMemberDTO{
			OrgID: row.OrgID, UserID: row.UserID, Username: row.Username, DisplayName: row.DisplayName,
			OrgRole: row.OrgRole, MonthlyQuota: row.MonthlyQuota, MonthlyUsed: row.MonthlyUsed,
			Status: row.Status, Disabled: row.Status == "disabled", JoinedAt: row.JoinedAt,
		})
	}
	return result
}

func (s *Server) adminInviteItems(ctx context.Context, rows []creativestudio.InviteCode) ([]adminInviteDTO, error) {
	orgIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.OrgID != "" {
			orgIDs = append(orgIDs, row.OrgID)
		}
	}
	orgNames := map[string]string{}
	if len(orgIDs) > 0 {
		var orgs []creativestudio.Organization
		if err := s.store.DB().WithContext(ctx).Select("id", "name").Where("id IN ?", orgIDs).Find(&orgs).Error; err != nil {
			return nil, err
		}
		for _, org := range orgs {
			orgNames[org.ID] = org.Name
		}
	}
	result := make([]adminInviteDTO, 0, len(rows))
	for _, row := range rows {
		result = append(result, adminInviteDTO{
			Code: row.Code, Kind: row.Kind, OrgID: row.OrgID, OrgName: orgNames[row.OrgID],
			MaxUses: row.MaxUses, UsedCount: row.UsedCount, BonusCredits: row.BonusCredits,
			ExpiresAt: row.ExpiresAt, Disabled: row.Disabled, Note: row.Note,
			CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt,
		})
	}
	return result, nil
}

// ---------- Organizations ----------

func (s *Server) handleAdminListOrgs(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	page, size, err := adminQueryPaging(r, 20)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	query := r.URL.Query()
	rows, total, err := s.store.ListOrganizations(r.Context(), actor.ID, strings.TrimSpace(query.Get("query")), strings.TrimSpace(query.Get("status")), page, size)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	items, err := s.buildAdminOrgDTOs(r.Context(), rows)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, map[string]any{"orgs": items, "total": total, "page": page})
}

type adminOrgUpdateRequest struct {
	Name             *string `json:"name"`
	Status           *string `json:"status"`
	SeatLimit        *int    `json:"seatLimit"`
	DiscountBps      *int    `json:"discountBps"`
	ConcurrencyLimit *int    `json:"concurrencyLimit"`
	ContactName      *string `json:"contactName"`
}

func (s *Server) handleAdminUpdateOrg(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, orgID string) {
	var payload adminOrgUpdateRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	org, err := s.store.UpdateOrganization(r.Context(), actor.ID, orgID, creativestudio.OrgPatch{
		Name: payload.Name, Status: payload.Status, SeatLimit: payload.SeatLimit,
		DiscountBps: payload.DiscountBps, ConcurrencyLimit: payload.ConcurrencyLimit,
		ContactName: payload.ContactName,
	})
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	items, err := s.buildAdminOrgDTOs(r.Context(), []creativestudio.Organization{*org})
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, items[0])
}

func (s *Server) handleAdminAdjustOrgCredits(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, orgID string) {
	var payload adminCreditAdjustRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	if err := s.store.AdjustOrganizationCredits(r.Context(), actor.ID, orgID, payload.Delta, payload.Reason, payload.OperationID); err != nil {
		writeAdminDomainError(w, err)
		return
	}
	item, err := s.loadAdminOrgDTO(r.Context(), strings.TrimSpace(orgID))
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, item)
}

func (s *Server) handleAdminListOrgMembers(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, orgID string) {
	rows, err := s.store.ListOrgMembers(r.Context(), actor.ID, orgID)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, map[string]any{"members": adminOrgMemberItems(rows)})
}

type adminOrgMemberAddRequest struct {
	UserID       string `json:"userId"`
	OrgRole      string `json:"orgRole"`
	MonthlyQuota *int64 `json:"monthlyQuota"`
}

func (s *Server) handleAdminAddOrgMember(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, orgID string) {
	var payload adminOrgMemberAddRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	quota := int64(0)
	if payload.MonthlyQuota != nil {
		quota = *payload.MonthlyQuota
	}
	if err := s.store.AddOrgMember(r.Context(), actor.ID, orgID, payload.UserID, payload.OrgRole, quota); err != nil {
		writeAdminDomainError(w, err)
		return
	}
	rows, err := s.store.ListOrgMembers(r.Context(), actor.ID, orgID)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	for _, item := range adminOrgMemberItems(rows) {
		if item.UserID == strings.TrimSpace(payload.UserID) {
			mediaOK(w, item)
			return
		}
	}
	previewError(w, http.StatusNotFound, "not_found", "目标资源不存在")
}

type adminOrgMemberUpdateRequest struct {
	OrgRole      *string `json:"orgRole"`
	MonthlyQuota *int64  `json:"monthlyQuota"`
	Status       *string `json:"status"`
}

func (s *Server) handleAdminUpdateOrgMember(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, orgID, userID string) {
	var payload adminOrgMemberUpdateRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	rows, err := s.store.ListOrgMembers(r.Context(), actor.ID, orgID)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	var existing *creativestudio.OrgMemberView
	for i := range rows {
		if rows[i].UserID == strings.TrimSpace(userID) {
			existing = &rows[i]
			break
		}
	}
	if existing == nil {
		previewError(w, http.StatusNotFound, "not_found", "目标资源不存在")
		return
	}
	role := existing.OrgRole
	if payload.OrgRole != nil {
		role = *payload.OrgRole
	}
	quota := existing.MonthlyQuota
	if payload.MonthlyQuota != nil {
		quota = *payload.MonthlyQuota
	}
	status := existing.Status
	if payload.Status != nil {
		status = *payload.Status
	}
	if err := s.store.UpdateOrgMember(r.Context(), actor.ID, orgID, userID, role, quota, status); err != nil {
		writeAdminDomainError(w, err)
		return
	}
	rows, err = s.store.ListOrgMembers(r.Context(), actor.ID, orgID)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	for _, item := range adminOrgMemberItems(rows) {
		if item.UserID == strings.TrimSpace(userID) {
			mediaOK(w, item)
			return
		}
	}
	previewError(w, http.StatusNotFound, "not_found", "目标资源不存在")
}

// ---------- Invites & registration settings ----------

func (s *Server) handleAdminListInvites(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	page, size, err := adminQueryPaging(r, 20)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	rows, total, err := s.store.ListInviteCodes(r.Context(), actor.ID, page, size)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	items, err := s.adminInviteItems(r.Context(), rows)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, map[string]any{"invites": items, "total": total, "page": page})
}

type adminCreateInvitesRequest struct {
	Kind          string `json:"kind"`
	OrgID         string `json:"orgId"`
	MaxUses       int    `json:"maxUses"`
	Count         int    `json:"count"`
	BonusCredits  int64  `json:"bonusCredits"`
	ExpiresInDays *int   `json:"expiresInDays"`
	Note          string `json:"note"`
}

func (s *Server) handleAdminCreateInvites(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	var payload adminCreateInvitesRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	var expiresAt *time.Time
	if payload.ExpiresInDays != nil {
		days := *payload.ExpiresInDays
		if days < 1 || days > 3650 {
			writeAdminDomainError(w, creativestudio.ErrInvalid)
			return
		}
		value := time.Now().UTC().Add(time.Duration(days) * 24 * time.Hour)
		expiresAt = &value
	}
	rows, err := s.store.CreateInviteCodes(r.Context(), actor.ID, creativestudio.CreateInviteCodesInput{
		Kind: payload.Kind, OrgID: payload.OrgID, Count: payload.Count, MaxUses: payload.MaxUses,
		BonusCredits: payload.BonusCredits, ExpiresAt: expiresAt, Note: payload.Note,
	})
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	items, err := s.adminInviteItems(r.Context(), rows)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, map[string]any{"invites": items})
}

type adminInviteStatusRequest struct {
	Disabled bool `json:"disabled"`
}

func (s *Server) handleAdminSetInviteStatus(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, code string) {
	var payload adminInviteStatusRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	if err := s.store.SetInviteCodeDisabled(r.Context(), actor.ID, code, payload.Disabled); err != nil {
		writeAdminDomainError(w, err)
		return
	}
	var row creativestudio.InviteCode
	normalized := strings.ToUpper(strings.TrimSpace(code))
	if err := s.store.DB().WithContext(r.Context()).Where("code = ?", normalized).Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeAdminDomainError(w, creativestudio.ErrNotFound)
			return
		}
		writeAdminDomainError(w, err)
		return
	}
	items, err := s.adminInviteItems(r.Context(), []creativestudio.InviteCode{row})
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, items[0])
}

func (s *Server) handleAdminGetRegSettings(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	settings, err := s.store.GetRegistrationSettings(r.Context())
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, settings)
}

func (s *Server) handleAdminUpdateRegSettings(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	var payload creativestudio.RegistrationSettings
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	settings, err := s.store.UpdateRegistrationSettings(r.Context(), actor.ID, payload)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, settings)
}
