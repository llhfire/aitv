// Package creativehistory stores a non-executable projection of imported tasks.
package creativehistory

import (
	"context"
	"errors"
	"regexp"
	"time"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/model"
)

var safeID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type Task struct {
	ID                string     `json:"id" gorm:"primaryKey;size:128"`
	Owner             string     `json:"-" gorm:"not null;index;size:128"`
	ProjectID         string     `json:"projectId,omitempty" gorm:"size:128"`
	Type              string     `json:"type" gorm:"size:32"`
	Status            string     `json:"status" gorm:"size:24"`
	Stage             string     `json:"stage,omitempty" gorm:"size:24"`
	Error             string     `json:"error,omitempty" gorm:"size:128"`
	StartedAt         *time.Time `json:"startedAt,omitempty"`
	CompletedAt       *time.Time `json:"completedAt,omitempty"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
	SourceFingerprint string     `json:"-" gorm:"not null;size:64"`
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func sameProjection(a, b Task) bool {
	return a.ID == b.ID && a.Owner == b.Owner && a.SourceFingerprint == b.SourceFingerprint && a.ProjectID == b.ProjectID && a.Type == b.Type && a.Status == b.Status && a.Stage == b.Stage && a.Error == b.Error && a.CreatedAt.Equal(b.CreatedAt) && a.UpdatedAt.Equal(b.UpdatedAt) && sameTime(a.StartedAt, b.StartedAt) && sameTime(a.CompletedAt, b.CompletedAt)
}

func (Task) TableName() string { return "creative_beeftv_history_tasks" }

func List(ctx context.Context, db *gorm.DB, owner string, page, size int) ([]Task, bool, error) {
	if !safeID.MatchString(owner) || page < 1 || page > 100000 || size < 1 || size > 100 {
		return nil, false, errors.New("invalid request")
	}
	if !db.Migrator().HasTable(&Task{}) {
		return []Task{}, false, nil
	}
	var rows []Task
	err := db.WithContext(ctx).Where("owner = ?", owner).Order("created_at DESC, id DESC").Limit(size + 1).Offset((page - 1) * size).Find(&rows).Error
	more := len(rows) > size
	if more {
		rows = rows[:size]
	}
	if rows == nil {
		rows = []Task{}
	}
	return rows, more, err
}

// Import requires an already verified graph import, and checks every non-empty
// project still belongs to that mapped owner. It never imports executable jobs.
func Import(ctx context.Context, source, canvas, target *gorm.DB, fingerprint string) (int, error) {
	if source == nil || canvas == nil || target == nil || len(fingerprint) != 64 {
		return 0, errors.New("invalid source")
	}
	var mapped struct{ Owner string }
	if e := canvas.WithContext(ctx).Table("creative_beeftv_imports").Select("owner").Where("id = ?", fingerprint).Take(&mapped).Error; e != nil || !safeID.MatchString(mapped.Owner) {
		return 0, errors.New("graph import mapping unavailable")
	}
	var owners []string
	if e := source.WithContext(ctx).Table("resources").Distinct("user_id").Pluck("user_id", &owners).Error; e != nil || len(owners) != 1 || !safeID.MatchString(owners[0]) {
		return 0, errors.New("source owner ambiguous")
	}
	var sourceTasks []model.Task
	if e := source.WithContext(ctx).Select("id", "user_id", "project_id", "type", "status", "created_at", "updated_at", "started_at", "completed_at").Find(&sourceTasks).Error; e != nil {
		return 0, e
	}
	rows := make([]Task, 0, len(sourceTasks))
	for _, t := range sourceTasks {
		if t.UserID != owners[0] || !safeID.MatchString(t.ID) || (t.ProjectID != "" && !safeID.MatchString(t.ProjectID)) {
			return 0, errors.New("task owner or identity invalid")
		}
		if t.Type != "canvas_image" && t.Type != "canvas_video" && t.Type != "canvas_text" {
			return 0, errors.New("unsupported task type")
		}
		if t.Status != "succeeded" && t.Status != "failed" && t.Status != "canceled" && t.Status != "cancelled" {
			return 0, errors.New("nonterminal source task requires review")
		}
		if t.ProjectID != "" {
			var count int64
			if e := source.WithContext(ctx).Table("canvas_projects").Where("id = ? AND user_id = ?", t.ProjectID, owners[0]).Count(&count).Error; e != nil || count != 1 {
				return 0, errors.New("source canvas owner mismatch")
			}
			if e := canvas.WithContext(ctx).Table("canvas_projects").Where("id = ? AND user_id = ?", t.ProjectID, mapped.Owner).Count(&count).Error; e != nil || count != 1 {
				return 0, errors.New("canvas owner mapping unavailable")
			}
		}
		row := Task{ID: t.ID, Owner: mapped.Owner, ProjectID: t.ProjectID, Type: t.Type, Status: string(t.Status), CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt, StartedAt: t.StartedAt, CompletedAt: t.CompletedAt, SourceFingerprint: fingerprint}
		if row.Status == "failed" {
			row.Error = "原任务生成失败，详细信息保存在旧快照中"
		}
		rows = append(rows, row)
	}
	if e := target.AutoMigrate(&Task{}); e != nil {
		return 0, e
	}
	err := target.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, row := range rows {
			var old Task
			e := tx.Where("id = ?", row.ID).Take(&old).Error
			if e == nil {
				if !sameProjection(old, row) {
					return errors.New("import conflict")
				}
				continue
			}
			if !errors.Is(e, gorm.ErrRecordNotFound) {
				return e
			}
			if e = tx.Create(&row).Error; e != nil {
				return e
			}
		}
		return nil
	})
	return len(rows), err
}
