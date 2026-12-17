package creativestudio

import (
	"context"
	"time"
)

// OperationalRecord intentionally excludes task inputs, outputs, upstream IDs,
// session tokens and model credentials.
type OperationalRecord struct {
	ID        string
	Owner     string
	Actor     string
	Kind      string
	Status    string
	Amount    int64
	CreatedAt time.Time
}

// ListOperationalRecords enforces the administrator check at the data layer.
// Queries are bounded and filtered in SQL before pagination.
func (s *Store) ListOperationalRecords(ctx context.Context, actor, category, owner, status string, page int) ([]OperationalRecord, int64, error) {
	if page < 1 || page > 100000 || len(owner) > 128 || len(status) > 32 {
		return nil, 0, ErrInvalid
	}
	db := s.db.WithContext(ctx)
	if err := requireAdmin(db, actor); err != nil {
		return nil, 0, err
	}
	var table, fields string
	switch category {
	case "jobs":
		table = "creative_oneclick_jobs"
		fields = "id, owner, kind, status, created_at"
	case "ledger":
		table = "creative_ledger"
		fields = "id, account_id AS owner, reason AS kind, delta AS amount, created_at"
	case "audit":
		table = "creative_audits"
		fields = "id, target_id AS owner, actor_id AS actor, action AS kind, created_at"
	default:
		return nil, 0, ErrInvalid
	}
	if !db.Migrator().HasTable(table) {
		return nil, 0, ErrInvalid
	}
	q := db.Table(table)
	if owner != "" {
		column := "owner"
		if category == "ledger" {
			column = "account_id"
		} else if category == "audit" {
			column = "target_id"
		}
		q = q.Where(column+" = ?", owner)
	}
	if status != "" {
		if category != "jobs" {
			return nil, 0, ErrInvalid
		}
		q = q.Where("status = ?", status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []OperationalRecord
	if err := q.Select(fields).Order("created_at DESC, id DESC").Limit(30).Offset((page - 1) * 30).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}
