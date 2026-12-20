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
	"time"
)

func TestHTTPFailsClosedAndEnforcesOwnerOriginAndAssets(t *testing.T) {
	_, q := budgetFixture(t, 100)
	origin := "http://localhost:8896"
	auth := func(r *http.Request) (string, error) {
		owner := r.Header.Get("X-Test-Owner")
		if owner == "" {
			return "", errors.New("missing")
		}
		return owner, nil
	}
	unavailable, err := HTTPHandler(q, auth, testAssets{}, origin, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	available, err := HTTPHandler(q, auth, testAssets{}, origin, nil, func(context.Context, string) error { return nil }, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	req := func(h http.Handler, method, path, owner, binding, requestOrigin, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+path, bytes.NewBufferString(body))
		r.Header.Set("X-Test-Owner", owner)
		r.Header.Set("X-Creative-Workspace-Id", binding)
		if requestOrigin != "" {
			r.Header.Set("Origin", requestOrigin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	payload := `{"kind":"ad-skit","input":{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}}`
	caps := req(unavailable, "GET", "/api/oneclick/jobs/capabilities", "user-a", "user-a", "", "")
	if caps.Code != 200 || !strings.Contains(caps.Body.String(), `"ad-skit":false`) {
		t.Fatal("unavailable capability misrepresented")
	}
	if w := req(unavailable, "POST", "/api/oneclick/jobs", "user-a", "user-a", origin, payload); w.Code != 503 {
		t.Fatalf("unavailable accepted %d", w.Code)
	}
	if w := req(available, "POST", "/api/oneclick/jobs/quotes", "user-a", "user-a", "http://evil.test", payload); w.Code != 403 {
		t.Fatal("csrf accepted")
	}
	if w := req(available, "POST", "/api/oneclick/jobs/quotes", "user-a", "user-b", origin, payload); w.Code != 409 {
		t.Fatal("stale tab accepted")
	}
	bad := `{"kind":"ad-skit","input":{"productRefs":["foreign-media"]}}`
	if w := req(available, "POST", "/api/oneclick/jobs/quotes", "user-a", "user-a", origin, bad); w.Code != 400 {
		t.Fatal("foreign media accepted")
	}
	if w := req(available, "POST", "/api/oneclick/jobs", "user-a", "user-a", origin, payload); w.Code != 409 {
		t.Fatal("direct submission bypassed quotation")
	}
	good := req(available, "POST", "/api/oneclick/jobs/quotes", "user-a", "user-a", origin, payload)
	if good.Code != 200 || balance(t, q) != 100 {
		t.Fatalf("valid rejected %d %s", good.Code, good.Body)
	}
	var result struct {
		Quote        BudgetQuote     `json:"quote"`
		EditSegments json.RawMessage `json:"editSegments"`
	}
	if err = json.Unmarshal(good.Body.Bytes(), &result); err != nil || result.Quote.Total != 20 {
		t.Fatal("quote missing", err)
	}
	if result.EditSegments != nil {
		t.Fatal("unexpected edit segments on non-edit quote")
	}
	quotePath := "/api/oneclick/jobs/quotes/" + result.Quote.ID
	if w := req(available, "GET", quotePath, "user-b", "user-b", "", ""); w.Code != 404 {
		t.Fatal("foreign quotation accessible")
	}
	if w := req(available, "POST", quotePath+"/confirm", "user-b", "user-b", origin, ""); w.Code != 404 {
		t.Fatal("foreign quotation confirmed")
	}
	if w := req(available, "POST", quotePath+"/confirm", "user-a", "user-a", "http://evil.test", ""); w.Code != 403 {
		t.Fatal("cross origin confirmation accepted")
	}
	for i := 0; i < 2; i++ {
		if w := req(available, "POST", quotePath+"/confirm", "user-a", "user-a", origin, ""); w.Code != 202 || balance(t, q) != 80 {
			t.Fatalf("confirmation/retry failed %d %s", w.Code, w.Body)
		}
	}
	if w := req(unavailable, "POST", quotePath+"/confirm", "user-a", "user-a", origin, ""); w.Code != 202 || balance(t, q) != 80 {
		t.Fatal("confirmed task must be retrievable when worker is unavailable")
	}
	var job Job
	if err = q.db.Take(&job).Error; err != nil {
		t.Fatal(err)
	}
	if w := req(available, "GET", "/api/oneclick/jobs/"+job.ID, "user-b", "user-b", "", ""); w.Code != 404 {
		t.Fatal("foreign job accessible")
	}
	if w := req(available, "GET", "/api/oneclick/jobs/"+job.ID+"/history", "user-b", "user-b", "", ""); w.Code != 404 {
		t.Fatal("foreign history accessible")
	}
	if err = q.db.AutoMigrate(&Step{}); err != nil {
		t.Fatal(err)
	}
	if err = q.db.Create(&Step{JobID: job.ID, Owner: "user-a", Name: "video", Status: "submitted", TextOutput: "fixture-private-text", ExternalID: "fixture-upstream-id"}).Error; err != nil {
		t.Fatal(err)
	}
	if err = q.db.Create(&Event{ID: "event-private", JobID: job.ID, Owner: "user-a", Stage: "video", Status: "submitted", ExternalID: "fixture-upstream-id"}).Error; err != nil {
		t.Fatal(err)
	}
	if w := req(available, "GET", "/api/oneclick/jobs/"+job.ID+"/history", "user-a", "user-a", "", ""); w.Code != 200 || strings.Contains(w.Body.String(), "fixture-upstream-id") || strings.Contains(w.Body.String(), "fixture-private-text") {
		t.Fatal("private stage information exposed")
	}
	if _, err = HTTPHandler(q, auth, testAssets{}, "http://evil.test", nil, nil); err == nil {
		t.Fatal("public plaintext origin allowed")
	}
	if _, err = HTTPHandler(q, auth, testAssets{}, "http://studio.localhost:8898", nil, nil); err != nil {
		t.Fatal("studio localhost rejected")
	}
	if _, err = HTTPHandler(q, auth, testAssets{}, "http://studio.localhost.evil.test:8898", nil, nil); err == nil {
		t.Fatal("lookalike public origin allowed")
	}
}
func TestWorkerRunsExplicitlyAndDoesNotStartWhenIncomplete(t *testing.T) {
	q := fixture(t)
	w := &Worker{Executor: &Executor{Queue: q}}
	if err := w.Available(context.Background(), "ad-skit"); err == nil {
		t.Fatal("inactive worker available")
	}
	if err := w.Run(context.Background()); err == nil {
		t.Fatal("incomplete worker started")
	}
	e, job, _, _ := setupExecutor(t, "ad-skit", `{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`)
	// setupExecutor claims the job; exercise RunOnce with a fresh queue instead.
	_ = job
	if err := e.Queue.db.Model(&Job{}).Where("id = ?", job.ID).Updates(map[string]any{"status": "queued", "lease_token": "", "lease_until": nil}).Error; err != nil {
		t.Fatal(err)
	}
	w = &Worker{Executor: e, allowUnquotedForTests: true}
	if err := w.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := e.Queue.Get(context.Background(), "user-a", job.ID)
	if err != nil || got.Status != "completed" {
		t.Fatal("worker did not complete mock job")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err = w.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("worker did not stop with context")
	}
}

type onlyVideoProvider struct{ testProvider }

func (*onlyVideoProvider) Supports(stage string) bool { return stage == "video_generate" }
func TestWorkerRefusesIncompleteProvidersEvenForPreexistingQueue(t *testing.T) {
	e, job, _, credits := setupExecutor(t, "ad-skit", `{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`)
	if err := e.Queue.db.Model(&Job{}).Where("id = ?", job.ID).Updates(map[string]any{"status": "queued", "lease_token": "", "lease_until": nil}).Error; err != nil {
		t.Fatal(err)
	}
	provider := &onlyVideoProvider{}
	e.Provider = provider
	w := &Worker{Executor: e, allowUnquotedForTests: true}
	if err := w.RunOnce(context.Background()); err != nil {
		t.Fatal("isolated failure should not stop worker", err)
	}
	after, err := e.Queue.Get(context.Background(), "user-a", job.ID)
	if err != nil || after.Status != "needs_attention" || credits.reserved != 0 || len(provider.calls) != 0 {
		t.Fatal("incomplete provider incurred work")
	}
}

type gatedModels struct{}

func (gatedModels) Resolve(_ context.Context, stage string) (ResolvedModel, error) {
	if stage == "skit_draft" {
		return ResolvedModel{}, errors.New("disabled")
	}
	return ResolvedModel{Stage: stage, Model: "fixture", Version: 1}, nil
}

type brokenPrices struct{ breakDB func() }

func (p brokenPrices) Price(context.Context, string) (int64, error) {
	p.breakDB()
	return 0, errors.New("storage failed")
}
func TestWorkerContinuesAfterIsolatedConfigurationFailure(t *testing.T) {
	q := fixture(t)
	ctx := context.Background()
	first, err := q.Enqueue(ctx, "user-a", "ad-skit", "one", json.RawMessage(`{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`))
	if err != nil {
		t.Fatal(err)
	}
	second, err := q.Enqueue(ctx, "user-a", "marketing-studio", "two", json.RawMessage(`{"videoPrompt":"v","promptOverride":"image"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err = q.db.Model(&Job{}).Where("id = ?", first.ID).Update("created_at", time.Now().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	provider := &testProvider{}
	credits := &testCredits{}
	worker := &Worker{allowUnquotedForTests: true, Executor: &Executor{Queue: q, Models: gatedModels{}, Prices: testPrices{}, Assets: testAssets{}, Credits: credits, Provider: provider}}
	if err = worker.RunOnce(ctx); err != nil {
		t.Fatalf("first error stopped worker: %v", err)
	}
	after, err := q.Get(ctx, "user-a", first.ID)
	if err != nil || after.Status != "needs_attention" {
		t.Fatal("first task not safely recorded")
	}
	if err = worker.RunOnce(ctx); err != nil {
		t.Fatalf("second task failed: %v", err)
	}
	after, err = q.Get(ctx, "user-a", second.ID)
	if err != nil || after.Status != "completed" || len(provider.calls) != 2 {
		t.Fatal("second task did not complete")
	}
}
func TestWorkerPropagatesFailureToPersistAttention(t *testing.T) {
	q := fixture(t)
	ctx := context.Background()
	if _, err := q.Enqueue(ctx, "user-a", "ad-skit", "one", json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	raw, err := q.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	worker := &Worker{allowUnquotedForTests: true, Executor: &Executor{Queue: q, Models: testModels{}, Prices: brokenPrices{breakDB: func() { _ = raw.Close() }}, Assets: testAssets{}, Credits: &testCredits{}, Provider: &testProvider{}}}
	if err = worker.RunOnce(ctx); err == nil {
		t.Fatal("failure to persist attention was swallowed")
	}
}

func TestWorkerProductionGateNeverClaimsQueuedTask(t *testing.T) {
	q := fixture(t)
	ctx := context.Background()
	job, err := q.Enqueue(ctx, "user-a", "ad-skit", "safe-gate", json.RawMessage(`{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`))
	if err != nil {
		t.Fatal(err)
	}
	provider, credits := &testProvider{}, &testCredits{}
	w := &Worker{Executor: &Executor{Queue: q, Models: testModels{}, Assets: testAssets{}, Credits: credits, Prices: testPrices{}, Provider: provider}}
	if !errors.Is(w.RunOnce(ctx), ErrInvalid) || !errors.Is(w.Run(ctx), ErrInvalid) || !errors.Is(w.Available(ctx, "ad-skit"), ErrInvalid) {
		t.Fatal("production gate must remain closed")
	}
	saved, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || saved.Status != "queued" || len(provider.calls) != 0 || credits.reserved != 0 {
		t.Fatal("closed worker claimed or charged task")
	}
}
