package bootstrap

import (
	"context"
	"errors"
	"time"
)

type OperationalCanvas struct {
	ID, Owner, Kind string
	Amount          int64
	CreatedAt       time.Time
}

// OperationalCanvasPage only exposes canvas metadata; callers must enforce
// administrator authorization before calling it.
func (r *Runtime) OperationalCanvasPage(ctx context.Context, owner string, page int) ([]OperationalCanvas, int64, error) {
	if r == nil || r.db == nil || page < 1 || page > 100000 || len(owner) > 128 {
		return nil, 0, errors.New("invalid request")
	}
	q := r.db.WithContext(ctx).Table("canvas_projects")
	if owner != "" {
		q = q.Where("user_id = ?", owner)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return nil, 0, err
	}
	var rows []OperationalCanvas
	if err := q.Select("id, user_id AS owner, title AS kind, revision AS amount, created_at").Order("created_at DESC,id DESC").Limit(30).Offset((page - 1) * 30).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, count, nil
}
