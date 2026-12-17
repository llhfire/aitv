package oneclick

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/database"
	_ "infinite-canvas/backend/internal/database/pgdriver"
)

func TestPGCompatSQLiteMigrateAndClaim(t *testing.T) {
	q := fixture(t)
	if err := MigrateAll(q.db); err != nil {
		t.Fatalf("repeat MigrateAll: %v", err)
	}
	for _, model := range []any{&Job{}, &Event{}, &HistoryRecord{}, &HiddenJob{}, &BudgetQuote{}, &BudgetLine{}, &Step{}, &openAIResult{}} {
		if !q.db.Migrator().HasTable(model) {
			t.Fatalf("missing table for %T", model)
		}
	}
	ctx := context.Background()
	job, err := q.Enqueue(ctx, "user-a", "ad-skit", "pg-compat-key", json.RawMessage(`{"text":"兼容测试"}`))
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := q.Claim(ctx, time.Minute)
	if err != nil || claimed == nil || claimed.ID != job.ID || claimed.Status != "running" || claimed.LeaseToken == "" {
		t.Fatalf("claim = %#v, err=%v", claimed, err)
	}
	second, err := q.Claim(ctx, time.Minute)
	if err != nil || second != nil {
		t.Fatalf("second claim should be empty: %#v err=%v", second, err)
	}
	sql := q.db.ToSQL(func(tx *gorm.DB) *gorm.DB {
		var row Job
		return nextQueuedJobQuery(tx).Take(&row)
	})
	if strings.Contains(strings.ToUpper(sql), "FOR UPDATE") || strings.Contains(strings.ToUpper(sql), "SKIP LOCKED") {
		t.Fatalf("sqlite claim unexpectedly uses row locking: %s", sql)
	}
}

func TestPGCompatClaimSQLUsesSkipLocked(t *testing.T) {
	pg := postgresDryRun(t)
	queries := map[string]func(*gorm.DB) *gorm.DB{
		"claim": func(tx *gorm.DB) *gorm.DB {
			var job Job
			return nextQueuedJobQuery(tx).Take(&job)
		},
		"claim-quoted": func(tx *gorm.DB) *gorm.DB {
			var job Job
			return nextQuotedJobQuery(tx).Take(&job)
		},
	}
	for name, build := range queries {
		sql := strings.ToUpper(pg.ToSQL(build))
		if !strings.Contains(sql, "FOR UPDATE SKIP LOCKED") {
			t.Fatalf("%s SQL missing FOR UPDATE SKIP LOCKED: %s", name, sql)
		}
		lower := strings.ToLower(sql)
		for _, forbidden := range []string{"rowid", "datetime("} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("%s SQL contains SQLite-only syntax %q: %s", name, forbidden, sql)
			}
		}
	}
}

func TestPGCompatLivePostgresQueue(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("CREATIVE_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("CREATIVE_TEST_POSTGRES_DSN 未设置，跳过实时 PostgreSQL 队列测试")
	}
	db, err := database.Open(database.Config{Driver: "postgres", DSN: dsn})
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	if err := database.ConfigurePool(db); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	q, err := New(db)
	if err != nil {
		t.Fatalf("migrate postgres: %v", err)
	}
	ctx := context.Background()
	owner := fmt.Sprintf("pgtest-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_ = db.Where("owner = ?", owner).Delete(&Job{}).Error
		_ = db.Where("owner = ?", owner).Delete(&Event{}).Error
		_ = db.Where("owner = ?", owner).Delete(&HistoryRecord{}).Error
	})
	const jobs = 6
	for i := 0; i < jobs; i++ {
		if _, err := q.Enqueue(ctx, owner, "ad-skit", fmt.Sprintf("key-%02d", i), json.RawMessage(`{"text":"x"}`)); err != nil {
			t.Fatalf("enqueue %d: %v", i, err)
		}
	}
	claimed := concurrentClaims(t, ctx, 12, q.Claim)
	seen := map[string]bool{}
	for _, job := range claimed {
		if job == nil {
			continue
		}
		if job.Owner != owner {
			continue
		}
		if seen[job.ID] {
			t.Fatalf("duplicate claim for job %s", job.ID)
		}
		seen[job.ID] = true
	}
	if len(seen) != jobs {
		t.Fatalf("claimed %d unique jobs, want %d", len(seen), jobs)
	}
}
