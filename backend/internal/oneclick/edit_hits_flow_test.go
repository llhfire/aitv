package oneclick

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type staticEditHitPlanner struct {
	mu       sync.Mutex
	spans    []EditHitSpan
	shotCuts []int
	err      error
	calls    int
	last     EditHitRequest
}

func (p *staticEditHitPlanner) PlanHits(_ context.Context, req EditHitRequest) (EditHitPlan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	p.last = req
	return EditHitPlan{Spans: append([]EditHitSpan{}, p.spans...), ShotFrames: append([]int{}, p.shotCuts...)}, p.err
}

type hitTimelineFake struct {
	*longComposeFake
	mu               sync.Mutex
	splitCalls       int
	splitRanges      []EditHitSpan
	splitSource      string
	timelineCalls    int
	timelineTotal    int
	timelineClips    []EditedTimelineClip
	timelineSource   string
	timelineSplitIDs []string
}

func (f *hitTimelineFake) SplitEditWindows(_ context.Context, _, _, source string, ranges []EditHitSpan, windows [][]EditWindow) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(windows) != len(ranges) {
		return nil, ErrInvalid
	}
	f.splitCalls++
	f.splitRanges = append([]EditHitSpan{}, ranges...)
	f.splitSource = source
	ids := make([]string, len(ranges))
	for i := range ranges {
		ids[i] = fmt.Sprintf("hit-seg-%d", i+1)
	}
	return ids, nil
}

func (f *hitTimelineFake) ComposeEditedTimeline(_ context.Context, _, _, source string, totalSec int, clips []EditedTimelineClip) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.timelineCalls++
	f.timelineSource = source
	f.timelineTotal = totalSec
	f.timelineClips = append([]EditedTimelineClip{}, clips...)
	return "timeline-merged", nil
}

func TestEditHitFlowQuoteCheckAndTimelineExecution(t *testing.T) {
	ctx := context.Background()
	planner := &staticEditHitPlanner{spans: []EditHitSpan{{StartSec: 4, EndSec: 5}, {StartSec: 10, EndSec: 18}}}
	budget, q := newLongBudgetFixture(t, 100, 29)
	budget.EditPlanner = planner
	input := json.RawMessage(`{"referenceMode":"edit","referenceVideo":"video","avatarRef":"avatar","productRefs":["product"],"audioRefs":["audio"],"productNote":"替换女人手里的大礼盒，不要替换小包装"}`)
	quote, lines, err := budget.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil {
		t.Fatal(err)
	}
	wantNames := []string{"reference-edit-01", "reference-edit-02", "reference-merge"}
	if quote.Total != 30 || len(lines) != len(wantNames) {
		t.Fatalf("quote total=%d lines=%d", quote.Total, len(lines))
	}
	for i, want := range wantNames {
		if lines[i].Name != want {
			t.Fatalf("line %d = %s want %s", i, lines[i].Name, want)
		}
	}
	if planner.last.Owner != "user-a" || planner.last.SourceVideo != "video" || planner.last.Duration != 29 || fmt.Sprint(planner.last.ImageRefs) != "[avatar product]" || !strings.Contains(planner.last.Prompt, "大礼盒") {
		t.Fatalf("planner request = %+v", planner.last)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimQuoted(ctx, time.Minute)
	if err != nil || claimed == nil || claimed.ID != job.ID {
		t.Fatalf("claim: %v", err)
	}
	provider := &testProvider{}
	composer := &hitTimelineFake{longComposeFake: &longComposeFake{}}
	executor := &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: durationAssets{testAssets: testAssets{}, duration: 29}, Prices: testPrices{}, Credits: &testCredits{}, Provider: provider, Composer: composer, EditPlanner: planner}
	worker := &Worker{Executor: executor}
	if err = worker.CheckQuote(ctx, "user-a", quote.ID); err != nil {
		t.Fatalf("check quote: %v", err)
	}
	if err = executor.RunClaimed(ctx, claimed); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if composer.splitCalls != 1 || composer.timelineCalls != 1 || composer.timelineSource != "video" || composer.timelineTotal != 29 {
		t.Fatalf("composer calls split=%d timeline=%d source=%s total=%d", composer.splitCalls, composer.timelineCalls, composer.timelineSource, composer.timelineTotal)
	}
	if fmt.Sprint(composer.splitRanges) != "[{4 8} {10 18}]" {
		t.Fatalf("split ranges = %v", composer.splitRanges)
	}
	wantClips := []EditedTimelineClip{
		{StartSec: 4, EndSec: 8, ResourceID: "resource-reference-edit-01", Windows: []EditWindow{{120, 150}}},
		{StartSec: 10, EndSec: 18, ResourceID: "resource-reference-edit-02", Windows: []EditWindow{{300, 540}}},
	}
	if fmt.Sprint(composer.timelineClips) != fmt.Sprint(wantClips) {
		t.Fatalf("timeline clips = %#v want %#v", composer.timelineClips, wantClips)
	}
	provider.mu.Lock()
	if len(provider.calls) != 2 {
		t.Fatalf("provider calls = %d", len(provider.calls))
	}
	byStep := map[string]StageRequest{}
	for _, call := range provider.calls {
		byStep[call.Step] = call
	}
	provider.mu.Unlock()
	for i, wantRefs := range [][]string{{"hit-seg-1", "avatar", "product", "audio"}, {"hit-seg-2", "avatar", "product", "audio"}} {
		call, ok := byStep[fmt.Sprintf("reference-edit-%02d", i+1)]
		if !ok {
			t.Fatalf("missing edit call %d", i+1)
		}
		if call.SourceVideo != wantRefs[0] || fmt.Sprint(call.References) != fmt.Sprint(wantRefs) {
			t.Fatalf("edit call %d source=%s refs=%v", i+1, call.SourceVideo, call.References)
		}
		if !strings.Contains(call.Prompt, "命中片段编辑") || !strings.Contains(call.Prompt, "大礼盒") || !strings.Contains(call.Prompt, "字幕花字") {
			t.Fatalf("edit prompt missing context: %s", call.Prompt)
		}
	}
	if composer.editCalls != 0 {
		t.Fatal("legacy ComposeEdited must not run in hit mode")
	}
	final, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || final.Status != "completed" || !bytes.Contains([]byte(final.Output), []byte("timeline-merged")) {
		t.Fatalf("final job %+v err=%v", final, err)
	}
	if got := balance(t, q); got != 70 {
		t.Fatalf("balance = %d want 70", got)
	}
}

