package creativestudio

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/localcrypto"
)

var safeCatalogID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ModelChannel is an admin-configured upstream channel shared by catalog models.
type ModelChannel struct {
	ID             string    `gorm:"primaryKey;size:64" json:"id"`
	Name           string    `gorm:"not null;size:120" json:"name"`
	Protocol       string    `gorm:"not null;size:40" json:"protocol"`
	BaseURL        string    `gorm:"not null;size:512" json:"baseUrl"`
	EncryptedKey   string    `gorm:"not null;type:text" json:"-"`
	KeyPreview     string    `gorm:"not null;default:'';size:32" json:"keyPreview"`
	MaxConcurrency int       `gorm:"not null;default:5" json:"maxConcurrency"`
	TimeoutSec     int       `gorm:"not null;default:60" json:"timeoutSec"`
	Enabled        bool      `gorm:"not null;default:true" json:"enabled"`
	UpdatedBy      string    `gorm:"not null;size:64" json:"updatedBy"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

func (ModelChannel) TableName() string { return "creative_model_channels" }

// CatalogModel is a selectable model published by an admin, bound to a channel.
type CatalogModel struct {
	ID                 string    `gorm:"primaryKey;size:64" json:"id"`
	ChannelID          string    `gorm:"not null;index;size:64;uniqueIndex:idx_catalog_channel_model" json:"channelId"`
	ModelID            string    `gorm:"not null;size:160;uniqueIndex:idx_catalog_channel_model" json:"modelId"`
	DisplayName        string    `gorm:"not null;size:120" json:"displayName"`
	Capability         string    `gorm:"not null;size:24" json:"capability"`
	Enabled            bool      `gorm:"not null;default:false" json:"enabled"`
	SortOrder          int       `gorm:"not null;default:0" json:"sortOrder"`
	CostFen            int64     `gorm:"not null;default:0" json:"costFen"`
	PriceMultiplierBps int       `gorm:"not null;default:10000" json:"priceMultiplierBps"`
	CreditsHint        int64     `gorm:"not null;default:0" json:"creditsHint"`
	TagsJSON           string    `gorm:"not null;default:'[]';type:text" json:"-"`
	Tags               []string  `gorm:"-" json:"tags"`
	Verified           bool      `gorm:"not null;default:false" json:"verified"`
	UpdatedBy          string    `gorm:"not null;size:64" json:"updatedBy"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

func (CatalogModel) TableName() string { return "creative_model_catalog" }

type ModelChannelInput struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Protocol       string `json:"protocol"`
	BaseURL        string `json:"baseUrl"`
	Key            string `json:"key"`
	MaxConcurrency int    `json:"maxConcurrency"`
	TimeoutSec     int    `json:"timeoutSec"`
	Enabled        *bool  `json:"enabled"`
}

type CatalogModelInput struct {
	ID                 string   `json:"id"`
	ChannelID          string   `json:"channelId"`
	ModelID            string   `json:"modelId"`
	DisplayName        string   `json:"displayName"`
	Capability         string   `json:"capability"`
	Enabled            bool     `json:"enabled"`
	SortOrder          int      `json:"sortOrder"`
	CostFen            int64    `json:"costFen"`
	PriceMultiplierBps int      `json:"priceMultiplierBps"`
	CreditsHint        int64    `json:"creditsHint"`
	Tags               []string `json:"tags"`
	Verified           bool     `json:"verified"`
}

// RuntimeModelChannel is the decrypted channel used only by trusted workers.
type RuntimeModelChannel struct {
	ID             string
	Name           string
	Protocol       string
	BaseURL        string `json:"-"`
	Secret         string `json:"-"`
	MaxConcurrency int
	TimeoutSec     int
	Enabled        bool
}

// PublishedCatalogModel is the secret-free model catalogue exposed to clients.
type PublishedCatalogModel struct {
	ID          string   `json:"id"`
	ModelID     string   `json:"modelId"`
	DisplayName string   `json:"displayName"`
	Capability  string   `json:"capability"`
	SortOrder   int      `json:"sortOrder"`
	CreditsHint int64    `json:"creditsHint"`
	Tags        []string `json:"tags"`
	Verified    bool     `json:"verified"`
}

