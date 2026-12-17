package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestRetryKnownResultsRejectsUnknownAndOtherOwners(t *testing.T) {
	ctx := context.Background()
	budget, q := budgetFixture(t, 100)
	quote, _, err := budget.Quote(ctx, "user-a", "ad-skit", json.RawMessage(`{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`))
	if err != nil {
		t.Fatal(err)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = q.db.Model(&Job{}).Where("id = ?", job.ID).Update("status", "needs_attention").Error; err != nil {
		t.Fatal(err)
	}
	if err = budget.line(ctx, "user-a", quote.ID, "product-image", "pending", "inflight"); err != nil {
		t.Fatal(err)
	}
	step := Step{JobID: job.ID, Owner: "user-a", Name: "product-image", Status: "submitting"}
	if err = q.db.AutoMigrate(&Step{}); err != nil {
		t.Fatal(err)
	}
	if err = q.db.Create(&step).Error; err != nil {
		t.Fatal(err)
	}
	if err = q.RetryKnownResults(ctx, "foreign", job.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("other owner accepted", err)
	}
	if err = q.RetryKnownResults(ctx, "user-a", job.ID); !errors.Is(err, ErrSubmissionUncertain) {
		t.Fatal("unknown accepted", err)
	}
	if err = q.db.Model(&Step{}).Where("job_id = ?", job.ID).Updates(map[string]any{"status": "submitted", "external_id": "task-123"}).Error; err != nil {
		t.Fatal(err)
	}
	if err = q.RetryKnownResults(ctx, "user-a", job.ID); err != nil {
		t.Fatal(err)
	}
	if err = q.RetryKnownResults(ctx, "user-a", job.ID); !errors.Is(err, ErrConflict) {
		t.Fatal("duplicate recovery", err)
	}
	current, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || current.Status != "queued" {
		t.Fatal("not queued", err)
	}
	events, err := q.History(ctx, "user-a", job.ID)
	if err != nil || len(events) != 1 || events[0].Status != "recovery_requested" {
		t.Fatal("missing recovery history", err)
	}
}

func TestKnownProviderIDRecoveryNeverResubmits(t *testing.T) {
	ctx := context.Background()
	budget, q := budgetFixture(t, 100)
	quote, _, err := budget.Quote(ctx, "user-a", "ad-skit", json.RawMessage(`{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`))
	if err != nil {
		t.Fatal(err)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimQuoted(ctx, time.Minute)
	if err != nil || claimed == nil {
		t.Fatal(err)
	}
	provider := &testProvider{awaitFail: errors.New("network interrupted")}
	e := &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: testAssets{}, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider}
	if err = e.RunClaimed(ctx, claimed); !errors.Is(err, ErrSubmissionUncertain) {
		t.Fatal(err)
	}
	if err = q.RetryKnownResults(ctx, "user-a", job.ID); err != nil {
		t.Fatal(err)
	}
	provider.awaitFail = nil
	claimed, err = q.ClaimQuoted(ctx, time.Minute)
	if err != nil || claimed == nil {
		t.Fatal(err)
	}
	if err = e.RunClaimed(ctx, claimed); err != nil {
		t.Fatal(err)
	}
	if len(provider.calls) != 2 || provider.calls[0].Step != "product-image" || provider.calls[1].Step != "video" || balance(t, q) != 80 {
		t.Fatalf("duplicate submission or charge: %d %d", len(provider.calls), balance(t, q))
	}
}
