package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestStepHistoryUsesPersistedTimesAndScopesOwner(t *testing.T) {
	q := fixture(t)
	ctx := context.Background()
	job, err := q.Enqueue(ctx, "user-a", "ad-skit", "history-test", json.RawMessage(`{"x":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.StepHistory(ctx, "user-b", job.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("cross owner step history allowed")
	}
	if list, err := q.StepHistory(ctx, "user-a", job.ID); err != nil || len(list) != 0 {
		t.Fatal("missing step table should be empty")
	}
	if err = q.db.AutoMigrate(&Step{}); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	end := start.Add(17 * time.Second)
	accepted := start.Add(3 * time.Second)
	rows := []Step{{JobID: job.ID, Name: "video", Owner: "user-a", Status: "ready", CreatedAt: start, UpdatedAt: end, TextOutput: "private output", ReservationID: "private"}, {JobID: job.ID, Name: "image", Owner: "user-a", Status: "submitted", CreatedAt: start.Add(time.Second), UpdatedAt: start.Add(4 * time.Second)}}
	for i := range rows {
		if err = q.db.Create(&rows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = q.db.Create(&Event{ID: "event-1", JobID: job.ID, Owner: "user-a", Stage: "video", Status: "submitted", ExternalID: "upstream", CreatedAt: accepted}).Error; err != nil {
		t.Fatal(err)
	}
	got, err := q.StepHistory(ctx, "user-a", job.ID)
	if err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	if got[0].Name != "video" || got[0].SubmissionRecordedAt == nil || !got[0].SubmissionRecordedAt.Equal(accepted) || got[0].FinishedAt == nil || got[0].ElapsedMillis == nil || *got[0].ElapsedMillis != 17000 {
		t.Fatalf("bad finished step: %+v", got[0])
	}
	if got[1].FinishedAt != nil || got[1].ElapsedMillis != nil || got[1].SubmissionRecordedAt != nil {
		t.Fatal("fabricated pending timestamps")
	}
	raw, _ := json.Marshal(got)
	if string(raw) == "" || containsSecret(string(raw)) {
		t.Fatal("private stage fields exposed")
	}
}

func containsSecret(s string) bool {
	return strings.Contains(s, "private") || strings.Contains(s, "upstream")
}
