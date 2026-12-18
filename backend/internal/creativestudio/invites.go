package creativestudio

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
)

const inviteCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

var inviteCodePattern = regexp.MustCompile(`^[A-Z0-9-]{4,32}$`)

// InviteCode is an administrator-issued registration credential.
type InviteCode struct {
	Code         string     `gorm:"primaryKey;size:32" json:"code"`
	Kind         string     `gorm:"not null;size:24" json:"kind"`
	OrgID        string     `gorm:"not null;default:'';size:64;index" json:"orgId"`
	MaxUses      int        `gorm:"not null;default:1" json:"maxUses"`
	UsedCount    int        `gorm:"not null;default:0" json:"usedCount"`
	BonusCredits int64      `gorm:"not null;default:0" json:"bonusCredits"`
	ExpiresAt    *time.Time `json:"expiresAt,omitempty"`
	Disabled     bool       `gorm:"not null;default:false" json:"disabled"`
	Note         string     `gorm:"not null;default:'';size:200" json:"note"`
	CreatedBy    string     `gorm:"not null;size:64" json:"createdBy"`
	CreatedAt    time.Time  `json:"createdAt"`
}

func (InviteCode) TableName() string { return "creative_invite_codes" }

type CreateInviteCodesInput struct {
	Kind         string     `json:"kind"`
	OrgID        string     `json:"orgId"`
	Count        int        `json:"count"`
	MaxUses      int        `json:"maxUses"`
	BonusCredits int64      `json:"bonusCredits"`
	ExpiresAt    *time.Time `json:"expiresAt"`
	Note         string     `json:"note"`
}

func validInviteKind(kind string) bool {
	return kind == "any" || kind == "personal" || kind == "enterprise" || kind == "org_member"
}

func normalizeInviteCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

func randomInviteCode() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	var out [14]byte
	copy(out[:5], "AITV-")
	for i := 0; i < 4; i++ {
		out[5+i] = inviteCodeAlphabet[int(raw[i])%len(inviteCodeAlphabet)]
	}
	out[9] = '-'
	for i := 0; i < 4; i++ {
		out[10+i] = inviteCodeAlphabet[int(raw[4+i])%len(inviteCodeAlphabet)]
	}
	return string(out[:]), nil
}

