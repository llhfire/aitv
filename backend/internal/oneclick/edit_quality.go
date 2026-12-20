package oneclick

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type EditReviewer interface {
	ReviewEdit(context.Context, EditReviewRequest) (EditReviewResult, error)
}

type editProtector interface {
	ProtectEdit(ctx context.Context, owner, jobID, sourceClipID, candidateID, fullMaskID string, startSec, endSec int, fullCandidate bool) (string, error)
}

// Both optional videos use the original timeline. Neither is sent to the
// video generation provider or changes the number of chargeable steps.
type editLayers struct {
	Mask       string `json:"editMask"`
	Correction string `json:"editCorrection"`
}

func (l editLayers) validate(ctx context.Context, owner, source string, assets AssetGuard, duration float64) error {
	if l == (editLayers{}) {
		return nil
	}
	if l.Mask == "" || l.Mask == source || l.Correction == source || l.Mask == l.Correction {
		return &sub2APIVideoValidationError{message: "请使用独立的全长遮罩，校正视频需配合遮罩使用"}
	}
	for _, id := range []string{l.Mask, l.Correction} {
		if id == "" {
			continue
		}
		d, err := probeEditDuration(ctx, owner, assets, id, nil, nil)
		if err != nil || d <= 0 || editFrameCount(d) != editFrameCount(duration) {
			return &sub2APIVideoValidationError{message: "遮罩和校正视频必须可读取，并与原片在 30 帧时间线上等长"}
		}
	}
	return nil
}

func (e *Executor) checkEditTools(plan videoPlan) error {
	if plan.Mode == "replica" {
		return e.checkReplicaTools(plan)
	}
	if !plan.HitMode {
		return nil
	}
	if plan.layers.Mask != "" {
		if _, ok := e.Composer.(editProtector); !ok || e.EditReviewer == nil {
			return ErrInvalid
		}
	}
	if e.EditReviewer != nil {
		if _, ok := e.Composer.(TimelineComposer); !ok {
			return ErrInvalid
		}
		for i, s := range plan.EditSegments {
			if _, err := editReviewIndices(float64(s.EndSec-s.StartSec), plan.relativeWindows(i)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p videoPlan) relativeWindows(i int) []EditWindow {
	if i >= len(p.EditWindows) {
		return nil
	}
	offset := p.EditSegments[i].StartSec * editFPS
	var ranges []EditWindow
	for _, w := range p.EditWindows[i] {
		ranges = append(ranges, EditWindow{w.StartFrame - offset, w.EndFrame - offset})
	}
	return ranges
}

func (e *Executor) logReview(ctx context.Context, job *Job, i int, status, message string) error {
	stage := fmt.Sprintf("reference-review-%02d", i+1)
	return e.Queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := Queue{db: tx, now: e.Queue.now}
		if err := q.transition(ctx, job.ID, job.LeaseToken, map[string]any{"stage": stage}); err != nil {
			return err
		}
		return tx.Create(&HistoryRecord{ID: uuid.NewString(), JobID: job.ID, Owner: job.Owner, Stage: stage, Status: status, Message: message, CreatedAt: q.now()}).Error
	})
}

// Finish all paid stages before reviewing. A failed review can use an explicit,
// owner-supplied correction once, never another paid generation request.
func (e *Executor) reviewEdits(ctx context.Context, job *Job, plan videoPlan, sources, candidates, images []string, prompt string) error {
	if e.EditReviewer == nil {
		return nil
	}
	var blocked []string
	for i, span := range plan.EditSegments {
		label := fmt.Sprintf("第 %d 段（原片 %d 秒起）", i+1, span.StartSec)
		if err := e.Queue.transition(ctx, job.ID, job.LeaseToken, map[string]any{"stage": fmt.Sprintf("reference-review-%02d", i+1)}); err != nil {
			return err
		}
		req := EditReviewRequest{Owner: job.Owner, SourceVideo: sources[i], Prompt: prompt, ImageRefs: images, Duration: float64(span.EndSec - span.StartSec), Windows: plan.relativeWindows(i)}
		for attempt, id := range []string{candidates[i], plan.layers.Correction} {
			if job.Stage == revisionStage && attempt == 0 {
				continue
			}
			var err error
			if plan.layers.Mask != "" {
				id, err = e.Composer.(editProtector).ProtectEdit(ctx, job.Owner, job.ID, sources[i], id, plan.layers.Mask, span.StartSec, span.EndSec, attempt == 1)
			}
			reason := "局部合成未完成"
			var verdict EditReviewResult
			if err == nil && id != "" {
				req.EditedVideo = id
				verdict, err = e.EditReviewer.ReviewEdit(ctx, req)
				reason = "视觉复核未完成"
			}
			status := "review_blocked"
			if err == nil && verdict.Passed {
				status, reason = "review_passed", "视觉抽查通过"
				candidates[i] = id
			} else if err == nil && len(verdict.Issues) > 0 {
				reason = "段内 " + strings.Join(verdict.Issues, "，")
			}
			if info := completedReview(err); info != "" {
				reason += "，" + info
			}
			if attempt == 1 {
				reason = "使用遮罩内校正画面，" + reason
			}
			if err := e.logReview(ctx, job, i, status, label+reason); err != nil {
				return err
			}
			if status == "review_passed" {
				break
			}
			if err == nil && attempt == 0 && plan.layers.Correction != "" && len(verdict.Issues) > 0 {
				continue
			}
			blocked = append(blocked, label+reason)
			break
		}
	}
	if len(blocked) > 0 {
		return &definiteFailureError{message: fmt.Sprintf("%d 段待复核，已保留生成片段，未合成。%s", len(blocked), truncateUTF8(strings.Join(blocked, "。"), 800))}
	}
	return nil
}