func validChannelProtocol(protocol string) bool {
	return protocol == "openai-compatible" || protocol == "volcengine-ark" || protocol == "bailian-compatible"
}

func validCatalogCapability(capability string) bool {
	switch capability {
	case "text", "vision", "image", "video", "audio", "asr":
		return true
	default:
		return false
	}
}

func maskChannelKey(secret string) string {
	runes := []rune(secret)
	if len(runes) <= 8 {
		return "****"
	}
	return string(runes[:3]) + "****" + string(runes[len(runes)-4:])
}

func normalizeTags(tags []string) (string, []string, error) {
	seen := map[string]bool{}
	cleaned := make([]string, 0, len(tags))
	for _, tag := range tags {
		trimmed := strings.TrimSpace(tag)
		if trimmed == "" {
			continue
		}
		if utf8.RuneCountInString(trimmed) > 32 || hasControlRune(trimmed) {
			return "", nil, ErrInvalid
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		cleaned = append(cleaned, trimmed)
		if len(cleaned) > 16 {
			return "", nil, ErrInvalid
		}
	}
	encoded, err := json.Marshal(cleaned)
	if err != nil {
		return "", nil, err
	}
	return string(encoded), cleaned, nil
}

func parseCatalogTags(encoded string) []string {
	tags := []string{}
	if strings.TrimSpace(encoded) == "" {
		return tags
	}
	if err := json.Unmarshal([]byte(encoded), &tags); err != nil {
		return []string{}
	}
	if tags == nil {
		return []string{}
	}
	return tags
}

func populateCatalogTags(rows []CatalogModel) {
	for i := range rows {
		rows[i].Tags = parseCatalogTags(rows[i].TagsJSON)
	}
}

// ListModelChannels returns admin channel metadata without ciphertext.
func (s *Store) ListModelChannels(ctx context.Context, actorID string) ([]ModelChannel, error) {
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, err
	}
	var rows []ModelChannel
	if err := s.db.WithContext(ctx).Order("updated_at DESC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].EncryptedKey = ""
	}
	if rows == nil {
		rows = []ModelChannel{}
	}
	return rows, nil
}

