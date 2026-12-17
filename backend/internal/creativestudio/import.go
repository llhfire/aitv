package creativestudio

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var safeLegacyID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type legacyImport struct {
	Fingerprint string `gorm:"primaryKey;size:64"`
	Accounts    int
	CreatedAt   time.Time
}

func (legacyImport) TableName() string { return "creative_legacy_imports" }

type LegacyLedger struct {
	ID        string `gorm:"primaryKey;size:100"`
	AccountID string `gorm:"index;not null"`
	Delta     int64
	Reason    string
	Reference string
	CreatedAt string
}

func (LegacyLedger) TableName() string { return "creative_legacy_ledger" }

type LegacyAudit struct {
	ID        string `gorm:"primaryKey;size:100"`
	ActorID   string
	TargetID  string
	Action    string
	Detail    string
	CreatedAt string
}

func (LegacyAudit) TableName() string { return "creative_legacy_audits" }

func validEncodedSecret(value string) bool {
	p := strings.Split(value, "$")
	if len(p) != 4 || p[0] != "pbkdf2-sha256" {
		return false
	}
	n, err := strconv.Atoi(p[1])
	if err != nil || n < iterations || n > 1000000 {
		return false
	}
	salt, e1 := hex.DecodeString(p[2])
	sum, e2 := hex.DecodeString(p[3])
	return e1 == nil && e2 == nil && len(salt) == 16 && len(sum) == 32
}

// ImportLegacySnapshot reads a caller-supplied, immutable snapshot and imports
// account hashes, balances and immutable history atomically. It never writes
// to source; no original browser sessions are imported.
func (s *Store) ImportLegacySnapshot(ctx context.Context, source *sql.DB, fingerprint string) error {
	if source == nil || len(fingerprint) != 64 {
		return ErrInvalid
	}
	if _, err := hex.DecodeString(fingerprint); err != nil {
		return ErrInvalid
	}
	rows, err := source.QueryContext(ctx, `SELECT c.userId,c.username,c.secretHash,c.role,c.disabled,c.version,u.credits,c.createdAt,c.updatedAt FROM LoginCredential c JOIN User u ON u.id=c.userId ORDER BY c.userId`)
	if err != nil {
		return err
	}
	var accounts []Account
	names := map[string]bool{}
	ids := map[string]bool{}
	for rows.Next() {
		var a Account
		var created, updated string
		if err = rows.Scan(&a.ID, &a.Username, &a.PasswordHash, &a.Role, &a.Disabled, &a.Version, &a.Credits, &created, &updated); err != nil {
			rows.Close()
			return err
		}
		a.Username = NormalizeUsername(a.Username)
		a.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
		if err != nil {
			rows.Close()
			return ErrInvalid
		}
		a.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
		if err != nil {
			rows.Close()
			return ErrInvalid
		}
		if !safeLegacyID.MatchString(a.ID) || !validUsername(a.Username) || !validEncodedSecret(a.PasswordHash) || (a.Role != "admin" && a.Role != "user") || a.Version < 0 || a.Credits < 0 || a.Credits > maxCredits || names[a.Username] || ids[a.ID] {
			rows.Close()
			return ErrInvalid
		}
		names[a.Username] = true
		ids[a.ID] = true
		accounts = append(accounts, a)
		if len(accounts) > 10000 {
			rows.Close()
			return ErrInvalid
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(accounts) == 0 {
		return ErrInvalid
	}
	countRow := func(table string) (int, error) {
		var n int
		err := source.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n)
		return n, err
	}
	// A dangling legacy credential indicates incomplete data, not an account to skip.
	count, err := countRow("LoginCredential")
	if err != nil || count != len(accounts) {
		return ErrInvalid
	}
	ledgerRows, err := source.QueryContext(ctx, `SELECT id,userId,delta,reason,COALESCE(ref,''),createdAt FROM CreditLedger ORDER BY id`)
	if err != nil {
		return err
	}
	var ledger []LegacyLedger
	for ledgerRows.Next() {
		var x LegacyLedger
		if err = ledgerRows.Scan(&x.ID, &x.AccountID, &x.Delta, &x.Reason, &x.Reference, &x.CreatedAt); err != nil {
			ledgerRows.Close()
			return err
		}
		if !ids[x.AccountID] || len(x.ID) > 100 {
			ledgerRows.Close()
			return ErrInvalid
		}
		ledger = append(ledger, x)
		if len(ledger) > 1000000 {
			ledgerRows.Close()
			return ErrInvalid
		}
	}
	err = ledgerRows.Err()
	ledgerRows.Close()
	if err != nil {
		return err
	}
	auditRows, err := source.QueryContext(ctx, `SELECT id,actorId,action,targetId,detail,createdAt FROM AdminAudit ORDER BY id`)
	if err != nil {
		return err
	}
	var audits []LegacyAudit
	for auditRows.Next() {
		var a LegacyAudit
		if err = auditRows.Scan(&a.ID, &a.ActorID, &a.Action, &a.TargetID, &a.Detail, &a.CreatedAt); err != nil {
			auditRows.Close()
			return err
		}
		if len(a.ID) > 100 {
			auditRows.Close()
			return ErrInvalid
		}
		audits = append(audits, a)
		if len(audits) > 1000000 {
			auditRows.Close()
			return ErrInvalid
		}
	}
	err = auditRows.Err()
	auditRows.Close()
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing legacyImport
		err := tx.Where("fingerprint = ?", fingerprint).Take(&existing).Error
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		guard := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&bootstrapGuard{ID: "initial"})
		if guard.Error != nil {
			return guard.Error
		}
		if guard.RowsAffected != 1 {
			return ErrConflict
		}
		var n int64
		if err := tx.Model(&Account{}).Count(&n).Error; err != nil {
			return err
		}
		if n != 0 {
			return ErrConflict
		}
		for i := range accounts {
			if err := tx.Create(&accounts[i]).Error; err != nil {
				return err
			}
		}
		for i := range ledger {
			if err := tx.Create(&ledger[i]).Error; err != nil {
				return err
			}
		}
		for i := range audits {
			if err := tx.Create(&audits[i]).Error; err != nil {
				return err
			}
		}
		return tx.Create(&legacyImport{Fingerprint: fingerprint, Accounts: len(accounts)}).Error
	})
}
