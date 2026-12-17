package creativestudio

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/database"
)

func TestImportPreservesLegacyAccountCreditsAndHistoryWithoutOverwriting(t *testing.T) {
	target, db := fixture(t)
	ctx := context.Background()
	sourceGorm, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "legacy.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	source, err := sourceGorm.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	_, err = source.Exec(`CREATE TABLE User (id TEXT PRIMARY KEY, credits INTEGER); CREATE TABLE LoginCredential (userId TEXT, username TEXT, secretHash TEXT, role TEXT, disabled BOOLEAN, version INTEGER, createdAt TEXT, updatedAt TEXT); CREATE TABLE CreditLedger(id TEXT,userId TEXT,delta INTEGER,reason TEXT,ref TEXT,createdAt TEXT); CREATE TABLE AdminAudit(id TEXT,actorId TEXT,action TEXT,targetId TEXT,detail TEXT,createdAt TEXT);`)
	if err != nil {
		t.Fatal(err)
	}
	secret := "legacy-fixture-secret-123"
	hash, err := hashSecret(secret)
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err = source.Exec(`INSERT INTO User VALUES (?,?); INSERT INTO LoginCredential VALUES (?,?,?,?,?,?,?,?); INSERT INTO CreditLedger VALUES (?,?,?,?,?,?); INSERT INTO AdminAudit VALUES (?,?,?,?,?,?)`, "user-1", 40, "user-1", "admin@example.test", hash, "admin", false, 2, stamp, stamp, "ledger-1", "user-1", 40, "initial", nil, stamp, "audit-1", "user-1", "grant", "user-1", "", stamp); err != nil {
		t.Fatal(err)
	}
	fingerprint := strings.Repeat("a", 64)
	if err = target.ImportLegacySnapshot(ctx, source, fingerprint); err != nil {
		t.Fatal(err)
	}
	token, account, err := target.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if account.ID != "user-1" || account.Credits != 40 || account.Role != "admin" || token == "" {
		t.Fatal("account metadata not preserved")
	}
	if err = target.Grant(ctx, account.ID, account.ID, "operation-123", "test", 5); err != nil {
		t.Fatal(err)
	}
	if err = target.ImportLegacySnapshot(ctx, source, fingerprint); err != nil {
		t.Fatal(err)
	}
	var current Account
	if err = db.First(&current, "id = ?", account.ID).Error; err != nil {
		t.Fatal(err)
	}
	if current.Credits != 45 {
		t.Fatal("reimport overwrote balance")
	}
	var lc, ac int64
	db.Model(&LegacyLedger{}).Count(&lc)
	db.Model(&LegacyAudit{}).Count(&ac)
	if lc != 1 || ac != 1 {
		t.Fatalf("legacy rows = %d %d", lc, ac)
	}
	if err = target.ImportLegacySnapshot(ctx, source, strings.Repeat("b", 64)); !errors.Is(err, ErrConflict) {
		t.Fatalf("different snapshot = %v", err)
	}
	var originalCredits int64
	if err = source.QueryRow("SELECT credits FROM User WHERE id = ?", "user-1").Scan(&originalCredits); err != nil || originalCredits != 40 {
		t.Fatal("source modified")
	}
}
