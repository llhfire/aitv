package creativestudio

import (
	"context"
	"errors"
	"infinite-canvas/backend/internal/mediakit"
	"os"
	"strings"
	"time"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/localcrypto"
)

// ErrExternalConfigMissing reports that neither the database nor the
// environment provides credentials for an external provider.
var ErrExternalConfigMissing = errors.New("external_provider_not_configured")

// ExternalProviderDefinition describes one server-side external data provider
// that the hosted workspace may call with an encrypted service token.
type ExternalProviderDefinition struct {
	ID              string `json:"id"`
	Label           string `json:"label"`
	DefaultEndpoint string `json:"defaultEndpoint"`
	EnvVar          string `json:"-"`
}

var externalProviderDefinitions = []ExternalProviderDefinition{
	{ID: "tikhub", Label: "TikHub（抖音视频/挂车解析）", DefaultEndpoint: "https://api.tikhub.io", EnvVar: "TIKHUB_TOKEN"},
	{ID: "justone", Label: "JustOneAPI（抖音商品 SKU 详情）", DefaultEndpoint: "https://api.justoneapi.com", EnvVar: "JUSTONE_TOKEN"},
	{ID: mediakit.Stage, Label: "MediaKit 视频处理", DefaultEndpoint: mediakit.Base},
}

func findExternalProvider(id string) (ExternalProviderDefinition, bool) {
	for _, def := range externalProviderDefinitions {
		if def.ID == id {
			return def, true
		}
	}
	return ExternalProviderDefinition{}, false
}

// ExternalConfig is the persisted, admin-managed provider configuration. The
// token is always stored encrypted with the workspace settings key.
type ExternalConfig struct {
	Provider     string `gorm:"primaryKey;size:40"`
	Endpoint     string `gorm:"not null;size:512"`
	EncryptedKey string `gorm:"not null;type:text" json:"-"`
	Version      int64  `gorm:"not null"`
	UpdatedBy    string `gorm:"not null;size:64"`
	UpdatedAt    time.Time
}

func (ExternalConfig) TableName() string { return "creative_external_configs" }

// ExternalConfigSummary is the secret-free view returned to administrators.
type ExternalConfigSummary struct {
	Provider        string `json:"provider"`
	Label           string `json:"label"`
	DefaultEndpoint string `json:"defaultEndpoint"`
	Endpoint        string `json:"endpoint"`
	HasKey          bool   `json:"hasKey"`
	Source          string `json:"source"`
}

// ExternalRuntimeConfig is the resolved server-side runtime configuration. The
// token must never be serialized to logs, responses or browser callers.
type ExternalRuntimeConfig struct {
	Provider string `json:"provider"`
	Endpoint string `json:"endpoint"`
	Token    string `json:"-"`
	Version  int64  `json:"version"`
	Source   string `json:"source"`
}

// MigrateExternalConfigs creates or updates the external provider table.
func (s *Store) MigrateExternalConfigs(ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return s.db.WithContext(ctx).AutoMigrate(&ExternalConfig{})
}

// ListExternalConfigs returns every supported provider with its effective
// endpoint and whether a usable credential exists. It requires an admin actor
// and never exposes the credential or its ciphertext.
func (s *Store) ListExternalConfigs(ctx context.Context, actorID string) ([]ExternalConfigSummary, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, err
	}
	var rows []ExternalConfig
	if err := s.db.WithContext(ctx).Find(&rows).Error; err != nil {
		return nil, err
	}
	byProvider := make(map[string]ExternalConfig, len(rows))
	for _, row := range rows {
		byProvider[row.Provider] = row
	}
	result := make([]ExternalConfigSummary, 0, len(externalProviderDefinitions))
	for _, def := range externalProviderDefinitions {
		summary := ExternalConfigSummary{
			Provider:        def.ID,
			Label:           def.Label,
			DefaultEndpoint: def.DefaultEndpoint,
			Endpoint:        def.DefaultEndpoint,
		}
		row, hasRow := byProvider[def.ID]
		if hasRow && row.Endpoint != "" {
			summary.Endpoint = row.Endpoint
		}
		switch {
		case hasRow && row.EncryptedKey != "":
			summary.HasKey = true
			summary.Source = "db"
		case os.Getenv(def.EnvVar) != "":
			summary.HasKey = true
			summary.Source = "env"
		}
		result = append(result, summary)
	}
	return result, nil
}

