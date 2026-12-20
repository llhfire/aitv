package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func postgresDryRun(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=127.0.0.1 user=oneclick dbname=oneclick_test sslmode=disable"}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestPostgresClaimUsesSkipLocked(t *testing.T) {
	pg := postgresDryRun(t)
	for name, build := range map[string]func(*gorm.DB) *gorm.DB{
		"claim": func(tx *gorm.DB) *gorm.DB {
			var job Job
			return nextQueuedJobQuery(tx).Take(&job)
		},
		"claim-quoted": func(tx *gorm.DB) *gorm.DB {
			var job Job
			return nextQuotedJobQuery(tx).Take(&job)
		},
	} {
		sql := pg.ToSQL(build)
		if !strings.Contains(sql, "FOR UPDATE SKIP LOCKED") {
			t.Fatalf("%s SQL missing FOR UPDATE SKIP LOCKED: %s", name, sql)
		}
	}

	sqlite := fixture(t)
	sql := sqlite.db.ToSQL(func(tx *gorm.DB) *gorm.DB {
		var job Job
		return nextQueuedJobQuery(tx).Take(&job)
	})
	if strings.Contains(sql, "FOR UPDATE") || strings.Contains(sql, "SKIP LOCKED") {
		t.Fatalf("sqlite claim SQL must not use row locking: %s", sql)
	}
}

func TestQuoteLinesQueryUsesPortableStableOrder(t *testing.T) {
	for _, tc := range []struct {
		name string
		db   *gorm.DB
	}{
		{"postgres", postgresDryRun(t)},
		{"sqlite", fixture(t).db},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sql := tc.db.ToSQL(func(tx *gorm.DB) *gorm.DB {
				var lines []BudgetLine
				return quoteLinesQuery(tx, "quote-1").Find(&lines)
			})
			lower := strings.ToLower(sql)
			if strings.Contains(lower, "rowid") {
				t.Fatalf("quote lines SQL depends on rowid: %s", sql)
			}
			if !strings.Contains(lower, "order by") || !strings.Contains(lower, "name") {
				t.Fatalf("quote lines SQL missing stable order: %s", sql)
			}
		})
	}
}

func TestQuoteLinesEndpointReturnsStableNameOrder(t *testing.T) {
	budget, q := budgetFixture(t, 100)
	ctx := context.Background()
	quote, lines, err := budget.Quote(ctx, "user-a", "drama-studio", json.RawMessage(`{"script":`+dramaFixture("动作")+`,"operation":"all"}`))
	if err != nil || len(lines) != 7 {
		t.Fatalf("quote %d %v", len(lines), err)
	}
	origin := "http://localhost:8896"
	handler, err := HTTPHandler(q, func(r *http.Request) (string, error) {
		return r.Header.Get("X-Test-Owner"), nil
	}, testAssets{}, origin, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	get := func() []BudgetLine {
		r := httptest.NewRequest("GET", origin+"/api/oneclick/jobs/quotes/"+quote.ID, nil)
		r.Header.Set("X-Test-Owner", "user-a")
		r.Header.Set("X-Creative-Workspace-Id", "user-a")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("quote status %d %s", w.Code, w.Body)
		}
		var body struct {
			Lines []BudgetLine `json:"lines"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Lines
	}
	got := get()
	want := []string{"character-hero", "compose", "scene", "shot-0", "shot-1", "shot-2", "shot-3"}
	if len(got) != len(want) {
		t.Fatalf("lines %d, want %d", len(got), len(want))
	}
	for i, name := range want {
		if got[i].Name != name {
			t.Fatalf("line %d = %q, want %q", i, got[i].Name, name)
		}
	}
	again := get()
	for i := range got {
		if again[i].Name != got[i].Name {
			t.Fatal("quote line order changed between reads")
		}
	}
}

func TestConcurrentClaimsNeverDuplicateJobs(t *testing.T) {
	t.Run("claim", func(t *testing.T) {
		q := fixture(t)
		ctx := context.Background()
		const jobs = 12
		for i := 0; i < jobs; i++ {
			if _, err := q.Enqueue(ctx, "user-a", "ad-skit", fmt.Sprintf("job-%02d", i), json.RawMessage(`{"text":"x"}`)); err != nil {
				t.Fatal(err)
			}
		}
		claimed := concurrentClaims(t, ctx, 24, q.Claim)
		assertUniqueClaims(t, q, claimed, jobs)
	})
	t.Run("claim-quoted", func(t *testing.T) {
		t.Setenv("CREATIVE_MAX_ACTIVE_ONECLICK_JOBS", "100")
		budget, q := budgetFixture(t, 1000)
		ctx := context.Background()
		const jobs = 6
		input := json.RawMessage(`{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`)
		for i := 0; i < jobs; i++ {
			quote, _, err := budget.Quote(ctx, "user-a", "ad-skit", input)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = budget.Confirm(ctx, "user-a", quote.ID); err != nil {
				t.Fatal(err)
			}
		}
		claimed := concurrentClaims(t, ctx, 12, q.ClaimQuoted)
		assertUniqueClaims(t, q, claimed, jobs)
	})
}

func concurrentClaims(t *testing.T, ctx context.Context, workers int, claim func(context.Context, time.Duration) (*Job, error)) []*Job {
	t.Helper()
	type result struct {
		job *Job
		err error
	}
	results := make(chan result, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			job, err := claim(ctx, time.Minute)
			results <- result{job: job, err: err}
		}()
	}
	wg.Wait()
	close(results)
	claimed := make([]*Job, 0, workers)
	for item := range results {
		if item.err != nil {
			t.Fatalf("claim: %v", item.err)
		}
		if item.job != nil {
			claimed = append(claimed, item.job)
		}
	}
	return claimed
}

func assertUniqueClaims(t *testing.T, q *Queue, claimed []*Job, want int) {
	t.Helper()
	seen := map[string]bool{}
	tokens := map[string]bool{}
	for _, job := range claimed {
		if seen[job.ID] {
			t.Fatalf("duplicate claim for job %s", job.ID)
		}
		if job.Status != "running" || job.LeaseToken == "" || tokens[job.LeaseToken] {
			t.Fatalf("invalid claimed job %+v", job)
		}
		seen[job.ID] = true
		tokens[job.LeaseToken] = true
	}
	if len(seen) != want {
		t.Fatalf("claimed %d unique jobs, want %d", len(seen), want)
	}
	var running int64
	if err := q.db.Model(&Job{}).Where("status = ?", "running").Count(&running).Error; err != nil || running != int64(want) {
		t.Fatalf("running jobs %d, want %d, err %v", running, want, err)
	}
}

func TestMigrateAllCreatesAllTablesIdempotently(t *testing.T) {
	if err := MigrateAll(nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil database: %v", err)
	}
	q := fixture(t)
	if err := MigrateAll(q.db); err != nil {
		t.Fatalf("repeat migration: %v", err)
	}
	for _, model := range []any{&Job{}, &Event{}, &HistoryRecord{}, &HiddenJob{}, &BudgetQuote{}, &BudgetLine{}, &Step{}, &openAIResult{}} {
		if !q.db.Migrator().HasTable(model) {
			t.Fatalf("missing table for %T", model)
		}
	}
}
