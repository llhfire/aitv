package creativestudio

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

// AccountLedgerEntry is one credit change with the balance after it was
// applied, computed from the account's current balance walking newest first.
type AccountLedgerEntry struct {
	ID           string    `json:"id"`
	Delta        int64     `json:"delta"`
	BalanceAfter int64     `json:"balanceAfter"`
	Reason       string    `json:"reason"`
	CreatedAt    time.Time `json:"createdAt"`
}

// AccountLedgerPage is the signed-in account's own credit statement.
type AccountLedgerPage struct {
	Entries  []AccountLedgerEntry `json:"entries"`
	Total    int64                `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"pageSize"`
	Balance  int64                `json:"balance"`
}

// ListOwnLedger returns the authenticated account's own ledger without any
// admin capability. The caller must pass the session account ID, never a
// client-supplied target ID.
func (s *Store) ListOwnLedger(ctx context.Context, accountID string, page, pageSize int) (*AccountLedgerPage, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	accountID = strings.TrimSpace(accountID)
	if accountID == "" || len(accountID) > 128 || page < 1 || page > 100000 || pageSize < 1 || pageSize > 100 {
		return nil, ErrInvalid
	}
	var account Account
	if err := s.db.WithContext(ctx).Select("id", "credits").Where("id = ?", accountID).Take(&account).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var total int64
	if err := s.db.WithContext(ctx).Model(&Ledger{}).Where("account_id = ?", accountID).Count(&total).Error; err != nil {
		return nil, err
	}
	var rows []Ledger
	if err := s.db.WithContext(ctx).Where("account_id = ?", accountID).
		Order("created_at DESC, id DESC").
		Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, err
	}
	// Compute the balance after the newest row in this page by subtracting all
	// strictly newer entries from the account's current balance, then walk the
	// page backwards so every entry shows its true post-change balance.
	var newerSum int64
	if len(rows) > 0 {
		first := rows[0]
		if err := s.db.WithContext(ctx).Model(&Ledger{}).
			Where("account_id = ? AND (created_at > ? OR (created_at = ? AND id > ?))", accountID, first.CreatedAt, first.CreatedAt, first.ID).
			Select("COALESCE(SUM(delta), 0)").Scan(&newerSum).Error; err != nil {
			return nil, err
		}
	}
	running := account.Credits - newerSum
	entries := make([]AccountLedgerEntry, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, AccountLedgerEntry{
			ID:           row.ID,
			Delta:        row.Delta,
			BalanceAfter: running,
			Reason:       row.Reason,
			CreatedAt:    row.CreatedAt,
		})
		running -= row.Delta
	}
	return &AccountLedgerPage{Entries: entries, Total: total, Page: page, PageSize: pageSize, Balance: account.Credits}, nil
}