// SaveExternalConfig persists an admin-managed provider endpoint and token.
// An empty rawKey keeps the previously stored credential; a new row requires a
// token. The plaintext token is never written to the audit log.
func (s *Store) SaveExternalConfig(ctx context.Context, actorID, keyDir, provider, endpoint, rawKey string) error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	if _, ok := findExternalProvider(provider); !ok {
		return ErrInvalid
	}
	endpoint = strings.TrimSpace(endpoint)
	if endpoint != "" {
		normalized, err := normalizeModelEndpoint(endpoint)
		if err != nil {
			return ErrInvalid
		}
		endpoint = normalized
	}
	if rawKey != "" && !validSecret(rawKey) {
		return ErrInvalid
	}
	auditID, err := randomID(16)
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		var old ExternalConfig
		lookup := tx.Where("provider = ?", provider).Take(&old).Error
		if lookup != nil && !errors.Is(lookup, gorm.ErrRecordNotFound) {
			return lookup
		}
		exists := lookup == nil
		if provider == mediakit.Stage && exists && old.Endpoint != endpoint && rawKey == "" {
			return ErrInvalid
		}
		ciphertext := old.EncryptedKey
		if rawKey != "" {
			encrypted, err := localcrypto.Encrypt(keyDir, rawKey)
			if err != nil {
				return err
			}
			ciphertext = encrypted
		} else if !exists || ciphertext == "" {
			return ErrInvalid
		}
		next := ExternalConfig{
			Provider:     provider,
			Endpoint:     endpoint,
			EncryptedKey: ciphertext,
			Version:      old.Version + 1,
			UpdatedBy:    actorID,
			UpdatedAt:    s.now(),
		}
		if !exists {
			if err := tx.Create(&next).Error; err != nil {
				return err
			}
		} else {
			result := tx.Model(&ExternalConfig{}).
				Where("provider = ? AND version = ?", provider, old.Version).
				Select("endpoint", "encrypted_key", "version", "updated_by", "updated_at").
				Updates(&next)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrConflict
			}
		}
		return tx.Create(&Audit{
			ID:        auditID,
			ActorID:   actorID,
			TargetID:  provider,
			Action:    "external_config_save",
			Detail:    endpoint,
			CreatedAt: s.now(),
		}).Error
	})
}

// ResolveExternalConfig resolves the runtime provider configuration for trusted
// server workers, preferring the encrypted database record and falling back to
// the provider's environment variable when the database has no key.
func (s *Store) ResolveExternalConfig(ctx context.Context, keyDir, provider string) (ExternalRuntimeConfig, error) {
	if s == nil || s.db == nil {
		return ExternalRuntimeConfig{}, ErrInvalid
	}
	def, ok := findExternalProvider(provider)
	if !ok {
		return ExternalRuntimeConfig{}, ErrInvalid
	}
	endpoint := def.DefaultEndpoint
	var row ExternalConfig
	lookup := s.db.WithContext(ctx).Where("provider = ?", provider).Take(&row).Error
	if lookup != nil && !errors.Is(lookup, gorm.ErrRecordNotFound) {
		return ExternalRuntimeConfig{}, lookup
	}
	if lookup == nil {
		if row.Endpoint != "" {
			endpoint = row.Endpoint
		}
		if row.EncryptedKey != "" {
			token, err := localcrypto.Decrypt(keyDir, row.EncryptedKey)
			if err != nil {
				return ExternalRuntimeConfig{}, err
			}
			if token != "" {
				return ExternalRuntimeConfig{
					Provider: provider,
					Endpoint: endpoint,
					Token:    token,
					Version:  row.Version,
					Source:   "db",
				}, nil
			}
		}
	}
	if token := os.Getenv(def.EnvVar); token != "" {
		return ExternalRuntimeConfig{
			Provider: provider,
			Endpoint: endpoint,
			Token:    token,
			Source:   "env",
		}, nil
	}
	return ExternalRuntimeConfig{}, ErrExternalConfigMissing
}
