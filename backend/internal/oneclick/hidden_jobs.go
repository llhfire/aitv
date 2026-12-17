package oneclick

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// HiddenJob is a reversible owner-only list preference. Neither the job nor
// its results, billing entries or history are removed.
type HiddenJob struct {
	JobID     string `gorm:"primaryKey;size:36"`
	Owner     string `gorm:"not null;index;size:128"`
	CreatedAt time.Time
}

func (HiddenJob) TableName() string { return "creative_oneclick_hidden_jobs" }

func (q *Queue) Hidden(ctx context.Context, owner string, limit int) ([]Job, error) {
	if !identity.MatchString(owner) {
		return nil, ErrInvalid
	}
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	var jobs []Job
	err := q.db.WithContext(ctx).Where("owner = ? AND EXISTS (SELECT 1 FROM creative_oneclick_hidden_jobs h WHERE h.job_id = creative_oneclick_jobs.id AND h.owner = creative_oneclick_jobs.owner)", owner).Order("created_at DESC, id DESC").Limit(limit).Find(&jobs).Error
	return jobs, err
}

// SetHidden only accepts terminal jobs. Work with an uncertain upstream result
// remains visible so it can be reconciled safely.
func (q *Queue) SetHidden(ctx context.Context, owner, id string, hidden bool) error {
	if !identity.MatchString(owner) || !identity.MatchString(id) {
		return ErrInvalid
	}
	return q.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var job Job
		if err := tx.Where("owner = ? AND id = ?", owner, id).Take(&job).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return ErrNotFound
			}
			return err
		}
		if !hidden {
			return tx.Where("owner = ? AND job_id = ?", owner, id).Delete(&HiddenJob{}).Error
		}
		if job.Status != "completed" && job.Status != "failed" {
			return ErrConflict
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&HiddenJob{JobID: id, Owner: owner, CreatedAt: q.now()}).Error
	})
}
