package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
)

func trialOfferFixture(t *testing.T) (*BudgetService, *BudgetQuote) {
	t.Helper()
	s, q := newLongBudgetFixture(t, 45, 12)
	for _, err := range []error{
		q.db.Create(&creativestudio.StagePrice{Stage: "image_edit", Amount: 5, Version: 1, UpdatedBy: "system"}).Error,
		q.db.Create(&creativestudio.StageModel{Stage: "image_edit", Model: "fixture", Endpoint: "https://provider.example", EncryptedKey: "fixture", Version: 1, Verified: true, UpdatedBy: "system"}).Error,
		q.db.Model(&creativestudio.StageModel{}).Where("stage IN ?", []string{"video_generate", "video_edit"}).Update("model", creativestudio.ManagedVideoStandard).Error,
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	s.EditPlanner = &staticEditHitPlanner{spans: []EditHitSpan{{0, 12}}, shotCuts: []int{128, 237}}
	offer, _, err := s.Quote(context.Background(), "user-a", "ad-reference", json.RawMessage(replicaQuoteExample))
	if err != nil {
		t.Fatal(err)
	}
	s.EditPlanner = nil // Trial quotes must never require a second hit analysis.
	var stored BudgetQuote
	if err := q.db.Where("id = ?", offer.ID).Take(&stored).Error; err != nil {
		t.Fatal(err)
	}
	return s, &stored
}

func quoteTrialRequest(t *testing.T, source map[string]any, shot trialSelection) json.RawMessage {
	t.Helper()
	source["shots"] = []trialSelection{shot}
	raw, err := json.Marshal(map[string]any{"referenceMode": "replica", "replicaTrial": source})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestReplicaTrialFromOfferedQuote(t *testing.T) {
	s, source := trialOfferFixture(t)
	ctx := context.Background()
	before := balance(t, s.queue)
	if source.Total <= before {
		t.Fatal("fixture should only have credits for a single shot")
	}
	shot := trialSelection{Index: 2, Mode: "edit", Captions: true, Note: " 只换手中礼盒 "}
	input := quoteTrialRequest(t, map[string]any{"sourceQuoteId": source.ID}, shot)
	trial, lines, err := s.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil {
		t.Fatal(err)
	}
	if trial.ID == source.ID || trial.Total != 40 || trial.Status != "offered" || trial.JobID != "" || len(lines) != 5 ||
		lines[0].Stage != "general_text" || lines[1].Stage != "image_edit" || lines[2].Stage != "image_edit" ||
		lines[3].Stage != "video_edit" || lines[4].Stage != "local_compose" {
		t.Fatalf("trial must only quote the requested clip and composition: %+v", lines)
	}
	var frozen replicaInput
	want := []ReplicaShot{
		{EditWindow: EditWindow{0, 128}, Kind: "pass"},
		{EditWindow: EditWindow{128, 237}, Kind: "video", Seconds: 4, Index: 1, SourceIndex: 2, Mode: "edit", Keyframes: 2, Captions: true, Note: "只换手中礼盒"},
		{EditWindow: EditWindow{237, 360}, Kind: "pass"},
	}
	if json.Unmarshal([]byte(trial.Input), &frozen) != nil || frozen.Parent != source.ID || !frozen.Enhanced || !reflect.DeepEqual(frozen.Shots, want) ||
		frozen.ReferenceVideo != "source" || !reflect.DeepEqual(frozen.ProductRefs, []string{"gift"}) {
		t.Fatalf("wrong trial %+v", frozen)
	}
	var jobs int64
	if err := s.queue.db.Model(&Job{}).Count(&jobs).Error; err != nil || jobs != 0 || balance(t, s.queue) != before {
		t.Fatal("creating a trial quote ran or debited a job")
	}
	shot.Index = 1
	recursive := quoteTrialRequest(t, map[string]any{"sourceQuoteId": trial.ID}, shot)
	if _, _, err = s.Quote(ctx, "user-a", "ad-reference", recursive); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nested quote: %v", err)
	}
	job, err := s.Confirm(ctx, "user-a", trial.ID)
	if err != nil || balance(t, s.queue) != before-trial.Total || job.Input != trial.Input {
		t.Fatalf("trial confirmation: %v", err)
	}
	recursive = quoteTrialRequest(t, map[string]any{"sourceJobId": job.ID}, shot)
	if _, _, err = s.Quote(ctx, "user-a", "ad-reference", recursive); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nested job: %v", err)
	}
	var after BudgetQuote
	if err := s.queue.db.Where("id = ?", source.ID).Take(&after).Error; err != nil || !reflect.DeepEqual(after, *source) {
		t.Fatal("trial changed the original offer")
	}
	var changed int64
	if err := s.queue.db.Model(&BudgetLine{}).Where("quote_id = ? AND status <> ?", source.ID, "pending").Count(&changed).Error; err != nil || changed != 0 {
		t.Fatal("trial consumed lines from the original offer")
	}
}

