package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHiddenJobsRemainRecoverableAndOwnerScoped(t *testing.T) {
	q := fixture(t)
	ctx := context.Background()
	job, err := q.Enqueue(ctx, "user-a", "ad-skit", "hide-test", json.RawMessage(`{"plan":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err = q.SetHidden(ctx, "user-a", job.ID, true); !errors.Is(err, ErrConflict) {
		t.Fatalf("queued job hidden: %v", err)
	}
	if err = q.db.Model(&Job{}).Where("id = ?", job.ID).Updates(map[string]any{"status": "needs_attention"}).Error; err != nil {
		t.Fatal(err)
	}
	if err = q.SetHidden(ctx, "user-a", job.ID, true); !errors.Is(err, ErrConflict) {
		t.Fatalf("uncertain job hidden: %v", err)
	}
	if err = q.db.Model(&Job{}).Where("id = ?", job.ID).Updates(map[string]any{"status": "completed", "output": `{"videoResourceId":"kept"}`}).Error; err != nil {
		t.Fatal(err)
	}
	if err = q.SetHidden(ctx, "user-b", job.ID, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign hide: %v", err)
	}
	for i := 0; i < 2; i++ {
		if err = q.SetHidden(ctx, "user-a", job.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	jobs, _, err := q.ListFiltered(ctx, JobListFilter{Owner: "user-a", Limit: 100})
	if err != nil || len(jobs) != 0 {
		t.Fatalf("visible after hiding: %v %v", jobs, err)
	}
	hidden, _, err := q.ListFiltered(ctx, JobListFilter{Owner: "user-a", Hidden: true, Limit: 100})
	if err != nil || len(hidden) != 1 || hidden[0].ID != job.ID {
		t.Fatalf("hidden list: %v %v", hidden, err)
	}
	foreign, _, err := q.ListFiltered(ctx, JobListFilter{Owner: "user-b", Hidden: true, Limit: 100})
	if err != nil || len(foreign) != 0 {
		t.Fatalf("foreign list: %v %v", foreign, err)
	}
	got, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || got.Output != `{"videoResourceId":"kept"}` {
		t.Fatalf("result not retained: %v %v", got, err)
	}
	if err = q.SetHidden(ctx, "user-b", job.ID, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign restore: %v", err)
	}
	if err = q.SetHidden(ctx, "user-a", job.ID, false); err != nil {
		t.Fatal(err)
	}
	jobs, _, err = q.ListFiltered(ctx, JobListFilter{Owner: "user-a", Limit: 100})
	if err != nil || len(jobs) != 1 {
		t.Fatalf("not restored: %v %v", jobs, err)
	}
}

func TestHideHTTPChecksOriginAndAccount(t *testing.T) {
	q := fixture(t)
	job, err := q.Enqueue(context.Background(), "user-a", "ad-skit", "http-hide", json.RawMessage(`{"plan":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err = q.db.Model(&Job{}).Where("id = ?", job.ID).Update("status", "failed").Error; err != nil {
		t.Fatal(err)
	}
	origin := "http://localhost:8896"
	h, err := HTTPHandler(q, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-Owner"), nil }, testAssets{}, origin, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	request := func(owner, requestOrigin string) int {
		r := httptest.NewRequest("POST", origin+"/api/oneclick/jobs/"+job.ID+"/hide", nil)
		r.Header.Set("X-Test-Owner", owner)
		r.Header.Set("X-Creative-Workspace-Id", owner)
		r.Header.Set("Origin", requestOrigin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if got := request("user-a", "http://evil.test"); got != 403 {
		t.Fatalf("foreign origin %d", got)
	}
	if got := request("user-b", origin); got != 404 {
		t.Fatalf("foreign account %d", got)
	}
	if got := request("user-a", origin); got != 200 {
		t.Fatalf("owner %d", got)
	}
}
