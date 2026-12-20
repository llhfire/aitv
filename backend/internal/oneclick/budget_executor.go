package oneclick

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/creativestudio"
)

// budgetStep only admits a step frozen by the owner's confirmed quote.
func (e *Executor) budgetStep(ctx context.Context, job *Job, name, stage string, model ResolvedModel) (BudgetQuote, BudgetLine, error) {
	var quote BudgetQuote
	var line BudgetLine
	if err := e.Queue.db.WithContext(ctx).Where("job_id = ? AND owner = ? AND status = ?", job.ID, job.Owner, "reserved").Take(&quote).Error; err != nil {
		return quote, line, ErrConflict
	}
	if err := e.Queue.db.WithContext(ctx).Where("quote_id = ? AND name = ? AND stage = ?", quote.ID, name, stage).Take(&line).Error; err != nil {
		return quote, line, ErrConflict
	}
	if stage != "local_compose" && (line.Model != model.Model || line.ModelVersion != model.Version) {
		return quote, line, ErrConflict
	}
	return quote, line, nil
}

// Executed in the same transaction as the step journal. An interrupted
// submission cannot be mistaken for an unused budget line.
func (e *Executor) beginBudgetStep(tx *gorm.DB, job *Job, name string, model ResolvedModel, amount int64) error {
	var quote BudgetQuote
	if err := tx.Where("job_id = ? AND owner = ? AND status = ?", job.ID, job.Owner, "reserved").Take(&quote).Error; err != nil {
		return ErrConflict
	}
	var line BudgetLine
	if err := tx.Where("quote_id = ? AND name = ? AND price = ? AND status = ?", quote.ID, name, amount, "pending").Take(&line).Error; err != nil {
		return ErrConflict
	}
	if line.Stage != "local_compose" {
		var current creativestudio.StageModel
		if line.Model != model.Model || line.ModelVersion != model.Version || tx.Where("stage = ? AND verified = ? AND version = ? AND model = ?", line.Stage, true, line.ModelVersion, line.Model).Take(&current).Error != nil {
			return ErrConflict
		}
	}
	result := tx.Model(&BudgetLine{}).Where("quote_id = ? AND name = ? AND status = ?", quote.ID, name, "pending").UpdateColumn("status", "inflight")
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrConflict
	}
	return nil
}

func (e *Executor) finishBudgetStep(ctx context.Context, job *Job, name, status string) error {
	var quote BudgetQuote
	if err := e.Queue.db.WithContext(ctx).Where("job_id = ? AND owner = ? AND status = ?", job.ID, job.Owner, "reserved").Take(&quote).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrConflict
		}
		return ErrConflict
	}
	err := e.Budget.line(ctx, job.Owner, quote.ID, name, "inflight", status)
	if errors.Is(err, ErrInvalid) && status == "committed" {
		// A resumed job reuses steps completed under an earlier settled quote;
		// those lines are already committed and have no row in the retry quote.
		var committed int64
		countErr := e.Queue.db.WithContext(ctx).Table("creative_oneclick_budget_lines AS l").
			Joins("JOIN creative_oneclick_budget_quotes AS q ON q.id = l.quote_id").
			Where("q.job_id = ? AND q.owner = ? AND l.name = ? AND l.status = ?", job.ID, job.Owner, name, "committed").
			Count(&committed).Error
		var ready int64
		stepErr := e.Queue.db.WithContext(ctx).Model(&Step{}).
			Where("job_id = ? AND owner = ? AND name = ? AND status = ?", job.ID, job.Owner, name, "ready").
			Count(&ready).Error
		if countErr == nil && stepErr == nil && committed > 0 && ready == 1 {
			return nil
		}
	}
	return err
}

// ReconcileFinalized handles a crash between a durable terminal job and its
// budget refund. Any still-inflight stage prevents release and is left for
// operator investigation; the method never submits provider work.
func (s *BudgetService) ReconcileFinalized(ctx context.Context, limit int) (int, error) {
	if s == nil || limit < 1 || limit > 1000 {
		return 0, ErrInvalid
	}
	var quotes []BudgetQuote
	err := s.queue.db.WithContext(ctx).Table("creative_oneclick_budget_quotes AS q").
		Select("q.*").Joins("JOIN creative_oneclick_jobs AS j ON j.id = q.job_id AND j.owner = q.owner").
		Where("q.status = ? AND j.status IN ?", "reserved", []string{"completed", "failed"}).
		Where("NOT EXISTS (SELECT 1 FROM creative_oneclick_budget_lines AS l WHERE l.quote_id = q.id AND l.status = ?)", "inflight").
		Order("q.created_at, q.id").Limit(limit).Scan(&quotes).Error
	if err != nil {
		return 0, err
	}
	count := 0
	for _, quote := range quotes {
		err := s.release(ctx, quote.Owner, quote.ID)
		if err == ErrSubmissionUncertain {
			continue
		}
		if err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}
