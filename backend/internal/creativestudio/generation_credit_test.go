package creativestudio

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestGenerationReservationIsAtomicIdempotentAndOwned(t *testing.T) {
	store, db := fixture(t)
	ctx := context.Background()
	secret := "fixture-secret-2026"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	_, admin, err := store.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.CreateAccount(ctx, admin.ID, "user@example.test", secret); err != nil {
		t.Fatal(err)
	}
	_, user, err := store.Login(ctx, "user@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Grant(ctx, admin.ID, user.ID, "grant-0001", "fixture", 100); err != nil {
		t.Fatal(err)
	}
	if err = store.ReserveGeneration(ctx, user.ID, "job-step-001", 30); err != nil {
		t.Fatal(err)
	}
	if err = store.ReserveGeneration(ctx, user.ID, "job-step-001", 30); err != nil {
		t.Fatal(err)
	}
	if err = store.ReserveGeneration(ctx, user.ID, "job-step-001", 31); !errors.Is(err, ErrConflict) {
		t.Fatal("mismatched replay accepted")
	}
	if err = store.ReserveGeneration(ctx, admin.ID, "job-step-001", 30); !errors.Is(err, ErrConflict) {
		t.Fatal("foreign reservation accepted")
	}
	var account Account
	if err = db.First(&account, "id = ?", user.ID).Error; err != nil || account.Credits != 70 {
		t.Fatalf("incorrect debit %d %v", account.Credits, err)
	}
	if err = store.FinishGeneration(ctx, admin.ID, "job-step-001", false); !errors.Is(err, ErrInvalid) {
		t.Fatal("foreign refund accepted")
	}
	if err = store.FinishGeneration(ctx, user.ID, "job-step-001", false); err != nil {
		t.Fatal(err)
	}
	if err = store.FinishGeneration(ctx, user.ID, "job-step-001", false); err != nil {
		t.Fatal(err)
	}
	if err = db.First(&account, "id = ?", user.ID).Error; err != nil || account.Credits != 100 {
		t.Fatalf("incorrect refund %d %v", account.Credits, err)
	}
	if err = store.FinishGeneration(ctx, user.ID, "job-step-001", true); !errors.Is(err, ErrConflict) {
		t.Fatal("refunded operation committed")
	}
	if err = store.ReserveGeneration(ctx, user.ID, "job-step-002", 101); !errors.Is(err, ErrInsufficientCredits) {
		t.Fatal("insufficient funds accepted")
	}
	var n int64
	if err = db.Model(&GenerationReservation{}).Where("id = ?", "job-step-002").Count(&n).Error; err != nil || n != 0 {
		t.Fatal("failed debit left reservation")
	}
	if err = store.ReserveGeneration(ctx, user.ID, "job-step-003", 20); err != nil {
		t.Fatal(err)
	}
	if err = store.FinishGeneration(ctx, user.ID, "job-step-003", true); err != nil {
		t.Fatal(err)
	}
	if err = store.FinishGeneration(ctx, user.ID, "job-step-003", false); !errors.Is(err, ErrConflict) {
		t.Fatal("committed operation refunded")
	}
}

func TestConcurrentGenerationReservationsDoNotDoubleCharge(t *testing.T) {
	store, db := fixture(t)
	ctx := context.Background()
	secret := "fixture-secret-2026"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	_, admin, err := store.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Grant(ctx, admin.ID, admin.ID, "grant-concurrent", "fixture", 100); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = store.ReserveGeneration(ctx, admin.ID, "same-job-step", 30) }()
	}
	wg.Wait()
	var account Account
	if err = db.First(&account, "id = ?", admin.ID).Error; err != nil || account.Credits != 70 {
		t.Fatalf("concurrent debit %d: %v", account.Credits, err)
	}
	var count int64
	if err = db.Model(&GenerationReservation{}).Where("id = ?", "same-job-step").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("reservations %d: %v", count, err)
	}
}
