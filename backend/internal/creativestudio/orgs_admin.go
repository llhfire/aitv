package creativestudio

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
)

func escapeLikePattern(input string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + strings.ToLower(replacer.Replace(input)) + "%"
}

func normalizePaging(page, pageSize int) (int, int, error) {
	if page == 0 {
		page = 1
	}
	if pageSize == 0 {
		pageSize = 20
	}
	if page < 1 || page > 100000 || pageSize < 1 || pageSize > 200 {
		return 0, 0, ErrInvalid
	}
	return page, pageSize, nil
}

// ListOrganizations lists enterprise organizations with SQL-level filtering
// and pagination.
func (s *Store) ListOrganizations(ctx context.Context, actorID, query, status string, page, pageSize int) ([]Organization, int64, error) {
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, 0, err
	}
	page, pageSize, err := normalizePaging(page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	status = strings.TrimSpace(status)
	if status != "" && status != "active" && status != "suspended" {
		return nil, 0, ErrInvalid
	}
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) > 120 || hasControlRune(query) {
		return nil, 0, ErrInvalid
	}
	db := s.db.WithContext(ctx).Model(&Organization{})
	if status != "" {
		db = db.Where("status = ?", status)
	}
	if query != "" {
		pattern := escapeLikePattern(query)
		db = db.Where("(LOWER(name) LIKE ? ESCAPE '\\' OR LOWER(contact_name) LIKE ? ESCAPE '\\' OR LOWER(id) LIKE ? ESCAPE '\\')", pattern, pattern, pattern)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Organization
	if err := db.Order("created_at DESC, id ASC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func revokeOrganizationSessions(tx *gorm.DB, orgID, ownerUserID string) error {
	sub := tx.Model(&OrgMember{}).Select("user_id").Where("org_id = ?", orgID)
	query := tx.Where("account_id IN (?)", sub)
	if ownerUserID != "" {
		query = tx.Where("account_id IN (?) OR account_id = ?", sub, ownerUserID)
	}
	return query.Delete(&Session{}).Error
}

// UpdateOrganization applies partial admin updates. Suspending an organization
// deletes every member session in the same transaction for immediate logout.
func (s *Store) UpdateOrganization(ctx context.Context, actorID, orgID string, patch OrgPatch) (*Organization, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, err
	}
	orgID = strings.TrimSpace(orgID)
	if orgID == "" || len(orgID) > 64 {
		return nil, ErrInvalid
	}
	var nextName, nextNormalized, nextContact string
	nameChanged := false
	if patch.Name != nil {
		display, normalized, err := normalizeOrgName(*patch.Name)
		if err != nil {
			return nil, err
		}
		nextName, nextNormalized = display, normalized
		nameChanged = true
	}
	if patch.Status != nil && *patch.Status != "active" && *patch.Status != "suspended" {
		return nil, ErrInvalid
	}
	if patch.SeatLimit != nil && (*patch.SeatLimit < 1 || *patch.SeatLimit > 10000) {
		return nil, ErrInvalid
	}
	if patch.DiscountBps != nil && (*patch.DiscountBps < 1000 || *patch.DiscountBps > 10000) {
		return nil, ErrInvalid
	}
	if patch.ConcurrencyLimit != nil && (*patch.ConcurrencyLimit < 1 || *patch.ConcurrencyLimit > 100) {
		return nil, ErrInvalid
	}
	if patch.ContactName != nil {
		trimmed := strings.TrimSpace(*patch.ContactName)
		if utf8.RuneCountInString(trimmed) > 80 || hasControlRune(trimmed) {
			return nil, ErrInvalid
		}
		nextContact = trimmed
	}
	auditID, err := randomID(16)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var result Organization
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		var org Organization
		if err := tx.Where("id = ?", orgID).Take(&org).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if nameChanged {
			var dup int64
			if err := tx.Model(&Organization{}).Where("normalized_name = ? AND id <> ?", nextNormalized, orgID).Count(&dup).Error; err != nil {
				return err
			}
			if dup != 0 {
				return ErrOrgNameTaken
			}
			org.Name = nextName
			org.NormalizedName = nextNormalized
		}
		if patch.Status != nil {
			org.Status = *patch.Status
		}
		if patch.SeatLimit != nil {
			org.SeatLimit = *patch.SeatLimit
		}
		if patch.DiscountBps != nil {
			org.DiscountBps = *patch.DiscountBps
		}
		if patch.ConcurrencyLimit != nil {
			org.ConcurrencyLimit = *patch.ConcurrencyLimit
		}
		if patch.ContactName != nil {
			org.ContactName = nextContact
		}
		org.UpdatedAt = now
		if err := tx.Model(&Organization{}).Where("id = ?", orgID).Updates(map[string]any{
			"name":              org.Name,
			"normalized_name":   org.NormalizedName,
			"status":            org.Status,
			"seat_limit":        org.SeatLimit,
			"discount_bps":      org.DiscountBps,
			"concurrency_limit": org.ConcurrencyLimit,
			"contact_name":      org.ContactName,
			"updated_at":        now,
		}).Error; err != nil {
			return err
		}
		if patch.Status != nil && *patch.Status == "suspended" {
			if err := revokeOrganizationSessions(tx, org.ID, org.OwnerUserID); err != nil {
				return err
			}
		}
		if err := tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: orgID, Action: "org_update", Detail: org.Status, CreatedAt: now}).Error; err != nil {
			return err
		}
		result = org
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// AdjustOrganizationCredits atomically credits or debits the shared pool with
// operation-ID idempotency.
func (s *Store) AdjustOrganizationCredits(ctx context.Context, actorID, orgID string, delta int64, reason, opID string) error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return err
	}
	orgID = strings.TrimSpace(orgID)
	reason = strings.TrimSpace(reason)
	if orgID == "" || len(orgID) > 64 || delta == 0 || delta > maxCredits || delta < -maxCredits ||
		reason == "" || utf8.RuneCountInString(reason) > 200 || hasControlRune(reason) || !generationOperationID.MatchString(opID) {
		return ErrInvalid
	}
	ledgerAccount := orgLedgerAccountID(orgID)
	auditID, err := randomID(16)
	if err != nil {
		return err
	}
	now := s.now()
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		var org Organization
		if err := tx.Where("id = ?", orgID).Take(&org).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		var existing Ledger
		lookup := tx.Where("id = ?", opID).Take(&existing).Error
		if lookup == nil {
			if existing.AccountID == ledgerAccount && existing.ActorID == actorID && existing.Delta == delta && existing.Reason == reason {
				return nil
			}
			return ErrConflict
		}
		if !errors.Is(lookup, gorm.ErrRecordNotFound) {
			return lookup
		}
		if delta > 0 {
			if org.Credits > maxCredits-delta {
				return ErrInvalid
			}
			res := tx.Model(&Organization{}).Where("id = ? AND credits <= ?", orgID, maxCredits-delta).UpdateColumns(map[string]any{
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
			res := tx.Model(&Organization{}).Where("id = ? AND credits >= ?", orgID, amount).UpdateColumns(map[string]any{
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
		if err := tx.Create(&Ledger{ID: opID, AccountID: ledgerAccount, ActorID: actorID, Delta: delta, Reason: reason, CreatedAt: now}).Error; err != nil {
			return err
		}
		return tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: orgID, Action: "org_credit_adjust", Detail: opID, CreatedAt: now}).Error
	})
}

