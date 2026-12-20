package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"infinite-canvas/backend/internal/creativestudio"
	"strings"
	"testing"
	"time"
)

type qualityFixture struct {
	*hitTimelineFake
	calls  []EditReviewRequest
	layers []string
	result string
}

func (f *qualityFixture) ProtectEdit(_ context.Context, owner, job, source, candidate, mask string, start, end int, full bool) (string, error) {
	f.layers = append(f.layers, fmt.Sprint(owner, " ", mask, " ", start, end, full))
	return "protected-" + candidate, nil
}
func (f *qualityFixture) ReviewEdit(_ context.Context, req EditReviewRequest) (EditReviewResult, error) {
	f.calls = append(f.calls, req)
	if f.result == "unavailable" {
		return EditReviewResult{}, errors.New("internal")
	}
	if f.result == "pass" || (req.EditedVideo == "protected-repair" && f.result == "repair") {
		return EditReviewResult{Passed: true}, nil
	}
	return EditReviewResult{Issues: []string{"人物裁切"}}, nil
}

func TestEditQualityControlsMerge(t *testing.T) {
	for _, mode := range []string{"pass", "repair", "blocked", "unavailable"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			planner := &staticEditHitPlanner{spans: []EditHitSpan{{StartSec: 7, EndSec: 12}}, shotCuts: []int{221}}
			budget, q := newLongBudgetFixture(t, 100, 29)
			budget.EditPlanner = planner
			input := json.RawMessage(`{"referenceMode":"edit","referenceVideo":"video","editMask":"mask","editCorrection":"repair","productRefs":["product"],"audioRefs":["audio"],"productNote":"替换包装"}`)
			quote, _, err := budget.Quote(ctx, "user-a", "ad-reference", input)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = budget.Confirm(ctx, "user-a", quote.ID); err != nil {
				t.Fatal(err)
			}
			job, err := q.ClaimQuoted(ctx, time.Minute)
			if err != nil || job == nil {
				t.Fatal(err)
			}
			provider := &testProvider{}
			f := &qualityFixture{hitTimelineFake: &hitTimelineFake{longComposeFake: &longComposeFake{}}, result: mode}
			e := &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: budget.assets, Prices: testPrices{}, Credits: &testCredits{}, Provider: provider, Composer: f, EditPlanner: planner, EditReviewer: f}
			if err = (&Worker{Executor: e}).CheckQuote(ctx, "user-a", quote.ID); err != nil {
				t.Fatal(err)
			}
			err = e.RunClaimed(ctx, job)
			final, getErr := q.Get(ctx, job.Owner, job.ID)
			if getErr != nil {
				t.Fatal(getErr)
			}
			if len(provider.calls) != 1 || fmt.Sprint(provider.calls[0].References) != "[hit-seg-1 product audio]" {
				t.Fatalf("paid calls %v", provider.calls)
			}
			if len(f.calls) == 0 || fmt.Sprint(f.calls[0].Windows) != "[{11 150}]" || fmt.Sprint(f.calls[0].ImageRefs) != "[product]" {
				t.Fatalf("review %+v %v %v", f.calls, final.Error, err)
			}
			attempts := 1
			if mode == "blocked" || mode == "repair" {
				attempts++
			}
			if len(f.calls) != attempts || len(f.layers) != attempts {
				t.Fatal(f.calls, f.layers)
			}
			if mode == "blocked" || mode == "unavailable" {
				if !errors.Is(err, ErrDefiniteFailure) || f.timelineCalls != 0 || final.Status != "failed" || final.Output != "" {
					t.Fatal(final, err)
				}
				if mode == "blocked" {
					revision := &editLayers{Mask: "newmask", Correction: "newcorrection"}
					if _, err = budget.Resume(ctx, job.Owner, job.ID, revision); !errors.Is(err, ErrConflict) {
						t.Fatalf("paid revision allowed: %v", err)
					}
					if err = q.db.Model(&creativestudio.StagePrice{}).Where("stage=?", "local_compose").Update("amount", 0).Error; err != nil {
						t.Fatal(err)
					}
					before := balance(t, q)
					if _, err = budget.Resume(ctx, "other", job.ID, revision); err == nil {
						t.Fatal("other owner")
					}
					if _, err = budget.Resume(ctx, job.Owner, job.ID, revision); err != nil {
						t.Fatal(err)
					}
					job, err = q.ClaimQuoted(ctx, time.Minute)
					if err != nil || job == nil || job.Stage != revisionStage {
						t.Fatal(job, err)
					}
					if err = (&Worker{Executor: e}).checkJobQuote(ctx, job); err != nil {
						t.Fatal(err)
					}
					f.result = "pass"
					if err = e.RunClaimed(ctx, job); err != nil {
						t.Fatal(err)
					}
					if len(provider.calls) != 1 || len(f.calls) != 3 || f.calls[2].EditedVideo != "protected-newcorrection" || balance(t, q) != before || f.timelineCalls != 1 {
						t.Fatal(provider.calls, f.calls, balance(t, q))
					}
				}
				return
			}
			if err != nil || final.Status != "completed" || f.timelineCalls != 1 || f.timelineClips[0].ResourceID != f.calls[attempts-1].EditedVideo {
				t.Fatal(final, err)
			}
		})
	}
}

func TestEditQualityRejectsInvalidLayer(t *testing.T) {
	for _, l := range []editLayers{{Correction: "repair"}, {Mask: "video"}, {Mask: "mask", Correction: "mask"}, {Mask: "mask"}} {
		if err := l.validate(context.Background(), "user-a", "video", durationAssets{testAssets: testAssets{}, duration: 7}, 29); err == nil {
			t.Fatal(l)
		}
	}
}

func TestReadRevision(t *testing.T) {
	for _, bad := range []string{"{}", "null", `{"editMask":"m","editCorrection":"c","productNote":"replace"}`, `{"editMask":"m"}`, `{"editMask":"m","editCorrection":"c"} {}`} {
		if _, err := readRevision(strings.NewReader(bad)); err == nil {
			t.Fatal(bad)
		}
	}
	if v, err := readRevision(strings.NewReader("")); err != nil || v != nil {
		t.Fatal(v, err)
	}
	if v, err := readRevision(strings.NewReader(`{"editMask":"mask","editCorrection":"corr"}`)); err != nil || v == nil || v.Mask != "mask" {
		t.Fatal(v, err)
	}
}
