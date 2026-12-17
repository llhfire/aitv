package oneclick

import (
	"context"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// RetryKnownResults resumes an interrupted, confirmed task only when every
// provider submission was durably journaled. Unknown submissions are never
// retried because a provider may have accepted them before the connection lost.
func (q *Queue) RetryKnownResults(ctx context.Context, owner, id string) error {
	if q == nil || !identity.MatchString(owner) || !identity.MatchString(id) {
		return ErrInvalid
	}
	return q.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var job Job
		if err := tx.Where("id = ? AND owner = ?", id, owner).Take(&job).Error; err != nil {
			return ErrNotFound
		}
		if job.Status != "needs_attention" {
			return ErrConflict
		}
		var quote BudgetQuote
		if err := tx.Where("job_id = ? AND owner = ? AND status = ?", id, owner, "reserved").Take(&quote).Error; err != nil {
			return ErrConflict
		}
		var steps []Step
		if err := tx.Where("job_id = ? AND owner = ?", id, owner).Find(&steps).Error; err != nil {
			return err
		}
		for _, step := range steps {
			var line BudgetLine
			if err := tx.Where("quote_id = ? AND name = ?", quote.ID, step.Name).Take(&line).Error; err != nil {
				return ErrConflict
			}
			switch step.Status {
			case "submitted":
				if !externalIdentity.MatchString(step.ExternalID) || line.Status != "inflight" {
					return ErrSubmissionUncertain
				}
			case "ready":
				if line.Status != "inflight" && line.Status != "committed" {
					return ErrConflict
				}
			case "failed":
				if line.Status != "inflight" && line.Status != "refunded" {
					return ErrConflict
				}
			default:
				return ErrSubmissionUncertain
			}
		}
		res := tx.Model(&Job{}).Where("id = ? AND owner = ? AND status = ?", id, owner, "needs_attention").Updates(map[string]any{"status": "queued", "error": "", "lease_token": "", "lease_until": nil, "updated_at": q.now()})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrConflict
		}
		return tx.Create(&HistoryRecord{ID: uuid.NewString(), JobID: id, Owner: owner, Stage: job.Stage, Status: "recovery_requested", Message: "尝试取回已提交任务", CreatedAt: q.now()}).Error
	})
}
