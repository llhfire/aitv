package creativestudio

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/localcrypto"
	"infinite-canvas/backend/internal/protocol"
)

// ListCatalogModels lists admin catalog models, optionally filtered by channel.
func (s *Store) ListCatalogModels(ctx context.Context, actorID, channelID string) ([]CatalogModel, error) {
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	if len(channelID) > 64 {
		return nil, ErrInvalid
	}
	q := s.db.WithContext(ctx).Model(&CatalogModel{})
	if channelID != "" {
		q = q.Where("channel_id = ?", channelID)
	}
	var rows []CatalogModel
	if err := q.Order("sort_order ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []CatalogModel{}
	}
	populateCatalogTags(rows)
	return rows, nil
}

// SaveCatalogModel creates or updates a catalog model entry.
func (s *Store) SaveCatalogModel(ctx context.Context, actorID string, in CatalogModelInput) (*CatalogModel, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, err
	}
	channelID := strings.TrimSpace(in.ChannelID)
	if channelID == "" || len(channelID) > 64 || !modelName.MatchString(in.ModelID) {
		return nil, ErrInvalid
	}
	if !validCatalogCapability(in.Capability) {
		return nil, ErrInvalid
	}
	displayName := strings.TrimSpace(in.DisplayName)
	if displayName == "" {
		displayName = in.ModelID
	}
	if utf8.RuneCountInString(displayName) > 120 || hasControlRune(displayName) {
		return nil, ErrInvalid
	}
	if in.CostFen < 0 || in.CostFen > maxCredits || in.CreditsHint < 0 || in.CreditsHint > maxCredits {
		return nil, ErrInvalid
	}
	if in.SortOrder < -100000 || in.SortOrder > 100000 {
		return nil, ErrInvalid
	}
	if in.PriceMultiplierBps == 0 {
		in.PriceMultiplierBps = 10000
	}
	if in.PriceMultiplierBps < 1 || in.PriceMultiplierBps > 100000 {
		return nil, ErrInvalid
	}
	tagsJSON, tags, err := normalizeTags(in.Tags)
	if err != nil {
		return nil, err
	}
	modelRowID := strings.TrimSpace(in.ID)
	if modelRowID != "" && !safeCatalogID.MatchString(modelRowID) {
		return nil, ErrInvalid
	}
	auditID, err := randomID(16)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var result CatalogModel
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		var channel ModelChannel
		if err := tx.Where("id = ?", channelID).Take(&channel).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		var old CatalogModel
		lookup := tx.Where("id = ?", modelRowID).Take(&old).Error
		exists := lookup == nil
		if lookup != nil && !errors.Is(lookup, gorm.ErrRecordNotFound) {
			return lookup
		}
		if modelRowID == "" {
			generated, genErr := randomID(16)
			if genErr != nil {
				return genErr
			}
			modelRowID = generated
		}
		var duplicates int64
		dupQuery := tx.Model(&CatalogModel{}).Where("channel_id = ? AND model_id = ?", channelID, in.ModelID)
		if exists {
			dupQuery = dupQuery.Where("id <> ?", modelRowID)
		}
		if err := dupQuery.Count(&duplicates).Error; err != nil {
			return err
		}
		if duplicates != 0 {
			return ErrConflict
		}
		row := CatalogModel{
			ID:                 modelRowID,
			ChannelID:          channelID,
			ModelID:            in.ModelID,
			DisplayName:        displayName,
			Capability:         in.Capability,
			Enabled:            in.Enabled,
			SortOrder:          in.SortOrder,
			CostFen:            in.CostFen,
			PriceMultiplierBps: in.PriceMultiplierBps,
			CreditsHint:        in.CreditsHint,
			TagsJSON:           tagsJSON,
			Verified:           in.Verified,
			UpdatedBy:          actorID,
			UpdatedAt:          now,
		}
		if exists {
			if err := tx.Model(&CatalogModel{}).Where("id = ?", modelRowID).Updates(map[string]any{
				"channel_id":           row.ChannelID,
				"model_id":             row.ModelID,
				"display_name":         row.DisplayName,
				"capability":           row.Capability,
				"enabled":              row.Enabled,
				"sort_order":           row.SortOrder,
				"cost_fen":             row.CostFen,
				"price_multiplier_bps": row.PriceMultiplierBps,
				"credits_hint":         row.CreditsHint,
				"tags_json":            row.TagsJSON,
				"verified":             row.Verified,
				"updated_by":           actorID,
				"updated_at":           now,
			}).Error; err != nil {
				return err
			}
		} else if err := tx.Create(&row).Error; err != nil {
			return err
		}
		if err := tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: modelRowID, Action: "catalog_model_save", Detail: row.ModelID, CreatedAt: now}).Error; err != nil {
			return err
		}
		row.Tags = tags
		result = row
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// DeleteCatalogModel removes a catalog model entry.
func (s *Store) DeleteCatalogModel(ctx context.Context, actorID, modelID string) error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return err
	}
	modelID = strings.TrimSpace(modelID)
	if modelID == "" || len(modelID) > 64 {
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
		var row CatalogModel
		if err := tx.Where("id = ?", modelID).Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if err := tx.Where("id = ?", modelID).Delete(&CatalogModel{}).Error; err != nil {
			return err
		}
		return tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: modelID, Action: "catalog_model_delete", Detail: row.ModelID, CreatedAt: now}).Error
	})
}

