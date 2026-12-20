package oneclick

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// A partial retry reserves only missing steps. Reused outputs and archived
// takes must have their own receipt from a settled quote, not a new line.
func verifySettledTake(tx *gorm.DB, job Job, step Step) error {
	if job.Kind != "ad-reference" || step.Status != "ready" || !externalIdentity.MatchString(step.ExternalID) {
		return ErrConflict
	}
	name := step.Name
	if original, ok := strings.CutPrefix(name, priorPrefix); ok {
		const suffix = 37 // hyphen + canonical UUID, assigned by changeReplicaTake
		if len(original) <= suffix || original[len(original)-suffix] != '-' {
			return ErrConflict
		}
		id, err := uuid.Parse(original[len(original)-suffix+1:])
		name = original[:len(original)-suffix]
		if err != nil || id == uuid.Nil || !replicaMediaStep(name) {
			return ErrConflict
		}
	}
	var line BudgetLine
	err := tx.Table("creative_oneclick_budget_lines AS l").Select("l.*").
		Joins("JOIN creative_oneclick_budget_quotes AS q ON q.id = l.quote_id").
		Joins("JOIN creative_oneclick_events AS e ON e.job_id = q.job_id AND e.owner = q.owner AND e.stage = l.name AND e.created_at BETWEEN q.created_at AND q.updated_at").
		Where("q.job_id = ? AND q.owner = ? AND q.kind = ? AND q.status = ?", job.ID, job.Owner, job.Kind, "settled").
		Where("l.name = ? AND l.status = ? AND l.model = ? AND l.model_version = ? AND l.price = ?", name, "committed", step.Model, step.ModelVersion, step.Amount).
		Where("e.status = ? AND e.external_id = ? AND e.created_at BETWEEN ? AND ?", "submitted", step.ExternalID, step.CreatedAt, step.UpdatedAt).
		Take(&line).Error
	if err != nil || (isTextStage(line.Stage) && strings.TrimSpace(step.TextOutput) == "") || (!isTextStage(line.Stage) && !identity.MatchString(step.ResourceID)) {
		return ErrConflict
	}
	return nil
}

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
				if errors.Is(err, gorm.ErrRecordNotFound) && verifySettledTake(tx, job, step) == nil {
					continue
				}
				return ErrConflict
			}
			switch step.Status {
			case "submitting":
				// Only the local merge has no remote side effect. Keep every
				// paid receipt and its quoted amount intact during recovery.
				if job.Kind != "ad-reference" || job.Mode != "replica" || step.Name != "reference-merge" || line.Stage != "local_compose" || line.Status != "inflight" || step.Model != "local-ffmpeg" || step.ExternalID != "" || step.ResourceID != "" || step.Amount != line.Price {
					return ErrSubmissionUncertain
				}
				reset := tx.Model(&BudgetLine{}).Where("quote_id=? AND name=? AND status=?", quote.ID, step.Name, "inflight").UpdateColumn("status", "pending")
				if reset.Error != nil || reset.RowsAffected != 1 {
					return ErrConflict
				}
				removed := tx.Where("owner=? AND job_id=? AND name=? AND status=?", owner, id, step.Name, "submitting").Delete(&Step{})
				if removed.Error != nil || removed.RowsAffected != 1 {
					return ErrConflict
				}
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
