package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/protocol"
)

type frozenFixtureModels struct{}

func (frozenFixtureModels) Resolve(_ context.Context, stage string) (ResolvedModel, error) {
	model := ResolvedModel{Stage: stage, Model: "fixture-model", Version: 1}
	if stage == "video_edit" {
		model.VideoProtocol = protocol.Sub2APIVideoProtocol
	}
	return model, nil
}

func TestBudgetExecutorSettlementAndUnknown(t *testing.T) {
	for _, mode := range []string{"success", "failed", "unknown", "changed-model"} {
		t.Run(mode, func(t *testing.T) {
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
			if err = q.db.Model(&creativestudio.StagePrice{}).Where("stage = ?", "video_generate").Updates(map[string]any{"amount": 70, "version": 2}).Error; err != nil {
				t.Fatal(err)
			}
			if mode == "changed-model" {
				if err = q.db.Model(&creativestudio.StageModel{}).Where("stage = ?", "image_generate").Update("version", 2).Error; err != nil {
					t.Fatal(err)
				}
			}
			job, err = q.Claim(ctx, time.Minute)
			if err != nil || job == nil {
				t.Fatal(err)
			}
			provider, credits := &testProvider{}, &testCredits{}
			if mode == "failed" {
				provider.fail, provider.failStep = ErrDefiniteFailure, "video"
			}
			if mode == "unknown" {
				provider.fail, provider.failStep = errors.New("connection lost"), "video"
			}
			executor := &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: testAssets{}, Prices: testPrices{}, Credits: credits, Provider: provider}
			err = executor.RunClaimed(ctx, job)
			var got BudgetQuote
			if dbErr := q.db.Where("id = ?", quote.ID).Take(&got).Error; dbErr != nil {
				t.Fatal(dbErr)
			}
			if credits.reserved != 0 || credits.committed != 0 || credits.refunded != 0 {
				t.Fatal("legacy per-step credits used")
			}
			switch mode {
			case "success":
				if err != nil || got.Status != "settled" || balance(t, q) != 80 {
					t.Fatalf("success %v %#v balance %d", err, got, balance(t, q))
				}
			case "failed":
				if !errors.Is(err, ErrDefiniteFailure) || got.Status != "settled" || balance(t, q) != 90 {
					t.Fatalf("failure %v %#v balance %d", err, got, balance(t, q))
				}
			case "unknown":
				if !errors.Is(err, ErrSubmissionUncertain) || got.Status != "reserved" || balance(t, q) != 80 {
					t.Fatalf("unknown %v %#v", err, got)
				}
			case "changed-model":
				if !errors.Is(err, ErrSubmissionUncertain) || got.Status != "reserved" || len(provider.calls) != 0 {
					t.Fatalf("changed model %v %#v", err, got)
				}
			}
		})
	}
}

func TestBudgetReconcileAfterTerminalCrash(t *testing.T) {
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
	if err = budget.line(ctx, "user-a", quote.ID, "product-image", "pending", "inflight"); err != nil {
		t.Fatal(err)
	}
	if err = q.db.Model(&Job{}).Where("id = ?", job.ID).Update("status", "failed").Error; err != nil {
		t.Fatal(err)
	}
	if n, err := budget.ReconcileFinalized(ctx, 10); err != nil || n != 0 || balance(t, q) != 80 {
		t.Fatal("uncertain line released", n, err)
	}
	if err = budget.line(ctx, "user-a", quote.ID, "product-image", "inflight", "committed"); err != nil {
		t.Fatal(err)
	}
	if n, err := budget.ReconcileFinalized(ctx, 10); err != nil || n != 1 || balance(t, q) != 90 {
		t.Fatal("refund not recovered", n, err)
	}
	if n, err := budget.ReconcileFinalized(ctx, 10); err != nil || n != 0 || balance(t, q) != 90 {
		t.Fatal("duplicate refund", n, err)
	}
}

func TestParallelShotsBudgetIsSettledPerStep(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("fail=%v", fail), func(t *testing.T) {
			ctx := context.Background()
			budget, q := budgetFixture(t, 100)
			input := json.RawMessage(`{"script":` + dramaFixture("动作") + `,"existing":{"characters":{"hero":"existing-hero"},"scene":"existing-scene"}}`)
			quote, _, err := budget.Quote(ctx, "user-a", "drama-studio", input)
			if err != nil || quote.Total != 50 {
				t.Fatal("quote", quote, err)
			}
			_, err = budget.Confirm(ctx, "user-a", quote.ID)
			if err != nil {
				t.Fatal(err)
			}
			job, err := q.ClaimQuoted(ctx, time.Minute)
			if err != nil || job == nil {
				t.Fatal(err)
			}
			provider := &parallelShotProvider{started: map[string]int{}, barrier: make(chan struct{}), fail: fail}
			e := &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: testAssets{}, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider, Composer: fourShotComposer{}}
			err = e.RunClaimed(ctx, job)
			if fail && !errors.Is(err, ErrSubmissionUncertain) {
				t.Fatal("expected uncertainty", err)
			}
			if !fail && err != nil {
				t.Fatal(err)
			}
			var saved BudgetQuote
			if err = q.db.Where("id = ?", quote.ID).Take(&saved).Error; err != nil {
				t.Fatal(err)
			}
			if fail && (saved.Status != "reserved" || balance(t, q) != 50) {
				t.Fatal("unsafe refund", saved.Status, balance(t, q))
			}
			if !fail && (saved.Status != "settled" || balance(t, q) != 50) {
				t.Fatal("incorrect settlement", saved.Status, balance(t, q))
			}
		})
	}
}