// BindCatalogModelToStage synchronizes the selected catalog model's channel
// endpoint, encrypted key and model ID into creative_stage_models, inheriting
// the catalog model's verification state.
func (s *Store) BindCatalogModelToStage(ctx context.Context, actorID, keyDir, stage, catalogModelID string) error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return err
	}
	stage = strings.TrimSpace(stage)
	catalogModelID = strings.TrimSpace(catalogModelID)
	if !validStage(stage) || catalogModelID == "" || len(catalogModelID) > 64 {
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
		var catalog CatalogModel
		if err := tx.Where("id = ?", catalogModelID).Take(&catalog).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		var channel ModelChannel
		if err := tx.Where("id = ?", catalog.ChannelID).Take(&channel).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if !channel.Enabled || channel.EncryptedKey == "" {
			return ErrInvalid
		}
		if _, err := localcrypto.Decrypt(keyDir, channel.EncryptedKey); err != nil {
			return err
		}
		baseEndpoint, err := normalizeModelEndpoint(channel.BaseURL)
		if err != nil {
			return ErrInvalid
		}
		var old StageModel
		lookup := tx.Where("stage = ?", stage).Take(&old).Error
		if lookup != nil && !errors.Is(lookup, gorm.ErrRecordNotFound) {
			return lookup
		}
		exists := lookup == nil
		oldSub2API := exists && old.VideoProtocol == protocol.Sub2APIVideoProtocol && validVideoProtocolForStage(stage, old.VideoProtocol)
		sameBinding := false
		if exists && old.Model == catalog.ModelID {
			if oldSub2API {
				sameBinding = promoteSub2APIEndpoint(baseEndpoint) == promoteSub2APIEndpoint(old.Endpoint)
			} else {
				sameBinding = baseEndpoint == old.Endpoint
			}
		}
		endpoint := baseEndpoint
		constraints := false
		videoProtocol := ""
		if sameBinding {
			constraints = old.TaskTypeConstraints
			if validVideoProtocolForStage(stage, old.VideoProtocol) {
				videoProtocol = old.VideoProtocol
			}
			if oldSub2API {
				endpoint = promoteSub2APIEndpoint(baseEndpoint)
			}
		}
		next := StageModel{
			Stage:               stage,
			Model:               catalog.ModelID,
			Endpoint:            endpoint,
			EncryptedKey:        channel.EncryptedKey,
			Version:             old.Version + 1,
			Verified:            catalog.Verified,
			TaskTypeConstraints: constraints,
			VideoProtocol:       videoProtocol,
			UpdatedBy:           actorID,
			UpdatedAt:           now,
		}
		if exists {
			result := tx.Model(&StageModel{}).Where("stage = ? AND version = ?", stage, old.Version).Select("model", "endpoint", "encrypted_key", "version", "verified", "task_type_constraints", "video_protocol", "updated_by", "updated_at").Updates(&next)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrConflict
			}
		} else if err := tx.Create(&next).Error; err != nil {
			return err
		}
		return tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: stage, Action: "model_stage_bind", Detail: catalog.ModelID, CreatedAt: now}).Error
	})
}

// ListPublishedCatalogModels returns the client-safe model catalogue without
// endpoints or credentials.
func (s *Store) ListPublishedCatalogModels(ctx context.Context) ([]PublishedCatalogModel, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	type publishedRow struct {
		ID          string
		ModelID     string
		DisplayName string
		Capability  string
		SortOrder   int
		CreditsHint int64
		TagsJSON    string
		Verified    bool
	}
	var rows []publishedRow
	if err := s.db.WithContext(ctx).
		Table("creative_model_catalog AS m").
		Select("m.id, m.model_id, m.display_name, m.capability, m.sort_order, m.credits_hint, m.tags_json, m.verified").
		Joins("JOIN creative_model_channels AS c ON c.id = m.channel_id").
		Where("m.enabled = ? AND c.enabled = ?", true, true).
		Order("m.sort_order ASC, m.id ASC").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]PublishedCatalogModel, 0, len(rows))
	for _, row := range rows {
		result = append(result, PublishedCatalogModel{
			ID:          row.ID,
			ModelID:     row.ModelID,
			DisplayName: row.DisplayName,
			Capability:  row.Capability,
			SortOrder:   row.SortOrder,
			CreditsHint: row.CreditsHint,
			Tags:        parseCatalogTags(row.TagsJSON),
			Verified:    row.Verified,
		})
	}
	return result, nil
}
