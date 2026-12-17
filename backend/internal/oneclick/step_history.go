package oneclick

import (
	"context"
	"time"
)

// StepHistory reports only persisted timestamps; start is when the step was
// journaled, not necessarily the instant the HTTP request left this server.
// Completion follows validation and storage, so it is not an upstream latency.
type StepHistory struct {
	Name                 string     `json:"name"`
	Status               string     `json:"status"`
	StartedAt            time.Time  `json:"startedAt"`
	SubmissionRecordedAt *time.Time `json:"submissionRecordedAt,omitempty"`
	FinishedAt           *time.Time `json:"finishedAt,omitempty"`
	ElapsedMillis        *int64     `json:"elapsedMillis,omitempty"`
}

func (q *Queue) StepHistory(ctx context.Context, owner, id string) ([]StepHistory, error) {
	if _, err := q.Get(ctx, owner, id); err != nil {
		return nil, err
	}
	result := []StepHistory{}
	if !q.db.Migrator().HasTable(&Step{}) {
		return result, nil
	}
	var steps []Step
	if err := q.db.WithContext(ctx).Where("owner=? AND job_id=?", owner, id).Order("created_at,name").Limit(500).Find(&steps).Error; err != nil {
		return nil, err
	}
	var events []Event
	if err := q.db.WithContext(ctx).Where("owner=? AND job_id=? AND status=?", owner, id, "submitted").Order("created_at,id").Limit(500).Find(&events).Error; err != nil {
		return nil, err
	}
	submissions := make(map[string]time.Time)
	for _, event := range events {
		if _, ok := submissions[event.Stage]; !ok {
			submissions[event.Stage] = event.CreatedAt
		}
	}
	for _, step := range steps {
		item := StepHistory{Name: step.Name, Status: step.Status, StartedAt: step.CreatedAt}
		if t, ok := submissions[step.Name]; ok {
			item.SubmissionRecordedAt = &t
		}
		if (step.Status == "ready" || step.Status == "failed") && !step.CreatedAt.IsZero() && !step.UpdatedAt.IsZero() && !step.UpdatedAt.Before(step.CreatedAt) {
			t := step.UpdatedAt
			duration := t.Sub(step.CreatedAt).Milliseconds()
			item.FinishedAt = &t
			item.ElapsedMillis = &duration
		}
		result = append(result, item)
	}
	return result, nil
}
