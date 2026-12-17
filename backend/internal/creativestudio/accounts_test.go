package creativestudio

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"infinite-canvas/backend/internal/database"
)

func TestAdminAccountPagination(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	if err := s.BootstrapAdmin(ctx, "admin@example.test", "example-only-password"); err != nil {
		t.Fatal(err)
	}
	_, admin, err := s.Login(ctx, "admin@example.test", "example-only-password", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 55; i++ {
		row := Account{ID: fmt.Sprintf("user-%02d", i), Username: fmt.Sprintf("user-%02d", i), PasswordHash: "test-hash", Role: "user"}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	first, total, err := s.ListAccountsPage(ctx, admin.ID, 1, 50)
	if err != nil || total != 56 || len(first) != 50 {
		t.Fatalf("first page: %d %d %v", total, len(first), err)
	}
	second, _, err := s.ListAccountsPage(ctx, admin.ID, 2, 50)
	if err != nil || len(second) != 6 {
		t.Fatalf("second page: %d %v", len(second), err)
	}
	for _, a := range append(first, second...) {
		if a.PasswordHash != "" {
			t.Fatal("password hash leaked")
		}
	}
	if _, _, err := s.ListAccountsPage(ctx, "user-01", 1, 50); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin access: %v", err)
	}
}

func fixture(t *testing.T) (*Store, *gorm.DB) {
	t.Helper()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "test.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	store := NewStore(db)
	if err = store.Migrate(); err != nil {
		t.Fatal(err)
	}
	return store, db
}
func TestAccountSessionsIsolationAndRevocation(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	adminPassword := "fixture-admin-secret-123"
	userPassword := "fixture-user-secret-456"
	if err := s.BootstrapAdmin(ctx, "Admin@Example.test", adminPassword); err != nil {
		t.Fatal(err)
	}
	if err := s.BootstrapAdmin(ctx, "another@example.test", adminPassword); !errors.Is(err, ErrConflict) {
		t.Fatalf("second bootstrap = %v", err)
	}
	adminToken, admin, err := s.Login(ctx, "ADMIN@example.test", adminPassword, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if admin.Role != "admin" || admin.PasswordHash != "" {
		t.Fatal("incorrect principal projection")
	}
	if err = s.CreateAccount(ctx, admin.ID, "person@example.test", userPassword); err != nil {
		t.Fatal(err)
	}
	token, user, err := s.Login(ctx, "person@example.test", userPassword, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if user.ID == admin.ID || user.Role != "user" {
		t.Fatal("identity not isolated")
	}
	if err = s.CreateAccount(ctx, user.ID, "other@example.test", userPassword); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin create = %v", err)
	}
	if _, _, err = s.Login(ctx, "person@example.test", "bad", time.Hour); !errors.Is(err, ErrCredentials) {
		t.Fatalf("bad credential = %v", err)
	}
	if _, err = s.Authenticate(ctx, token); err != nil {
		t.Fatal(err)
	}
	if err = db.Model(&Account{}).Where("id = ?", user.ID).UpdateColumn("version", gorm.Expr("version + 1")).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = s.Authenticate(ctx, token); !errors.Is(err, ErrCredentials) {
		t.Fatalf("revoked session = %v", err)
	}
	if err = s.Logout(ctx, adminToken); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Authenticate(ctx, adminToken); !errors.Is(err, ErrCredentials) {
		t.Fatalf("logged-out session = %v", err)
	}
}
func TestAdminGrantIsAtomicAndIdempotent(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	secret := "fixture-secret-12345"
	if err := s.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	_, admin, err := s.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.CreateAccount(ctx, admin.ID, "user@example.test", secret); err != nil {
		t.Fatal(err)
	}
	_, user, err := s.Login(ctx, "user@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Grant(ctx, user.ID, user.ID, "fixture-operation-1", "test", 20); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin grant = %v", err)
	}
	if err = s.Grant(ctx, admin.ID, user.ID, "fixture-operation-1", "test", 20); err != nil {
		t.Fatal(err)
	}
	if err = s.Grant(ctx, admin.ID, user.ID, "fixture-operation-1", "test", 20); err != nil {
		t.Fatal(err)
	}
	if err = s.Grant(ctx, admin.ID, user.ID, "fixture-operation-1", "test", 21); !errors.Is(err, ErrConflict) {
		t.Fatalf("different replay = %v", err)
	}
	var saved Account
	if err = db.First(&saved, "id = ?", user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Credits != 20 {
		t.Fatalf("balance = %d", saved.Credits)
	}
	var ledgerCount, auditCount int64
	db.Model(&Ledger{}).Count(&ledgerCount)
	db.Model(&Audit{}).Where("action = ?", "grant_credits").Count(&auditCount)
	if ledgerCount != 1 || auditCount != 1 {
		t.Fatalf("ledger=%d audit=%d", ledgerCount, auditCount)
	}
}
