package oneclick

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestEditPromptFollowsFramePlanInProviderRequests(t *testing.T) {
	ctx := context.Background()
	planner := &staticEditHitPlanner{
		spans:    []EditHitSpan{{0, 15}, {27, 32}},
		shotCuts: []int{3, 221, 289, 437, 477, 500, 799, 839, 889},
	}
	budget, q := newLongBudgetFixture(t, 100, 31.533333)
	budget.EditPlanner = planner
	input := json.RawMessage(`{"referenceMode":"edit","referenceVideo":"video","productRefs":["product"],"productNote":"替换外包装","extraNote":"保留内盒"}`)
	quote, _, err := budget.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = budget.Confirm(ctx, "user-a", quote.ID); err != nil {
		t.Fatal(err)
	}
	job, err := q.ClaimQuoted(ctx, time.Minute)
	if err != nil || job == nil {
		t.Fatal("claim", err)
	}
	provider := &testProvider{}
	composer := &hitTimelineFake{longComposeFake: &longComposeFake{}}
	executor := &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: budget.assets, Prices: testPrices{}, Credits: &testCredits{}, Provider: provider, Composer: composer, EditPlanner: planner}
	if err = executor.RunClaimed(ctx, job); err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"reference-edit-01": {"[0.000,7.367) 对应原片 [0.000,7.367)", "切点 0.100 秒", "[7.367,8.000) 为补帧"},
		"reference-edit-02": {"[0.367,7.567) 对应原片 [7.367,14.567)", "切点 2.633 秒", "[0.000,0.367)、[7.567,8.000) 为补帧"},
		"reference-edit-03": {"[0.633,5.533) 对应原片 [26.633,31.533)", "切点 1.967, 3.633 秒", "[0.000,0.633)、[5.533,6.000) 为补帧"},
	}
	for _, call := range provider.calls {
		parts, ok := want[call.Step]
		if !ok {
			t.Fatalf("unexpected paid step %s", call.Step)
		}
		delete(want, call.Step)
		for _, s := range append(parts, "替换外包装\n保留内盒", "原片全长 31.533 秒", "商品图仅提供产品外观", "口型开合时刻", "字幕花字") {
			if !strings.Contains(call.Prompt, s) {
				t.Fatalf("%s missing %q in %q", call.Step, s, call.Prompt)
			}
		}
	}
	if len(want) > 0 || composer.timelineCalls != 1 {
		t.Fatalf("unsubmitted %v, merges %d", want, composer.timelineCalls)
	}
}

func TestEditPromptDistinguishesPaddingFromShotCuts(t *testing.T) {
	p := videoPlan{EditDuration: 8}
	if err := p.planEditWindows(EditHitPlan{Spans: []EditHitSpan{{0, 1}, {2, 3}}}); err != nil {
		t.Fatal(err)
	}
	prompt := p.hitEditPrompt(strings.Repeat("盒", 4000), 0)
	if len(prompt) > 12000 || !utf8.ValidString(prompt) || !strings.HasPrefix(prompt, "盒") ||
		strings.Contains(prompt, "完整片段") || strings.Contains(prompt, "段内切点") ||
		!strings.Contains(prompt, "[1.000,2.000)、[3.000,6.000) 为补帧") {
		t.Fatalf("unexpected padded prompt %q", truncateUTF8(prompt, 100))
	}
}