func TestReplicaTrialQuoteRejectsInvalidSources(t *testing.T) {
	s, offer := trialOfferFixture(t)
	ctx := context.Background()
	shot := trialSelection{Index: 2, Mode: "reference", Keyframes: 2}
	sources := []map[string]any{
		{}, {"sourceQuoteId": ""}, {"sourceQuoteId": nil}, {"sourceQuoteId": 42},
		{"sourceQuoteId": "bad id"}, {"sourceQuoteId": strings.Repeat("a", 129)}, {"sourceQuoteId": "missing"},
		{"sourceQuoteId": offer.ID, "sourceJobId": "job"}, {"sourceQuoteId": offer.ID, "sourceJobId": ""},
		{"sourceQuoteId": offer.ID, "sourceJobId": nil}, {"sourceJobId": offer.ID},
	}
	for i, source := range sources {
		if _, err := s.trialInput(ctx, "user-a", quoteTrialRequest(t, source, shot)); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid source %d: %v", i, err)
		}
	}
	valid := quoteTrialRequest(t, map[string]any{"sourceQuoteId": offer.ID}, shot)
	if _, err := s.trialInput(ctx, "other-owner", valid); !errors.Is(err, ErrInvalid) {
		t.Fatalf("foreign quote: %v", err)
	}
	for _, bad := range []trialSelection{{Index: 2, Mode: "auto"}, {Index: 2, Mode: "reference", Keyframes: 1}, {Index: 2, Mode: "edit", Keyframes: 2}, {Index: 4, Mode: "edit"}} {
		if _, err := s.trialInput(ctx, "user-a", quoteTrialRequest(t, map[string]any{"sourceQuoteId": offer.ID}, bad)); !errors.Is(err, ErrInvalid) {
			t.Fatalf("bad shot %+v: %v", bad, err)
		}
	}
	now := s.queue.now()
	s.queue.now = func() time.Time { return now }
	for name, mutate := range map[string]func(*BudgetQuote){
		"expired":    func(q *BudgetQuote) { q.ExpiresAt = now.Add(-time.Second) },
		"deadline":   func(q *BudgetQuote) { q.ExpiresAt = now },
		"bound":      func(q *BudgetQuote) { q.JobID = "job" },
		"reserved":   func(q *BudgetQuote) { q.Status = "reserved" },
		"wrong-kind": func(q *BudgetQuote) { q.Kind = "ad-skit" },
		"unfrozen":   func(q *BudgetQuote) { q.Input = replicaQuoteExample },
		"wrong-mode": func(q *BudgetQuote) {
			q.Input = strings.Replace(q.Input, `"referenceMode":"replica"`, `"referenceMode":"edit"`, 1)
		},
		"invalid-timeline": func(q *BudgetQuote) { q.Input = strings.Replace(q.Input, `"startFrame":0`, `"startFrame":1`, 1) },
	} {
		bad := *offer
		bad.ID = name
		mutate(&bad)
		if err := s.queue.db.Create(&bad).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := s.trialInput(ctx, "user-a", quoteTrialRequest(t, map[string]any{"sourceQuoteId": bad.ID}, shot)); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted %s: %v", name, err)
		}
	}
}
