package oneclick

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestReplicaDefaultBriefFrozenBeforePlanning(t *testing.T) {
	svc, _ := trialOfferFixture(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name, fields, note, extra string
		enhanced                  bool
	}{
		{"omitted", "", replicaDefaultBrief, "", false},
		{"blank", `,"productNote":" \t ", "replicaEnhanced":true`, replicaDefaultBrief, "", true},
		{"extra", `,"extraNote":"  保留原提绳  "`, replicaDefaultBrief, "  保留原提绳  ", false},
		{"specific", `,"productNote":"  只换右侧礼盒  ", "extraNote":"保留左侧"`, "  只换右侧礼盒  ", "保留左侧", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			planner := &staticEditHitPlanner{spans: []EditHitSpan{{0, 4}}}
			svc.EditPlanner = planner
			input := json.RawMessage(`{"referenceMode":"replica","referenceVideo":"source","productRefs":["gift"]` + tc.fields + `}`)
			offer, _, err := svc.Quote(ctx, "user-a", "ad-reference", input)
			if err != nil {
				t.Fatal(err)
			}
			var stored BudgetQuote
			if err = svc.queue.db.Where("id=?", offer.ID).Take(&stored).Error; err != nil {
				t.Fatal(err)
			}
			var frozen replicaInput
			if json.Unmarshal([]byte(stored.Input), &frozen) != nil || stored.Input != offer.Input || frozen.ProductNote != tc.note || frozen.ExtraNote != tc.extra || len(frozen.Shots) == 0 {
				t.Fatalf("wrong snapshot %+v", frozen)
			}
			if planner.calls != 1 || planner.last.Prompt != combineEditPrompt(tc.note, tc.extra) || planner.last.DetectSpeech != tc.enhanced {
				t.Fatalf("wrong analysis %+v", planner.last)
			}
			if _, err = resolveVideoPlan(ctx, stored.Owner, stored.Kind, json.RawMessage(stored.Input), svc.assets, nil); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReplicaDefaultRejectsAmbiguousAndOverBudgetInputs(t *testing.T) {
	svc, _ := trialOfferFixture(t)
	planner := &staticEditHitPlanner{spans: []EditHitSpan{{0, 4}}}
	svc.EditPlanner = planner
	for _, fields := range []string{
		`"productNote":"只换右侧","product\u004eote":""`,
		`"ProductNote":"只换右侧","productNote":" "`,
		`"productNote":null`,
		`"productNote":true`,
		`"extraNote":"` + strings.Repeat("a", 10000-len(replicaDefaultBrief)) + `"`,
	} {
		input := json.RawMessage(`{"referenceMode":"replica","referenceVideo":"source","productRefs":["gift"],` + fields + `}`)
		if _, _, err := svc.Quote(context.Background(), "user-a", "ad-reference", input); err == nil || planner.calls != 0 {
			t.Fatal("invalid input reached analysis")
		}
	}
	for _, input := range []string{
		`{"referenceMode":"edit","referenceVideo":"source","productRefs":["gift"]}`,
		`{"referenceMode":"reference","referenceVideos":["source"],"productRefs":["gift"],"duration":8,"ratio":"9:16"}`,
	} {
		if _, _, err := svc.Quote(context.Background(), "user-a", "ad-reference", json.RawMessage(input)); err == nil || planner.calls != 0 {
			t.Fatal("default escaped replica mode")
		}
	}
}

func TestReplicaDefaultPreservesLegacyTrialIntent(t *testing.T) {
	svc, source := trialOfferFixture(t)
	var legacy replicaInput
	if err := json.Unmarshal([]byte(source.Input), &legacy); err != nil {
		t.Fatal(err)
	}
	legacy.ProductNote, legacy.ExtraNote = "", "只换左侧小盒"
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err = svc.queue.db.Model(&BudgetQuote{}).Where("id=?", source.ID).Update("input", string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	input := quoteTrialRequest(t, map[string]any{"sourceQuoteId": source.ID}, trialSelection{Index: 2, Mode: "edit", Captions: true})
	trial, _, err := svc.Quote(context.Background(), "user-a", "ad-reference", input)
	if err != nil {
		t.Fatal(err)
	}
	var frozen replicaInput
	if json.Unmarshal([]byte(trial.Input), &frozen) != nil || frozen.ProductNote != "" || frozen.ExtraNote != legacy.ExtraNote || frozen.Parent != source.ID {
		t.Fatal("trial rewrote its original brief")
	}
}
