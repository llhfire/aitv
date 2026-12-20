package oneclick

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestPlanHitEditSegmentsWholeSecondRules(t *testing.T) {
	cases := []struct {
		name    string
		spans   []EditHitSpan
		total   int
		cuts    []int
		want    []EditHitSpan
		wantErr bool
	}{
		{
			name:  "short hit expands forward with context",
			spans: []EditHitSpan{{StartSec: 4, EndSec: 5}},
			total: 29,
			want:  []EditHitSpan{{StartSec: 4, EndSec: 8}},
		},
		{
			name:  "short hit at end expands backward",
			spans: []EditHitSpan{{StartSec: 27, EndSec: 29}},
			total: 29,
			want:  []EditHitSpan{{StartSec: 25, EndSec: 29}},
		},
		{
			name:  "overlapping expanded spans merge",
			spans: []EditHitSpan{{StartSec: 4, EndSec: 5}, {StartSec: 7, EndSec: 11}},
			total: 29,
			want:  []EditHitSpan{{StartSec: 4, EndSec: 11}},
		},
		{
			name:  "touching hits merge",
			spans: []EditHitSpan{{StartSec: 0, EndSec: 2}, {StartSec: 2, EndSec: 5}},
			total: 29,
			want:  []EditHitSpan{{StartSec: 0, EndSec: 5}},
		},
		{
			name:  "continuous one-take hit stays whole",
			spans: []EditHitSpan{{StartSec: 0, EndSec: 15}},
			total: 29,
			want:  []EditHitSpan{{StartSec: 0, EndSec: 15}},
		},
		{
			name:  "one-take hit up to provider limit stays whole",
			spans: []EditHitSpan{{StartSec: 0, EndSec: 29}},
			total: 29,
			want:  []EditHitSpan{{StartSec: 0, EndSec: 29}},
		},
		{
			name:  "one-take hit over provider limit splits balanced",
			spans: []EditHitSpan{{StartSec: 0, EndSec: 35}},
			total: 35,
			want:  []EditHitSpan{{StartSec: 0, EndSec: 18}, {StartSec: 18, EndSec: 35}},
		},
		{
			name:  "multi-shot hit splits at camera cuts",
			spans: []EditHitSpan{{StartSec: 0, EndSec: 15}},
			total: 29,
			cuts:  []int{4, 8, 12},
			want:  []EditHitSpan{{StartSec: 0, EndSec: 4}, {StartSec: 4, EndSec: 8}, {StartSec: 8, EndSec: 15}},
		},
		{
			name:  "short shot pieces group into valid segments",
			spans: []EditHitSpan{{StartSec: 0, EndSec: 15}},
			total: 29,
			cuts:  []int{2, 7, 10},
			want:  []EditHitSpan{{StartSec: 0, EndSec: 7}, {StartSec: 7, EndSec: 15}},
		},
		{
			name:  "infeasible shot grouping falls back to balanced split",
			spans: []EditHitSpan{{StartSec: 0, EndSec: 33}},
			total: 40,
			cuts:  []int{30},
			want:  []EditHitSpan{{StartSec: 0, EndSec: 17}, {StartSec: 17, EndSec: 33}},
		},
		{
			name:  "cuts outside hit range are ignored",
			spans: []EditHitSpan{{StartSec: 4, EndSec: 8}},
			total: 29,
			cuts:  []int{1, 10},
			want:  []EditHitSpan{{StartSec: 4, EndSec: 8}},
		},
		{
			name:  "tiny pieces around a cut merge back",
			spans: []EditHitSpan{{StartSec: 0, EndSec: 5}},
			total: 29,
			cuts:  []int{2},
			want:  []EditHitSpan{{StartSec: 0, EndSec: 5}},
		},
		{
			name:  "out of range spans are clamped and expanded",
			spans: []EditHitSpan{{StartSec: -2, EndSec: 1}, {StartSec: 28, EndSec: 40}},
			total: 29,
			want:  []EditHitSpan{{StartSec: 0, EndSec: 4}, {StartSec: 25, EndSec: 29}},
		},
		{
			name:    "no hits is a validation error",
			spans:   nil,
			total:   29,
			wantErr: true,
		},
		{
			name:    "too short source is rejected",
			spans:   []EditHitSpan{{StartSec: 0, EndSec: 3}},
			total:   3,
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := planHitEditSegments(tc.spans, tc.total, tc.cuts)
			if tc.wantErr {
				if err == nil || !errors.Is(err, ErrInvalid) {
					t.Fatalf("want validation error, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("segments = %#v want %#v", got, tc.want)
			}
		})
	}
}

func TestPlanHitEditSegmentsDoesNotSplitOneTakeByLegacyTargetEnv(t *testing.T) {
	t.Setenv("CREATIVE_EDIT_SEGMENT_SECONDS", "5")
	got, err := planHitEditSegments([]EditHitSpan{{StartSec: 0, EndSec: 15}}, 29, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []EditHitSpan{{StartSec: 0, EndSec: 15}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("segments = %#v want %#v", got, want)
	}
}

func TestPlanHitEditSegmentsBoundsFragmentedPlans(t *testing.T) {
	var spans []EditHitSpan
	for second := 0; second < 75; second += 5 {
		spans = append(spans, EditHitSpan{StartSec: second, EndSec: second + 1})
	}
	got, err := planHitEditSegments(spans, 80, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || len(got) > maxLongSegments {
		t.Fatalf("segment count %d exceeds policy", len(got))
	}
	previousEnd := -1
	for _, segment := range got {
		length := segment.EndSec - segment.StartSec
		if length < segmentMinSec || length > hitEditSegmentMaxSec {
			t.Fatalf("invalid segment length %d in %#v", length, got)
		}
		if segment.StartSec < previousEnd {
			t.Fatalf("overlapping segments %#v", got)
		}
		previousEnd = segment.EndSec
	}
	for _, span := range spans {
		covered := false
		for _, segment := range got {
			if span.StartSec >= segment.StartSec && span.EndSec <= segment.EndSec {
				covered = true
				break
			}
		}
		if !covered {
			t.Fatalf("hit span %#v not covered by %#v", span, got)
		}
	}
}

type countingHitDetector struct {
	calls int
	plan  EditHitPlan
	err   error
}

func (d *countingHitDetector) DetectHits(context.Context, EditHitRequest) (EditHitPlan, error) {
	d.calls++
	return d.plan, d.err
}

func TestCachedEditHitPlannerReusesPersistedSpans(t *testing.T) {
	q := fixture(t)
	detector := &countingHitDetector{plan: EditHitPlan{
		Spans:      []EditHitSpan{{StartSec: 4, EndSec: 9}},
		ShotFrames: []int{187},
	}}
	planner, err := NewCachedEditHitPlanner(q.db, detector)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	request := EditHitRequest{Owner: "user-a", SourceVideo: "source", ImageRefs: []string{"product"}, Prompt: "替换女人手里的大礼盒", Duration: 29}
	first, err := planner.PlanHits(ctx, request)
	if err != nil || !reflect.DeepEqual(first, detector.plan) {
		t.Fatalf("first plan = %#v err=%v", first, err)
	}
	second, err := planner.PlanHits(ctx, request)
	if err != nil || !reflect.DeepEqual(second, first) {
		t.Fatalf("cached plan = %#v err=%v", second, err)
	}
	if detector.calls != 1 {
		t.Fatalf("detector calls = %d want 1", detector.calls)
	}
	// Different prompt or owner must not reuse another analysis.
	otherPrompt := request
	otherPrompt.Prompt = "替换小包装"
	if _, err = planner.PlanHits(ctx, otherPrompt); err != nil {
		t.Fatal(err)
	}
	otherOwner := request
	otherOwner.Owner = "user-b"
	if _, err = planner.PlanHits(ctx, otherOwner); err != nil {
		t.Fatal(err)
	}
	if detector.calls != 3 {
		t.Fatalf("detector calls = %d want 3", detector.calls)
	}
	// Reopening the planner (new process) still reuses the persisted plan.
	reopened, err := NewCachedEditHitPlanner(q.db, detector)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := reopened.PlanHits(ctx, request); err != nil || !reflect.DeepEqual(got, first) {
		t.Fatalf("reopened plan = %#v err=%v", got, err)
	}
	if detector.calls != 3 {
		t.Fatalf("persisted cache missed, calls=%d", detector.calls)
	}
	if _, err = planner.PlanHits(ctx, EditHitRequest{Owner: "bad owner", SourceVideo: "source"}); err == nil {
		t.Fatal("invalid request accepted")
	}
}
