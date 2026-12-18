package creativestudio

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"
)

var ErrOrgSeatLimit = errors.New("org_seat_limit_reached")

// Organization is an enterprise tenant workspace with a shared credit pool.
type Organization struct {
	ID               string    `gorm:"primaryKey;size:64" json:"id"`
	Name             string    `gorm:"not null;size:120" json:"name"`
	NormalizedName   string    `gorm:"uniqueIndex;not null;size:120" json:"-"`
	Status           string    `gorm:"not null;size:24" json:"status"`
	SeatLimit        int       `gorm:"not null;default:10" json:"seatLimit"`
	Credits          int64     `gorm:"not null;default:0" json:"credits"`
	DiscountBps      int       `gorm:"not null;default:10000" json:"discountBps"`
	ConcurrencyLimit int       `gorm:"not null;default:5" json:"concurrencyLimit"`
	ContactName      string    `gorm:"not null;default:'';size:80" json:"contactName"`
	OwnerUserID      string    `gorm:"not null;index;size:64" json:"ownerUserId"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

func (Organization) TableName() string { return "creative_organizations" }

// OrgMember links an account to an organization with role and quota limits.
type OrgMember struct {
	OrgID        string    `gorm:"primaryKey;size:64" json:"orgId"`
	UserID       string    `gorm:"primaryKey;size:64;index" json:"userId"`
	OrgRole      string    `gorm:"not null;size:24" json:"orgRole"`
	MonthlyQuota int64     `gorm:"not null;default:0" json:"monthlyQuota"`
	MonthlyUsed  int64     `gorm:"not null;default:0" json:"monthlyUsed"`
	Status       string    `gorm:"not null;size:24" json:"status"`
	JoinedAt     time.Time `json:"joinedAt"`
}

func (OrgMember) TableName() string { return "creative_org_members" }

type RegisterInput struct {
	Username    string `json:"username"`
	Secret      string `json:"secret"`
	AccountType string `json:"accountType"`
	CompanyName string `json:"companyName"`
	DisplayName string `json:"displayName"`
	InviteCode  string `json:"inviteCode"`
	ClientIP    string `json:"-"`
}

type OrgPatch struct {
	Name             *string `json:"name"`
	Status           *string `json:"status"`
	SeatLimit        *int    `json:"seatLimit"`
	DiscountBps      *int    `json:"discountBps"`
	ConcurrencyLimit *int    `json:"concurrencyLimit"`
	ContactName      *string `json:"contactName"`
}

type OrgMemberView struct {
	OrgID        string     `json:"orgId"`
	UserID       string     `json:"userId"`
	Username     string     `json:"username"`
	DisplayName  string     `json:"displayName"`
	AccountType  string     `json:"accountType"`
	OrgRole      string     `json:"orgRole"`
	MonthlyQuota int64      `json:"monthlyQuota"`
	MonthlyUsed  int64      `json:"monthlyUsed"`
	Status       string     `json:"status"`
	JoinedAt     time.Time  `json:"joinedAt"`
	LastLoginAt  *time.Time `json:"lastLoginAt,omitempty"`
}

type OrgMembership struct {
	Organization Organization `json:"organization"`
	OrgRole      string       `json:"orgRole"`
	MonthlyQuota int64        `json:"monthlyQuota"`
	MonthlyUsed  int64        `json:"monthlyUsed"`
	Status       string       `json:"status"`
	JoinedAt     time.Time    `json:"joinedAt"`
}

func validOrgRole(role string) bool {
	return role == "org_owner" || role == "org_manager" || role == "org_member"
}

func hasControlRune(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// normalizeOrgName validates a company name and returns its display form and
// case/whitespace-normalized uniqueness key.
func normalizeOrgName(name string) (string, string, error) {
	trimmed := strings.TrimSpace(norm.NFKC.String(name))
	if utf8.RuneCountInString(trimmed) < 2 || utf8.RuneCountInString(trimmed) > 80 || hasControlRune(trimmed) {
		return "", "", ErrInvalid
	}
	display := strings.Join(strings.Fields(trimmed), " ")
	normalized := strings.ToLower(display)
	if normalized == "" || len(normalized) > 120 {
		return "", "", ErrInvalid
	}
	return display, normalized, nil
}

func orgLedgerAccountID(orgID string) string { return "org:" + orgID }

func isRegistrationSentinel(err error) bool {
	return errors.Is(err, ErrOrgNameTaken) || errors.Is(err, ErrUsernameTaken) || errors.Is(err, ErrInvalid) ||
		errors.Is(err, ErrInviteCodeInvalid) || errors.Is(err, ErrConflict) || errors.Is(err, ErrOrgSeatLimit) ||
		errors.Is(err, ErrRegistrationClosed)
}

// RegisterUser creates a personal or enterprise account atomically, applying
// the current registration policy, invite consumption, company deduplication
// and bonus credit grants in a single transaction.
func (s *Store) RegisterUser(ctx context.Context, in RegisterInput) (*Account, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	settings, err := s.GetRegistrationSettings(ctx)
	if err != nil {
		return nil, err
	}
	if settings.Mode == RegistrationModeAdminOnly {
		return nil, ErrRegistrationClosed
	}
	username := NormalizeUsername(in.Username)
	if !validUsername(username) {
		return nil, ErrInvalid
	}
	if !validNewSecret(in.Secret) {
		return nil, ErrInvalid
	}
	rawAccountType := strings.TrimSpace(in.AccountType)
	if rawAccountType != "" && rawAccountType != "personal" && rawAccountType != "enterprise" {
		return nil, ErrInvalid
	}
	accountType := rawAccountType
	if accountType == "" {
		accountType = "personal"
	}
	displayName := strings.TrimSpace(in.DisplayName)
	if utf8.RuneCountInString(displayName) > 80 || hasControlRune(displayName) {
		return nil, ErrInvalid
	}
	inviteCodeRaw := strings.TrimSpace(in.InviteCode)
	if settings.Mode == RegistrationModeInviteOnly && inviteCodeRaw == "" {
		return nil, ErrInviteCodeInvalid
	}
	clientIP := strings.TrimSpace(in.ClientIP)
	if len(clientIP) > 64 || strings.ContainsAny(clientIP, "\r\n\x00") {
		return nil, ErrInvalid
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
	var normalizedOrgName string
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txSettings, err := readRegistrationSettings(tx)
		if err != nil {
			return err
		}
		if txSettings.Mode == RegistrationModeAdminOnly {
			return ErrRegistrationClosed
		}
		if txSettings.Mode == RegistrationModeInviteOnly && inviteCodeRaw == "" {
			return ErrInviteCodeInvalid
		}
		var invite *InviteCode
		if inviteCodeRaw != "" {
			invite, err = loadInviteForRegistration(tx, inviteCodeRaw, rawAccountType, now)
			if err != nil {
				return err
			}
		}
		if invite == nil && txSettings.Mode != RegistrationModeOpen {
			return ErrInviteCodeInvalid
		}
		var existingNames int64
		if err := tx.Model(&Account{}).Where("username = ?", username).Count(&existingNames).Error; err != nil {
			return err
		}
		if existingNames != 0 {
			return ErrUsernameTaken
		}
		joinOrgID := ""
		createOwnerOrg := false
		orgDisplayName := ""
		if invite != nil && invite.Kind == "org_member" {
			accountType = "enterprise"
			var org Organization
			if err := tx.Where("id = ?", invite.OrgID).Take(&org).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrInviteCodeInvalid
				}
				return err
			}
			if org.Status != "active" {
				return ErrInviteCodeInvalid
			}
			var activeMembers int64
			if err := tx.Model(&OrgMember{}).Where("org_id = ? AND status = ?", org.ID, "active").Count(&activeMembers).Error; err != nil {
				return err
			}
			if activeMembers >= int64(org.SeatLimit) {
				return ErrOrgSeatLimit
			}
			joinOrgID = org.ID
		} else if accountType == "enterprise" {
			orgDisplayName, normalizedOrgName, err = normalizeOrgName(in.CompanyName)
			if err != nil {
				return err
			}
			var existingOrgs int64
			if err := tx.Model(&Organization{}).Where("normalized_name = ?", normalizedOrgName).Count(&existingOrgs).Error; err != nil {
				return err
			}
			if existingOrgs != 0 {
				return ErrOrgNameTaken
			}
			createOwnerOrg = true
		} else if strings.TrimSpace(in.CompanyName) != "" {
			return ErrInvalid
		}
		if invite != nil {
			if err := consumeInviteCode(tx, invite.Code, now); err != nil {
				return err
			}
		}
		bonus := txSettings.DefaultBonusCredits
		source := "self"
		if invite != nil {
			if invite.BonusCredits > 0 {
				bonus = invite.BonusCredits
			}
			if invite.Kind == "org_member" {
				source = "org_invite"
			} else {
				source = "invite_code"
			}
		}
		account := Account{
			ID:             userID,
			Username:       username,
			PasswordHash:   hash,
			Role:           "user",
			AccountType:    accountType,
			DisplayName:    displayName,
			RegisterSource: source,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if bonus > 0 && !createOwnerOrg {
			account.Credits = bonus
		}
		if err := tx.Create(&account).Error; err != nil {
			return err
		}
		if createOwnerOrg {
			orgID, genErr := randomID(16)
			if genErr != nil {
				return genErr
			}
			org := Organization{
				ID:               orgID,
				Name:             orgDisplayName,
				NormalizedName:   normalizedOrgName,
				Status:           "active",
				SeatLimit:        txSettings.DefaultOrgSeatLimit,
				Credits:          bonus,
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
			member := OrgMember{OrgID: orgID, UserID: userID, OrgRole: "org_owner", Status: "active", JoinedAt: now}
			if err := tx.Create(&member).Error; err != nil {
				return err
			}
		} else if joinOrgID != "" {
			member := OrgMember{OrgID: joinOrgID, UserID: userID, OrgRole: "org_member", Status: "active", JoinedAt: now}
			if err := tx.Create(&member).Error; err != nil {
				return err
			}
		}
		if bonus > 0 {
			ledger := Ledger{ID: "register-bonus:" + userID, AccountID: userID, ActorID: "system", Delta: bonus, Reason: "register_bonus", CreatedAt: now}
			if err := tx.Create(&ledger).Error; err != nil {
				return err
			}
		}
		detail := fmt.Sprintf("%s:%s", accountType, source)
		if clientIP != "" {
			detail += ":" + clientIP
		}
		if err := tx.Create(&Audit{ID: auditID, ActorID: userID, TargetID: userID, Action: "register_account", Detail: detail, CreatedAt: now}).Error; err != nil {
			return err
		}
		account.PasswordHash = ""
		result = account
		return nil
	})
	if err != nil {
		if normalizedOrgName != "" && !isRegistrationSentinel(err) {
			var existing int64
			if s.db.WithContext(ctx).Model(&Organization{}).Where("normalized_name = ?", normalizedOrgName).Count(&existing).Error == nil && existing > 0 {
				return nil, ErrOrgNameTaken
			}
		}
		return nil, err
	}
	return &result, nil
}
