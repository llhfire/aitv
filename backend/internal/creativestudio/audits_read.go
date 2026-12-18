package creativestudio

import (
	"context"
	"strings"
)

type AuditFilter struct {
	Action   string `json:"action"`
	ActorID  string `json:"actorId"`
	TargetID string `json:"targetId"`
	Page     int    `json:"page"`
	PageSize int    `json:"pageSize"`
}

// ListAudits searches audit records in reverse chronological order.
func (s *Store) ListAudits(ctx context.Context, actorID string, filter AuditFilter) ([]Audit, int64, error) {
	if s == nil || s.db == nil {
		return nil, 0, ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, 0, err
	}
	page, pageSize, err := normalizePaging(filter.Page, filter.PageSize)
	if err != nil {
		return nil, 0, err
	}
	action := strings.TrimSpace(filter.Action)
	actorFilter := strings.TrimSpace(filter.ActorID)
	targetFilter := strings.TrimSpace(filter.TargetID)
	if len(action) > 40 || len(actorFilter) > 64 || len(targetFilter) > 64 || hasControlRune(action) || hasControlRune(actorFilter) || hasControlRune(targetFilter) {
		return nil, 0, ErrInvalid
	}
	db := s.db.WithContext(ctx).Model(&Audit{})
	if action != "" {
		db = db.Where("action = ?", action)
	}
	if actorFilter != "" {
		db = db.Where("actor_id = ?", actorFilter)
	}
	if targetFilter != "" {
		db = db.Where("target_id = ?", targetFilter)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Audit
	if err := db.Order("created_at DESC, id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	if rows == nil {
		rows = []Audit{}
	}
	return rows, total, nil
}
