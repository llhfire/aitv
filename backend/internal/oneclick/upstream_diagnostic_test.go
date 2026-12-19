package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSeedanceFailedStatusExposesOnlySafeCode(t *testing.T) {
	for _, tc := range []struct{ code, expected string }{
		{"chat_stream_incomplete", "chat_stream_incomplete"},
		{"https://private.example/?token=secret", ""},
		{"invalid_secret_key", ""},
		{strings.Repeat("x", 65), ""},
	} {
		client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			body, _ := json.Marshal(map[string]any{"status": "failed", "error": map[string]any{"code": tc.code, "message": "https://secret.example/?secret=hidden"}})
			return seedanceResponse(r, 200, string(body)), nil
		})}
		s := &Seedance{assets: &editAssets{}, modelHTTP: client, validate: func(context.Context, string) error { return nil }}
		r := StageRequest{Model: ResolvedModel{Stage: "video_generate", Model: "model", Version: 1, Endpoint: "https://provider.example/api/v3", Secret: "fixture"}}
		_, err := s.Await(context.Background(), r, "remote-1")
		var failure *upstreamFailure
		if !errors.As(err, &failure) || !errors.Is(err, ErrSubmissionUncertain) || failure.code != tc.expected || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unsafe or missing code: %q %v", tc.code, err)
		}
	}
}

func TestSynchronousEditUncertainDetailReachesJobWithoutRefund(t *testing.T) {
	ctx := context.Background()
	input := `{"referenceVideo":"video","referenceMode":"edit","productNote":"替换杯子"}`
	e, job, provider, credits := setupExecutor(t, "ad-reference", input)
	provider.fail = &submissionUncertainError{detail: "上游请求超时"}
	if err := e.RunClaimed(ctx, job); !errors.Is(err, ErrSubmissionUncertain) {
		t.Fatalf("classification = %v", err)
	}
	saved, err := e.Queue.Get(ctx, "user-a", job.ID)
	if err != nil || saved.Status != "needs_attention" || saved.Error != "结果待核对（上游请求超时），请勿重复提交" {
		t.Fatalf("job = %+v err=%v", saved, err)
	}
	if credits.reserved != 1 || credits.refunded != 0 || credits.committed != 0 {
		t.Fatalf("credits changed: %+v", credits)
	}
	var step Step
	if err := e.Queue.db.Where("job_id = ? AND name = ?", job.ID, "reference-edit").Take(&step).Error; err != nil || step.Status != "submitting" || step.ExternalID != "" {
		t.Fatalf("step = %+v err=%v", step, err)
	}
}