// SaveModelChannel creates or updates a channel, encrypting its key with the
// workspace key and exposing only a masked preview in admin views.
func (s *Store) SaveModelChannel(ctx context.Context, actorID, keyDir string, in ModelChannelInput) (*ModelChannel, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 120 || hasControlRune(name) {
		return nil, ErrInvalid
	}
	if !validChannelProtocol(in.Protocol) {
		return nil, ErrInvalid
	}
	baseURL, err := normalizeModelEndpoint(in.BaseURL)
	if err != nil {
		return nil, ErrInvalid
	}
	if in.MaxConcurrency == 0 {
		in.MaxConcurrency = 5
	}
	if in.TimeoutSec == 0 {
		in.TimeoutSec = 60
	}
	if in.MaxConcurrency < 1 || in.MaxConcurrency > 100 || in.TimeoutSec < 5 || in.TimeoutSec > 600 {
		return nil, ErrInvalid
	}
	if in.Key != "" && !validSecret(in.Key) {
		return nil, ErrInvalid
	}
	channelID := strings.TrimSpace(in.ID)
	if channelID != "" && !safeCatalogID.MatchString(channelID) {
		return nil, ErrInvalid
	}
	auditID, err := randomID(16)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var result ModelChannel
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		var old ModelChannel
		lookup := tx.Where("id = ?", channelID).Take(&old).Error
		exists := lookup == nil
		if lookup != nil && !errors.Is(lookup, gorm.ErrRecordNotFound) {
			return lookup
		}
		if channelID == "" {
			generated, genErr := randomID(16)
			if genErr != nil {
				return genErr
			}
			channelID = generated
		}
		ciphertext := old.EncryptedKey
		preview := old.KeyPreview
		if in.Key != "" {
			encrypted, encErr := localcrypto.Encrypt(keyDir, in.Key)
			if encErr != nil {
				return encErr
			}
			ciphertext = encrypted
			preview = maskChannelKey(in.Key)
		} else if !exists || ciphertext == "" {
			return ErrInvalid
		} else if old.BaseURL != baseURL {
			return ErrInvalid
		}
		enabled := true
		if exists {
			enabled = old.Enabled
		}
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		row := ModelChannel{
			ID:             channelID,
			Name:           name,
			Protocol:       in.Protocol,
			BaseURL:        baseURL,
			EncryptedKey:   ciphertext,
			KeyPreview:     preview,
			MaxConcurrency: in.MaxConcurrency,
			TimeoutSec:     in.TimeoutSec,
			Enabled:        enabled,
			UpdatedBy:      actorID,
			UpdatedAt:      now,
		}
		if exists {
			if err := tx.Model(&ModelChannel{}).Where("id = ?", channelID).Updates(map[string]any{
				"name":            row.Name,
				"protocol":        row.Protocol,
				"base_url":        row.BaseURL,
				"encrypted_key":   row.EncryptedKey,
				"key_preview":     row.KeyPreview,
				"max_concurrency": row.MaxConcurrency,
				"timeout_sec":     row.TimeoutSec,
				"enabled":         row.Enabled,
				"updated_by":      actorID,
				"updated_at":      now,
			}).Error; err != nil {
				return err
			}
		} else {
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			if !enabled {
				if err := tx.Model(&ModelChannel{}).Where("id = ?", channelID).UpdateColumn("enabled", false).Error; err != nil {
					return err
				}
				row.Enabled = false
			}
		}
		if err := tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: channelID, Action: "model_channel_save", Detail: name, CreatedAt: now}).Error; err != nil {
			return err
		}
		row.EncryptedKey = ""
		result = row
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// DeleteModelChannel removes an unreferenced channel.
func (s *Store) DeleteModelChannel(ctx context.Context, actorID, channelID string) error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return err
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" || len(channelID) > 64 {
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
		var row ModelChannel
		if err := tx.Where("id = ?", channelID).Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		var modelCount int64
		if err := tx.Model(&CatalogModel{}).Where("channel_id = ?", channelID).Count(&modelCount).Error; err != nil {
			return err
		}
		if modelCount > 0 {
			return ErrConflict
		}
		if err := tx.Where("id = ?", channelID).Delete(&ModelChannel{}).Error; err != nil {
			return err
		}
		return tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: channelID, Action: "model_channel_delete", Detail: row.Name, CreatedAt: now}).Error
	})
}

// ResolveChannelSecret decrypts a channel's credential for trusted server workers.
func (s *Store) ResolveChannelSecret(ctx context.Context, keyDir, channelID string) (RuntimeModelChannel, error) {
	if s == nil || s.db == nil {
		return RuntimeModelChannel{}, ErrInvalid
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" || len(channelID) > 64 {
		return RuntimeModelChannel{}, ErrInvalid
	}
	var row ModelChannel
	if err := s.db.WithContext(ctx).Where("id = ?", channelID).Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return RuntimeModelChannel{}, ErrNotFound
		}
		return RuntimeModelChannel{}, err
	}
	if !row.Enabled || row.EncryptedKey == "" {
		return RuntimeModelChannel{}, ErrInvalid
	}
	secret, err := localcrypto.Decrypt(keyDir, row.EncryptedKey)
	if err != nil {
		return RuntimeModelChannel{}, err
	}
	if secret == "" {
		return RuntimeModelChannel{}, ErrInvalid
	}
	return RuntimeModelChannel{
		ID:             row.ID,
		Name:           row.Name,
		Protocol:       row.Protocol,
		BaseURL:        row.BaseURL,
		Secret:         secret,
		MaxConcurrency: row.MaxConcurrency,
		TimeoutSec:     row.TimeoutSec,
		Enabled:        row.Enabled,
	}, nil
}