func writeOrgAudit(tx *gorm.DB, actorID, targetID, action, detail string, now time.Time) error {
	auditID, err := randomID(16)
	if err != nil {
		return err
	}
	return tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: targetID, Action: action, Detail: detail, CreatedAt: now}).Error
}

// ListOrgMembers returns organization members with account summary fields.
func (s *Store) ListOrgMembers(ctx context.Context, actorID, orgID string) ([]OrgMemberView, error) {
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, err
	}
	var count int64
	if err := s.db.WithContext(ctx).Model(&Organization{}).Where("id = ?", orgID).Count(&count).Error; err != nil {
		return nil, err
	}
	if count != 1 {
		return nil, ErrNotFound
	}
	rows := make([]OrgMemberView, 0)
	if err := s.db.WithContext(ctx).
		Table("creative_org_members AS m").
		Select("m.org_id, m.user_id, a.username, a.display_name, a.account_type, m.org_role, m.monthly_quota, m.monthly_used, m.status, m.joined_at, a.last_login_at").
		Joins("LEFT JOIN creative_accounts AS a ON a.id = m.user_id").
		Where("m.org_id = ?", orgID).
		Order("CASE WHEN m.org_role = 'org_owner' THEN 0 WHEN m.org_role = 'org_manager' THEN 1 ELSE 2 END, m.joined_at ASC, m.user_id ASC").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// AddOrgMember attaches an existing account to an organization.
