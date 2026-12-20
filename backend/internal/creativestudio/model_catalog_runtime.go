package creativestudio

import (
	"context"
	"strings"
)

// ResolveCatalogTextModel resolves a published, verified text model to its
// server-side channel. Ambiguous model IDs cannot identify a unique channel.
func (s *Store) ResolveCatalogTextModel(ctx context.Context, keyDir, model string) (RuntimeModel, error) {
	if s == nil || s.db == nil || !modelName.MatchString(model) {
		return RuntimeModel{}, ErrInvalid
	}
	var rows []CatalogModel
	if err := s.db.WithContext(ctx).Table("creative_model_catalog AS m").
		Select("m.*").Joins("JOIN creative_model_channels AS c ON c.id = m.channel_id").
		Where("m.model_id = ? AND m.capability = ? AND m.enabled = ? AND m.verified = ? AND c.enabled = ?", model, "text", true, true, true).
		Limit(2).Scan(&rows).Error; err != nil {
		return RuntimeModel{}, err
	}
	if len(rows) == 0 {
		return RuntimeModel{}, ErrNotFound
	}
	if len(rows) != 1 {
		return RuntimeModel{}, ErrConflict
	}
	channel, err := s.ResolveChannelSecret(ctx, keyDir, rows[0].ChannelID)
	if err != nil {
		return RuntimeModel{}, err
	}
	if channel.Protocol != "openai-compatible" && channel.Protocol != "bailian-compatible" && channel.Protocol != "volcengine-ark" {
		return RuntimeModel{}, ErrInvalid
	}
	if strings.TrimSpace(channel.BaseURL) == "" || channel.Secret == "" {
		return RuntimeModel{}, ErrInvalid
	}
	return RuntimeModel{Model: rows[0].ModelID, Endpoint: channel.BaseURL, Secret: channel.Secret}, nil
}
