package oneclick

import (
	"context"
	"errors"
)

// Settle already dispatched work before splitting or rechecking a scene. A
// later visual veto must never strand a billed video with no retrieval path.
func (e *Executor) settleReplicaReceipts(ctx context.Context, job *Job) error {
	if e.Budget == nil {
		return nil
	}
	var active []BudgetLine
	err := e.Queue.db.WithContext(ctx).Table("creative_oneclick_budget_lines AS l").
		Select("l.*").Joins("JOIN creative_oneclick_budget_quotes AS q ON q.id = l.quote_id").
		Where("q.owner=? AND q.job_id=? AND q.status=? AND l.status=?", job.Owner, job.ID, "reserved", "inflight").
		Order("l.name").Find(&active).Error
	if err != nil {
		return ErrSubmissionUncertain
	}
	var failure, uncertain error
	for _, line := range active {
		if ctx.Err() != nil {
			return ErrSubmissionUncertain
		}
		if err := e.settleReplicaReceipt(ctx, job, line); err != nil {
			if errors.Is(err, ErrDefiniteFailure) {
				failure = err
			} else {
				uncertain = errors.Join(uncertain, err)
			}
		}
	}
	// Never expose a definite failure to the release path while a sibling
	// submission remains unsettled. Each known receipt gets its own attempt.
	if uncertain != nil {
		return uncertain
	}
	return failure
}

func (e *Executor) settleReplicaReceipt(ctx context.Context, job *Job, line BudgetLine) error {
	var step Step
	if e.Queue.db.WithContext(ctx).Where("owner=? AND job_id=? AND name=?", job.Owner, job.ID, line.Name).Take(&step).Error != nil {
		return ErrSubmissionUncertain
	}
	switch step.Status {
	case "ready":
		if e.commitStep(ctx, job, line.Name) != nil {
			return ErrSubmissionUncertain
		}
		return nil
	case "failed":
		if e.refundStep(ctx, job, line.Name) != nil {
			return ErrSubmissionUncertain
		}
		return ErrDefiniteFailure
	case "submitted":
		if !externalIdentity.MatchString(step.ExternalID) || line.Stage == "local_compose" {
			return ErrSubmissionUncertain
		}
		// stageSource validates the model and reuses the original external
		// ID. The line is inflight, so it cannot reserve a new submission.
		_, err := e.stage(ctx, job, line.Name, line.Stage, "", nil, 0, "", "")
		return err
	default:
		return ErrSubmissionUncertain
	}
}