func (s *Store) AddOrgMember(ctx context.Context, actorID, orgID, userID, role string, quota int64) error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return err
	}
	orgID, userID = strings.TrimSpace(orgID), strings.TrimSpace(userID)
	if orgID == "" || len(orgID) > 64 || userID == "" || len(userID) > 64 || !validOrgRole(role) || quota < 0 || quota > maxCredits {
		return ErrInvalid
	}
	now := s.now()
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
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
		var account Account
		if err := tx.Where("id = ?", userID).Take(&account).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if account.Disabled {
			return ErrInvalid
		}
		var existing int64
		if err := tx.Model(&OrgMember{}).Where("org_id = ? AND user_id = ?", orgID, userID).Count(&existing).Error; err != nil {
			return err
		}
		if existing != 0 {
			return ErrConflict
		}
		var members int64
		if err := tx.Model(&OrgMember{}).Where("org_id = ?", orgID).Count(&members).Error; err != nil {
			return err
		}
		if members >= int64(org.SeatLimit) {
			return ErrOrgSeatLimit
		}
		member := OrgMember{OrgID: orgID, UserID: userID, OrgRole: role, MonthlyQuota: quota, MonthlyUsed: 0, Status: "active", JoinedAt: now}
		if err := tx.Create(&member).Error; err != nil {
			return err
		}
		if err := tx.Model(&Account{}).Where("id = ?", userID).UpdateColumns(map[string]any{"account_type": "enterprise", "updated_at": now}).Error; err != nil {
			return err
		}
		if role == "org_owner" {
			if err := tx.Model(&OrgMember{}).Where("org_id = ? AND user_id <> ? AND org_role = ?", orgID, userID, "org_owner").UpdateColumn("org_role", "org_manager").Error; err != nil {
				return err
			}
			if err := tx.Model(&Organization{}).Where("id = ?", orgID).UpdateColumns(map[string]any{"owner_user_id": userID, "updated_at": now}).Error; err != nil {
				return err
			}
		}
		return writeOrgAudit(tx, actorID, orgID, "org_member_add", userID+":"+role, now)
	})
}

// UpdateOrgMember updates role, monthly quota and status of an existing member.
func (s *Store) UpdateOrgMember(ctx context.Context, actorID, orgID, userID, role string, quota int64, status string) error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return err
	}
	orgID, userID = strings.TrimSpace(orgID), strings.TrimSpace(userID)
	if orgID == "" || len(orgID) > 64 || userID == "" || len(userID) > 64 || !validOrgRole(role) || quota < 0 || quota > maxCredits || (status != "active" && status != "disabled") {
		return ErrInvalid
	}
	now := s.now()
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		var org Organization
		if err := tx.Where("id = ?", orgID).Take(&org).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		var member OrgMember
		if err := tx.Where("org_id = ? AND user_id = ?", orgID, userID).Take(&member).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if member.OrgRole == "org_owner" && role != "org_owner" && org.OwnerUserID == userID {
			return ErrInvalid
		}
		if err := tx.Model(&OrgMember{}).Where("org_id = ? AND user_id = ?", orgID, userID).UpdateColumns(map[string]any{
			"org_role":      role,
			"monthly_quota": quota,
			"status":        status,
		}).Error; err != nil {
			return err
		}
		if role == "org_owner" {
			if err := tx.Model(&OrgMember{}).Where("org_id = ? AND user_id <> ? AND org_role = ?", orgID, userID, "org_owner").UpdateColumn("org_role", "org_manager").Error; err != nil {
				return err
			}
			if err := tx.Model(&Organization{}).Where("id = ?", orgID).UpdateColumns(map[string]any{"owner_user_id": userID, "updated_at": now}).Error; err != nil {
				return err
			}
		}
		return writeOrgAudit(tx, actorID, orgID, "org_member_update", userID, now)
	})
}

// ListUserOrganizations returns the organizations a user belongs to.
func (s *Store) ListUserOrganizations(ctx context.Context, userID string) ([]OrgMembership, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	userID = strings.TrimSpace(userID)
	if userID == "" || len(userID) > 64 {
		return nil, ErrInvalid
	}
	var members []OrgMember
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).Order("joined_at ASC, org_id ASC").Find(&members).Error; err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return []OrgMembership{}, nil
	}
	ids := make([]string, 0, len(members))
	for _, m := range members {
		ids = append(ids, m.OrgID)
	}
	var orgs []Organization
	if err := s.db.WithContext(ctx).Where("id IN ?", ids).Find(&orgs).Error; err != nil {
		return nil, err
	}
	byID := make(map[string]Organization, len(orgs))
	for _, org := range orgs {
		byID[org.ID] = org
	}
	result := make([]OrgMembership, 0, len(members))
	for _, m := range members {
		org, ok := byID[m.OrgID]
		if !ok {
			continue
		}
		result = append(result, OrgMembership{
			Organization: org,
			OrgRole:      m.OrgRole,
			MonthlyQuota: m.MonthlyQuota,
			MonthlyUsed:  m.MonthlyUsed,
			Status:       m.Status,
			JoinedAt:     m.JoinedAt,
		})
	}
	return result, nil
}
