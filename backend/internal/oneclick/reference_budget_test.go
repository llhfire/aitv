package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
)

func TestReferenceQuoteAndExecutionRequireOnlyOneEdit(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "edit-failed"}[failed], func(t *testing.T) {
			ctx := context.Background()
			budget, q := budgetFixture(t, 100)
			// Neither motion transfer nor the optional voice providers are required.
			if err := q.db.Where("stage IN ?", []string{"motion_transfer", "voice_generate", "lip_sync", "general_text"}).Delete(&creativestudio.StageModel{}).Error; err != nil {
				t.Fatal(err)
			}
			input := json.RawMessage(`{"referenceVideo":"reference-video","productRefs":["product-one"],"avatarRef":"avatar-one","productNote":"替换产品"}`)
			quote, lines, err := budget.Quote(ctx, "user-a", "ad-reference", input)
			if err != nil || quote.Total != 10 || len(lines) != 1 || lines[0].Name != "reference-edit" {
				t.Fatal("wrong quote", quote, lines, err)
			}
			if _, err = budget.Confirm(ctx, "user-a", quote.ID); err != nil {
				t.Fatal(err)
			}
			job, err := q.ClaimQuoted(ctx, time.Minute)
			if err != nil || job == nil {
				t.Fatal(err)
			}
			p := &testProvider{}
			if failed {
				p.fail = ErrDefiniteFailure
			}
			e := &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: testAssets{}, Credits: &testCredits{}, Prices: testPrices{}, Provider: p}
			err = e.RunClaimed(ctx, job)
			if failed && (!errors.Is(err, ErrDefiniteFailure) || balance(t, q) != 100) {
				t.Fatal("failed edit not refunded", err, balance(t, q))
			}
			if !failed && (err != nil || balance(t, q) != 90) {
				t.Fatal("successful edit settlement", err, balance(t, q))
			}
			if len(p.calls) != 1 || p.calls[0].Step != "reference-edit" || len(p.calls[0].References) != 3 {
				t.Fatal("unexpected edit attempts", p.calls)
			}
		})
	}
}
