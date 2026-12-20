package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type failedReview27 struct{ calls int }

func (f *failedReview27) ReviewEdit(_ context.Context, _ EditReviewRequest) (EditReviewResult, error) {
	f.calls++
	return incompleteReview([]editHitFrame{{Index: 1}, {Index: 2}}, []hitFrameResult{{Index: 1, Hit: true, Reason: "人物出框、fixture-secret"}, {}}, errors.New("private-raw"))
}
func TestReviewHistory27(t *testing.T) {
	ctx := context.Background()
	budget, q := newLongBudgetFixture(t, 100, 29)
	budget.EditPlanner = &staticEditHitPlanner{spans: []EditHitSpan{{StartSec: 7, EndSec: 12}}, shotCuts: []int{221}}
	quote, _, err := budget.Quote(ctx, "user-a", "ad-reference", json.RawMessage(`{"referenceMode":"edit","referenceVideo":"video","editMask":"mask","editCorrection":"repair","productRefs":["product"],"audioRefs":["audio"],"productNote":"替换包装"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = budget.Confirm(ctx, "user-a", quote.ID); err != nil {
		t.Fatal(err)
	}
	job, err := q.ClaimQuoted(ctx, time.Minute)
	if err != nil || job == nil {
		t.Fatal(err)
	}
	f := &failedReview27{}
	e := &Executor{Queue: q, EditReviewer: f}
	p := videoPlan{EditSegments: []EditHitSpan{{StartSec: 7, EndSec: 12}}}
	p.layers.Correction = "repair"
	err = e.reviewEdits(ctx, job, p, []string{"source"}, []string{"candidate"}, nil, "替换包装")
	if err == nil || f.calls != 1 || !strings.Contains(err.Error(), "人物出框") {
		t.Fatalf("unexpected retry or missing evidence %d %v", f.calls, err)
	}
	v, cause := f.ReviewEdit(ctx, EditReviewRequest{})
	if ok, err := e.replicaVerdict(ctx, job, 1, "视频", v, cause); err != nil || ok {
		t.Fatal("replica not blocked", err)
	}
	var rows []HistoryRecord
	if err = q.db.Where("job_id=? AND status=?", job.ID, "review_blocked").Find(&rows).Error; err != nil || len(rows) != 2 {
		t.Fatal("missing history", err, len(rows))
	}
	for _, r := range rows {
		if !strings.Contains(r.Message, "已完成批次") || !strings.Contains(r.Message, "人物出框") || !strings.Contains(r.Message, "无法确认") || strings.Contains(r.Message, "fixture-secret") || strings.Contains(r.Message, "private-raw") {
			t.Fatal("missing or unsafe evidence")
		}
	}
}