// CreateInviteCodes creates 1-50 invite codes atomically and returns the
// generated codes to the administrator for distribution.
func (s *Store) CreateInviteCodes(ctx context.Context, actorID string, in CreateInviteCodesInput) ([]InviteCode, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, err
	}
	if in.Kind == "" {
		in.Kind = "any"
	}
	if !validInviteKind(in.Kind) {
		return nil, ErrInvalid
	}
	in.OrgID = strings.TrimSpace(in.OrgID)
	if in.Kind == "org_member" {
		if in.OrgID == "" || len(in.OrgID) > 64 {
			return nil, ErrInvalid
		}
	} else if in.OrgID != "" {
		return nil, ErrInvalid
	}
	if in.Count == 0 {
		in.Count = 1
	}
	if in.Count < 1 || in.Count > 50 {
		return nil, ErrInvalid
	}
	if in.MaxUses == 0 {
		in.MaxUses = 1
	}
	if in.MaxUses < 1 || in.MaxUses > 100000 {
		return nil, ErrInvalid
	}
	if in.BonusCredits < 0 || in.BonusCredits > maxCredits {
		return nil, ErrInvalid
	}
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 200 {
		return nil, ErrInvalid
	}
	now := s.now()
	if in.ExpiresAt != nil {
		expires := in.ExpiresAt.UTC()
		if !expires.After(now) {
			return nil, ErrInvalid
		}
		in.ExpiresAt = &expires
	}
	auditID, err := randomID(16)
	if err != nil {
		return nil, err
	}
	var created []InviteCode
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		if in.Kind == "org_member" {
			var org Organization
			if err := tx.Where("id = ? AND status = ?", in.OrgID, "active").Take(&org).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrNotFound
				}
				return err
			}
		}
		created = make([]InviteCode, 0, in.Count)
		for i := 0; i < in.Count; i++ {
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
			row := InviteCode{
				Code:         code,
				Kind:         in.Kind,
				OrgID:        in.OrgID,
				MaxUses:      in.MaxUses,
				BonusCredits: in.BonusCredits,
				ExpiresAt:    in.ExpiresAt,
				Note:         in.Note,
				CreatedBy:    actorID,
				CreatedAt:    now,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			created = append(created, row)
		}
		target := in.OrgID
		if target == "" {
			target = "invite_codes"
		}
		return tx.Create(&Audit{
			ID:        auditID,
			ActorID:   actorID,
			TargetID:  target,
			Action:    "invite_code_create",
			Detail:    fmt.Sprintf("%s:%d", in.Kind, in.Count),
			CreatedAt: now,
		}).Error
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

// ListInviteCodes returns invite codes in reverse creation order with paging.
func (s *Store) ListInviteCodes(ctx context.Context, actorID string, page, pageSize int) ([]InviteCode, int64, error) {
	if page < 1 || page > 100000 || pageSize < 1 || pageSize > 200 {
		return nil, 0, ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, 0, err
	}
	var total int64
	if err := s.db.WithContext(ctx).Model(&InviteCode{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []InviteCode
	if err := s.db.WithContext(ctx).Order("created_at DESC, code ASC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// SetInviteCodeDisabled enables or disables an existing invite code.
func (s *Store) SetInviteCodeDisabled(ctx context.Context, actorID, code string, disabled bool) error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return err
	}
	code = normalizeInviteCode(code)
	if !inviteCodePattern.MatchString(code) {
		return ErrInvalid
	}
	auditID, err := randomID(16)
	if err != nil {
		return err
	}
	now := s.now()
	detail := "active"
	if disabled {
		detail = "disabled"
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		result := tx.Model(&InviteCode{}).Where("code = ?", code).UpdateColumn("disabled", disabled)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrNotFound
		}
		return tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: code, Action: "invite_code_update", Detail: detail, CreatedAt: now}).Error
	})
}

// loadInviteForRegistration validates an invite code for the requested account
// type. It must be called inside the registration transaction.
func loadInviteForRegistration(tx *gorm.DB, rawCode, accountType string, now time.Time) (*InviteCode, error) {
	code := normalizeInviteCode(rawCode)
	if !inviteCodePattern.MatchString(code) {
		return nil, ErrInviteCodeInvalid
	}
	var invite InviteCode
	if err := tx.Where("code = ?", code).Take(&invite).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInviteCodeInvalid
		}
		return nil, err
	}
	if invite.Disabled || invite.UsedCount >= invite.MaxUses || (invite.ExpiresAt != nil && !invite.ExpiresAt.After(now)) {
		return nil, ErrInviteCodeInvalid
	}
	switch invite.Kind {
	case "any":
	case "personal":
		if accountType != "" && accountType != "personal" {
			return nil, ErrInviteCodeInvalid
		}
	case "enterprise":
		if accountType != "enterprise" {
			return nil, ErrInviteCodeInvalid
		}
	case "org_member":
		if accountType == "personal" {
			return nil, ErrInviteCodeInvalid
		}
	default:
		return nil, ErrInviteCodeInvalid
	}
	return &invite, nil
}

// consumeInviteCode atomically increments usage only when the code still has
// remaining capacity, preventing concurrent over-issuance.
func consumeInviteCode(tx *gorm.DB, code string, now time.Time) error {
	result := tx.Model(&InviteCode{}).
		Where("code = ? AND disabled = ? AND used_count < max_uses AND (expires_at IS NULL OR expires_at > ?)", code, false, now).
		UpdateColumn("used_count", gorm.Expr("used_count + 1"))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrInviteCodeInvalid
	}
	return nil
}
