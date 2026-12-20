package oneclick

import (
	"context"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// A failure code does not establish that a submitted task was non-billable.
// Persist the safe diagnostic and uncertain job state together while retaining
// the submitted step, external ID and reserved budget for reconciliation.
func (e *Executor) recordUpstreamFailure(ctx context.Context, job *Job, failure *upstreamStageFailure) error {
	if e == nil || e.Queue == nil || job == nil || failure == nil || !identity.MatchString(failure.stage) {
		return ErrInvalid
	}
	code := sanitizedUpstreamCode(failure.code)
	message := "上游任务返回失败，结果待核对"
	if code != "" {
		message += "（错误码：" + code + "）"
	}
	return e.Queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&Job{}).Where("id = ? AND owner = ? AND status = ? AND lease_token = ? AND lease_until > ?", job.ID, job.Owner, "running", job.LeaseToken, e.Queue.now()).Count(&count).Error; err != nil || count != 1 {
			return ErrConflict
		}
		stepQuery := tx.Model(&Step{}).Where("job_id = ? AND owner = ? AND name = ? AND status = ?", job.ID, job.Owner, failure.stage, "submitted")
		if failure.sync {
			stepQuery = tx.Model(&Step{}).Where("job_id = ? AND owner = ? AND name = ? AND status = ?", job.ID, job.Owner, failure.stage, "submitting")
		} else {
			stepQuery = stepQuery.Where("external_id <> ?", "")
		}
		if err := stepQuery.Count(&count).Error; err != nil || count != 1 {
			return ErrConflict
		}
		q := &Queue{db: tx, now: e.Queue.now}
		if err := q.transition(ctx, job.ID, job.LeaseToken, map[string]any{"status": "needs_attention", "error": message, "lease_token": "", "lease_until": nil}); err != nil {
			return err
		}
		return tx.Create(&HistoryRecord{ID: uuid.NewString(), JobID: job.ID, Owner: job.Owner, Stage: failure.stage, Status: "upstream_failed", Message: message, CreatedAt: e.Queue.now()}).Error
	})
}
