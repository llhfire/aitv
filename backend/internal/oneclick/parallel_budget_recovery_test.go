package oneclick

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
)

type interruptedShotProvider struct {
	mu          sync.Mutex
	submits     map[string]int
	awaiting    int
	allAwaiting chan struct{}
}

func (p *interruptedShotProvider) Submit(_ context.Context, r StageRequest) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.submits[r.Step]++
	return "remote-" + r.Step, nil
}
func (p *interruptedShotProvider) Await(ctx context.Context, _ StageRequest, _ string) (string, error) {
	p.mu.Lock()
	p.awaiting++
	if p.awaiting == 3 {
		close(p.allAwaiting)
	}
	p.mu.Unlock()
	<-ctx.Done()
	return "", ctx.Err()
}

func TestParallelBudgetCrashPreservesEverySubmittedShot(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "jobs.sqlite")
	budget, q := budgetFixtureAt(t, 100, path)
	input := json.RawMessage(`{"script":` + dramaFixture("动作") + `,"existing":{"characters":{"hero":"existing-hero"},"scene":"existing-scene"}}`)
	quote, _, err := budget.Quote(ctx, "user-a", "drama-studio", input)
	if err != nil {
		t.Fatal(err)
	}
	confirmed, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil || balance(t, q) != 50 {
		t.Fatal("initial reservation", err)
	}
	job, err := q.ClaimQuoted(ctx, time.Minute)
	if err != nil || job == nil {
		t.Fatal("claim", err)
	}
	provider := &interruptedShotProvider{submits: map[string]int{}, allAwaiting: make(chan struct{})}
	e := &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: testAssets{}, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider, Composer: fourShotComposer{}}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- e.RunClaimed(runCtx, job) }()
	select {
	case <-provider.allAwaiting:
	case <-time.After(5 * time.Second):
		cancel()
		<-done
		t.Fatal("parallel submissions did not reach upstream")
	}
	cancel()
	<-done
	var steps []Step
	if err := q.db.Where("job_id = ? AND owner = ?", job.ID, "user-a").Find(&steps).Error; err != nil {
		t.Fatal(err)
	}
	if len(steps) != 3 {
		t.Fatalf("expected 3 durable checkpoints, got %d", len(steps))
	}
	for _, step := range steps {
		if step.Status != "submitted" || step.ExternalID != "remote-"+step.Name {
			t.Fatalf("lost checkpoint: %+v", step)
		}
	}
	oldDB, err := q.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := oldDB.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := database.Open(database.Config{Driver: "sqlite", DSN: path})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := reopened.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	q, err = New(reopened)
	if err != nil {
		t.Fatal(err)
	}
	q.now = func() time.Time { return job.LeaseUntil.Add(time.Second) }
	if n, err := q.RecoverExpired(ctx); err != nil || n != 1 {
		t.Fatal("expired recovery", n, err)
	}
	restarted, err := newBudgetService(q, testAssets{})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := restarted.ReconcileFinalized(ctx, 100); err != nil || n != 0 {
		t.Fatal("uncertain budget released", n, err)
	}
	again, err := restarted.Confirm(ctx, "user-a", quote.ID)
	if err != nil || again.ID != confirmed.ID || balance(t, q) != 50 {
		t.Fatal("repeat confirmation debited or duplicated", err)
	}
	if next, err := q.ClaimQuoted(ctx, time.Minute); err != nil || next != nil {
		t.Fatal("uncertain shots resubmitted", err)
	}
	var debits int64
	if err := q.db.Model(&creativestudio.Ledger{}).Where("account_id = ? AND reason = ?", "user-a", "generation_budget").Count(&debits).Error; err != nil || debits != 1 {
		t.Fatal("debit count", debits, err)
	}
	var lines []BudgetLine
	if err := q.db.Where("quote_id = ? AND status = ?", quote.ID, "inflight").Find(&lines).Error; err != nil || len(lines) != 3 {
		t.Fatal("missing in-flight reservations", len(lines), err)
	}
	if len(provider.submits) != 3 {
		t.Fatal("unexpected submissions", provider.submits)
	}
	for _, n := range provider.submits {
		if n != 1 {
			t.Fatal("duplicate upstream submission")
		}
	}
}
