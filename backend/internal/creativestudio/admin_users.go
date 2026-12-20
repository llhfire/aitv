package creativestudio

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
)

type AdminCreateAccountInput struct {
	Username       string `json:"username"`
	Secret         string `json:"secret"`
	Role           string `json:"role"`
	AccountType    string `json:"accountType"`
	DisplayName    string `json:"displayName"`
	CompanyName    string `json:"companyName"`
	OrgID          string `json:"orgId"`
	InitialCredits int64  `json:"initialCredits"`
	OperationID    string `json:"operationId"`
}

type AccountFilter struct {
	Query       string `json:"query"`
	AccountType string `json:"accountType"`
	Status      string `json:"status"`
	Role        string `json:"role"`
	OrgID       string `json:"orgId"`
	Page        int    `json:"page"`
	PageSize    int    `json:"pageSize"`
}

type AdminAccountItem struct {
	ID                 string     `json:"id"`
	Username           string     `json:"username"`
	DisplayName        string     `json:"displayName"`
	Role               string     `json:"role"`
	AccountType        string     `json:"accountType"`
	RegisterSource     string     `json:"registerSource"`
	Disabled           bool       `json:"disabled"`
	DisabledReason     string     `json:"disabledReason"`
	DisabledAt         *time.Time `json:"disabledAt,omitempty"`
	MustChangePassword bool       `json:"mustChangePassword"`
	Credits            int64      `json:"credits"`
	LastLoginAt        *time.Time `json:"lastLoginAt,omitempty"`
	LastLoginIP        string     `json:"lastLoginIp"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
	OrgID              string     `json:"orgId"`
	OrgName            string     `json:"orgName"`
	OrgRole            string     `json:"orgRole"`
}

type AccountDetail struct {
	Account        AdminAccountItem `json:"account"`
	Organizations  []OrgMembership  `json:"organizations"`
	ActiveSessions int64            `json:"activeSessions"`
	RecentLedger   []Ledger         `json:"recentLedger"`
}

const adminAccountSelect = "id, username, display_name, role, account_type, register_source, disabled, disabled_reason, disabled_at, must_change_password, credits, last_login_at, last_login_ip, created_at, updated_at"

type accountOrgLink struct {
	UserID  string `gorm:"column:user_id"`
	OrgID   string `gorm:"column:org_id"`
	OrgName string `gorm:"column:org_name"`
	OrgRole string `gorm:"column:org_role"`
}

func buildAdminAccountItems(db *gorm.DB, accounts []Account) ([]AdminAccountItem, error) {
	if len(accounts) == 0 {
		return []AdminAccountItem{}, nil
	}
	ids := make([]string, 0, len(accounts))
	for _, account := range accounts {
		ids = append(ids, account.ID)
	}
	var links []accountOrgLink
	if err := db.Table("creative_org_members AS m").
		Select("m.user_id, m.org_id, o.name AS org_name, m.org_role").
		Joins("JOIN creative_organizations AS o ON o.id = m.org_id").
		Where("m.user_id IN ?", ids).
		Order("m.joined_at ASC, m.org_id ASC").
		Scan(&links).Error; err != nil {
		return nil, err
	}
	byUser := make(map[string]accountOrgLink, len(accounts))
	for _, link := range links {
		current, ok := byUser[link.UserID]
		if !ok || (current.OrgRole != "org_owner" && link.OrgRole == "org_owner") {
			byUser[link.UserID] = link
		}
	}
	items := make([]AdminAccountItem, 0, len(accounts))
	for _, account := range accounts {
		link := byUser[account.ID]
		items = append(items, AdminAccountItem{
			ID:                 account.ID,
			Username:           account.Username,
			DisplayName:        account.DisplayName,
			Role:               account.Role,
			AccountType:        account.AccountType,
			RegisterSource:     account.RegisterSource,
			Disabled:           account.Disabled,
			DisabledReason:     account.DisabledReason,
			DisabledAt:         account.DisabledAt,
			MustChangePassword: account.MustChangePassword,
			Credits:            account.Credits,
			LastLoginAt:        account.LastLoginAt,
			LastLoginIP:        account.LastLoginIP,
			CreatedAt:          account.CreatedAt,
			UpdatedAt:          account.UpdatedAt,
			OrgID:              link.OrgID,
			OrgName:            link.OrgName,
			OrgRole:            link.OrgRole,
		})
	}
	return items, nil
}

// AdminCreateAccount creates an account with optional organization ownership
// or existing-org membership plus an idempotent initial credit grant.
func (s *Store) AdminCreateAccount(ctx context.Context, actorID string, in AdminCreateAccountInput) (*Account, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, err
	}
	username := NormalizeUsername(in.Username)
	if !validUsername(username) || !validNewSecret(in.Secret) {
		return nil, ErrInvalid
	}
	role := strings.TrimSpace(in.Role)
	if role == "" {
		role = "user"
	}
	if !validPromoterRole(role) {
		return nil, ErrInvalid
	}
	accountType := strings.TrimSpace(in.AccountType)
	companyName := strings.TrimSpace(in.CompanyName)
	orgID := strings.TrimSpace(in.OrgID)
	if accountType == "" {
		if companyName != "" || orgID != "" {
			accountType = "enterprise"
		} else {
			accountType = "personal"
		}
	}
	if accountType != "personal" && accountType != "enterprise" {
		return nil, ErrInvalid
	}
	displayName := strings.TrimSpace(in.DisplayName)
	if utf8.RuneCountInString(displayName) > 80 || hasControlRune(displayName) {
		return nil, ErrInvalid
	}
	if accountType == "enterprise" {
		if (companyName == "") == (orgID == "") {
			return nil, ErrInvalid
		}
	} else if companyName != "" || orgID != "" {
		return nil, ErrInvalid
	}
	if len(orgID) > 64 {
		return nil, ErrInvalid
	}
	if in.InitialCredits < 0 || in.InitialCredits > maxCredits {
		return nil, ErrInvalid
	}
	if in.InitialCredits > 0 && !generationOperationID.MatchString(in.OperationID) {
		return nil, ErrInvalid
	}
	var orgDisplayName, normalizedOrgName string
	var err error
	if companyName != "" {
		orgDisplayName, normalizedOrgName, err = normalizeOrgName(companyName)
		if err != nil {
			return nil, err
		}
	}
	hash, err := hashSecret(in.Secret)
	if err != nil {
		return nil, err
	}
	userID, err := randomID(16)
	if err != nil {
		return nil, err
	}
	auditID, err := randomID(16)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var result Account
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		var usernameCount int64
		if err := tx.Model(&Account{}).Where("username = ?", username).Count(&usernameCount).Error; err != nil {
			return err
		}
		if usernameCount != 0 {
			return ErrUsernameTaken
		}
		var settings RegistrationSettings
		if companyName != "" {
			var orgCount int64
			if err := tx.Model(&Organization{}).Where("normalized_name = ?", normalizedOrgName).Count(&orgCount).Error; err != nil {
				return err
			}
			if orgCount != 0 {
				return ErrOrgNameTaken
			}
			settings, err = readRegistrationSettings(tx)
			if err != nil {
				return err
			}
		}
		if orgID != "" {
			var org Organization
			if err := tx.Where("id = ?", orgID).Take(&org).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrNotFound
				}
				return err
			}
			if org.Status != "active" {
				return ErrInvalid
			}
			var members int64
			if err := tx.Model(&OrgMember{}).Where("org_id = ?", orgID).Count(&members).Error; err != nil {
				return err
			}
			if members >= int64(org.SeatLimit) {
				return ErrOrgSeatLimit
			}
		}
		if in.InitialCredits > 0 {
			var ledgerCount int64
			if err := tx.Model(&Ledger{}).Where("id = ?", in.OperationID).Count(&ledgerCount).Error; err != nil {
				return err
			}
			if ledgerCount != 0 {
				return ErrConflict
			}
		}
		account := Account{
			ID:             userID,
			Username:       username,
			PasswordHash:   hash,
			Role:           role,
			Credits:        in.InitialCredits,
			AccountType:    accountType,
			DisplayName:    displayName,
			RegisterSource: "admin_created",
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if err := tx.Create(&account).Error; err != nil {
			return err
		}
		if companyName != "" {
			createdOrgID, genErr := randomID(16)
			if genErr != nil {
				return genErr
			}
			org := Organization{
				ID:               createdOrgID,
				Name:             orgDisplayName,
				NormalizedName:   normalizedOrgName,
				Status:           "active",
				SeatLimit:        settings.DefaultOrgSeatLimit,
				Credits:          0,
				DiscountBps:      10000,
				ConcurrencyLimit: 5,
				ContactName:      displayName,
				OwnerUserID:      userID,
				CreatedAt:        now,
				UpdatedAt:        now,
			}
			if err := tx.Create(&org).Error; err != nil {
				return err
			}
			member := OrgMember{OrgID: createdOrgID, UserID: userID, OrgRole: "org_owner", Status: "active", JoinedAt: now}
			if err := tx.Create(&member).Error; err != nil {
				return err
			}
		} else if orgID != "" {
			member := OrgMember{OrgID: orgID, UserID: userID, OrgRole: "org_member", Status: "active", JoinedAt: now}
			if err := tx.Create(&member).Error; err != nil {
				return err
			}
		}
		if in.InitialCredits > 0 {
			ledger := Ledger{ID: in.OperationID, AccountID: userID, ActorID: actorID, Delta: in.InitialCredits, Reason: "admin_create_credits", CreatedAt: now}
			if err := tx.Create(&ledger).Error; err != nil {
				return err
			}
		}
		detail := accountType + ":" + role
		if in.InitialCredits > 0 {
			detail += ":" + in.OperationID
		}
		if err := tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: userID, Action: "admin_create_account", Detail: detail, CreatedAt: now}).Error; err != nil {
			return err
		}
		account.PasswordHash = ""
		result = account
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// SetAccountDisabled disables or re-enables an account. Disabling deletes all
// active sessions in the same transaction for immediate logout.
func (s *Store) SetAccountDisabled(ctx context.Context, actorID, targetID string, disabled bool, reason string) error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return err
	}
	targetID = strings.TrimSpace(targetID)
	if targetID == "" || len(targetID) > 64 {
		return ErrInvalid
	}
	if disabled && actorID == targetID {
		return ErrInvalid
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 200 || hasControlRune(reason) {
		return ErrInvalid
	}
	auditID, err := randomID(16)
	if err != nil {
		return err
	}
	now := s.now()
	action := "account_enable"
	if disabled {
		action = "account_disable"
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		var account Account
		if err := tx.Where("id = ?", targetID).Take(&account).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		updates := map[string]any{"disabled": disabled, "updated_at": now}
		if disabled {
			updates["disabled_reason"] = reason
			updates["disabled_at"] = now
		} else {
			updates["disabled_reason"] = ""
			updates["disabled_at"] = nil
		}
		if err := tx.Model(&Account{}).Where("id = ?", targetID).UpdateColumns(updates).Error; err != nil {
			return err
		}
		if disabled {
			if err := tx.Where("account_id = ?", targetID).Delete(&Session{}).Error; err != nil {
				return err
			}
		}
		return tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: targetID, Action: action, Detail: reason, CreatedAt: now}).Error
	})
}

// ResetAccountPassword sets a new password, forces a change on next login and
// revokes all existing sessions.
func (s *Store) ResetAccountPassword(ctx context.Context, actorID, targetID, newSecret string) error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return err
	}
	targetID = strings.TrimSpace(targetID)
	if targetID == "" || len(targetID) > 64 {
		return ErrInvalid
	}
	hash, err := hashSecret(newSecret)
	if err != nil {
		return err
	}
	auditID, err := randomID(16)
	if err != nil {
		return err
	}
	now := s.now()
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		result := tx.Model(&Account{}).Where("id = ?", targetID).UpdateColumns(map[string]any{
			"password_hash":        hash,
			"must_change_password": true,
			"updated_at":           now,
		})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrNotFound
		}
		if err := tx.Where("account_id = ?", targetID).Delete(&Session{}).Error; err != nil {
			return err
		}
		return tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: targetID, Action: "account_password_reset", Detail: "", CreatedAt: now}).Error
	})
}

// RevokeAccountSessions forces an account offline by deleting its sessions.
func (s *Store) RevokeAccountSessions(ctx context.Context, actorID, targetID string) error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return err
	}
	targetID = strings.TrimSpace(targetID)
	if targetID == "" || len(targetID) > 64 {
		return ErrInvalid
	}
	auditID, err := randomID(16)
	if err != nil {
		return err
	}
	now := s.now()
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&Account{}).Where("id = ?", targetID).Count(&count).Error; err != nil {
			return err
		}
		if count != 1 {
			return ErrNotFound
		}
		if err := tx.Where("account_id = ?", targetID).Delete(&Session{}).Error; err != nil {
			return err
		}
		return tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: targetID, Action: "account_sessions_revoke", Detail: "", CreatedAt: now}).Error
	})
}

// AdjustAccountCredits supports positive credits and negative corrections with
// idempotent operation IDs and non-negative balance enforcement.
func (s *Store) AdjustAccountCredits(ctx context.Context, actorID, targetID string, delta int64, reason, operationID string) error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return err
	}
	targetID = strings.TrimSpace(targetID)
	reason = strings.TrimSpace(reason)
	if targetID == "" || len(targetID) > 64 || delta == 0 || delta > maxCredits || delta < -maxCredits ||
		reason == "" || utf8.RuneCountInString(reason) > 200 || hasControlRune(reason) || !generationOperationID.MatchString(operationID) {
		return ErrInvalid
	}
	auditID, err := randomID(16)
	if err != nil {
		return err
	}
	now := s.now()
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		var account Account
		if err := tx.Where("id = ?", targetID).Take(&account).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		var existing Ledger
		lookup := tx.Where("id = ?", operationID).Take(&existing).Error
		if lookup == nil {
			if existing.AccountID == targetID && existing.ActorID == actorID && existing.Delta == delta && existing.Reason == reason {
				return nil
			}
			return ErrConflict
		}
		if !errors.Is(lookup, gorm.ErrRecordNotFound) {
			return lookup
		}
		if delta > 0 {
			if account.Credits > maxCredits-delta {
				return ErrInvalid
			}
			res := tx.Model(&Account{}).Where("id = ? AND credits <= ?", targetID, maxCredits-delta).UpdateColumns(map[string]any{
				"credits":    gorm.Expr("credits + ?", delta),
				"updated_at": now,
			})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return ErrInvalid
			}
		} else {
			amount := -delta
			res := tx.Model(&Account{}).Where("id = ? AND credits >= ?", targetID, amount).UpdateColumns(map[string]any{
				"credits":    gorm.Expr("credits - ?", amount),
				"updated_at": now,
			})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return ErrInsufficientCredits
			}
		}
		if err := tx.Create(&Ledger{ID: operationID, AccountID: targetID, ActorID: actorID, Delta: delta, Reason: reason, CreatedAt: now}).Error; err != nil {
			return err
		}
		return tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: targetID, Action: "adjust_credits", Detail: operationID, CreatedAt: now}).Error
	})
}

// ListAccountsFiltered searches accounts with SQL-level filtering and paging.
func (s *Store) ListAccountsFiltered(ctx context.Context, actorID string, filter AccountFilter) ([]AdminAccountItem, int64, error) {
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, 0, err
	}
	page, pageSize, err := normalizePaging(filter.Page, filter.PageSize)
	if err != nil {
		return nil, 0, err
	}
	accountType := strings.TrimSpace(filter.AccountType)
	if accountType != "" && accountType != "personal" && accountType != "enterprise" {
		return nil, 0, ErrInvalid
	}
	status := strings.TrimSpace(filter.Status)
	if status != "" && status != "active" && status != "disabled" {
		return nil, 0, ErrInvalid
	}
	role := strings.TrimSpace(filter.Role)
	if role != "" && !validPromoterRole(role) {
		return nil, 0, ErrInvalid
	}
	orgID := strings.TrimSpace(filter.OrgID)
	if len(orgID) > 64 {
		return nil, 0, ErrInvalid
	}
	query := strings.TrimSpace(filter.Query)
	if utf8.RuneCountInString(query) > 120 || hasControlRune(query) {
		return nil, 0, ErrInvalid
	}
	db := s.db.WithContext(ctx).Model(&Account{})
	if accountType != "" {
		db = db.Where("account_type = ?", accountType)
	}
	if status == "active" {
		db = db.Where("disabled = ?", false)
	} else if status == "disabled" {
		db = db.Where("disabled = ?", true)
	}
	if role != "" {
		db = db.Where("role = ?", role)
	}
	if orgID != "" {
		sub := s.db.WithContext(ctx).Model(&OrgMember{}).Select("user_id").Where("org_id = ?", orgID)
		db = db.Where("id IN (?)", sub)
	}
	if query != "" {
		pattern := escapeLikePattern(query)
		db = db.Where("(LOWER(username) LIKE ? ESCAPE '\\' OR LOWER(display_name) LIKE ? ESCAPE '\\' OR LOWER(id) LIKE ? ESCAPE '\\')", pattern, pattern, pattern)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var accounts []Account
	if err := db.Select(adminAccountSelect).Order("created_at DESC, id ASC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&accounts).Error; err != nil {
		return nil, 0, err
	}
	items, err := buildAdminAccountItems(s.db.WithContext(ctx), accounts)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// GetAccountDetail returns an account summary, memberships, active session
// count and the 20 most recent credit ledger entries.
func (s *Store) GetAccountDetail(ctx context.Context, actorID, targetID string) (*AccountDetail, error) {
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, err
	}
	targetID = strings.TrimSpace(targetID)
	if targetID == "" || len(targetID) > 64 {
		return nil, ErrInvalid
	}
	var account Account
	if err := s.db.WithContext(ctx).Select(adminAccountSelect).Where("id = ?", targetID).Take(&account).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	items, err := buildAdminAccountItems(s.db.WithContext(ctx), []Account{account})
	if err != nil {
		return nil, err
	}
	orgs, err := s.ListUserOrganizations(ctx, targetID)
	if err != nil {
		return nil, err
	}
	var sessions int64
	if err := s.db.WithContext(ctx).Model(&Session{}).Where("account_id = ? AND expires_at > ?", targetID, s.now()).Count(&sessions).Error; err != nil {
		return nil, err
	}
	ledger := make([]Ledger, 0)
	if err := s.db.WithContext(ctx).Where("account_id = ?", targetID).Order("created_at DESC, id DESC").Limit(20).Find(&ledger).Error; err != nil {
		return nil, err
	}
	return &AccountDetail{Account: items[0], Organizations: orgs, ActiveSessions: sessions, RecentLedger: ledger}, nil
}
