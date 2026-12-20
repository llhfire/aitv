package oneclick

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestConfirmEnforcesPerOwnerActiveJobLimit(t *testing.T) {
	ctx := context.Background()
	budget, q := budgetFixture(t, 100)
	t.Setenv("CREATIVE_MAX_ACTIVE_ONECLICK_JOBS", "2")
	input := json.RawMessage(`{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`)
	quotes := make([]*BudgetQuote, 0, 3)
	jobs := make([]*Job, 0, 2)
	for i := 0; i < 2; i++ {
		quote, _, err := budget.Quote(ctx, "user-a", "ad-skit", input)
		if err != nil {
			t.Fatal(err)
		}
		job, err := budget.Confirm(ctx, "user-a", quote.ID)
		if err != nil {
			t.Fatal(err)
		}
		quotes = append(quotes, quote)
		jobs = append(jobs, job)
	}
	if got := balance(t, q); got != 60 {
		t.Fatalf("balance after two confirmations = %d want 60", got)
	}
	third, _, err := budget.Quote(ctx, "user-a", "ad-skit", input)
	if err != nil {
		t.Fatal(err)
	}
	quotes = append(quotes, third)
	if _, err = budget.Confirm(ctx, "user-a", third.ID); !errors.Is(err, ErrTooManyActive) {
		t.Fatalf("third confirmation error = %v want ErrTooManyActive", err)
	}
	if got := balance(t, q); got != 60 {
		t.Fatalf("rejected confirmation changed balance to %d", got)
	}
	var count int64
	if err = q.db.Model(&Job{}).Where("owner = ?", "user-a").Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("job count = %d err = %v", count, err)
	}
	// Replaying an already confirmed quote stays idempotent even at the limit.
	replayed, err := budget.Confirm(ctx, "user-a", quotes[0].ID)
	if err != nil || replayed.ID != jobs[0].ID || balance(t, q) != 60 {
		t.Fatalf("replay at limit = %v err = %v", replayed, err)
	}
	if err = q.db.Model(&Job{}).Where("id = ?", jobs[0].ID).Update("status", "completed").Error; err != nil {
		t.Fatal(err)
	}
	if _, err = budget.Confirm(ctx, "user-a", third.ID); err != nil {
		t.Fatalf("confirmation after slot freed: %v", err)
	}
	if got := balance(t, q); got != 40 {
		t.Fatalf("balance after slot freed = %d want 40", got)
	}
}

func TestResumeEnforcesActiveJobLimitWithoutDebiting(t *testing.T) {
	ctx := context.Background()
	budget, q := newLongBudgetFixture(t, 100, 0)
	t.Setenv("CREATIVE_MAX_ACTIVE_ONECLICK_JOBS", "1")
	input := json.RawMessage(`{"referenceMode":"reference","referenceVideos":["video"],"productNote":"借用运镜","duration":31,"ratio":"9:16"}`)
	quote, _, err := budget.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil {
		t.Fatal(err)
	}
	active, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	failed, err := q.Enqueue(ctx, "user-a", "ad-reference", "failed-for-resume", input)
	if err != nil {
		t.Fatal(err)
	}
	if err = q.db.Model(&Job{}).Where("id = ?", failed.ID).Updates(map[string]any{"status": "failed", "error": "segment unavailable"}).Error; err != nil {
		t.Fatal(err)
	}
	before := balance(t, q)
	if _, err = budget.Resume(ctx, "user-a", failed.ID, nil); !errors.Is(err, ErrTooManyActive) {
		t.Fatalf("resume error = %v want ErrTooManyActive", err)
	}
	if got := balance(t, q); got != before {
		t.Fatalf("rejected resume changed balance from %d to %d", before, got)
	}
	if err = q.db.Model(&Job{}).Where("id = ?", active.ID).Update("status", "completed").Error; err != nil {
		t.Fatal(err)
	}
	resumed, err := budget.Resume(ctx, "user-a", failed.ID, nil)
	if err != nil || resumed.Status != "queued" {
		t.Fatalf("resume after slot freed = %v err = %v", resumed, err)
	}
	if got := balance(t, q); got != before-40 {
		t.Fatalf("resumed reserve balance = %d want %d", got, before-40)
	}
}

