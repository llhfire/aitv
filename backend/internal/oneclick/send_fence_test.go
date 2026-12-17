package oneclick

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
)

func TestSendFenceRequiresLiveLeaseJournalBudgetAndModel(t *testing.T) {
	budget, q := budgetFixture(t, 100)
	ctx := context.Background()
	if err := q.db.AutoMigrate(&Step{}); err != nil {
		t.Fatal(err)
	}
	quote, _, err := budget.quote(ctx, "user-a", "ad-skit", json.RawMessage(`{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = budget.confirm(ctx, "user-a", quote.ID); err != nil {
		t.Fatal(err)
	}
	job, err := q.ClaimQuoted(ctx, 10*time.Minute)
	if err != nil || job == nil {
		t.Fatalf("claim: %v", err)
	}
	e := &Executor{Queue: q, Budget: budget}
	model := ResolvedModel{Stage: "image_generate", Model: "fixture-model", Version: 1}
	if _, err = e.prepare(ctx, job, "product-image", model, 10, "reservation"); err != nil {
		t.Fatal(err)
	}
	check := func() error { return e.beforeModelSend(ctx, job, "product-image", "image_generate", model) }
	if err = check(); err != nil {
		t.Fatalf("active rejected: %v", err)
	}
	if err = q.db.Model(&BudgetLine{}).Where("quote_id = ? AND name = ?", quote.ID, "product-image").Update("status", "pending").Error; err != nil {
		t.Fatal(err)
	}
	if check() == nil {
		t.Fatal("non-inflight budget accepted")
	}
	if err = q.db.Model(&BudgetLine{}).Where("quote_id = ? AND name = ?", quote.ID, "product-image").Update("status", "inflight").Error; err != nil {
		t.Fatal(err)
	}
	if err = q.db.Model(&creativestudio.StageModel{}).Where("stage = ?", "image_generate").Update("version", 2).Error; err != nil {
		t.Fatal(err)
	}
	if check() == nil {
		t.Fatal("changed model accepted")
	}
	if err = q.db.Model(&creativestudio.StageModel{}).Where("stage = ?", "image_generate").Update("version", 1).Error; err != nil {
		t.Fatal(err)
	}
	if err = q.db.Model(&Job{}).Where("id = ?", job.ID).Update("lease_until", q.now().Add(30*time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	if check() == nil {
		t.Fatal("near-expired lease accepted")
	}
	job.Owner = "user-b"
	if check() == nil {
		t.Fatal("foreign job accepted")
	}
}
