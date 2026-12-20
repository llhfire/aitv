package oneclick

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
)

// Only the second product shot contains a speaking face. The middle two
// seconds are original footage and must not require an image or video.
type automaticReplicaPlanner struct{ staticEditHitPlanner }

func (p *automaticReplicaPlanner) PlanHits(ctx context.Context, req EditHitRequest) (EditHitPlan, error) {
	hit, err := p.staticEditHitPlanner.PlanHits(ctx, req)
	hit.SpeechFrames = []int{210}
	return hit, err
}

func TestReplicaAutomaticFlow(t *testing.T) {
	ctx := t.Context()
	const input = `{"referenceMode":"replica","referenceVideo":"source","productRefs":["gift"],"replicaEnhanced":true}`
	const owner = "user-a"
	budget, q := newLongBudgetFixture(t, 500, 10)
	planner := &automaticReplicaPlanner{staticEditHitPlanner{spans: []EditHitSpan{{0, 4}, {6, 10}}, shotCuts: []int{120, 180}}}
	budget.EditPlanner = planner
	for _, err := range []error{
		q.db.Create(&creativestudio.StagePrice{Stage: "image_edit", Amount: 5, Version: 1, UpdatedBy: "system"}).Error,
		q.db.Create(&creativestudio.StageModel{Stage: "image_edit", Model: "fixture-model", Endpoint: "https://provider.example", EncryptedKey: "fixture", Version: 1, Verified: true, UpdatedBy: "system"}).Error,
		q.db.Model(&creativestudio.StageModel{}).Where("stage in ?", []string{"video_generate", "video_edit"}).Update("model", creativestudio.ManagedVideoStandard).Error,
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	quote, lines, err := budget.Quote(ctx, owner, "ad-reference", json.RawMessage(input))
	if err != nil {
		t.Fatal(err)
	}
	var frozen replicaInput
	if err = json.Unmarshal([]byte(quote.Input), &frozen); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(frozen.ProductNote) == "" || planner.last.Prompt != frozen.ProductNote || !planner.last.DetectSpeech {
		t.Fatal("missing or inconsistent default instruction for analysis and quote")
	}
	shots := frozen.Shots
	if len(shots) != 3 || shots[0].Mode != "reference" || shots[1].Kind != "pass" || shots[1].EditWindow != (EditWindow{120, 180}) || shots[2].Mode != "edit" {
		t.Fatalf("unexpected automatic plan %+v", shots)
	}
	if len(lines) != 9 || quote.Total != 70 || balance(t, q) != 500 {
		t.Fatalf("unexpected quote %d, stages=%d", quote.Total, len(lines))
	}
	media := trialMedia{&replicaTestMedia{hitTimelineFake: &hitTimelineFake{longComposeFake: &longComposeFake{}}}}
	provider := &testProvider{responses: map[string]string{"general_text": "白色目标外壳"}}
	executor := &Executor{Queue: q, Budget: budget, Models: replicaTestModels{}, Assets: budget.assets, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider, Composer: media, EditPlanner: planner, EditReviewer: media}
	worker := &Worker{Executor: executor}
	if err = worker.CheckQuote(ctx, owner, quote.ID); err != nil {
		t.Fatal(err)
	}
	job, err := budget.Confirm(ctx, owner, quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	checkSameJob := func() {
		t.Helper()
		again, err := budget.Confirm(ctx, owner, quote.ID)
		if err != nil || again.ID != job.ID || again.Input != quote.Input || balance(t, q) != 500-quote.Total {
			t.Fatalf("reconfirmation changed job or charge: %v", err)
		}
	}
	checkSameJob()
	claimed, err := q.ClaimQuoted(ctx, time.Minute)
	if err != nil || claimed == nil || claimed.ID != job.ID {
		t.Fatal("claim", err)
	}
	if err = worker.checkJobQuote(ctx, claimed); err != nil {
		t.Fatal(err)
	}
	if err = executor.RunClaimed(ctx, claimed); err != nil {
		t.Fatal(err)
	}
	done, err := q.Get(ctx, owner, job.ID)
	var output struct {
		VideoResourceID string `json:"videoResourceId"`
	}
	if err != nil || done.Status != "completed" || json.Unmarshal([]byte(done.Output), &output) != nil || output.VideoResourceID != "timeline-merged" {
		t.Fatalf("expected completed job with merged video, err %v", err)
	}
	checkSameJob()
	if next, err := q.ClaimQuoted(ctx, time.Minute); err != nil || next != nil {
		t.Fatal("duplicate job", err)
	}
	if planner.calls != 1 || len(provider.calls) != 8 || len(media.reviews) != 2 || media.timelineCalls != 1 || media.timelineSource != "source" || media.timelineTotal != 10 || len(media.timelineClips) != 2 {
		t.Fatalf("plans %d, submissions %d, reviews %d, merges %d", planner.calls, len(provider.calls), len(media.reviews), media.timelineCalls)
	}
	submitted := map[string]bool{}
	for _, r := range provider.calls {
		if submitted[r.Step] {
			t.Fatal("duplicated step", r.Step)
		}
		submitted[r.Step] = true
		if r.Model.Stage == "general_text" && !strings.Contains(r.Prompt, frozen.ProductNote) {
			t.Fatal("execution lost default instruction")
		}
		if strings.HasPrefix(r.Model.Stage, "video_") && !validReplicaRefs(r) {
			t.Fatal("wrong video inputs")
		}
	}
	for i, w := range []EditWindow{{0, 120}, {180, 300}} {
		clip, review := media.timelineClips[i], media.reviews[i]
		if !clip.Replica || !slices.Equal(clip.Windows, []EditWindow{w}) || !review.LockSubtitles || clip.ResourceID != review.EditedVideo {
			t.Fatal("unexpected clip or missing final review", clip)
		}
	}
	events, err := q.History(ctx, owner, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	passed := 0
	for _, e := range events {
		switch e.Status {
		case imageApproved, "review_blocked":
			t.Fatal("unexpected manual review", e.Stage)
		case "review_passed":
			passed++
		}
	}
	if passed != 6 {
		t.Fatalf("expected automatic review of four frames and two clips, got %d", passed)
	}
}
