package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/protocol"
)

func replicaRecoveryFixture(t *testing.T, provider StageProvider) (*Worker, *Job, *BudgetQuote, *replicaTestMedia) {
	t.Helper()
	ctx := context.Background()
	const owner = "user-a"
	budget, q := budgetFixture(t, 500)
	budget.assets = durationAssets{duration: 10}
	budget.EditPlanner = &staticEditHitPlanner{spans: []EditHitSpan{{0, 2}, {8, 10}}, shotCuts: []int{3, 60, 240}}
	if err := q.db.Model(&creativestudio.StageModel{}).Where("stage = ?", "video_generate").Updates(map[string]any{"model": creativestudio.ManagedVideoStandard, "video_protocol": protocol.Sub2APIVideoProtocol}).Error; err != nil {
		t.Fatal(err)
	}
	quote, _, err := budget.Quote(ctx, owner, "ad-reference", json.RawMessage(replicaQuoteExample))
	if err != nil {
		t.Fatal(err)
	}
	job, err := budget.Confirm(ctx, owner, quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	media := &replicaTestMedia{hitTimelineFake: &hitTimelineFake{longComposeFake: &longComposeFake{}}}
	exec := &Executor{Queue: q, Budget: budget, Models: replicaTestModels{}, Assets: budget.assets, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider, Composer: media, EditPlanner: budget.EditPlanner, EditReviewer: media}
	return &Worker{Executor: exec}, job, quote, media
}

func TestRecoverInterruptedReplicaRetakeUsesSettledReceipts(t *testing.T) {
	ctx := context.Background()
	const owner = "user-a"
	provider := &testProvider{responses: map[string]string{"general_text": "按图换包装"}}
	worker, job, quote, media := replicaRecoveryFixture(t, provider)
	q, budget := worker.Executor.Queue, worker.Executor.Budget
	media.failVideo = true
	run := func(status string) {
		t.Helper()
		if err := worker.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		actual, err := q.Get(ctx, owner, job.ID)
		if err != nil || actual.Status != status {
			t.Fatalf("job status want %q got %+v err=%v", status, actual, err)
		}
	}
	run("failed")
	current := func() Step {
		t.Helper()
		var step Step
		if err := q.db.Where("job_id=? AND name=?", job.ID, "replica-video-02").Take(&step).Error; err != nil {
			t.Fatal(err)
		}
		return step
	}
	redo := func(step Step) {
		t.Helper()
		cost := int64(20)
		if _, err := budget.resume(ctx, owner, job.ID, nil, &replicaRevision{Step: step.Name, Expected: step.ResourceID, MaxCredits: &cost}); err != nil {
			t.Fatal(err)
		}
	}
	old := current()
	redo(old)
	run("failed")
	second := current()
	if second.ResourceID == old.ResourceID || second.ExternalID == old.ExternalID {
		t.Fatal("second take reused the first provider key")
	}
	redo(second)
	media.failVideo = false
	provider.awaitFail = errors.New("interrupted")
	run("needs_attention")
	pending := current()
	if pending.Status != "submitted" || pending.ExternalID == old.ExternalID || pending.ExternalID == second.ExternalID {
		t.Fatal("third take not journaled separately")
	}
	before := balance(t, q)
	requests := len(provider.calls)
	// The old video is now archived and the other shots have no line in the
	// retry quote. Neither a refunded take nor an unknown receipt can be reused.
	line := q.db.Model(&BudgetLine{}).Where("quote_id=? AND name=?", quote.ID, old.Name)
	if err := line.UpdateColumn("status", "refunded").Error; err != nil {
		t.Fatal(err)
	}
	if err := q.RetryKnownResults(ctx, owner, job.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("uncommitted archive accepted: %v", err)
	}
	if err := line.UpdateColumn("status", "committed").Error; err != nil {
		t.Fatal(err)
	}
	archived := q.db.Model(&Step{}).Where("job_id=? AND resource_id=?", job.ID, old.ResourceID)
	if err := archived.UpdateColumn("external_id", second.ExternalID).Error; err != nil {
		t.Fatal(err)
	}
	if err := q.RetryKnownResults(ctx, owner, job.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("another take's receipt accepted for the same stage: %v", err)
	}
	if err := archived.UpdateColumn("external_id", old.ExternalID).Error; err != nil {
		t.Fatal(err)
	}
	event := q.db.Model(&Event{}).Where("job_id=? AND stage=?", job.ID, "replica-image-02")
	if err := event.UpdateColumn("status", "unknown").Error; err != nil {
		t.Fatal(err)
	}
	if err := q.RetryKnownResults(ctx, owner, job.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("missing submission receipt accepted: %v", err)
	}
	if err := event.UpdateColumn("status", "submitted").Error; err != nil {
		t.Fatal(err)
	}
	if err := q.RetryKnownResults(ctx, owner, job.ID); err != nil {
		t.Fatal(err)
	}
	provider.awaitFail = nil
	run("completed")
	if len(provider.calls) != requests || balance(t, q) != before || media.timelineCalls != 1 {
		t.Fatal("recovery resubmitted work, recharged or skipped composition")
	}
	ready := current()
	if ready.Status != "ready" || ready.ExternalID != pending.ExternalID || ready.ResourceID == old.ResourceID || ready.ResourceID == second.ResourceID || media.timelineClips[1].ResourceID != ready.ResourceID {
		t.Fatal("recovered video did not reach the active timeline")
	}
	assets, err := budget.replicaAssets(ctx, job, replicaShotsFromInput(job.Input))
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range assets {
		if a.Step == old.Name && a.Resource == ready.ResourceID && len(a.Versions) == 2 && a.Versions[0] == second.ResourceID && a.Versions[1] == old.ResourceID {
			return
		}
	}
	t.Fatal("active and prior takes out of sync")
}

type replicaBatchProvider struct {
	*testProvider
	recovering bool
	polls      []string
}

func (p *replicaBatchProvider) Await(ctx context.Context, r StageRequest, id string) (string, error) {
	if r.Model.Stage == "video_generate" {
		if !p.recovering {
			return "", ErrSubmissionUncertain
		}
		p.mu.Lock()
		p.polls = append(p.polls, id)
		first := len(p.polls) == 1
		p.mu.Unlock()
		if first {
			return "", &upstreamFailure{code: "expired"}
		}
	}
	return p.testProvider.Await(ctx, r, id)
}

func TestReplicaRecoveryDrainsSiblingsAfterUncertainResult(t *testing.T) {
	ctx := context.Background()
	provider := &replicaBatchProvider{testProvider: &testProvider{responses: map[string]string{"general_text": "按图换包装"}}}
	worker, job, quote, media := replicaRecoveryFixture(t, provider)
	q := worker.Executor.Queue
	run := func(status string) {
		t.Helper()
		if err := worker.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		result, err := q.Get(ctx, job.Owner, job.ID)
		if err != nil || result.Status != status {
			t.Fatalf("expected %s got %+v err=%v", status, result, err)
		}
	}
	check := func(name, status, lineStatus string) Step {
		t.Helper()
		var step Step
		var line BudgetLine
		if err := q.db.Where("job_id=? AND owner=? AND name=?", job.ID, job.Owner, name).Take(&step).Error; err != nil {
			t.Fatal(err)
		}
		if err := q.db.Where("quote_id=? AND name=?", quote.ID, name).Take(&line).Error; err != nil {
			t.Fatal(err)
		}
		if step.Status != status || line.Status != lineStatus || !strings.HasPrefix(step.ExternalID, "remote-"+name+"-") {
			t.Fatalf("%s step=%s line=%s", name, step.Status, line.Status)
		}
		return step
	}
	run("needs_attention")
	first := check("replica-video-02", "submitted", "inflight")
	second := check("replica-video-03", "submitted", "inflight")
	requests, before := len(provider.calls), balance(t, q)
	provider.recovering = true
	recoverBatch := func(status string) {
		t.Helper()
		if err := q.RetryKnownResults(ctx, job.Owner, job.ID); err != nil {
			t.Fatal(err)
		}
		run(status)
		if len(provider.calls) != requests || before != balance(t, q) {
			t.Fatal("recovery resubmitted or recharged")
		}
	}
	recoverBatch("needs_attention")
	check(first.Name, "submitted", "inflight")
	saved := check(second.Name, "ready", "committed")
	if len(provider.polls) != 2 || provider.polls[0] != first.ExternalID || provider.polls[1] != second.ExternalID || saved.ResourceID == "" || media.timelineCalls != 0 {
		t.Fatalf("sibling not retrieved independently: polls=%v resource=%q merges=%d", provider.polls, saved.ResourceID, media.timelineCalls)
	}
	// A mismatched version must never be polled or silently replaced.
	setVersion := func(version int64) {
		t.Helper()
		if err := q.db.Model(&Step{}).Where("job_id=? AND name=?", job.ID, first.Name).UpdateColumn("model_version", version).Error; err != nil {
			t.Fatal(err)
		}
	}
	setVersion(first.ModelVersion + 1)
	recoverBatch("needs_attention")
	if len(provider.polls) != 2 {
		t.Fatal("polled an incompatible version")
	}
	setVersion(first.ModelVersion)
	recoverBatch("completed")
	if len(provider.polls) != 3 || provider.polls[2] != first.ExternalID || media.timelineCalls != 1 || media.timelineClips[2].ResourceID != saved.ResourceID {
		t.Fatal("follow-up did not reuse completed sibling")
	}
}
