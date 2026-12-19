package oneclick

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPWorkerRecoveryAndAccountingTogether(t *testing.T) {
	const origin = "http://localhost:8896"
	ctx := context.Background()
	budget, q := budgetFixture(t, 100)
	provider := &testProvider{awaitFail: errors.New("lost response")}
	exec := &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: testAssets{}, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider}
	worker := &Worker{Executor: exec}
	worker.running.Store(true)
	auth := func(r *http.Request) (string, error) { return r.Header.Get("X-Test-Owner"), nil }
	h, err := HTTPHandler(q, auth, testAssets{}, origin, nil, worker.Available, worker.CheckQuote)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, owner string, body []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+path, bytes.NewReader(body))
		r.Header.Set("X-Test-Owner", owner)
		r.Header.Set("X-Creative-Workspace-Id", owner)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	payload := []byte(`{"kind":"ad-skit","input":{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}}`)
	if r := request("POST", "/api/oneclick/jobs", "user-a", payload); r.Code != http.StatusConflict {
		t.Fatal("direct unquoted submit accepted", r.Code)
	}
	legacy, err := q.Enqueue(ctx, "user-a", "ad-skit", "legacy-job", json.RawMessage(`{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err = q.db.Model(&Job{}).Where("id = ?", legacy.ID).Update("status", "needs_attention").Error; err != nil {
		t.Fatal(err)
	}
	if r := request("POST", "/api/oneclick/jobs/"+legacy.ID+"/recover", "user-a", nil); r.Code != http.StatusConflict {
		t.Fatal("legacy recovery accepted", r.Code)
	}
	offer := request("POST", "/api/oneclick/jobs/quotes", "user-a", payload)
	if offer.Code != http.StatusOK {
		t.Fatal(offer.Code, offer.Body)
	}
	var response struct {
		Quote BudgetQuote `json:"quote"`
	}
	if err = json.Unmarshal(offer.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	path := "/api/oneclick/jobs/quotes/" + response.Quote.ID + "/confirm"
	if r := request("POST", path, "user-b", nil); r.Code != http.StatusNotFound {
		t.Fatal("foreign confirmation", r.Code)
	}
	var job Job
	for i := 0; i < 2; i++ {
		r := request("POST", path, "user-a", nil)
		if r.Code != http.StatusAccepted || balance(t, q) != 80 {
			t.Fatal("confirm", r.Code, r.Body)
		}
		var v struct {
			Job Job `json:"job"`
		}
		if err = json.Unmarshal(r.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		if i > 0 && job.ID != v.Job.ID {
			t.Fatal("duplicate task")
		}
		job = v.Job
	}
	if err = worker.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	status, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || status.Status != "needs_attention" {
		t.Fatal(status, err)
	}
	recovery := "/api/oneclick/jobs/" + job.ID + "/recover"
	if r := request("POST", recovery, "user-b", nil); r.Code != http.StatusNotFound {
		t.Fatal("foreign recovery", r.Code)
	}
	if err = q.db.Model(&Step{}).Where("job_id = ? AND name = ?", job.ID, "product-image").Update("status", "submitting").Error; err != nil {
		t.Fatal(err)
	}
	if r := request("POST", recovery, "user-a", nil); r.Code != http.StatusConflict {
		t.Fatal("unknown submission recovered", r.Code)
	}
	if err = q.db.Model(&Step{}).Where("job_id = ? AND name = ?", job.ID, "product-image").Update("status", "submitted").Error; err != nil {
		t.Fatal(err)
	}
	if r := request("POST", recovery, "user-a", nil); r.Code != http.StatusAccepted {
		t.Fatal("recover", r.Code, r.Body)
	}
	provider.awaitFail = nil
	// Reconstruct the worker against the same durable store, as after restart.
	worker = &Worker{Executor: exec}
	if err = worker.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	status, err = q.Get(ctx, "user-a", job.ID)
	if err != nil || status.Status != "completed" {
		t.Fatal(status, err)
	}
	if len(provider.calls) != 2 || provider.calls[0].Step != "product-image" || provider.calls[1].Step != "video" || balance(t, q) != 80 {
		t.Fatal("duplicate charge or provider submit")
	}
	if r := request("GET", "/api/oneclick/jobs/"+job.ID, "user-b", nil); r.Code != http.StatusNotFound {
		t.Fatal("foreign job readable", r.Code)
	}
}
