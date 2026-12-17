package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestQuotedWorkerDoesNotClaimLegacyJobs(t *testing.T) {
	ctx := context.Background()
	budget, q := budgetFixture(t, 100)
	legacy, err := q.Enqueue(ctx, "user-a", "ad-skit", "old-job", json.RawMessage(`{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`))
	if err != nil {
		t.Fatal(err)
	}
	quote, _, err := budget.Quote(ctx, "user-a", "ad-skit", json.RawMessage(`{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`))
	if err != nil {
		t.Fatal(err)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	provider, credits := &testProvider{}, &testCredits{}
	w := &Worker{Executor: &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: testAssets{}, Credits: credits, Prices: testPrices{}, Provider: provider}}
	if err = w.CheckQuote(ctx, "foreign", quote.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("other owner accepted", err)
	}
	if err = w.CheckQuote(ctx, "user-a", quote.ID); err != nil {
		t.Fatal(err)
	}
	if err = w.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	old, err := q.Get(ctx, "user-a", legacy.ID)
	if err != nil || old.Status != "queued" {
		t.Fatalf("legacy changed %+v %v", old, err)
	}
	done, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || done.Status != "completed" || balance(t, q) != 80 {
		t.Fatalf("quoted job %+v %v", done, err)
	}
	if len(provider.calls) != 2 || credits.reserved != 0 {
		t.Fatal("unexpected provider or legacy charges")
	}
}

func TestQuotedRecoveryDoesNotTouchLegacyRunning(t *testing.T) {
	ctx := context.Background()
	budget, q := budgetFixture(t, 100)
	legacy, err := q.Enqueue(ctx, "user-a", "ad-skit", "old-running", json.RawMessage(`{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`))
	if err != nil {
		t.Fatal(err)
	}
	quote, _, err := budget.Quote(ctx, "user-a", "ad-skit", json.RawMessage(`{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`))
	if err != nil {
		t.Fatal(err)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{legacy.ID, job.ID} {
		if err = q.db.Model(&Job{}).Where("id = ?", id).Updates(map[string]any{"status": "running", "lease_token": "token", "lease_until": time.Now().Add(-time.Minute)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	n, err := q.RecoverExpiredQuoted(ctx)
	if err != nil || n != 1 {
		t.Fatal("recovery", n, err)
	}
	old, _ := q.Get(ctx, "user-a", legacy.ID)
	newer, _ := q.Get(ctx, "user-a", job.ID)
	if old.Status != "running" || newer.Status != "needs_attention" {
		t.Fatal("wrong recovery scope", old.Status, newer.Status)
	}
}

func TestQuotedWorkerRefusesUnsupportedProviderBeforeConfirm(t *testing.T) {
	ctx := context.Background()
	budget, q := budgetFixture(t, 100)
	quote, _, err := budget.Quote(ctx, "user-a", "ad-reference", json.RawMessage(`{"referenceVideo":"video","avatarRef":"avatar","productNote":"替换人物"}`))
	if err != nil {
		t.Fatal(err)
	}
	router, err := NewProviderRouter(map[string]StageProvider{"video_generate": &testProvider{}})
	if err != nil {
		t.Fatal(err)
	}
	w := &Worker{Executor: &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Provider: router}}
	if err = w.CheckQuote(ctx, "user-a", quote.ID); !errors.Is(err, ErrInvalid) || balance(t, q) != 100 {
		t.Fatal("unsupported quote accepted", err)
	}
}

type modelFilteredProvider struct{ *testProvider }

func (p modelFilteredProvider) SupportsModel(stage, name string) bool { return stage != "image_edit" }

func TestQuoteRejectsUnsupportedEditModelBeforeReserving(t *testing.T) {
	ctx := context.Background()
	budget, q := budgetFixture(t, 100)
	quote, _, err := budget.Quote(ctx, "user-a", "marketing-studio", json.RawMessage(`{"videoPrompt":"v","promptOverride":"p","productRefs":["reference"]}`))
	if err != nil {
		t.Fatal(err)
	}
	filtered := modelFilteredProvider{&testProvider{}}
	router, err := NewProviderRouter(map[string]StageProvider{"image_edit": filtered, "video_generate": filtered})
	if err != nil {
		t.Fatal(err)
	}
	w := &Worker{Executor: &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Provider: router}}
	if err = w.CheckQuote(ctx, "user-a", quote.ID); !errors.Is(err, ErrInvalid) || balance(t, q) != 100 {
		t.Fatal("unsupported edit model accepted", err)
	}
}