func TestEditHitFlowWholeVideoSingleEdit(t *testing.T) {
	ctx := context.Background()
	planner := &staticEditHitPlanner{spans: []EditHitSpan{{StartSec: 0, EndSec: 10}}}
	budget, q := newLongBudgetFixture(t, 100, 10)
	budget.EditPlanner = planner
	input := json.RawMessage(`{"referenceMode":"edit","referenceVideo":"video","productRefs":["product"],"productNote":"替换大礼盒"}`)
	quote, lines, err := budget.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil {
		t.Fatal(err)
	}
	if quote.Total != 10 || len(lines) != 1 || lines[0].Name != "reference-edit" {
		t.Fatalf("whole-video quote total=%d lines=%+v", quote.Total, lines)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimQuoted(ctx, time.Minute)
	if err != nil || claimed == nil {
		t.Fatal("claim", err)
	}
	provider := &testProvider{}
	executor := &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: durationAssets{testAssets: testAssets{}, duration: 10}, Prices: testPrices{}, Credits: &testCredits{}, Provider: provider, EditPlanner: planner}
	worker := &Worker{Executor: executor}
	if err = worker.CheckQuote(ctx, "user-a", quote.ID); err != nil {
		t.Fatalf("check quote without composer: %v", err)
	}
	if err = executor.RunClaimed(ctx, claimed); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	provider.mu.Lock()
	if len(provider.calls) != 1 {
		t.Fatalf("provider calls = %d", len(provider.calls))
	}
	call := provider.calls[0]
	provider.mu.Unlock()
	if call.Step != "reference-edit" || call.SourceVideo != "" || fmt.Sprint(call.References) != "[video product]" {
		t.Fatalf("whole-video edit call = %+v", call)
	}
	if !strings.Contains(call.Prompt, "完整片段") || !strings.Contains(call.Prompt, "替换大礼盒") {
		t.Fatalf("whole-video prompt = %s", call.Prompt)
	}
	final, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || final.Status != "completed" || !bytes.Contains([]byte(final.Output), []byte("resource-reference-edit")) {
		t.Fatalf("final job %+v err=%v", final, err)
	}
}

