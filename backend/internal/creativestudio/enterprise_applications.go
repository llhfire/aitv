package creativestudio

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"
)

// EnterpriseApplication stores an enterprise onboarding request submitted from
// the public login page. Approval provisions the organization and an
// organization-scoped invite code; the applicant then completes registration
// with that invite code so no password ever passes through the review queue.
type EnterpriseApplication struct {
	ID             string     `gorm:"primaryKey;size:64" json:"id"`
	CompanyName    string     `gorm:"not null;size:120" json:"companyName"`
	NormalizedName string     `gorm:"not null;index;size:120" json:"-"`
	ContactName    string     `gorm:"not null;size:80" json:"contactName"`
	ContactPhone   string     `gorm:"not null;size:40" json:"contactPhone"`
	ContactEmail   string     `gorm:"not null;default:'';size:120" json:"contactEmail"`
	Note           string     `gorm:"not null;default:'';type:text" json:"note"`
	Status         string     `gorm:"not null;size:24;index" json:"status"`
	ReviewNote     string     `gorm:"not null;default:'';size:500" json:"reviewNote"`
	ReviewedBy     string     `gorm:"not null;default:'';size:64" json:"reviewedBy"`
	ReviewedAt     *time.Time `json:"reviewedAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

func (EnterpriseApplication) TableName() string { return "creative_enterprise_applications" }

type EnterpriseApplicationInput struct {
	CompanyName  string `json:"companyName"`
	ContactName  string `json:"contactName"`
	ContactPhone string `json:"contactPhone"`
	ContactEmail string `json:"contactEmail"`
	Note         string `json:"note"`
}

var contactPhonePattern = regexp.MustCompile(`^[0-9+\-\s()]{5,40}$`)

func hasDisallowedTextControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return true
		}
	}
	return false
}

func normalizeEnterpriseApplicationInput(in EnterpriseApplicationInput) (EnterpriseApplicationInput, string, string, error) {
	display, normalized, err := normalizeOrgName(in.CompanyName)
	if err != nil {
		return EnterpriseApplicationInput{}, "", "", err
	}
	contactName := strings.TrimSpace(in.ContactName)
	if utf8.RuneCountInString(contactName) < 1 || utf8.RuneCountInString(contactName) > 80 || hasControlRune(contactName) {
		return EnterpriseApplicationInput{}, "", "", ErrInvalid
	}
	phone := strings.Join(strings.Fields(strings.TrimSpace(in.ContactPhone)), " ")
	if !contactPhonePattern.MatchString(phone) {
		return EnterpriseApplicationInput{}, "", "", ErrInvalid
	}
	email := strings.TrimSpace(in.ContactEmail)
	if email != "" {
		if utf8.RuneCountInString(email) > 120 || strings.ContainsAny(email, " \t\r\n") || hasControlRune(email) || strings.Count(email, "@") != 1 {
			return EnterpriseApplicationInput{}, "", "", ErrInvalid
		}
		local, domain, _ := strings.Cut(email, "@")
		if local == "" || domain == "" || !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
			return EnterpriseApplicationInput{}, "", "", ErrInvalid
		}
	}
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(note) > 500 || hasDisallowedTextControl(note) {
		return EnterpriseApplicationInput{}, "", "", ErrInvalid
	}
	return EnterpriseApplicationInput{
		CompanyName:  display,
		ContactName:  contactName,
		ContactPhone: phone,
		ContactEmail: email,
		Note:         note,
	}, display, normalized, nil
}

// SubmitEnterpriseApplication validates and persists a pending application.
// Existing organizations and duplicate pending applications are rejected with
// explicit domain errors so the UI can explain the next step.
func (s *Store) SubmitEnterpriseApplication(ctx context.Context, in EnterpriseApplicationInput) (*EnterpriseApplication, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	normalizedInput, display, normalized, err := normalizeEnterpriseApplicationInput(in)
	if err != nil {
		return nil, err
	}
	normalizedInput.CompanyName = display
	id, err := randomID(16)
	if err != nil {
		return nil, err
	}
	auditID, err := randomID(16)
	if err != nil {
		return nil, err
	}
	now := s.now()
	row := EnterpriseApplication{
		ID:             id,
		CompanyName:    display,
		NormalizedName: normalized,
		ContactName:    normalizedInput.ContactName,
		ContactPhone:   normalizedInput.ContactPhone,
		ContactEmail:   normalizedInput.ContactEmail,
		Note:           normalizedInput.Note,
		Status:         "pending",
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var orgCount int64
		if err := tx.Model(&Organization{}).Where("normalized_name = ?", normalized).Count(&orgCount).Error; err != nil {
			return err
		}
		if orgCount != 0 {
			return ErrOrgNameTaken
		}
		var pendingCount int64
		if err := tx.Model(&EnterpriseApplication{}).Where("normalized_name = ? AND status = ?", normalized, "pending").Count(&pendingCount).Error; err != nil {
			return err
		}
		if pendingCount != 0 {
			return ErrConflict
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		return tx.Create(&Audit{
			ID: auditID, ActorID: "system", TargetID: id,
			Action: "enterprise_application_submit", Detail: "pending", CreatedAt: now,
		}).Error
	})
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// ListEnterpriseApplications returns applications for admin review with SQL
// filtering and pagination.
func (s *Store) ListEnterpriseApplications(ctx context.Context, actorID, status, query string, page, pageSize int) ([]EnterpriseApplication, int64, error) {
	if s == nil || s.db == nil {
		return nil, 0, ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, 0, err
	}
	page, pageSize, err := normalizePaging(page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	status = strings.TrimSpace(status)
	if status != "" && status != "pending" && status != "approved" && status != "rejected" {
		return nil, 0, ErrInvalid
	}
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) > 120 || hasControlRune(query) {
		return nil, 0, ErrInvalid
	}
	db := s.db.WithContext(ctx).Model(&EnterpriseApplication{})
	if status != "" {
		db = db.Where("status = ?", status)
	}
	if query != "" {
		pattern := escapeLikePattern(query)
		db = db.Where("(LOWER(company_name) LIKE ? ESCAPE '\\' OR LOWER(contact_name) LIKE ? ESCAPE '\\' OR LOWER(contact_phone) LIKE ? ESCAPE '\\' OR LOWER(contact_email) LIKE ? ESCAPE '\\' OR LOWER(id) LIKE ? ESCAPE '\\')",
			pattern, pattern, pattern, pattern, pattern)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]EnterpriseApplication, 0)
	if err := db.Order("created_at DESC, id ASC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ReviewEnterpriseApplication approves or rejects a pending application.
// Approving provisions an enterprise organization and a seat-scoped
// org_member invite code that the applicant can use to finish registration.
func (s *Store) ReviewEnterpriseApplication(ctx context.Context, actorID, applicationID, decision, note string) (*EnterpriseApplication, *Organization, *InviteCode, error) {
	if s == nil || s.db == nil {
		return nil, nil, nil, ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, nil, nil, err
	}
	applicationID = strings.TrimSpace(applicationID)
	decision = strings.TrimSpace(decision)
	note = strings.TrimSpace(note)
	if applicationID == "" || len(applicationID) > 64 || (decision != "approve" && decision != "reject") {
		return nil, nil, nil, ErrInvalid
	}
	if utf8.RuneCountInString(note) > 500 || hasDisallowedTextControl(note) {
		return nil, nil, nil, ErrInvalid
	}
	auditID, err := randomID(16)
	if err != nil {
		return nil, nil, nil, err
	}
	now := s.now()
	var updated EnterpriseApplication
	var org *Organization
	var invite *InviteCode
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		var row EnterpriseApplication
		if err := tx.Where("id = ?", applicationID).Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if row.Status != "pending" {
			return ErrConflict
		}
		nextStatus := "rejected"
		detail := "reject"
		if decision == "approve" {
			var existingOrgs int64
			if err := tx.Model(&Organization{}).Where("normalized_name = ?", row.NormalizedName).Count(&existingOrgs).Error; err != nil {
				return err
			}
			if existingOrgs != 0 {
				return ErrOrgNameTaken
			}
			settings, err := readRegistrationSettings(tx)
			if err != nil {
				return err
			}
			orgID, err := randomID(16)
			if err != nil {
				return err
			}
			createdOrg := Organization{
				ID:               orgID,
				Name:             row.CompanyName,
				NormalizedName:   row.NormalizedName,
				Status:           "active",
				SeatLimit:        settings.DefaultOrgSeatLimit,
				Credits:          0,
				DiscountBps:      10000,
				ConcurrencyLimit: 5,
				ContactName:      row.ContactName,
				OwnerUserID:      "",
				CreatedAt:        now,
				UpdatedAt:        now,
			}
			if err := tx.Create(&createdOrg).Error; err != nil {
				return err
			}
			var code string
			for attempt := 0; attempt < 8; attempt++ {
				generated, genErr := randomInviteCode()
				if genErr != nil {
					return genErr
				}
				var count int64
				if countErr := tx.Model(&InviteCode{}).Where("code = ?", generated).Count(&count).Error; countErr != nil {
					return countErr
				}
				if count == 0 {
					code = generated
					break
				}
			}
			if code == "" {
				return ErrConflict
			}
			inviteNote := truncateRunes("企业入驻申请通过："+row.CompanyName, 200)
			createdInvite := InviteCode{
				Code:      code,
				Kind:      "org_member",
				OrgID:     createdOrg.ID,
				MaxUses:   createdOrg.SeatLimit,
				Note:      inviteNote,
				CreatedBy: actorID,
				CreatedAt: now,
			}
			if err := tx.Create(&createdInvite).Error; err != nil {
				return err
			}
			org = &createdOrg
			invite = &createdInvite
			nextStatus = "approved"
			detail = fmt.Sprintf("approve:%s:%s", createdOrg.ID, createdInvite.Code)
		}
		row.Status = nextStatus
		row.ReviewNote = note
		row.ReviewedBy = actorID
		row.ReviewedAt = &now
		row.UpdatedAt = now
		if err := tx.Model(&EnterpriseApplication{}).Where("id = ? AND status = ?", row.ID, "pending").Updates(map[string]any{
			"status":      row.Status,
			"review_note": row.ReviewNote,
			"reviewed_by": row.ReviewedBy,
			"reviewed_at": row.ReviewedAt,
			"updated_at":  row.UpdatedAt,
		}).Error; err != nil {
			return err
		}
		if err := tx.Create(&Audit{
			ID: auditID, ActorID: actorID, TargetID: row.ID,
			Action: "enterprise_application_review", Detail: detail, CreatedAt: now,
		}).Error; err != nil {
			return err
		}
		updated = row
		return nil
	})
	if err != nil {
		return nil, nil, nil, err
	}
	return &updated, org, invite, nil
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}
