package creativepreview

import (
	"context"
	"net/http"
	"strings"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
)

// ---------- DTOs (field names mirror web/src/services/api/creative-admin.ts) ----------

type adminCreateUserResponse struct {
	creativestudio.AdminAccountItem
	Account creativestudio.AdminAccountItem `json:"account"`
}

type adminUserOrgMembershipDTO struct {
	OrgID        string    `json:"orgId"`
	OrgName      string    `json:"orgName"`
	OrgRole      string    `json:"orgRole"`
	MonthlyQuota int64     `json:"monthlyQuota"`
	MonthlyUsed  int64     `json:"monthlyUsed"`
	Status       string    `json:"status"`
	JoinedAt     time.Time `json:"joinedAt"`
}

type adminLedgerItemDTO struct {
	ID           string    `json:"id"`
	UserID       string    `json:"userId"`
	Delta        int64     `json:"delta"`
	BalanceAfter int64     `json:"balanceAfter"`
	Reason       string    `json:"reason"`
	OperatorID   string    `json:"operatorId,omitempty"`
	OperatorName string    `json:"operatorName,omitempty"`
	OperationID  string    `json:"operationId,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
}

type adminAccountDetailDTO struct {
	Account            creativestudio.AdminAccountItem `json:"account"`
	Organizations      []adminUserOrgMembershipDTO     `json:"organizations"`
	ActiveSessionCount int64                           `json:"activeSessionCount"`
	RecentLedger       []adminLedgerItemDTO            `json:"recentLedger"`
}

// ---------- Mappers ----------

func (s *Server) loadAdminAccountItem(ctx context.Context, actorID, userID string) (creativestudio.AdminAccountItem, bool, error) {
	detail, err := s.store.GetAccountDetail(ctx, actorID, userID)
	if err != nil {
		return creativestudio.AdminAccountItem{}, false, err
	}
	return detail.Account, true, nil
}

func (s *Server) adminAccountDetailDTO(ctx context.Context, detail *creativestudio.AccountDetail) adminAccountDetailDTO {
	orgs := make([]adminUserOrgMembershipDTO, 0, len(detail.Organizations))
	for _, membership := range detail.Organizations {
		orgs = append(orgs, adminUserOrgMembershipDTO{
			OrgID:        membership.Organization.ID,
			OrgName:      membership.Organization.Name,
			OrgRole:      membership.OrgRole,
			MonthlyQuota: membership.MonthlyQuota,
			MonthlyUsed:  membership.MonthlyUsed,
			Status:       membership.Status,
			JoinedAt:     membership.JoinedAt,
		})
	}
	actorIDs := make([]string, 0, len(detail.RecentLedger))
	for _, entry := range detail.RecentLedger {
		if entry.ActorID != "" && entry.ActorID != "system" {
			actorIDs = append(actorIDs, entry.ActorID)
		}
	}
	names := map[string]string{}
	if len(actorIDs) > 0 {
		var accounts []creativestudio.Account
		if err := s.store.DB().WithContext(ctx).Select("id", "username").Where("id IN ?", actorIDs).Find(&accounts).Error; err == nil {
			for _, a := range accounts {
				names[a.ID] = a.Username
			}
		}
	}
	ledger := make([]adminLedgerItemDTO, 0, len(detail.RecentLedger))
	running := detail.Account.Credits
	for _, entry := range detail.RecentLedger {
		item := adminLedgerItemDTO{
			ID:           entry.ID,
			UserID:       entry.AccountID,
			Delta:        entry.Delta,
			BalanceAfter: running,
			Reason:       entry.Reason,
			OperationID:  entry.ID,
			CreatedAt:    entry.CreatedAt,
		}
		if entry.ActorID != "" {
			item.OperatorID = entry.ActorID
			if entry.ActorID == "system" {
				item.OperatorName = "系统"
			} else if name := names[entry.ActorID]; name != "" {
				item.OperatorName = name
			}
		}
		running -= entry.Delta
		ledger = append(ledger, item)
	}
	return adminAccountDetailDTO{
		Account:            detail.Account,
		Organizations:      orgs,
		ActiveSessionCount: detail.ActiveSessions,
		RecentLedger:       ledger,
	}
}

// ---------- Users ----------

func (s *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	page, size, err := adminQueryPaging(r, 20)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	query := r.URL.Query()
	items, total, err := s.store.ListAccountsFiltered(r.Context(), actor.ID, creativestudio.AccountFilter{
		Query: strings.TrimSpace(query.Get("query")), AccountType: strings.TrimSpace(query.Get("accountType")),
		Status: strings.TrimSpace(query.Get("status")), Role: strings.TrimSpace(query.Get("role")),
		OrgID: strings.TrimSpace(query.Get("orgId")),
		Page:  page, PageSize: size,
	})
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	if items == nil {
		items = []creativestudio.AdminAccountItem{}
	}
	mediaOK(w, map[string]any{"users": items, "total": total, "page": page})
}

type adminCreateUserRequest struct {
	Username       string `json:"username"`
	Password       string `json:"password"`
	Role           string `json:"role"`
	AccountType    string `json:"accountType"`
	DisplayName    string `json:"displayName"`
	CompanyName    string `json:"companyName"`
	OrgID          string `json:"orgId"`
	InitialCredits int64  `json:"initialCredits"`
}

func (s *Server) handleAdminCreateUser(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	var payload adminCreateUserRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	operationID := ""
	if payload.InitialCredits > 0 {
		suffix, err := randomHex()
		if err != nil {
			writeAdminDomainError(w, err)
			return
		}
		operationID = "admin-create-" + suffix[:16]
	}
	account, err := s.store.AdminCreateAccount(r.Context(), actor.ID, creativestudio.AdminCreateAccountInput{
		Username: payload.Username, Secret: payload.Password, Role: payload.Role,
		AccountType: payload.AccountType, DisplayName: payload.DisplayName,
		CompanyName: payload.CompanyName, OrgID: payload.OrgID,
		InitialCredits: payload.InitialCredits, OperationID: operationID,
	})
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	item, _, err := s.loadAdminAccountItem(r.Context(), actor.ID, account.ID)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, adminCreateUserResponse{AdminAccountItem: item, Account: item})
}

func (s *Server) handleAdminGetUser(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, userID string) {
	detail, err := s.store.GetAccountDetail(r.Context(), actor.ID, userID)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, s.adminAccountDetailDTO(r.Context(), detail))
}

type adminUserStatusRequest struct {
	Disabled bool   `json:"disabled"`
	Reason   string `json:"reason"`
}

func (s *Server) handleAdminSetUserStatus(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, userID string) {
	var payload adminUserStatusRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	if err := s.store.SetAccountDisabled(r.Context(), actor.ID, userID, payload.Disabled, payload.Reason); err != nil {
		writeAdminDomainError(w, err)
		return
	}
	item, _, err := s.loadAdminAccountItem(r.Context(), actor.ID, userID)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, item)
}

type adminResetPasswordRequest struct {
	Password string `json:"password"`
}

func (s *Server) handleAdminResetUserPassword(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, userID string) {
	var payload adminResetPasswordRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	if err := s.store.ResetAccountPassword(r.Context(), actor.ID, userID, payload.Password); err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, map[string]any{"reset": true})
}

func (s *Server) handleAdminKickUserSessions(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, userID string) {
	var payload struct{}
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	var sessions int64
	if err := s.store.DB().WithContext(r.Context()).Model(&creativestudio.Session{}).
		Where("account_id = ?", strings.TrimSpace(userID)).Count(&sessions).Error; err != nil {
		writeAdminDomainError(w, err)
		return
	}
	if err := s.store.RevokeAccountSessions(r.Context(), actor.ID, userID); err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, map[string]any{"kicked": sessions})
}

type adminCreditAdjustRequest struct {
	Delta       int64  `json:"delta"`
	Reason      string `json:"reason"`
	OperationID string `json:"operationId"`
}

func (s *Server) handleAdminAdjustUserCredits(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, userID string) {
	var payload adminCreditAdjustRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	if err := s.store.AdjustAccountCredits(r.Context(), actor.ID, userID, payload.Delta, payload.Reason, payload.OperationID); err != nil {
		writeAdminDomainError(w, err)
		return
	}
	item, _, err := s.loadAdminAccountItem(r.Context(), actor.ID, userID)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, item)
}
