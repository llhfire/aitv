package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestLeaseRenewalRequiresCurrentUnexpiredOwnerAndToken(t *testing.T) {
	q := fixture(t)
	ctx := context.Background()
	created, err := q.Enqueue(ctx, "user-a", "ad-skit", "lease-test", json.RawMessage(`{"plan":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	job, err := q.Claim(ctx, time.Minute)
	if err != nil || job == nil || job.ID != created.ID {
		t.Fatalf("claim %v", err)
	}
	old := *job.LeaseUntil
	if err = q.renewLease(ctx, "user-a", job.ID, job.LeaseToken, 30*time.Minute); err != nil {
		t.Fatal(err)
	}
	current, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || current.LeaseUntil == nil || !current.LeaseUntil.After(old) || !current.UpdatedAt.Equal(job.UpdatedAt) {
		t.Fatal("lease did not extend without changing activity time")
	}
	for _, arg := range []struct{ owner, token string }{{"user-b", job.LeaseToken}, {"user-a", "other-token"}} {
		if err = q.renewLease(ctx, arg.owner, job.ID, arg.token, time.Minute); !errors.Is(err, ErrConflict) {
			t.Fatalf("wrong claim renewed: %v", err)
		}
	}
	if err = q.db.Model(&Job{}).Where("id = ?", job.ID).UpdateColumn("lease_until", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	if err = q.renewLease(ctx, "user-a", job.ID, job.LeaseToken, time.Minute); !errors.Is(err, ErrConflict) {
		t.Fatal("expired lease revived")
	}
	if n, e := q.RecoverExpired(ctx); e != nil || n != 1 {
		t.Fatalf("recovery %d %v", n, e)
	}
	if err = q.renewLease(ctx, "user-a", job.ID, job.LeaseToken, time.Minute); !errors.Is(err, ErrConflict) {
		t.Fatal("recovered job renewed")
	}
	current, err = q.Get(ctx, "user-a", job.ID)
	if err != nil || current.Status != "needs_attention" {
		t.Fatal("expired job was resubmitted")
	}
}

type blockingLeaseProvider struct {
	started chan struct{}
	calls   atomic.Int32
}

func (*blockingLeaseProvider) Supports(string) bool { return true }
func (p *blockingLeaseProvider) Submit(ctx context.Context, _ StageRequest) (string, error) {
	p.calls.Add(1)
	close(p.started)
	<-ctx.Done()
	return "", ctx.Err()
}
func (*blockingLeaseProvider) Await(context.Context, StageRequest, string) (string, error) {
	return "", ErrSubmissionUncertain
}

func TestWorkerCancelsProviderAfterLeaseIsTaken(t *testing.T) {
	e, job, _, _ := setupExecutor(t, "ad-skit", `{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`)
	if err := e.Queue.db.Model(&Job{}).Where("id = ?", job.ID).Updates(map[string]any{"status": "queued", "lease_token": "", "lease_until": nil}).Error; err != nil {
		t.Fatal(err)
	}
	provider := &blockingLeaseProvider{started: make(chan struct{})}
	e.Provider = provider
	w := &Worker{Executor: e, allowUnquotedForTests: true, renewIntervalForTests: 10 * time.Millisecond}
	done := make(chan error, 1)
	go func() { done <- w.RunOnce(context.Background()) }()
	select {
	case <-provider.started:
	case <-time.After(2 * time.Second):
		t.Fatal("provider did not start")
	}
	if err := e.Queue.db.Model(&Job{}).Where("id = ?", job.ID).UpdateColumn("lease_token", "replacement-token").Error; err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("lost ownership must stop the worker")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("provider was not canceled")
	}
	current, err := e.Queue.Get(context.Background(), job.Owner, job.ID)
	if err != nil || current.Status != "running" || current.LeaseToken != "replacement-token" || provider.calls.Load() != 1 {
		t.Fatal("stale worker changed new claim or retried the provider")
	}
}

func TestKeepLeaseCancelsInFlightOnOwnershipLossAndStopsOnCancel(t *testing.T) {
	q := fixture(t)
	ctx := context.Background()
	if _, err := q.Enqueue(ctx, "user-a", "ad-skit", "keep-test", json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	job, err := q.Claim(ctx, time.Minute)
	if err != nil || job == nil {
		t.Fatal(err)
	}
	child, cancel := context.WithCancelCause(ctx)
	done := keepLease(child, cancel, q, job, time.Minute, 10*time.Millisecond)
	// A different lease token models concurrent recovery/takeover. The old
	// provider must receive cancellation and must not change the new claim.
	if err = q.db.Model(&Job{}).Where("id = ?", job.ID).UpdateColumn("lease_token", "replacement-token").Error; err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("lost lease did not stop")
	}
	if !errors.Is(context.Cause(child), ErrConflict) {
		t.Fatalf("unexpected cancel cause: %v", context.Cause(child))
	}
	if err = q.renewLease(ctx, job.Owner, job.ID, job.LeaseToken, time.Minute); !errors.Is(err, ErrConflict) {
		t.Fatal("stale claim modified new owner")
	}
	updated, err := q.Get(ctx, job.Owner, job.ID)
	if err != nil || updated.LeaseToken != "replacement-token" || updated.Status != "running" {
		t.Fatal("new claim modified")
	}
	other, stop := context.WithCancelCause(ctx)
	done = keepLease(other, stop, q, updated, time.Minute, time.Hour)
	stop(context.Canceled)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancel leaked renewal goroutine")
	}
}

func TestKeepLeaseExtendsWhileWorkIsRunning(t *testing.T) {
	q := fixture(t)
	ctx := context.Background()
	if _, err := q.Enqueue(ctx, "user-a", "ad-skit", "live-test", json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	job, err := q.Claim(ctx, time.Second)
	if err != nil || job == nil {
		t.Fatal(err)
	}
	child, cancel := context.WithCancelCause(ctx)
	done := keepLease(child, cancel, q, job, time.Minute, 10*time.Millisecond)
	defer func() { cancel(context.Canceled); <-done }()
	deadline := time.After(time.Second)
	for {
		current, err := q.Get(ctx, job.Owner, job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.LeaseUntil != nil && current.LeaseUntil.After(job.LeaseUntil.Add(30*time.Second)) {
			return
		}
		select {
		case <-deadline:
			t.Fatal("running work did not receive lease renewal")
		case <-time.After(10 * time.Millisecond):
		}
	}
}
