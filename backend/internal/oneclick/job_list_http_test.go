package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTPJobListFilterPaginationSearchAndArchive(t *testing.T) {
	ctx := context.Background()
	budget, q := newLongBudgetFixture(t, 100, 31)
	origin := "http://localhost:8896"
	auth := func(r *http.Request) (string, error) { return r.Header.Get("X-Test-Owner"), nil }
	h, err := HTTPHandler(q, auth, durationAssets{testAssets: testAssets{}, duration: 31}, origin, nil, func(context.Context, string) error { return nil }, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}

	// Complete one long edit job through the executor so it carries credits and a cover.
	input := json.RawMessage(`{"referenceMode":"edit","referenceVideo":"video","productNote":"夏季新品饮料"}`)
	quote, _, err := budget.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil {
		t.Fatal(err)
	}
	completedJob, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimQuoted(ctx, time.Minute)
	if err != nil || claimed == nil {
		t.Fatal(err)
	}
	executor := &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: durationAssets{testAssets: testAssets{}, duration: 31}, Prices: testPrices{}, Credits: &testCredits{}, Provider: &testProvider{}, Composer: &longComposeFake{}}
	if err = executor.RunClaimed(ctx, claimed); err != nil {
		t.Fatal(err)
	}

	base := time.Now().Add(-time.Hour)
	mk := func(kind, key, raw string, offset time.Duration, status string) *Job {
		job, err := q.Enqueue(ctx, "user-a", kind, key, json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		if err = q.db.Model(&Job{}).Where("id = ?", job.ID).Updates(map[string]any{"status": status, "created_at": base.Add(offset)}).Error; err != nil {
			t.Fatal(err)
		}
		return job
	}
	marketing := mk("marketing-studio", "list-mk", `{"videoPrompt":"100%_促销饮料","duration":15,"ratio":"9:16"}`, 1*time.Minute, "failed")
	drama := mk("drama-studio", "list-dr", `{"operation":"new","script":{"title":"咖啡店奇遇"},"plan":{"ratio":"16:9"}}`, 2*time.Minute, "needs_attention")
	skit := mk("ad-skit", "list-sk", `{"plan":{"idea":"办公室搞笑带货","productImagePrompt":"杯子","videoPrompt":"反转"}}`, 3*time.Minute, "completed")
	if err = q.db.Model(&Job{}).Where("id = ?", completedJob.ID).Update("created_at", base.Add(4*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if err = q.db.Model(&Job{}).Where("id = ?", marketing.ID).Update("output", `{"videoResourceId":"mk-cover"}`).Error; err != nil {
		t.Fatal(err)
	}
	if err = q.SetHidden(ctx, "user-a", marketing.ID, true); err != nil {
		t.Fatal(err)
	}
	_ = drama

	get := func(path string) (int, string) {
		r := httptest.NewRequest("GET", origin+path, nil)
		r.Header.Set("X-Test-Owner", "user-a")
		r.Header.Set("X-Creative-Workspace-Id", "user-a")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	var listResp struct {
		Jobs     []JobView `json:"jobs"`
		Total    int64     `json:"total"`
		Page     int       `json:"page"`
		PageSize int       `json:"pageSize"`
		HasNext  bool      `json:"hasNext"`
	}
	decodeList := func(body string) {
		listResp = struct {
			Jobs     []JobView `json:"jobs"`
			Total    int64     `json:"total"`
			Page     int       `json:"page"`
			PageSize int       `json:"pageSize"`
			HasNext  bool      `json:"hasNext"`
		}{}
		if err := json.Unmarshal([]byte(body), &listResp); err != nil {
			t.Fatalf("decode %s: %v", body, err)
		}
	}

	code, body := get("/api/oneclick/jobs?page=1&pageSize=2")
	if code != 200 {
		t.Fatalf("list status %d %s", code, body)
	}
	decodeList(body)
	if listResp.Total != 3 || len(listResp.Jobs) != 2 || listResp.Page != 1 || listResp.PageSize != 2 || !listResp.HasNext {
		t.Fatalf("unexpected page %+v", listResp)
	}
	if listResp.Jobs[0].ID != completedJob.ID || listResp.Jobs[0].Title == "" || listResp.Jobs[0].CreditTotal != 40 || listResp.Jobs[0].CoverResourceID != "merged-edited" {
		t.Fatalf("completed view %+v", listResp.Jobs[0])
	}
	if strings.Contains(body, `"input"`) || strings.Contains(body, "referenceVideo") {
		t.Fatalf("raw input leaked: %s", body)
	}

	code, body = get("/api/oneclick/jobs?page=2&pageSize=2")
	decodeList(body)
	if code != 200 || listResp.Total != 3 || len(listResp.Jobs) != 1 || listResp.HasNext || listResp.Jobs[0].ID != drama.ID {
		t.Fatalf("second page %d %+v", code, listResp)
	}

	code, body = get("/api/oneclick/jobs?kind=ad-skit&q=" + "%E6%9D%AF%E5%AD%90")
	decodeList(body)
	if code != 200 || listResp.Total != 1 || listResp.Jobs[0].ID != skit.ID || listResp.PageSize != 100 {
		t.Fatalf("kind+query filter %d %+v", code, listResp)
	}
	code, body = get("/api/oneclick/jobs?archived=1&q=%25%5F")
	decodeList(body)
	if code != 200 || listResp.Total != 1 || listResp.Jobs[0].ID != marketing.ID {
		t.Fatalf("literal wildcard query %d %+v", code, listResp)
	}
	code, body = get("/api/oneclick/jobs?status=needs_attention")
	decodeList(body)
	if code != 200 || listResp.Total != 1 || listResp.Jobs[0].ID != drama.ID {
		t.Fatalf("status filter %d %+v", code, listResp)
	}
	code, body = get("/api/oneclick/jobs?archived=1")
	decodeList(body)
	if code != 200 || listResp.Total != 1 || listResp.Jobs[0].ID != marketing.ID || listResp.Jobs[0].CoverResourceID != "" {
		t.Fatalf("archived filter %d %+v", code, listResp)
	}
	code, body = get("/api/oneclick/jobs/hidden")
	decodeList(body)
	if code != 200 || listResp.Total != 1 || listResp.Jobs[0].ID != marketing.ID {
		t.Fatalf("hidden endpoint %d %+v", code, listResp)
	}
	for _, bad := range []string{"status=bogus", "page=0", "pageSize=101", "kind=unknown"} {
		if code, _ = get("/api/oneclick/jobs?" + bad); code != 400 {
			t.Fatalf("invalid query %s accepted with %d", bad, code)
		}
	}
}

func TestHTTPJobDetailSummaryAndResume(t *testing.T) {
	ctx := context.Background()
	budget, q := newLongBudgetFixture(t, 100, 31)
	origin := "http://localhost:8896"
	assets := durationAssets{testAssets: testAssets{}, duration: 31}
	input := json.RawMessage(`{"referenceMode":"edit","referenceVideo":"video","productNote":"替换产品","newVoice":false}`)
	quote, lines, err := budget.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil || len(lines) != 4 {
		t.Fatalf("quote %v %v", lines, err)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimQuoted(ctx, time.Minute)
	if err != nil || claimed == nil {
		t.Fatal(err)
	}
	provider := &testProvider{fail: ErrDefiniteFailure, failStep: "reference-edit-02"}
	executor := &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: assets, Prices: testPrices{}, Credits: &testCredits{}, Provider: provider, Composer: &longComposeFake{}}
	if err = executor.RunClaimed(ctx, claimed); !errors.Is(err, ErrDefiniteFailure) {
		t.Fatalf("run error %v", err)
	}

	auth := func(r *http.Request) (string, error) { return r.Header.Get("X-Test-Owner"), nil }
	available := func(context.Context, string) error { return nil }
	h, err := HTTPHandler(q, auth, assets, origin, nil, available, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	unavailable := func(context.Context, string) error { return errors.New("down") }
	hDown, err := HTTPHandler(q, auth, assets, origin, nil, unavailable, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	req := func(handler http.Handler, method, path, owner, requestOrigin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+path, nil)
		r.Header.Set("X-Test-Owner", owner)
		r.Header.Set("X-Creative-Workspace-Id", owner)
		if requestOrigin != "" {
			r.Header.Set("Origin", requestOrigin)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}

	w := req(h, "GET", "/api/oneclick/jobs/"+job.ID, "user-a", "")
	if w.Code != 200 {
		t.Fatalf("detail %d %s", w.Code, w.Body)
	}
	var detail struct {
		Job          JobView       `json:"job"`
		InputSummary InputSummary  `json:"inputSummary"`
		Resume       ResumePreview `json:"resume"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Job.Status != "failed" || detail.Job.CreditTotal != 20 || detail.Job.Mode != "edit" || detail.Job.Title == "" {
		t.Fatalf("job view %+v", detail.Job)
	}
	if detail.InputSummary.Mode != "edit" || detail.InputSummary.ProductNote != "替换产品" || !detail.InputSummary.HasEditVideo || detail.InputSummary.ReferenceVideoCount != 0 {
		t.Fatalf("input summary %+v", detail.InputSummary)
	}
	if !detail.Resume.Available || detail.Resume.Total != 20 || len(detail.Resume.Lines) != 2 {
		t.Fatalf("resume preview %+v", detail.Resume)
	}
	if strings.Contains(w.Body.String(), `"input"`) || strings.Contains(w.Body.String(), `"referenceVideo":"video"`) {
		t.Fatal("raw input leaked in detail")
	}
	if w = req(h, "GET", "/api/oneclick/jobs/"+job.ID, "user-b", ""); w.Code != 404 {
		t.Fatalf("foreign detail %d", w.Code)
	}
	if w = req(h, "POST", "/api/oneclick/jobs/"+job.ID+"/resume", "user-a", "http://evil.test"); w.Code != 403 {
		t.Fatalf("cross-origin resume %d", w.Code)
	}
	if w = req(h, "POST", "/api/oneclick/jobs/"+job.ID+"/resume", "user-b", origin); w.Code != 404 {
		t.Fatalf("foreign resume %d", w.Code)
	}
	if w = req(hDown, "POST", "/api/oneclick/jobs/"+job.ID+"/resume", "user-a", origin); w.Code != 503 {
		t.Fatalf("unavailable resume %d", w.Code)
	}
	w = req(h, "POST", "/api/oneclick/jobs/"+job.ID+"/resume", "user-a", origin)
	if w.Code != 202 || balance(t, q) != 60 {
		t.Fatalf("resume %d %s balance=%d", w.Code, w.Body, balance(t, q))
	}
	var resumed struct {
		Job JobView `json:"job"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &resumed); err != nil || resumed.Job.Status != "queued" || resumed.Job.ID != job.ID {
		t.Fatalf("resume response %s %v", w.Body, err)
	}
	if w = req(h, "POST", "/api/oneclick/jobs/"+job.ID+"/resume", "user-a", origin); w.Code != 409 {
		t.Fatalf("double resume %d", w.Code)
	}
}
