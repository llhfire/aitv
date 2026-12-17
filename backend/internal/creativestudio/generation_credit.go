package creativestudio

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"regexp"
	"time"
)

var generationOperationID = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
var ErrInsufficientCredits = errors.New("insufficient_credits")

type GenerationReservation struct {
	ID        string `gorm:"primaryKey;size:64"`
	AccountID string `gorm:"not null;index;size:64"`
	Amount    int64  `gorm:"not null"`
	Status    string `gorm:"not null;size:16"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (GenerationReservation) TableName() string { return "creative_generation_reservations" }

// ReserveGeneration debits exactly once per durable step identity. A retry of
// the same identity succeeds without a second debit; mismatched replays fail.
func (s *Store) ReserveGeneration(ctx context.Context, owner, operation string, amount int64) error {
	if !generationOperationID.MatchString(operation) || owner == "" || amount <= 0 || amount > maxCredits {
		return ErrInvalid
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing GenerationReservation
		err := tx.Where("id = ?", operation).Take(&existing).Error
		if err == nil {
			if existing.AccountID != owner || existing.Amount != amount || existing.Status == "refunded" {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		now := s.now()
		record := GenerationReservation{ID: operation, AccountID: owner, Amount: amount, Status: "reserved", CreatedAt: now, UpdatedAt: now}
		if err = tx.Create(&record).Error; err != nil {
			return err
		}
		result := tx.Model(&Account{}).Where("id = ? AND disabled = ? AND credits >= ?", owner, false, amount).UpdateColumn("credits", gorm.Expr("credits - ?", amount))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrInsufficientCredits
		}
		return tx.Create(&Ledger{ID: "generation-debit:" + operation, AccountID: owner, ActorID: "system", Delta: -amount, Reason: "generation", CreatedAt: now}).Error
	})
}

// FinishGeneration commits or refunds a reservation once. Repeated same-state
// callbacks are safe and never double refund; cross-account calls fail closed.
func (s *Store) FinishGeneration(ctx context.Context, owner, operation string, success bool) error {
	if !generationOperationID.MatchString(operation) || owner == "" {
		return ErrInvalid
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var reservation GenerationReservation
		if err := tx.Where("id = ? AND account_id = ?", operation, owner).Take(&reservation).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrInvalid
			}
			return err
		}
		target := "committed"
		if !success {
			target = "refunded"
		}
		if reservation.Status == target {
			return nil
		}
		if reservation.Status != "reserved" {
			return ErrConflict
		}
		changed := tx.Model(&GenerationReservation{}).Where("id = ? AND account_id = ? AND status = ?", operation, owner, "reserved").Updates(map[string]any{"status": target, "updated_at": s.now()})
		if changed.Error != nil {
			return changed.Error
		}
		if changed.RowsAffected != 1 {
			return ErrConflict
		}
		if success {
			return nil
		}
		result := tx.Model(&Account{}).Where("id = ? AND credits <= ?", owner, maxCredits-reservation.Amount).UpdateColumn("credits", gorm.Expr("credits + ?", reservation.Amount))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrInvalid
		}
		return tx.Create(&Ledger{ID: "generation-refund:" + operation, AccountID: owner, ActorID: "system", Delta: reservation.Amount, Reason: "generation_refund", CreatedAt: s.now()}).Error
	})
}
