package oneclick

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReferenceNewQuoteChargesOneVideoStepAndRejectsInvalidInputs(t *testing.T) {
	s, q := budgetFixture(t, 100)
	ctx := context.Background()
	input := json.RawMessage(`{"referenceMode":"reference","referenceVideos":["video"],"productRefs":["product"],"productNote":"借用运镜","duration":6,"ratio":"9:16"}`)
	quote, lines, err := s.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil || quote.Total != 10 || len(lines) != 1 || lines[0].Stage != "video_generate" {
		t.Fatal("wrong reference quote", err, lines)
	}
	if balance(t, q) != 100 {
		t.Fatal("quote charged")
	}
	for _, raw := range []string{`{"referenceMode":"reference","referenceVideos":["foreign-video"],"productNote":"x","duration":6,"ratio":"9:16"}`, `{"referenceMode":"reference","referenceVideos":["a","b","c","d","e","f"],"productNote":"x","duration":6,"ratio":"9:16"}`, `{"referenceMode":"reference","referenceVideos":["video"],"productNote":"x","duration":181,"ratio":"9:16"}`, `{"referenceMode":"reference","referenceVideos":["video"],"productNote":"x","duration":6,"ratio":"bad"}`, `{"referenceMode":"reference","referenceVideos":["video"],"productNote":"x","duration":6,"ratio":"9:16","newVoice":true}`} {
		if _, _, err = s.Quote(ctx, "user-a", "ad-reference", json.RawMessage(raw)); err == nil {
			t.Fatal("invalid or foreign reference accepted")
		}
	}
}

func TestReferenceNewHTTPQuoteOwnerIsolation(t *testing.T) {
	_, q := budgetFixture(t, 100)
	origin := "http://localhost:8896"
	handler, err := HTTPHandler(q, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-Owner"), nil }, testAssets{}, origin, nil, func(context.Context, string) error { return nil }, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	call := func(path, owner, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", origin+path, bytes.NewBufferString(body))
		r.Header.Set("X-Test-Owner", owner)
		r.Header.Set("X-Creative-Workspace-Id", owner)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	payload := `{"kind":"ad-reference","input":{"referenceMode":"reference","referenceVideos":["video"],"productNote":"借用运镜","duration":6,"ratio":"9:16"}}`
	w := call("/api/oneclick/jobs/quotes", "user-a", payload)
	if w.Code != 200 {
		t.Fatal("quote failed", w.Code)
	}
	var data struct {
		Quote BudgetQuote `json:"quote"`
	}
	if json.Unmarshal(w.Body.Bytes(), &data) != nil || data.Quote.ID == "" {
		t.Fatal("missing quote")
	}
	path := "/api/oneclick/jobs/quotes/" + data.Quote.ID + "/confirm"
	if w = call(path, "user-b", ""); w.Code != 404 || balance(t, q) != 100 {
		t.Fatal("foreign confirmation")
	}
	if w = call(path, "user-a", ""); w.Code != 202 || balance(t, q) != 90 {
		t.Fatal("confirmation failed", w.Code)
	}
}