func TestSynchronousEditUpstreamFailureRecordsSafeCodeWithoutExternalID(t *testing.T) {
	ctx := context.Background()
	input := `{"referenceVideo":"video","referenceMode":"edit","productNote":"替换杯子"}`
	e, job, provider, credits := setupExecutor(t, "ad-reference", input)
	provider.fail = &upstreamFailure{code: "completed_without_media", sync: true}
	if err := e.RunClaimed(ctx, job); !errors.Is(err, ErrSubmissionUncertain) {
		t.Fatalf("classification = %v", err)
	}
	saved, err := e.Queue.Get(ctx, "user-a", job.ID)
	if err != nil || saved.Status != "needs_attention" || !strings.Contains(saved.Error, "上游任务返回失败") || !strings.Contains(saved.Error, "completed_without_media") {
		t.Fatalf("job = %+v err=%v", saved, err)
	}
	if credits.reserved != 1 || credits.refunded != 0 || credits.committed != 0 {
		t.Fatalf("credits changed: %+v", credits)
	}
	events, err := e.Queue.History(ctx, "user-a", job.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range events {
		if event.Status == "upstream_failed" && strings.Contains(event.Message, "completed_without_media") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing sync upstream failure history: %+v", events)
	}
}

func TestDiagnosticRetainsBudgetAndRepeatedRecoveryDoesNotResubmit(t *testing.T) {
	ctx := context.Background()
	budget, q := budgetFixture(t, 100)
	quote, _, err := budget.Quote(ctx, "user-a", "ad-skit", json.RawMessage(`{"plan":{"videoPrompt":"v"},"productRefs":["img"]}`))
	if err != nil {
		t.Fatal(err)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	provider := &testProvider{awaitFail: &upstreamFailure{code: "chat_stream_incomplete"}}
	e := &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: testAssets{}, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider}
	w := &Worker{Executor: e}
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			if err = q.RetryKnownResults(ctx, "user-a", job.ID); err != nil {
				t.Fatal("repeat recovery failed", err)
			}
		}
		if err = w.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		stored, err := q.Get(ctx, "user-a", job.ID)
		if err != nil || stored.Status != "needs_attention" || !strings.Contains(stored.Error, "chat_stream_incomplete") || balance(t, q) != 90 {
			t.Fatal("unsafe state or budget", err)
		}
		var step Step
		if err = q.db.Where("job_id = ? AND name = ?", job.ID, "video").Take(&step).Error; err != nil || step.Status != "submitted" || step.ExternalID == "" {
			t.Fatal("upstream identifier lost")
		}
	}
	if len(provider.calls) != 1 {
		t.Fatalf("provider resubmitted: %d", len(provider.calls))
	}
	events, err := q.History(ctx, "user-a", job.ID)
	if err != nil {
		t.Fatal(err)
	}
	var failures, recoveries int
	for _, event := range events {
		if event.Status == "upstream_failed" && strings.Contains(event.Message, "chat_stream_incomplete") {
			failures++
		}
		if event.Status == "recovery_requested" {
			recoveries++
		}
	}
	if failures != 3 || recoveries != 2 {
		t.Fatalf("history incomplete %d %d", failures, recoveries)
	}
	// Existing installations may already have a legacy recovery event with an
	// empty external ID. It must not block further recovery or completion.
	if err = q.db.Create(&Event{ID: "legacy-recovery", JobID: job.ID, Owner: "user-a", Stage: "video", Status: "recovery_requested"}).Error; err != nil {
		t.Fatal(err)
	}
	if err = q.RetryKnownResults(ctx, "user-a", job.ID); err != nil {
		t.Fatal(err)
	}
	provider.awaitFail = nil
	if err = w.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	stored, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || stored.Status != "completed" || len(provider.calls) != 1 {
		t.Fatal("safe recovery did not complete", err)
	}
	events, err = q.History(ctx, "user-a", job.ID)
	if err != nil {
		t.Fatal(err)
	}
	var terminal bool
	for _, event := range events {
		if event.Status == "completed" {
			terminal = true
		}
	}
	if !terminal {
		t.Fatal("terminal history missing")
	}
	if _, err = q.History(ctx, "user-b", job.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("cross-account history exposed")
	}
	h, err := HTTPHandler(q, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-Owner"), nil }, testAssets{}, "http://localhost:8896", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		owner  string
		status int
	}{{"user-a", 200}, {"user-b", 404}} {
		r := httptest.NewRequest("GET", "http://localhost:8896/api/oneclick/jobs/"+job.ID+"/history", nil)
		r.Header.Set("X-Test-Owner", tc.owner)
		r.Header.Set("X-Creative-Workspace-Id", tc.owner)
		res := httptest.NewRecorder()
		h.ServeHTTP(res, r)
		if res.Code != tc.status || (tc.status == 200 && (!strings.Contains(res.Body.String(), "chat_stream_incomplete") || strings.Contains(res.Body.String(), "remote-video"))) {
			t.Fatal("unsafe HTTP history", res.Code)
		}
	}
}

func TestDiagnosticWriteFailureNeverSilentlySucceeds(t *testing.T) {
	ctx := context.Background()
	budget, q := budgetFixture(t, 100)
	quote, _, err := budget.Quote(ctx, "user-a", "ad-skit", json.RawMessage(`{"plan":{"videoPrompt":"v"},"productRefs":["img"]}`))
	if err != nil {
		t.Fatal(err)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	provider := &testProvider{awaitFail: &upstreamFailure{code: "chat_stream_incomplete"}}
	w := &Worker{Executor: &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: testAssets{}, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider}}
	if err = q.db.Exec("DROP TABLE creative_oneclick_history_records").Error; err != nil {
		t.Fatal(err)
	}
	if err = w.RunOnce(ctx); !errors.Is(err, errDiagnosticPersistence) {
		t.Fatalf("history failure suppressed: %v", err)
	}
	stored, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || stored.Status != "running" || balance(t, q) != 90 {
		t.Fatal("failed transaction altered state or budget")
	}
}

func TestDiagnosticRejectsMaliciousCodeEvenFromProvider(t *testing.T) {
	ctx := context.Background()
	budget, q := budgetFixture(t, 100)
	quote, _, err := budget.Quote(ctx, "user-a", "ad-skit", json.RawMessage(`{"plan":{"videoPrompt":"v"},"productRefs":["img"]}`))
	if err != nil {
		t.Fatal(err)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	provider := &testProvider{awaitFail: &upstreamFailure{code: "https://secret.example/?token=secret"}}
	w := &Worker{Executor: &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: testAssets{}, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider}}
	if err = w.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	stored, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || stored.Status != "needs_attention" || strings.Contains(stored.Error, "secret") || strings.Contains(stored.Error, "http") {
		t.Fatal("malicious diagnostic leaked")
	}
	events, err := q.History(ctx, "user-a", job.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(events)
	if strings.Contains(string(b), "secret") || strings.Contains(string(b), "http") {
		t.Fatal("malicious history leaked")
	}
}
