package oneclick

import (
	"context"
	"time"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/creativestudio"
)

// Called immediately before the provider POST, after expensive media probing
// and signing. Leave enough lease time for the longest model request timeout.
// A failed fence never authorizes another submit or refunds an unknown call.
func (e *Executor) beforeModelSend(ctx context.Context, job *Job, name, stage string, model ResolvedModel) error {
	if e == nil || e.Queue == nil || job == nil {
		return ErrConflict
	}
	return e.Queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var n int64
		if tx.Model(&Job{}).Where("id = ? AND owner = ? AND status = ? AND lease_token = ? AND lease_until > ?", job.ID, job.Owner, "running", job.LeaseToken, e.Queue.now().Add(4*time.Minute)).Count(&n).Error != nil || n != 1 {
			return ErrConflict
		}
		var step Step
		if tx.Where("job_id = ? AND owner = ? AND name = ? AND status = ? AND model = ? AND model_version = ?", job.ID, job.Owner, name, "submitting", model.Model, model.Version).Take(&step).Error != nil {
			return ErrConflict
		}
		if e.Budget != nil {
			var quote BudgetQuote
			if tx.Where("job_id = ? AND owner = ? AND status = ?", job.ID, job.Owner, "reserved").Take(&quote).Error != nil {
				return ErrConflict
			}
			var line BudgetLine
			if tx.Where("quote_id = ? AND name = ? AND stage = ? AND status = ? AND model = ? AND model_version = ?", quote.ID, name, stage, "inflight", model.Model, model.Version).Take(&line).Error != nil {
				return ErrConflict
			}
			var current creativestudio.StageModel
			if tx.Where("stage = ? AND verified = ? AND model = ? AND version = ?", stage, true, model.Model, model.Version).Take(&current).Error != nil {
				return ErrConflict
			}
		}
		return nil
	})
}