func TestEditHitFlowNoHitsRejectsQuote(t *testing.T) {
	ctx := context.Background()
	planner := &staticEditHitPlanner{}
	budget, _ := newLongBudgetFixture(t, 100, 29)
	budget.EditPlanner = planner
	_, _, err := budget.Quote(ctx, "user-a", "ad-reference", json.RawMessage(`{"referenceMode":"edit","referenceVideo":"video","productNote":"替换大礼盒"}`))
	var validation *sub2APIVideoValidationError
	if !errors.As(err, &validation) || !strings.Contains(validation.Error(), "未识别到") {
		t.Fatalf("want no-hit validation error, got %v", err)
	}
}

func TestEditHitFlowResumeReusesSamePlan(t *testing.T) {
	ctx := context.Background()
	planner := &staticEditHitPlanner{spans: []EditHitSpan{{StartSec: 4, EndSec: 8}}}
	budget, q := newLongBudgetFixture(t, 100, 29)
	budget.EditPlanner = planner
	input := json.RawMessage(`{"referenceMode":"edit","referenceVideo":"video","productNote":"替换大礼盒"}`)
	quote, lines, err := budget.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil || len(lines) != 2 || lines[0].Name != "reference-edit-01" || lines[1].Name != "reference-merge" {
		t.Fatalf("quote %v %+v", err, lines)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimQuoted(ctx, time.Minute)
	if err != nil || claimed == nil {
		t.Fatal("claim", err)
	}
	provider := &testProvider{fail: ErrDefiniteFailure, failStep: "reference-edit-01"}
	composer := &hitTimelineFake{longComposeFake: &longComposeFake{}}
	executor := &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: durationAssets{testAssets: testAssets{}, duration: 29}, Prices: testPrices{}, Credits: &testCredits{}, Provider: provider, Composer: composer, EditPlanner: planner}
	if err = executor.RunClaimed(ctx, claimed); !errors.Is(err, ErrDefiniteFailure) {
		t.Fatalf("expected definite failure, got %v", err)
	}
	saved, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || saved.Status != "failed" {
		t.Fatalf("job after failure %+v %v", saved, err)
	}
	preview, err := budget.ResumePreview(ctx, "user-a", job.ID)
	if err != nil || !preview.Available || len(preview.Lines) != 2 || preview.Lines[0].Name != "reference-edit-01" || preview.Lines[1].Name != "reference-merge" {
		t.Fatalf("resume preview %+v %v", preview, err)
	}
	resumed, err := budget.Resume(ctx, "user-a", job.ID, nil)
	if err != nil || resumed.Status != "queued" {
		t.Fatalf("resume %v %v", resumed, err)
	}
	var retryQuote BudgetQuote
	if err = q.db.Where("job_id = ? AND status = ?", job.ID, "reserved").Take(&retryQuote).Error; err != nil {
		t.Fatal(err)
	}
	worker := &Worker{Executor: executor}
	if err = worker.CheckQuote(ctx, "user-a", retryQuote.ID); err != nil {
		t.Fatalf("check retry quote: %v", err)
	}
	provider.fail, provider.failStep = nil, ""
	claimed, err = q.ClaimQuoted(ctx, time.Minute)
	if err != nil || claimed == nil {
		t.Fatal("claim retry", err)
	}
	if err = executor.RunClaimed(ctx, claimed); err != nil {
		t.Fatalf("retry run failed: %v", err)
	}
	if composer.splitCalls < 1 || composer.timelineCalls != 1 {
		t.Fatalf("retry composer calls split=%d timeline=%d", composer.splitCalls, composer.timelineCalls)
	}
	if fmt.Sprint(composer.splitRanges) != "[{4 8}]" {
		t.Fatalf("retry split ranges = %v", composer.splitRanges)
	}
	final, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || final.Status != "completed" {
		t.Fatalf("final job %+v %v", final, err)
	}
}

