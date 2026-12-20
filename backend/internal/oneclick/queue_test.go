package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"infinite-canvas/backend/internal/database"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func fixtureAt(t *testing.T, path string) *Queue {
	t.Helper()
	db, e := database.Open(database.Config{Driver: "sqlite", DSN: path})
	if e != nil {
		t.Fatal(e)
	}
	raw, e := db.DB()
	if e != nil {
		t.Fatal(e)
	}
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { raw.Close() })
	q, e := New(db)
	if e != nil {
		t.Fatal(e)
	}
	return q
}

func fixture(t *testing.T) *Queue {
	t.Helper()
	return fixtureAt(t, filepath.Join(t.TempDir(), "jobs.sqlite"))
}
func TestKindsIdempotencyAndAccountIsolation(t *testing.T) {
	q := fixture(t)
	ctx := context.Background()
	if _, e := q.Enqueue(ctx, "user-a", "ad-skit", "bad-key", json.RawMessage(`{"nested":{"api_key":"bad"}}`)); !errors.Is(e, ErrInvalid) {
		t.Fatal("client credential accepted")
	}
	if _, e := q.Enqueue(ctx, "user-a", "ad-skit", "bad-model", json.RawMessage(`{"nested":[{"model":"override"}]}`)); !errors.Is(e, ErrInvalid) {
		t.Fatal("client model override accepted")
	}
	for _, kind := range []string{"marketing-studio", "drama-studio", "ad-reference", "ad-skit"} {
		one, e := q.Enqueue(ctx, "user-a", kind, kind, json.RawMessage(`{"text":"测试"}`))
		if e != nil {
			t.Fatal(e)
		}
		again, e := q.Enqueue(ctx, "user-a", kind, kind, json.RawMessage(`{"text":"测试"}`))
		if e != nil || again.ID != one.ID {
			t.Fatal("idempotent replay failed")
		}
		if _, e = q.Enqueue(ctx, "user-a", kind, kind, json.RawMessage(`{"text":"other"}`)); !errors.Is(e, ErrConflict) {
			t.Fatal("input conflict accepted")
		}
		if _, e = q.Get(ctx, "user-b", one.ID); !errors.Is(e, ErrNotFound) {
			t.Fatal("cross account read")
		}
	}
	list, _, e := q.ListFiltered(ctx, JobListFilter{Owner: "user-a", Limit: 100})
	if e != nil || len(list) != 4 {
		t.Fatal("wrong count")
	}
	other, _, e := q.ListFiltered(ctx, JobListFilter{Owner: "user-b", Limit: 100})
	if e != nil || len(other) != 0 {
		t.Fatal("foreign tasks visible")
	}
}
func TestWorkerLeasesAndRecovery(t *testing.T) {
	q := fixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	q.now = func() time.Time { return now }
	job, e := q.Enqueue(ctx, "user-a", "ad-skit", "key-a", json.RawMessage(`{"product":"x"}`))
	if e != nil {
		t.Fatal(e)
	}
	claimed, e := q.Claim(ctx, time.Minute)
	if e != nil || claimed == nil {
		t.Fatal("claim failed")
	}
	if e = q.CheckpointExternal(ctx, job.ID, claimed.LeaseToken, "video", "provider-id"); e != nil {
		t.Fatal(e)
	}
	if e = q.CheckpointExternal(ctx, job.ID, claimed.LeaseToken, "video", "provider-id"); e != nil {
		t.Fatal(e)
	}
	history, e := q.History(ctx, "user-a", job.ID)
	if e != nil || len(history) != 1 || history[0].ExternalID != "provider-id" {
		t.Fatal("submission history not idempotent")
	}
	if _, e = q.History(ctx, "user-b", job.ID); !errors.Is(e, ErrNotFound) {
		t.Fatal("foreign history visible")
	}
	if e = q.CheckpointExternal(ctx, job.ID, claimed.LeaseToken, "video", "https://upstream.example/task?key=secret"); !errors.Is(e, ErrInvalid) {
		t.Fatal("sensitive upstream URL accepted")
	}
	if e = q.Complete(ctx, job.ID, "wrong-token", json.RawMessage(`{}`)); !errors.Is(e, ErrConflict) {
		t.Fatal("wrong lease accepted")
	}
	now = now.Add(2 * time.Minute)
	count, e := q.RecoverExpired(ctx)
	if e != nil || count != 1 {
		t.Fatal("expired job not recovered")
	}
	got, e := q.Get(ctx, "user-a", job.ID)
	if e != nil || got.Status != "needs_attention" || got.ExternalID != "provider-id" {
		t.Fatal("uncertain job was not preserved")
	}
	next, e := q.Claim(ctx, time.Minute)
	if e != nil || next != nil {
		t.Fatal("uncertain task resubmitted")
	}
	if e = q.Complete(ctx, job.ID, claimed.LeaseToken, json.RawMessage(`{}`)); !errors.Is(e, ErrConflict) {
		t.Fatal("stale worker completed")
	}
}
func TestConcurrentClaimHasSingleWinner(t *testing.T) {
	q := fixture(t)
	ctx := context.Background()
	if _, e := q.Enqueue(ctx, "user-a", "marketing-studio", "same-key", json.RawMessage(`{}`)); e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	results := make(chan *Job, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); job, _ := q.Claim(ctx, time.Minute); results <- job }()
	}
	wg.Wait()
	close(results)
	count := 0
	for job := range results {
		if job != nil {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("claims: %d", count)
	}
}

func TestFailureHistoryDoesNotExposeUpstreamURL(t *testing.T) {
	q := fixture(t)
	ctx := context.Background()
	job, err := q.Enqueue(ctx, "user-a", "ad-reference", "request-1", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := q.Claim(ctx, time.Minute)
	if err != nil || claimed == nil {
		t.Fatal("claim failed")
	}
	if err = q.Fail(ctx, job.ID, claimed.LeaseToken, "upstream error https://example.test/task?token=private"); err != nil {
		t.Fatal(err)
	}
	history, err := q.History(ctx, "user-a", job.ID)
	if err != nil || len(history) != 1 || history[0].Status != "failed" || strings.Contains(history[0].Message, "private") {
		t.Fatal("unsafe failure history")
	}
}
