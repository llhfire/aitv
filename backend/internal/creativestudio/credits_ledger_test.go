package creativestudio

import (
	"context"
	"testing"
	"time"
)

func TestListOwnLedgerPaginationAndPostBalances(t *testing.T) {
	store, db, adminID := bootstrapAdminFixture(t)
	ctx := context.Background()
	user, err := store.AdminCreateAccount(ctx, adminID, AdminCreateAccountInput{
		Username: "ledger-user", Secret: testPassword, AccountType: "personal", InitialCredits: 20,
		OperationID: "admin-create-ledger-user",
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	if err := store.Grant(ctx, adminID, user.ID, "grant-ledger-1", "topup", 30); err != nil {
		t.Fatalf("grant: %v", err)
	}
	now := time.Now().UTC()
	if err := db.Model(&Ledger{}).Where("id = ?", "admin-create-ledger-user").Update("created_at", now.Add(-3*time.Minute)).Error; err != nil {
		t.Fatalf("adjust initial ledger time: %v", err)
	}
	if err := db.Model(&Ledger{}).Where("id = ?", "grant-ledger-1").Update("created_at", now.Add(-2*time.Minute)).Error; err != nil {
		t.Fatalf("adjust grant time: %v", err)
	}
	rows := []Ledger{
		{ID: "gen-1", AccountID: user.ID, ActorID: "system", Delta: -10, Reason: "generation_budget", CreatedAt: now.Add(time.Minute)},
		{ID: "refund-1", AccountID: user.ID, ActorID: "system", Delta: 5, Reason: "generation_budget_refund", CreatedAt: now.Add(2 * time.Minute)},
	}
	for _, row := range rows {
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed ledger: %v", err)
		}
	}
	if err := db.Model(&Account{}).Where("id = ?", user.ID).Update("credits", 45).Error; err != nil {
		t.Fatalf("update balance: %v", err)
	}

	first, err := store.ListOwnLedger(ctx, user.ID, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if first.Balance != 45 || first.Total != 4 || len(first.Entries) != 2 {
		t.Fatalf("page 1 = %#v", first)
	}
	if first.Entries[0].ID != "refund-1" || first.Entries[0].BalanceAfter != 45 ||
		first.Entries[1].ID != "gen-1" || first.Entries[1].BalanceAfter != 40 {
		t.Fatalf("page 1 balances = %#v", first.Entries)
	}
	second, err := store.ListOwnLedger(ctx, user.ID, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Entries) != 2 || second.Entries[0].ID != "grant-ledger-1" || second.Entries[0].BalanceAfter != 50 ||
		second.Entries[1].ID != "admin-create-ledger-user" || second.Entries[1].BalanceAfter != 20 {
		t.Fatalf("page 2 balances = %#v", second.Entries)
	}
	if _, err := store.ListOwnLedger(ctx, "missing", 1, 20); err != ErrNotFound {
		t.Fatalf("missing account = %v", err)
	}
	if _, err := store.ListOwnLedger(ctx, user.ID, 0, 20); err != ErrInvalid {
		t.Fatalf("invalid page = %v", err)
	}
}
