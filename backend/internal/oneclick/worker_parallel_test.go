package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

type parallelJobProvider struct {
	testProvider
	started chan string
	release chan struct{}
}

func (p *parallelJobProvider) Await(ctx context.Context, req StageRequest, id string) (string, error) {
	if req.Model.Stage == "image_generate" {
		select {
		case p.started <- req.JobID:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		select {
		case <-p.release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return p.testProvider.Await(ctx, req, id)
}

func TestWorkerRunsTwoQuotedJobsWithoutDuplicatingCharges(t *testing.T) {
	t.Setenv("CREATIVE_MAX_ACTIVE_ONECLICK_JOBS", "3")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	budget, q := budgetFixture(t, 100)
	jobs := map[string]bool{}
	for range 3 {
		quote, _, err := budget.Quote(ctx, "user-a", "ad-skit", json.RawMessage(`{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`))
		if err != nil {
			t.Fatal(err)
		}
		job, err := budget.Confirm(ctx, "user-a", quote.ID)
		if err != nil {
			t.Fatal(err)
		}
		jobs[job.ID] = false
	}
	p := &parallelJobProvider{started: make(chan string, 3), release: make(chan struct{})}
	w := &Worker{Executor: &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: testAssets{}, Credits: &testCredits{}, Prices: testPrices{}, Provider: p}}
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("shutdown: %v", err)
		}
	}()
	wait := func() {
		t.Helper()
		select {
		case id := <-p.started:
			if started, ok := jobs[id]; !ok || started {
				t.Fatalf("unexpected repeat or unknown job %s", id)
			}
			jobs[id] = true
		case <-ctx.Done():
			t.Fatal("timed out waiting for parallel provider")
		}
	}
	wait()
	wait()
	for id, started := range jobs {
		job, err := q.Get(ctx, "user-a", id)
		if err != nil || (started && job.Status != "running") || (!started && job.Status != "queued") {
			t.Fatalf("unexpected slot state %+v %v", job, err)
		}
	}
	p.release <- struct{}{}
	wait()
	close(p.release)
	for id := range jobs {
		for {
			job, err := q.Get(ctx, "user-a", id)
			if err != nil {
				t.Fatal(err)
			}
			if job.Status == "completed" {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.calls) != 6 || balance(t, q) != 40 {
		t.Fatalf("calls=%d balance=%d", len(p.calls), balance(t, q))
	}
}

// Single-step adapter for isolated job tests.
func (w *Worker) RunOnce(ctx context.Context) error {
	if w == nil || w.Executor == nil || w.Executor.Queue == nil || (!w.allowUnquotedForTests && w.Executor.Budget == nil) {
		return ErrInvalid
	}
	job, err := w.claim(ctx)
	if err != nil || job == nil {
		return err
	}
	return w.runJob(ctx, job)
}