func TestEditHitHTTPQuoteUsesSharedPlanner(t *testing.T) {
	planner := &staticEditHitPlanner{spans: []EditHitSpan{{StartSec: 4, EndSec: 5}, {StartSec: 10, EndSec: 18}}}
	budget, q := newLongBudgetFixture(t, 100, 29)
	budget.EditPlanner = planner
	assets := durationAssets{testAssets: testAssets{}, duration: 29}
	executor := &Executor{
		Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: assets,
		Prices: testPrices{}, Credits: &testCredits{}, Provider: &testProvider{}, Composer: &hitTimelineFake{longComposeFake: &longComposeFake{}}, EditPlanner: planner,
	}
	worker := &Worker{Executor: executor}
	worker.running.Store(true)
	origin := "http://localhost:8896"
	handler, err := HTTPHandler(q, func(*http.Request) (string, error) { return "user-a", nil }, assets, origin, budget, worker.Available, worker.CheckQuote)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"kind":"ad-reference","input":{"referenceMode":"edit","referenceVideo":"video","productRefs":["product"],"productNote":"替换大礼盒"}}`
	req := httptest.NewRequest(http.MethodPost, origin+"/api/oneclick/jobs/quotes", strings.NewReader(body))
	req.Header.Set("Origin", origin)
	req.Header.Set("X-Creative-Workspace-Id", "user-a")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var response struct {
		Quote        BudgetQuote   `json:"quote"`
		Lines        []BudgetLine  `json:"lines"`
		EditSegments []EditHitSpan `json:"editSegments"`
	}
	if err = json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Lines) != 3 || response.Lines[0].Name != "reference-edit-01" || response.Lines[1].Name != "reference-edit-02" || response.Lines[2].Name != "reference-merge" {
		t.Fatalf("lines = %+v", response.Lines)
	}
	want := []EditHitSpan{{StartSec: 4, EndSec: 8}, {StartSec: 10, EndSec: 18}}
	if !slices.Equal(response.EditSegments, want) {
		t.Fatalf("edit segments = %v, want %v", response.EditSegments, want)
	}
	get := httptest.NewRequest(http.MethodGet, origin+"/api/oneclick/jobs/quotes/"+response.Quote.ID, nil)
	get.Header.Set("X-Creative-Workspace-Id", "user-a")
	stored := httptest.NewRecorder()
	handler.ServeHTTP(stored, get)
	var fields map[string]json.RawMessage
	if stored.Code != http.StatusOK || json.Unmarshal(stored.Body.Bytes(), &fields) != nil || fields["editSegments"] != nil {
		t.Fatalf("unexpected stored quote response %d %s", stored.Code, stored.Body)
	}
	if planner.calls != 2 {
		t.Fatalf("planner calls = %d", planner.calls)
	}
}

func TestEditHitFlowSplitsAtShotCutsButKeepsOneTakeWhole(t *testing.T) {
	ctx := context.Background()
	input := json.RawMessage(`{"referenceMode":"edit","referenceVideo":"video","productRefs":["product"],"productNote":"替换大礼盒"}`)
	budget, _ := newLongBudgetFixture(t, 100, 29)
	budget.EditPlanner = &staticEditHitPlanner{spans: []EditHitSpan{{StartSec: 0, EndSec: 15}}, shotCuts: []int{150, 300}}
	quote, lines, err := budget.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil {
		t.Fatal(err)
	}
	wantNames := []string{"reference-edit-01", "reference-edit-02", "reference-edit-03", "reference-merge"}
	if len(lines) != len(wantNames) || quote.Total != 40 {
		t.Fatalf("total=%d lines=%+v", quote.Total, lines)
	}
	for i, want := range wantNames {
		if lines[i].Name != want {
			t.Fatalf("line %d = %s want %s", i, lines[i].Name, want)
		}
	}

	oneTake, _ := newLongBudgetFixture(t, 100, 29)
	oneTake.EditPlanner = &staticEditHitPlanner{spans: []EditHitSpan{{StartSec: 0, EndSec: 29}}}
	quote, lines, err = oneTake.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil || quote.Total != 10 || len(lines) != 1 || lines[0].Name != "reference-edit" {
		t.Fatalf("one-take quote total=%d lines=%+v err=%v", quote.Total, lines, err)
	}
}
