package oneclick

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/creativestudio"
)

const replicaQuoteExample = `{"referenceMode":"replica","referenceVideo":"source","productRefs":["gift"],"productNote":"只换大礼盒印刷"}`

func TestReplicaQuoteFreezesEveryCutAndPricesOnlyRequests(t *testing.T) {
	ctx := context.Background()
	const duration = 946.0 / editFPS
	svc, queue := newLongBudgetFixture(t, 500, duration)
	planHits := &staticEditHitPlanner{
		spans:    []EditHitSpan{{0, 15}, {27, 32}},
		shotCuts: []int{3, 221, 289, 437, 477, 500, 534, 559, 591, 616, 642, 677, 708, 747, 799, 839, 889},
	}
	svc.EditPlanner = planHits
	if err := queue.db.Create(&creativestudio.StagePrice{Stage: "image_edit", Amount: 8, Version: 1, UpdatedBy: "system"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := queue.db.Create(&creativestudio.StageModel{Stage: "image_edit", Model: "fixture", Endpoint: "https://provider.example", EncryptedKey: "fixture", Version: 1, Verified: true, UpdatedBy: "system"}).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Quote(ctx, "user-a", "ad-reference", json.RawMessage(replicaQuoteExample)); err == nil {
		t.Fatal("unapproved video stage accepted")
	}
	if err := queue.db.Model(&creativestudio.StageModel{}).Where("stage = ?", "video_generate").Update("model", creativestudio.ManagedVideoStandard).Error; err != nil {
		t.Fatal(err)
	}
	quote, lines, err := svc.Quote(ctx, "user-a", "ad-reference", json.RawMessage(replicaQuoteExample))
	if err != nil {
		t.Fatal(err)
	}
	if quote.Total != 7*(10+8)+6*10+10 || len(lines) != 21 || len(quote.EditSegments) > 0 {
		t.Fatalf("total=%d lines=%+v", quote.Total, lines)
	}
	for _, line := range lines {
		if line.Name == "replica-video-01" || line.Stage == "video_edit" {
			t.Fatalf("billed wrong production path %+v", line)
		}
	}
	want := []ReplicaShot{
		{EditWindow: EditWindow{0, 3}, Kind: "still", Seconds: 0, Index: 1},
		{EditWindow: EditWindow{3, 221}, Kind: "video", Seconds: 8, Index: 2},
		{EditWindow: EditWindow{221, 289}, Kind: "video", Seconds: 4, Index: 3},
		{EditWindow: EditWindow{289, 437}, Kind: "video", Seconds: 5, Index: 4},
		{EditWindow: EditWindow{437, 799}, Kind: "pass", Seconds: 0, Index: 0},
		{EditWindow: EditWindow{799, 839}, Kind: "video", Seconds: 4, Index: 5},
		{EditWindow: EditWindow{839, 889}, Kind: "video", Seconds: 4, Index: 6},
		{EditWindow: EditWindow{889, 946}, Kind: "video", Seconds: 4, Index: 7},
	}
	var stored BudgetQuote
	if err := queue.db.Where("id = ?", quote.ID).Take(&stored).Error; err != nil {
		t.Fatal(err)
	}
	for _, offer := range []*BudgetQuote{quote, &stored} {
		w := httptest.NewRecorder()
		writeQuote(w, offer, lines)
		var out struct {
			Shots []ReplicaShot `json:"replicaShots"`
		}
		if json.Unmarshal(w.Body.Bytes(), &out) != nil || !reflect.DeepEqual(out.Shots, want) || strings.Contains(w.Body.String(), "_replicaShots") {
			t.Fatalf("wrong preview %+v", out)
		}
	}
	job, err := svc.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	calls := planHits.calls
	planHits.spans = nil
	plan, err := resolveVideoPlan(ctx, job.Owner, job.Kind, json.RawMessage(job.Input), svc.assets, planHits)
	if err != nil || planHits.calls != calls || !reflect.DeepEqual(plan.ReplicaShots, want) || !reflect.DeepEqual(plan.Segments, []int{0, 8, 4, 5, 4, 4, 4}) || !plan.replicaStill(0) || plan.replicaStill(1) {
		t.Fatalf("worker drift: %+v %v", plan, err)
	}
	for _, shot := range want {
		if shot.Index > 0 && !reflect.DeepEqual(plan.EditWindows[shot.Index-1], []EditWindow{shot.EditWindow}) {
			t.Fatalf("wrong source window %+v", shot)
		}
	}
	if _, err := resolveVideoPlan(ctx, job.Owner, job.Kind, json.RawMessage(job.Input), durationAssets{duration: 30}, planHits); err == nil {
		t.Fatal("mutated source duration accepted")
	}
}

func TestReplicaRejectsInvalidOrForgedInputsBeforeAnalysis(t *testing.T) {
	svc, _ := newLongBudgetFixture(t, 500, 10)
	planner := &staticEditHitPlanner{spans: []EditHitSpan{{0, 1}}}
	svc.EditPlanner = planner
	for _, field := range []string{
		`"referenceVideo":""`, `"referenceVideos":["video2"]`, `"productRefs":["product","second"]`, `"productRefs":[]`, `"productRefs":["source"]`, `"productNote":" "`,
		`"newVoice":true`, `"voiceText":"a"`, `"avatarRef":"actor"`, `"audioRefs":["sound"]`, `"editMask":"mask"`, `"editCorrection":"alt"`, `"duration":6`,
		`"_replicaShots":[{"startFrame":0,"endFrame":300,"kind":"video","seconds":10,"index":1}]`, `"_REPLICASHOTS":[]`,
	} {
		raw := json.RawMessage(strings.TrimSuffix(replicaQuoteExample, "}") + "," + field + "}")
		if _, _, err := svc.Quote(context.Background(), "user-a", "ad-reference", raw); err == nil || planner.calls != 0 {
			t.Fatalf("bad input reached analysis: %s", field)
		}
	}
}

func TestReplicaPromptBudgetCountsUTF8AndSeparator(t *testing.T) {
	planner := &staticEditHitPlanner{spans: []EditHitSpan{{0, 1}}}
	for _, suffix := range []string{"abc", "abcd"} {
		data, err := json.Marshal(map[string]any{
			"referenceMode": "replica", "referenceVideo": "source", "productRefs": []string{"item"},
			"productNote": strings.Repeat("换", 3332), "extraNote": suffix,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = resolveVideoPlan(context.Background(), "user-a", "ad-reference", data, durationAssets{duration: 12}, planner)
		if suffix == "abc" && err != nil || suffix == "abcd" && (err == nil || !strings.Contains(err.Error(), "预留")) || planner.calls != 1 {
			t.Fatalf("suffix %s error=%v planner calls=%d", suffix, err, planner.calls)
		}
	}
}

func TestReplicaSplitOnlyWhenRequiredAndNoFallbackToWholeVideo(t *testing.T) {
	cases := []struct {
		seconds   float64
		hits      *staticEditHitPlanner
		durations []int
	}{
		{15, &staticEditHitPlanner{spans: []EditHitSpan{{0, 15}}}, []int{15}},
		{30, &staticEditHitPlanner{spans: []EditHitSpan{{0, 30}}}, []int{30}},
		{30.1, &staticEditHitPlanner{spans: []EditHitSpan{{0, 31}}}, []int{16, 15}},
		{20, &staticEditHitPlanner{spans: []EditHitSpan{{0, 20}}, shotCuts: []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}}, nil},
		{20, &staticEditHitPlanner{}, nil},
	}
	for _, tc := range cases {
		p, err := resolveVideoPlan(context.Background(), "user-a", "ad-reference", json.RawMessage(replicaQuoteExample), durationAssets{duration: tc.seconds}, tc.hits)
		if (err == nil) != (tc.durations != nil) || !reflect.DeepEqual(p.Segments, tc.durations) {
			t.Fatalf("duration %.3f got %+v %v", tc.seconds, p, err)
		}
	}
}
