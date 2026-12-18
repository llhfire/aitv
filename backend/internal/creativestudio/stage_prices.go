package creativestudio

import (
	"context"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"time"
)

type StagePrice struct {
	Stage     string `gorm:"primaryKey;size:40"`
	Amount    int64  `gorm:"not null"`
	Version   int64  `gorm:"not null"`
	UpdatedBy string `gorm:"not null;size:64"`
	UpdatedAt time.Time
}

func (StagePrice) TableName() string { return "creative_stage_prices" }

type PriceSummary struct {
	Stage, Label string
	Amount       int64
	Configured   bool
}

func validPriceStage(stage string) bool { return validStage(stage) || stage == "local_compose" }
func (s *Store) ListStagePrices(ctx context.Context, actor string) ([]PriceSummary, error) {
	if err := requireAdmin(s.db.WithContext(ctx), actor); err != nil {
		return nil, err
	}
	var rows []StagePrice
	if err := s.db.WithContext(ctx).Find(&rows).Error; err != nil {
		return nil, err
	}
	by := map[string]StagePrice{}
	for _, r := range rows {
		by[r.Stage] = r
	}
	defs := StageDefinitions()
	defs = append(defs, StageDefinition{ID: "local_compose", Label: "本地视频拼接", Kind: "local"})
	result := make([]PriceSummary, 0, len(defs))
	for _, d := range defs {
		row, ok := by[d.ID]
		result = append(result, PriceSummary{Stage: d.ID, Label: d.Label, Amount: row.Amount, Configured: ok})
	}
	return result, nil
}
func upsertStagePrice(tx *gorm.DB, actor, stage string, amount int64, now time.Time) error {
	id, err := randomID(16)
	if err != nil {
		return err
	}
	var old StagePrice
	lookup := tx.Where("stage = ?", stage).Take(&old).Error
	if lookup != nil && !errors.Is(lookup, gorm.ErrRecordNotFound) {
		return lookup
	}
	next := StagePrice{Stage: stage, Amount: amount, Version: old.Version + 1, UpdatedBy: actor, UpdatedAt: now}
	if lookup == nil {
		res := tx.Model(&StagePrice{}).Where("stage = ? AND version = ?", stage, old.Version).Select("amount", "version", "updated_by", "updated_at").Updates(&next)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrConflict
		}
	} else if err = tx.Create(&next).Error; err != nil {
		return err
	}
	return tx.Create(&Audit{ID: id, ActorID: actor, TargetID: stage, Action: "model_stage_price", Detail: fmt.Sprint(amount), CreatedAt: now}).Error
}

func (s *Store) SaveStagePrice(ctx context.Context, actor, stage string, amount int64) error {
	if !validPriceStage(stage) || amount < 0 || amount > maxCredits {
		return ErrInvalid
	}
	now := s.now()
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actor); err != nil {
			return err
		}
		return upsertStagePrice(tx, actor, stage, amount, now)
	})
}
func (s *Store) StagePrice(ctx context.Context, stage string) (int64, error) {
	if !validPriceStage(stage) {
		return 0, ErrInvalid
	}
	var p StagePrice
	if err := s.db.WithContext(ctx).Where("stage = ?", stage).Take(&p).Error; err != nil {
		return 0, errors.New("stage_price_not_configured")
	}
	return p.Amount, nil
}
