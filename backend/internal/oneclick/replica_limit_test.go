package oneclick

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/creativestudio"
)

func replicaLimitHTTP(t *testing.T, s *BudgetService, afterCheck func()) func(string, string, int) *httptest.ResponseRecorder {
	t.Helper()
	const origin = "http://localhost:8896"
	media := trialMedia{&replicaTestMedia{hitTimelineFake: &hitTimelineFake{longComposeFake: &longComposeFake{}}}}
	w := &Worker{Executor: &Executor{Queue: s.queue, Budget: s, Models: replicaTestModels{}, Assets: s.assets, Provider: &testProvider{}, Composer: media, EditReviewer: media}}
	check := func(ctx context.Context, owner, id string) error {
		if err := w.CheckQuote(ctx, owner, id); err != nil {
			return err
		}
		if afterCheck != nil {
			afterCheck()
		}
		return nil
	}
	h, err := HTTPHandler(s.queue, func(*http.Request) (string, error) { return "user-a", nil }, s.assets, origin, s, func(context.Context, string) error { return nil }, check)
	if err != nil {
		t.Fatal(err)
	}
	return func(id, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		path := "/api/oneclick/jobs/quotes"
		if id != "" {
			path += "/" + id + "/confirm-limited"
			if body == "manual" {
				path = strings.TrimSuffix(path, "-limited")
				body = ""
			}
		}
		r := httptest.NewRequest(http.MethodPost, origin+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Creative-Workspace-Id", "user-a")
		r.Header.Set("Origin", origin)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != status {
			t.Fatalf("status %d want %d: %s", out.Code, status, out.Body)
		}
		return out
	}
}

func limitFixture(t *testing.T) (*BudgetService, *BudgetQuote) {
	t.Helper()
	svc, offer := trialOfferFixture(t)
	if err := svc.queue.db.Model(&creativestudio.StageModel{}).Where("stage=?", "image_edit").Update("model", "fixture-model").Error; err != nil {
		t.Fatal(err)
	}
	return svc, offer
}

func TestReplicaLimitHTTP(t *testing.T) {
	const request = `{"kind":"ad-reference","input":{"referenceMode":"replica","referenceVideo":"source","productRefs":["gift"],"replicaEnhanced":true}}`
	for _, mode := range []string{"exact", "below", "zero", "changed", "manual"} {
		t.Run(mode, func(t *testing.T) {
			svc, _ := limitFixture(t)
			svc.EditPlanner = &staticEditHitPlanner{spans: []EditHitSpan{{0, 4}}}
			q := svc.queue
			if mode == "zero" {
				if err := q.db.Model(&creativestudio.StagePrice{}).Where("version=?", 1).Update("amount", 0).Error; err != nil {
					t.Fatal(err)
				}
			}
			var offer struct {
				Quote                BudgetQuote `json:"quote"`
				SupportsReplicaLimit bool        `json:"supportsReplicaLimit"`
			}
			post := replicaLimitHTTP(t, svc, func() {
				if mode == "changed" && offer.Quote.ID != "" {
					if err := q.db.Model(&BudgetQuote{}).Where("id=?", offer.Quote.ID).Update("total", 41).Error; err != nil {
						t.Fatal(err)
					}
				}
			})
			if err := json.Unmarshal(post("", request, 200).Body.Bytes(), &offer); err != nil || offer.Quote.ID == "" || !offer.SupportsReplicaLimit {
				t.Fatal("quote failed", err)
			}
			id := offer.Quote.ID
			assertCounts := func(wantJobs, wantDebits int64, balanceWant int64) {
				t.Helper()
				var jobs, debts int64
				if err := q.db.Model(&Job{}).Count(&jobs).Error; err != nil {
					t.Fatal(err)
				}
				if err := q.db.Model(&creativestudio.Ledger{}).Where("reason=?", "generation_budget").Count(&debts).Error; err != nil {
					t.Fatal(err)
				}
				if jobs != wantJobs || debts != wantDebits || balance(t, q) != balanceWant {
					t.Fatalf("jobs=%d debits=%d balance=%d", jobs, debts, balance(t, q))
				}
			}
			if mode == "exact" {
				for _, bad := range []string{"", " ", `{}`, `null`, `[]`, `{"maxCredits":null}`, `{"maxCredits":false}`, `{"maxCredits":"40"}`, `{"maxCredits":40.0}`, `{"maxCredits":4e1}`, `{"maxCredits":-1}`, `{"maxCredits":9223372036854775808}`, `{"maxCredits":0,"maxCredits":40}`, `{"maxCredits":40,"max\u0043redits":40}`, `{"MaxCredits":40}`, `{"maxCredits":40,"extra":true}`, `{"maxCredits":40} {}`, `{"maxCredits":40`, `{"maxCredits":40}` + strings.Repeat(" ", 300)} {
					post(id, bad, http.StatusBadRequest)
				}
				post(id, `{"maxCredits":0}`, http.StatusConflict)
				post(id, `{"maxCredits":39}`, http.StatusConflict)
				assertCounts(0, 0, 45)
			}
			body := `{"maxCredits":40}`
			switch mode {
			case "zero":
				body = `{"maxCredits":0}`
			case "below":
				body = `{"maxCredits":42}`
			case "manual":
				body = "manual"
			case "changed":
				post(id, body, http.StatusConflict)
				assertCounts(0, 0, 45)
				return
			}
			var first string
			for range 2 {
				var result struct {
					Job Job `json:"job"`
				}
				if err := json.Unmarshal(post(id, body, http.StatusAccepted).Body.Bytes(), &result); err != nil || result.Job.ID == "" || first != "" && result.Job.ID != first {
					t.Fatal("invalid or duplicated job", err)
				}
				first = result.Job.ID
			}
			post(id, `{}`, 400)
			if mode == "zero" {
				assertCounts(1, 0, 45)
			} else {
				post(id, `{"maxCredits":39}`, 409)
				assertCounts(1, 1, 5)
			}
		})
	}
}

func TestReplicaLimitRejectsTrialsAndOtherModes(t *testing.T) {
	svc, offer := limitFixture(t)
	trial, _, err := svc.Quote(t.Context(), "user-a", "ad-reference", quoteTrialRequest(t, map[string]any{"sourceQuoteId": offer.ID}, trialSelection{Index: 2, Mode: "edit", Captions: true}))
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := svc.Quote(t.Context(), "user-a", "ad-reference", json.RawMessage(`{"referenceMode":"reference","referenceVideos":["video"],"productNote":"借用运镜","duration":6,"ratio":"9:16"}`))
	if err != nil {
		t.Fatal(err)
	}
	post := replicaLimitHTTP(t, svc, nil)
	post(trial.ID, `{"maxCredits":45}`, 400)
	post(other.ID, `{"maxCredits":45}`, 400)
	if balance(t, svc.queue) != 45 {
		t.Fatal("unexpected debit")
	}
	post(trial.ID, "manual", 202)
	if balance(t, svc.queue) != 45-trial.Total {
		t.Fatal("legacy trial confirmation failed")
	}
}
