package creativestudio

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	registrationSettingKey     = "registration"
	RegistrationModeInviteOnly = "invite_only"
	RegistrationModeOpen       = "open"
	RegistrationModeAdminOnly  = "admin_only"
)

// SystemSetting stores admin-managed workspace configuration as JSON values.
type SystemSetting struct {
	Key       string    `gorm:"primaryKey;size:64" json:"key"`
	ValueJSON string    `gorm:"not null;type:text" json:"-"`
	UpdatedBy string    `gorm:"not null;size:64" json:"updatedBy"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (SystemSetting) TableName() string { return "creative_system_settings" }

// RegistrationSettings controls self-service registration and default grants.
type RegistrationSettings struct {
	Mode                string `json:"mode"`
	DefaultBonusCredits int64  `json:"defaultBonusCredits"`
	DefaultOrgSeatLimit int    `json:"defaultOrgSeatLimit"`
	CreditYuanRate      int64  `json:"creditYuanRate"`
}

func defaultRegistrationSettings() RegistrationSettings {
	return RegistrationSettings{
		Mode:                RegistrationModeInviteOnly,
		DefaultBonusCredits: 0,
		DefaultOrgSeatLimit: 10,
		CreditYuanRate:      10,
	}
}

func validRegistrationMode(mode string) bool {
	return mode == RegistrationModeInviteOnly || mode == RegistrationModeOpen || mode == RegistrationModeAdminOnly
}

func normalizeRegistrationSettings(in RegistrationSettings) (RegistrationSettings, error) {
	if !validRegistrationMode(in.Mode) {
		return RegistrationSettings{}, ErrInvalid
	}
	if in.DefaultBonusCredits < 0 || in.DefaultBonusCredits > maxCredits {
		return RegistrationSettings{}, ErrInvalid
	}
	if in.DefaultOrgSeatLimit < 1 || in.DefaultOrgSeatLimit > 10000 {
		return RegistrationSettings{}, ErrInvalid
	}
	if in.CreditYuanRate < 1 || in.CreditYuanRate > 100000 {
		return RegistrationSettings{}, ErrInvalid
	}
	return in, nil
}

// GetRegistrationSettings returns the persisted registration policy, falling
// back to safe defaults when no administrator has saved settings yet.
func (s *Store) GetRegistrationSettings(ctx context.Context) (RegistrationSettings, error) {
	if s == nil || s.db == nil {
		return RegistrationSettings{}, ErrInvalid
	}
	return readRegistrationSettings(s.db.WithContext(ctx))
}

func readRegistrationSettings(db *gorm.DB) (RegistrationSettings, error) {
	settings := defaultRegistrationSettings()
	var row SystemSetting
	lookup := db.Where("key = ?", registrationSettingKey).Take(&row).Error
	if errors.Is(lookup, gorm.ErrRecordNotFound) {
		return settings, nil
	}
	if lookup != nil {
		return RegistrationSettings{}, lookup
	}
	if row.ValueJSON != "" {
		var stored RegistrationSettings
		if err := json.Unmarshal([]byte(row.ValueJSON), &stored); err != nil {
			return RegistrationSettings{}, ErrInvalid
		}
		if stored.Mode == "" {
			stored.Mode = settings.Mode
		}
		if stored.DefaultOrgSeatLimit == 0 {
			stored.DefaultOrgSeatLimit = settings.DefaultOrgSeatLimit
		}
		if stored.CreditYuanRate == 0 {
			stored.CreditYuanRate = settings.CreditYuanRate
		}
		normalized, err := normalizeRegistrationSettings(stored)
		if err != nil {
			return RegistrationSettings{}, err
		}
		settings = normalized
	}
	return settings, nil
}

// UpdateRegistrationSettings validates and persists the registration policy.
// Only admins may update it and the change is recorded in the audit log.
func (s *Store) UpdateRegistrationSettings(ctx context.Context, actorID string, in RegistrationSettings) (RegistrationSettings, error) {
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return RegistrationSettings{}, err
	}
	normalized, err := normalizeRegistrationSettings(in)
	if err != nil {
		return RegistrationSettings{}, err
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return RegistrationSettings{}, err
	}
	now := s.now()
	row := SystemSetting{Key: registrationSettingKey, ValueJSON: string(encoded), UpdatedBy: actorID, UpdatedAt: now}
	audit := Audit{ID: "", ActorID: actorID, TargetID: registrationSettingKey, Action: "system_settings_update", Detail: normalized.Mode, CreatedAt: now}
	auditID, err := randomID(16)
	if err != nil {
		return RegistrationSettings{}, err
	}
	audit.ID = auditID
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "key"}},
			DoUpdates: clause.AssignmentColumns([]string{"value_json", "updated_by", "updated_at"}),
		}).Create(&row).Error; err != nil {
			return err
		}
		return tx.Create(&audit).Error
	})
	if err != nil {
		return RegistrationSettings{}, err
	}
	return normalized, nil
}
