package oneclick

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const imageApproved = "image_approved"

// An approval belongs to an exact frame asset of an exact job. The history
// stores the asset ID and the public projection adds the readable label.
func recordImageApprovals(tx *gorm.DB, job *Job, plan videoPlan, ids []string, remaining int64, now time.Time) error {
	var names []string
	for _, l := range plan.Lines {
		if l.stage == "image_edit" {
			names = append(names, l.name)
		}
	}
	if len(ids) == 0 || len(ids) != len(names) || plan.Mode != "replica" {
		return ErrInvalid
	}
	var first BudgetQuote
	var committed int64
	if err := tx.Where("owner=? AND job_id=? AND status=?", job.Owner, job.ID, "settled").Order("created_at ASC").First(&first).Error; err != nil {
		return ErrConflict
	}
	if err := tx.Table("creative_oneclick_budget_lines AS l").Joins("JOIN creative_oneclick_budget_quotes AS q ON q.id=l.quote_id").Where("q.owner=? AND q.job_id=? AND l.status=?", job.Owner, job.ID, "committed").Select("COALESCE(SUM(l.price),0)").Scan(&committed).Error; err != nil {
		return err
	}
	if committed+remaining > first.Total {
		return ErrConflict
	}
	for i, id := range ids {
		var current Step
		if !identity.MatchString(id) || tx.Where("owner=? AND job_id=? AND name=? AND status=? AND resource_id=?", job.Owner, job.ID, names[i], "ready", id).Take(&current).Error != nil {
			return ErrConflict
		}
		row := HistoryRecord{ID: uuid.NewString(), JobID: job.ID, Owner: job.Owner, Stage: "reference-review-" + strings.TrimPrefix(dependentVideo(names[i]), "replica-video-"), Status: imageApproved, Message: id, CreatedAt: now}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

func (e *Executor) reviewReplicaFrame(ctx context.Context, job *Job, sh ReplicaShot, k int, take replicaTake, product string) (bool, error) {
	t, brief := take.keys[k], take.brief
	i := sh.Index - 1
	var count int64
	if err := e.Queue.db.WithContext(ctx).Model(&HistoryRecord{}).Where("owner=? AND job_id=? AND stage=? AND status=? AND message=?", job.Owner, job.ID, fmt.Sprintf("reference-review-%02d", i+1), imageApproved, t.image).Count(&count).Error; err != nil {
		return false, ErrSubmissionUncertain
	}
	if count > 0 {
		return true, nil
	}
	review := e.EditReviewer.(replicaImageReviewer).ReviewReplicaImage
	label := "参考图"
	if sh.Mode != "" {
		review = e.EditReviewer.(replicaInspector).ReviewReplicaKeyframe
		label = fmt.Sprintf("参考图 %d · 原片 %.3fs", k+1, float64(sh.StartFrame+t.frame)/editFPS)
	}
	full := func() (EditReviewResult, error) { return review(ctx, job.Owner, t.base, product, t.image, brief) }
	var verdict EditReviewResult
	var err error
	if sh.Mode != "" {
		pos, ok := slices.BinarySearch(take.indices, t.frame)
		if !ok || pos >= len(take.tracking.Frames) {
			return false, replicaFail("参考图缺少对应帧的商品跟踪记录")
		}
		verdict, err = e.checkTrackedCandidate(ctx, ReplicaDetailRequest{Parts: take.tracking.Parts, Owner: job.Owner, Source: t.base, Candidate: t.image, Product: product, Prompt: brief, Tracks: take.tracking.Frames[pos : pos+1]}, full)
	} else {
		verdict, err = full()
	}
	return e.replicaVerdict(ctx, job, i, label, verdict, err)
}
