package oneclick

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"infinite-canvas/backend/internal/creativestudio"
	"time"
)

// ResumePreview describes the steps that a failed ad-reference task may still
// execute without charging completed segments again.
type ResumePreview struct {
	Available bool         `json:"available"`
	Total     int64        `json:"total"`
	Lines     []BudgetLine `json:"lines,omitempty"`
}

func (s *BudgetService) ResumePreview(ctx context.Context, owner, jobID string) (ResumePreview, error) {
	if s == nil || !identity.MatchString(owner) || !identity.MatchString(jobID) {
		return ResumePreview{}, ErrInvalid
	}
	job, err := s.queue.Get(ctx, owner, jobID)
	if err != nil {
		return ResumePreview{}, err
	}
	if job.Kind != "ad-reference" || job.Status != "failed" {
		return ResumePreview{}, ErrConflict
	}
	plan, err := resolveVideoPlan(ctx, owner, job.Kind, json.RawMessage(job.Input), s.assets, s.EditPlanner)
	if err != nil {
		return ResumePreview{}, err
	}
	preview := ResumePreview{}
	err = s.queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&BudgetQuote{}).Where("job_id = ? AND owner = ? AND status = ?", job.ID, owner, "reserved").Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrConflict
		}
		missing, err := missingPlanLines(tx, job, plan)
		if err != nil {
			return err
		}
		lines, total, err := buildBudgetLines(tx, job.Kind, []byte(job.Input), missing, "")
		if err != nil {
			return err
		}
		preview = ResumePreview{Available: len(lines) > 0, Total: total, Lines: lines}
		return nil
	})
	if err != nil {
		return ResumePreview{}, err
	}
	return preview, nil
}

func missingPlanLines(tx *gorm.DB, job *Job, plan videoPlan) ([]plannedLine, error) {
	var steps []Step
	if err := tx.Where("job_id = ? AND owner = ?", job.ID, job.Owner).Find(&steps).Error; err != nil {
		return nil, err
	}
	ready := make(map[string]bool, len(steps))
	failed := make(map[string]bool)
	for _, step := range steps {
		switch step.Status {
		case "ready":
			ready[step.Name] = true
		case "failed":
			failed[step.Name] = true
		default:
			// Unknown upstream outcomes must be reconciled first.
			return nil, ErrSubmissionUncertain
		}
	}
	missing := make([]plannedLine, 0, len(plan.Lines))
	missingNames := make(map[string]bool)
	for _, line := range plan.Lines {
		if ready[line.name] {
			continue
		}
		missing = append(missing, line)
		missingNames[line.name] = true
	}
	for name := range failed {
		if !missingNames[name] {
			return nil, ErrConflict
		}
	}
	if len(missing) == 0 {
		return nil, ErrConflict
	}
	return missing, nil
}

