package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func nextQuotedJobQuery(tx *gorm.DB) *gorm.DB {
	query := tx.Table("creative_oneclick_jobs AS j").Select("j.*").
		Joins("JOIN creative_oneclick_budget_quotes AS q ON q.job_id = j.id AND q.owner = j.owner AND q.status = ?", "reserved").
		Where("j.status = ?", "queued").Order("j.created_at,j.id")
	return lockForClaim(tx, query)
}

// ClaimQuoted never changes an old or unconfirmed job, even if it predates
// this release and happens to have status queued.
func (q *Queue) ClaimQuoted(ctx context.Context, lease time.Duration) (*Job, error) {
	if q == nil || lease <= 0 || lease > time.Hour {
		return nil, ErrInvalid
	}
	var claimed *Job
	err := q.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var job Job
		err := nextQuotedJobQuery(tx).Take(&job).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		now := q.now()
		token := uuid.NewString()
		until := now.Add(lease)
		result := tx.Model(&Job{}).Where("id = ? AND owner = ? AND status = ?", job.ID, job.Owner, "queued").Updates(map[string]any{"status": "running", "lease_token": token, "lease_until": until, "updated_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return nil
		}
		job.Status = "running"
		job.LeaseToken = token
		job.LeaseUntil = &until
		job.UpdatedAt = now
		claimed = &job
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

// RecoverExpiredQuoted leaves legacy tasks untouched, including legacy tasks
// that were already running when this version started.
func (q *Queue) RecoverExpiredQuoted(ctx context.Context) (int64, error) {
	if q == nil {
		return 0, ErrInvalid
	}
	res := q.db.WithContext(ctx).Model(&Job{}).
		Where("status = ? AND lease_until <= ?", "running", q.now()).
		Where("EXISTS (SELECT 1 FROM creative_oneclick_budget_quotes AS q WHERE q.job_id = creative_oneclick_jobs.id AND q.owner = creative_oneclick_jobs.owner AND q.status = ?)", "reserved").
		Updates(map[string]any{"status": "needs_attention", "error": "任务中断，请先核对上游任务后再重试", "lease_token": "", "lease_until": nil, "updated_at": q.now()})
	return res.RowsAffected, res.Error
}

// CheckQuote verifies only stages actually required by the submitted input.
// It must be called before confirmation as well as immediately before work.
func (w *Worker) CheckQuote(ctx context.Context, owner, quoteID string) error {
	if w == nil || w.Executor == nil || w.Executor.Budget == nil || w.Executor.Queue == nil || w.Executor.Models == nil || w.Executor.Provider == nil || !identity.MatchString(owner) || !identity.MatchString(quoteID) {
		return ErrInvalid
	}
	var quote BudgetQuote
	if err := w.Executor.Queue.db.WithContext(ctx).Where("id = ? AND owner = ? AND status IN ?", quoteID, owner, []string{"offered", "reserved"}).Take(&quote).Error; err != nil {
		return ErrNotFound
	}
	if quote.Status == "offered" && !w.Executor.Queue.now().Before(quote.ExpiresAt) {
		return ErrConflict
	}
	plan, err := resolveVideoPlan(ctx, quote.Owner, quote.Kind, json.RawMessage(quote.Input), w.Executor.Assets, w.Executor.EditPlanner)
	if err != nil {
		return err
	}
	var lines []BudgetLine
	if err = w.Executor.Queue.db.WithContext(ctx).Where("quote_id = ?", quote.ID).Find(&lines).Error; err != nil {
		return err
	}
	planByName := make(map[string]plannedLine, len(plan.Lines))
	for _, step := range plan.Lines {
		planByName[step.name] = step
	}
	if quote.Status == "offered" && len(lines) != len(plan.Lines) {
		return ErrConflict
	}
	if plan.Mode == "replica" {
		vision, err := w.Executor.Models.Resolve(ctx, "vision")
		if err != nil || vision.Model == "" || vision.Version < 1 {
			return ErrInvalid
		}
	}
	if err := w.Executor.checkEditTools(plan); err != nil {
		return err
	}
	if plan.HitMode && plan.Mode != "replica" && !hitPlanWholeVideo(plan) {
		if _, ok := w.Executor.Composer.(EditRangeSplitter); !ok {
			return ErrInvalid
		}
		if _, ok := w.Executor.Composer.(TimelineComposer); !ok {
			return ErrInvalid
		}
		if _, ok := w.Executor.Composer.(ReferenceComposer); !ok {
			return ErrInvalid
		}
	}
	byName := make(map[string]BudgetLine, len(lines))
	for _, line := range lines {
		step, ok := planByName[line.Name]
		if !ok || line.Stage != step.stage {
			return ErrConflict
		}
		if _, duplicate := byName[line.Name]; duplicate {
			return ErrConflict
		}
		byName[line.Name] = line
	}
	if quote.Status == "reserved" && len(lines) != len(plan.Lines) {
		// A retry quote prices only the missing steps. Every step absent from
		// the quote must already be durably completed on the same job.
		if quote.JobID == "" {
			return ErrConflict
		}
		for _, step := range plan.Lines {
			if _, ok := byName[step.name]; ok {
				continue
			}
			var existing Step
			if err := w.Executor.Queue.db.WithContext(ctx).Where("job_id = ? AND owner = ? AND name = ? AND status = ?", quote.JobID, quote.Owner, step.name, "ready").Take(&existing).Error; err != nil {
				return ErrConflict
			}
		}
	}
	supported, ok := w.Executor.Provider.(interface{ Supports(string) bool })
	if !ok {
		return ErrInvalid
	}
	for _, step := range plan.Lines {
		line, ok := byName[step.name]
		if !ok {
			continue
		}
		if plan.Mode == "replica" && quote.Status == "reserved" && (line.Status == "committed" || line.Status == "refunded") {
			// Completed stages do not use the current provider configuration.
			status := "ready"
			if line.Status == "refunded" {
				status = "failed"
			}
			var existing Step
			if err := w.Executor.Queue.db.WithContext(ctx).Where("owner=? AND job_id=? AND name=? AND status=? AND amount=?", quote.Owner, quote.JobID, line.Name, status, line.Price).Take(&existing).Error; err != nil {
				return ErrConflict
			}
			if step.stage != "local_compose" && (existing.Model != line.Model || existing.ModelVersion != line.ModelVersion) {
				return ErrConflict
			}
			continue
		}
		if step.stage == "local_compose" {
			if w.Executor.Composer == nil {
				return ErrInvalid
			}
			if step.name == "reference-merge" && plan.Mode != "replica" {
				if _, ok := w.Executor.Composer.(ReferenceComposer); !ok {
					return ErrInvalid
				}
			}
			continue
		}
		if !supported.Supports(step.stage) {
			return ErrInvalid
		}
		model, err := w.Executor.Models.Resolve(ctx, step.stage)
		if err != nil || model.Model != line.Model || model.Version != line.ModelVersion {
			return ErrConflict
		}
		if err := validateSub2APIVideoQuote(quote.Kind, json.RawMessage(quote.Input), model.VideoProtocol, step.name, step.stage); err != nil {
			return err
		}
		if specific, ok := w.Executor.Provider.(interface{ SupportsModel(string, string) bool }); ok && !specific.SupportsModel(step.stage, model.Model) {
			return ErrInvalid
		}
		if specific, ok := w.Executor.Provider.(interface {
			SupportsInput(string, string, json.RawMessage) bool
		}); ok && !specific.SupportsInput(step.stage, model.Model, json.RawMessage(quote.Input)) {
			return ErrInvalid
		}
	}
	return nil
}

func (w *Worker) checkJobQuote(ctx context.Context, job *Job) error {
	var quote BudgetQuote
	if err := w.Executor.Queue.db.WithContext(ctx).Where("job_id = ? AND owner = ? AND status = ?", job.ID, job.Owner, "reserved").Take(&quote).Error; err != nil {
		return ErrConflict
	}
	if quote.Kind != job.Kind || quote.Input != job.Input {
		return ErrConflict
	}
	return w.CheckQuote(ctx, job.Owner, quote.ID)
}