func TestHTTPActiveJobLimitReturnsTooManyRequests(t *testing.T) {
	_, q := budgetFixture(t, 100)
	t.Setenv("CREATIVE_MAX_ACTIVE_ONECLICK_JOBS", "1")
	origin := "http://localhost:8896"
	auth := func(r *http.Request) (string, error) { return r.Header.Get("X-Test-Owner"), nil }
	available := func(context.Context, string) error { return nil }
	quoteCheck := func(context.Context, string, string) error { return nil }
	handler, err := HTTPHandler(q, auth, testAssets{}, origin, nil, available, quoteCheck)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+path, bytes.NewBufferString(body))
		r.Header.Set("X-Test-Owner", "user-a")
		r.Header.Set("X-Creative-Workspace-Id", "user-a")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	payload := `{"kind":"ad-skit","input":{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}}`
	quoteIDs := make([]string, 0, 2)
	for i := 0; i < 2; i++ {
		w := request("POST", "/api/oneclick/jobs/quotes", payload)
		if w.Code != 200 {
			t.Fatalf("quote %d failed: %d %s", i, w.Code, w.Body.String())
		}
		var result struct {
			Quote BudgetQuote `json:"quote"`
		}
		if err = json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		quoteIDs = append(quoteIDs, result.Quote.ID)
	}
	if w := request("POST", "/api/oneclick/jobs/quotes/"+quoteIDs[0]+"/confirm", ""); w.Code != http.StatusAccepted {
		t.Fatalf("first confirm = %d %s", w.Code, w.Body.String())
	}
	if w := request("POST", "/api/oneclick/jobs/quotes/"+quoteIDs[1]+"/confirm", ""); w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "30" || !strings.Contains(w.Body.String(), "任务过多") {
		t.Fatalf("over-limit confirm = %d retry=%q body=%s", w.Code, w.Header().Get("Retry-After"), w.Body.String())
	}
	if got := balance(t, q); got != 80 {
		t.Fatalf("balance = %d want 80", got)
	}
}

func TestHTTPResumeReturnsTooManyRequestsAtActiveLimit(t *testing.T) {
	ctx := context.Background()
	budget, q := newLongBudgetFixture(t, 100, 0)
	t.Setenv("CREATIVE_MAX_ACTIVE_ONECLICK_JOBS", "1")
	input := json.RawMessage(`{"referenceMode":"reference","referenceVideos":["video"],"productNote":"借用运镜","duration":31,"ratio":"9:16"}`)
	quote, _, err := budget.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = budget.Confirm(ctx, "user-a", quote.ID); err != nil {
		t.Fatal(err)
	}
	failed, err := q.Enqueue(ctx, "user-a", "ad-reference", "failed-http-resume", input)
	if err != nil {
		t.Fatal(err)
	}
	if err = q.db.Model(&Job{}).Where("id = ?", failed.ID).Updates(map[string]any{"status": "failed", "error": "segment unavailable"}).Error; err != nil {
		t.Fatal(err)
	}
	origin := "http://localhost:8896"
	auth := func(r *http.Request) (string, error) { return r.Header.Get("X-Test-Owner"), nil }
	available := func(context.Context, string) error { return nil }
	quoteCheck := func(context.Context, string, string) error { return nil }
	handler, err := HTTPHandler(q, auth, durationAssets{testAssets: testAssets{}, duration: 0}, origin, nil, available, quoteCheck)
	if err != nil {
		t.Fatal(err)
	}
	before := balance(t, q)
	r := httptest.NewRequest("POST", origin+"/api/oneclick/jobs/"+failed.ID+"/resume", nil)
	r.Header.Set("X-Test-Owner", "user-a")
	r.Header.Set("X-Creative-Workspace-Id", "user-a")
	r.Header.Set("Origin", origin)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "30" || !strings.Contains(w.Body.String(), "任务过多") {
		t.Fatalf("over-limit resume = %d retry=%q body=%s", w.Code, w.Header().Get("Retry-After"), w.Body.String())
	}
	if got := balance(t, q); got != before {
		t.Fatalf("rejected resume changed balance from %d to %d", before, got)
	}
}