// Resume re-prices and atomically reserves only the missing plan steps of a
// failed ad-reference task, then requeues the same job. Completed segments are
// left committed on the earlier settled quote and are reused by the executor.
func (s *BudgetService) Resume(ctx context.Context, owner, jobID string, revision *editLayers) (*Job, error) {
	return s.resume(ctx, owner, jobID, revision, nil)
}
func (s *BudgetService) resume(ctx context.Context, owner, jobID string, revision *editLayers, take *replicaRevision) (*Job, error) {
	if s == nil || !identity.MatchString(owner) || !identity.MatchString(jobID) {
		return nil, ErrInvalid
	}
	job, err := s.queue.Get(ctx, owner, jobID)
	if err != nil {
		return nil, err
	}
	if job.Kind != "ad-reference" || job.Status != "failed" {
		return nil, ErrConflict
	}
	if (len(replicaShotsFromInput(job.Input)) > 0) != (take != nil) || take != nil && (revision != nil || take.MaxCredits == nil) {
		return nil, ErrInvalid
	}
	if take != nil && take.Version != "" && s.assets.VerifyOwned(ctx, owner, []string{take.Version}) != nil {
		return nil, ErrInvalid
	}
	if take != nil && take.ApprovedImages != nil && (take.Step != "" || len(take.ApprovedImages) == 0 || len(take.ApprovedImages) > 3*maxLongSegments || s.assets.VerifyOwned(ctx, owner, take.ApprovedImages) != nil) {
		return nil, ErrInvalid
	}
	input, err := s.revisionInput(ctx, job, revision)
	if err != nil {
		return nil, err
	}
	plan, err := resolveVideoPlan(ctx, owner, job.Kind, json.RawMessage(input), s.assets, s.EditPlanner)
	if err != nil {
		return nil, err
	}
	var resumed *Job
	err = s.queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current Job
		if err := tx.Where("id = ? AND owner = ?", job.ID, owner).Take(&current).Error; err != nil {
			return ErrNotFound
		}
		if current.Kind != "ad-reference" || current.Status != "failed" || current.Input != job.Input || current.Stage != job.Stage {
			return ErrConflict
		}
		if err := checkActiveJobLimit(tx, owner, current.ID); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&BudgetQuote{}).Where("job_id = ? AND owner = ? AND status = ?", current.ID, owner, "reserved").Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrConflict
		}
		if take != nil && take.Step != "" {
			if err := changeReplicaTake(tx, &current, plan, take); err != nil {
				return err
			}
		}
		missing, err := missingPlanLines(tx, &current, plan)
		if err != nil {
			return err
		}
		now := s.queue.now()
		quote := BudgetQuote{ID: uuid.NewString(), Owner: owner, Kind: current.Kind, Input: input, Status: "reserved", JobID: current.ID, CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(15 * time.Minute)}
		lines, total, err := buildBudgetLines(tx, current.Kind, []byte(input), missing, quote.ID)
		if err != nil {
			return err
		}
		if take != nil && total != *take.MaxCredits {
			return ErrConflict
		}
		if take != nil && take.ApprovedImages != nil {
			if err := recordImageApprovals(tx, &current, plan, take.ApprovedImages, total, now); err != nil {
				return err
			}
		}
		quote.Total = total
		updates := map[string]any{"status": "queued", "error": "", "lease_token": "", "lease_until": nil, "updated_at": now}
		message := "补跑未完成步骤"
		if take != nil && take.Step != "" {
			message = "重做 " + take.Step + "，保留旧版以便复核"
			if take.Version != "" {
				message = "已选择 " + take.Step + " 的历史版本，重新复核"
			}
		}
		if revision != nil {
			if err := applyRevision(&current, input, plan, missing, total, updates); err != nil {
				return err
			}
			message = "更换遮罩和校正视频，仅复核并合成，复用已完成的生成步骤"
		}
		res := tx.Model(&Job{}).Where("id = ? AND owner = ? AND status = ? AND input_hash = ?", current.ID, owner, "failed", job.InputHash).Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrConflict
		}
		debit := tx.Model(&creativestudio.Account{}).Where("id = ? AND disabled = ? AND credits >= ?", owner, false, total).UpdateColumn("credits", gorm.Expr("credits - ?", total))
		if debit.Error != nil {
			return debit.Error
		}
		if debit.RowsAffected != 1 {
			return creativestudio.ErrInsufficientCredits
		}
		if err := tx.Create(&quote).Error; err != nil {
			return err
		}
		if err := tx.Create(&lines).Error; err != nil {
			return err
		}
		if total > 0 {
			if err := tx.Create(&creativestudio.Ledger{ID: "budget-retry-debit:" + quote.ID, AccountID: owner, ActorID: "system", Delta: -total, Reason: "generation_budget_retry", CreatedAt: now}).Error; err != nil {
				return err
			}
		}
		names := make([]string, 0, len(missing))
		for _, line := range missing {
			names = append(names, line.name)
		}
		if err := tx.Where("job_id = ? AND owner = ? AND status = ? AND name IN ?", current.ID, owner, "failed", names).Delete(&Step{}).Error; err != nil {
			return err
		}
		if err := tx.Create(&HistoryRecord{ID: uuid.NewString(), JobID: current.ID, Owner: owner, Stage: current.Stage, Status: "retry_requested", Message: message, CreatedAt: now}).Error; err != nil {
			return err
		}
		current.Status = "queued"
		current.Error = ""
		current.LeaseToken = ""
		current.LeaseUntil = nil
		current.UpdatedAt = now
		resumed = &current
		return nil
	})
	if err != nil {
		return nil, err
	}
	return resumed, nil
}
