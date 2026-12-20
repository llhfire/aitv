package oneclick

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestReplicaRestoredCaptionKeepsVerifiedTrack(t *testing.T) {
	ctx := context.Background()
	_, q := newLongBudgetFixture(t, 500, 4)
	if err := q.db.AutoMigrate(&Step{}, &HistoryRecord{}); err != nil {
		t.Fatal(err)
	}
	job := &Job{ID: "replay", Owner: "user-a"}
	m := trialMedia{&replicaTestMedia{}}
	e := Executor{Composer: m, Queue: q}
	sh := ReplicaShot{Index: 1, SourceIndex: 2, Kind: "video", Mode: "edit", Captions: true, EditWindow: EditWindow{49, 126}}
	bases := []string{"base-original-4", "base-original-70"}
	tracking, err := m.TrackReplicaProducts(ctx, job.Owner, bases, "product", "换包装")
	if err != nil {
		t.Fatal(err)
	}
	saved := replicaTrackRecord{Shot: 2, Start: 49, Indices: []int{4, 70}, Bases: bases, Product: "product", Tracking: tracking}
	row := HistoryRecord{ID: "history", JobID: job.ID, Owner: job.Owner, Stage: "reference-review-01", Status: replicaEvidence}
	put := func() {
		b, err := json.Marshal(saved)
		if err != nil {
			t.Fatal(err)
		}
		row.Message = string(b)
		if err := q.db.Save(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	put()
	check := func(input, product string, ok bool) {
		t.Helper()
		indices, ids, prior, err := e.replicaBases(ctx, job, sh, product, input, "cleaned", 2)
		if ok {
			if err != nil || prior == nil || !slices.Equal(indices, saved.Indices) || !slices.Equal(ids, bases) {
				t.Fatalf("lost saved track %v %v %v", indices, ids, err)
			}
		} else if err == nil || prior != nil {
			t.Fatal("accepted unrelated keyframes")
		}
	}
	check("original", "product", false)
	step := Step{Owner: job.Owner, JobID: job.ID, Name: "replica-video-01", Status: "ready", ResourceID: "raw"}
	if err := q.db.Create(&step).Error; err != nil {
		t.Fatal(err)
	}
	check("original", "product", true)
	for _, tc := range []struct {
		status, receipt string
		ok              bool
	}{
		{"submitting", "", false},
		{"submitted", "", false},
		{"submitted", "invalid receipt", false},
		{"submitted", "external-1", true},
	} {
		if err := q.db.Model(&step).Updates(map[string]any{"status": tc.status, "external_id": tc.receipt, "resource_id": ""}).Error; err != nil {
			t.Fatal(err)
		}
		check("original", "product", tc.ok)
	}
	check("foreign", "product", false)
	check("original", "changed", false)
	sh.Mode = "reference"
	check("original", "product", false)
	sh.Mode = "edit"
	saved.Bases = []string{"base-original-4", "base-cleaned-70"}
	put()
	check("original", "product", false)
	saved.Indices = []int{4, 77}
	saved.Bases = []string{"base-original-4", "base-original-77"}
	put()
	check("original", "product", false)
}

func TestTrackedPromptUsesScreenCoordinates(t *testing.T) {
	item := ReplicaTrackItem{ID: 1, Anchor: "右手圆盒", Face: "盖面", Occlusion: "指尖", Box: [4]int{94, 388, 540, 632}}
	other := ReplicaTrackItem{ID: 2, Anchor: "左手圆盒", Face: "底面", Occlusion: "无", Box: [4]int{620, 180, 940, 480}}
	track := ReplicaTracking{Frames: []ReplicaTrackFrame{{Frame: 1, Pose: "双手举盒", Items: []ReplicaTrackItem{item, other}}, {Frame: 2, Pose: "右手遮挡", Items: []ReplicaTrackItem{other}}}}
	indices := []int{10, 68}
	motion := trackedPrompt("编辑", track, indices, -1)
	for _, v := range []string{"0.333秒", "#1 右手圆盒位于左中（中心31.7%,51.0%，宽44.6%高24.4%）", "#2 左手圆盒位于右上（中心78.0%,33.0%，宽32.0%高30.0%）", "2.267秒，右手遮挡"} {
		if !strings.Contains(motion, v) {
			t.Fatal("wrong time, identity or scale", motion)
		}
	}
	still := trackedPrompt("定帧", track, indices, 1)
	if strings.Contains(still, "右手圆盒") || !strings.Contains(still, "左手圆盒") {
		t.Fatal(still)
	}
	compact := trackInstruction(track, indices, -1, false)
	prefix := strings.Repeat("x", 12000-len(compact))
	if got := trackedPrompt(prefix, track, indices, -1); got != prefix+compact {
		t.Fatal("partial geometry or missing object")
	}
	if got := trackedPrompt(prefix+"x", track, indices, -1); got != "" {
		t.Fatal("overflowed prompt")
	}
}
