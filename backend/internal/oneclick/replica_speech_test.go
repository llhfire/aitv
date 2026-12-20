package oneclick

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"infinite-canvas/backend/internal/creativestudio"
)

func TestReplicaSpeechFrameBoundary(t *testing.T) {
	shots := replicaTimeline([]EditWindow{{0, 3}, {3, 74}, {74, 90}, {100, 290}}, 290, nil)
	routeEnhancedShots(shots, []int{2, 74, 90, 99})
	if shots[0].Mode != "" || shots[1].Mode != "reference" || shots[1].Keyframes != 2 ||
		shots[2].Mode != "edit" || shots[2].Keyframes != 2 || shots[3].Mode != "" || shots[4].Keyframes != 3 {
		t.Fatalf("speech must stay in the matching dynamic shot: %+v", shots)
	}
}

func TestReplicaSpeechQuote(t *testing.T) {
	video := makeEditHitTestShotVideo(t, t.TempDir(), 12)
	verifySpeechQuote(t, video, makeEditHitTestPNG(t), 12, []int{1}, func(seconds float64) (bool, bool, bool) {
		// Second shot has the two signals in *different* samples.
		// Third shot only shows a face. Neither is speaking evidence.
		return true, seconds < 5 || seconds >= 8, seconds < 4 || seconds >= 5 && seconds < 8
	})
}

// Optional 946-frame project fixture. FFmpeg reads the original media and
// detects its camera cuts. Only the vision observations are replayed locally.
func TestReplicaSpeechLocalFootage(t *testing.T) {
	path := os.Getenv("REPLICA_SPEECH_VIDEO")
	if path == "" {
		t.Skip("set REPLICA_SPEECH_VIDEO and REPLICA_SPEECH_IMAGE for the 946-frame fixture")
	}
	video, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	image, err := os.ReadFile(os.Getenv("REPLICA_SPEECH_IMAGE"))
	if err != nil {
		t.Fatal(err)
	}
	verifySpeechQuote(t, video, image, 946.0/editFPS, []int{2, 7}, func(seconds float64) (bool, bool, bool) {
		hit := seconds < 15 || seconds >= 27
		face := seconds < 7 || seconds >= 27 && seconds < 28 || seconds >= 30
		return hit, face, seconds >= 3 && seconds < 7 || seconds >= 30
	})
}

func verifySpeechQuote(t *testing.T, video, product []byte, duration float64, edits []int, classify func(float64) (bool, bool, bool)) {
	t.Helper()
	ctx := context.Background()
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{
		"source": {data: video, kind: "video", mime: "video/mp4"},
		"gift":   {data: product, kind: "image", mime: "image/png"},
	}}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		batch := decodeHitRequest(t, r)
		if len(batch.frames) == 0 || batch.images != len(batch.frames)+1 || !strings.Contains(batch.texts[0], "faceVisible") || !strings.Contains(batch.texts[0], "speaking") {
			t.Error("expected speech and product analysis on the same samples")
		}
		var results []map[string]any
		for i, second := range batch.frames {
			hit, face, speaking := classify(second)
			results = append(results, map[string]any{"frame": i, "hit": hit, "faceVisible": face, "speaking": speaking})
		}
		reply, _ := json.Marshal(map[string]any{"results": results})
		_, _ = io.WriteString(w, encodeHitChatResponse(t, string(reply)))
	}))
	defer server.Close()
	detector, err := NewQwenEditHitDetector(editHitTestModels{endpoint: server.URL, secret: "fixture"}, store)
	if err != nil {
		t.Fatal(err)
	}
	detector.Client = server.Client()
	svc, q := newLongBudgetFixture(t, 1000, duration)
	svc.EditPlanner, err = NewCachedEditHitPlanner(q.db, detector)
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		q.db.Create(&creativestudio.StagePrice{Stage: "image_edit", Amount: 5, Version: 1, UpdatedBy: "system"}).Error,
		q.db.Create(&creativestudio.StageModel{Stage: "image_edit", Model: "fixture", Endpoint: "https://provider.example", EncryptedKey: "fixture", Version: 1, Verified: true, UpdatedBy: "system"}).Error,
		q.db.Model(&creativestudio.StageModel{}).Where("stage in ?", []string{"video_generate", "video_edit"}).Update("model", creativestudio.ManagedVideoStandard).Error,
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	var in map[string]any
	if err := json.Unmarshal([]byte(replicaQuoteExample), &in); err != nil {
		t.Fatal(err)
	}
	in["replicaEnhanced"] = true
	raw, _ := json.Marshal(in)
	quote, lines, err := svc.Quote(ctx, "user-a", "ad-reference", raw)
	if err != nil {
		t.Fatal(err)
	}
	shots := replicaShotsFromInput(quote.Input)
	for _, s := range shots {
		t.Logf("shot %d [%d,%d) %s %s, images=%d", s.Index, s.StartFrame, s.EndFrame, s.Kind, s.Mode, s.Keyframes)
		if s.Kind != "video" {
			continue
		}
		if !s.Captions || (s.Mode == "edit") != slices.Contains(edits, s.Index) {
			t.Fatalf("unexpected shot %+v", s)
		}
	}
	var edited, images int
	for _, line := range lines {
		switch line.Stage {
		case "video_edit":
			edited++
		case "image_edit":
			images++
		}
	}
	var expectedImages int
	for _, s := range shots {
		if s.Kind == "still" {
			expectedImages++
		}
		if s.Mode == "reference" || s.Mode == "edit" {
			expectedImages += s.Keyframes
		}
	}
	if edited != len(edits) || images != expectedImages || images == 0 {
		t.Fatalf("wrong prices: edits=%d images=%d", edited, images)
	}
	// No second model call, including reopening the analysis from SQLite.
	server.Close()
	second, _, err := svc.Quote(ctx, "user-a", "ad-reference", raw)
	if err != nil || !reflect.DeepEqual(shots, replicaShotsFromInput(second.Input)) {
		t.Fatalf("inconsistent cache hit: %v", err)
	}
	svc.EditPlanner = nil
	job, err := svc.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(shots, replicaShotsFromInput(job.Input)) {
		t.Fatal("confirmation rerouted a frozen quote")
	}
	// A manual reference trial overrides a parent's speech edit.
	trial, _ := json.Marshal(map[string]any{"referenceMode": "replica", "replicaTrial": map[string]any{
		"sourceJobId": job.ID, "shots": []trialSelection{{Index: edits[0], Mode: "reference", Keyframes: 2, Captions: true}},
	}})
	manual, _, err := svc.Quote(ctx, "user-a", "ad-reference", trial)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(replicaShotsFromInput(manual.Input), func(s ReplicaShot) bool {
		return s.SourceIndex == edits[0] && s.Mode == "reference" && s.Keyframes == 2
	}) {
		t.Fatal("manual trial was overridden")
	}
	t.Logf("vision batches=%d, video_edit=%d, image_edit=%d, cached quote and manual override verified", calls.Load(), edited, images)
}

func TestReplicaSpeechLegacyAndIncompleteEvidence(t *testing.T) {
	request := EditHitRequest{Owner: "user-a", SourceVideo: "source", Duration: 12}
	before := editHitCacheKey(request)
	request.DetectSpeech = true
	if before == editHitCacheKey(request) {
		t.Fatal("legacy cached product-only observations must not mask speech analysis")
	}
	observations, err := parseHitResults(`{"results":[
		{"frame":4,"hit":true,"faceVisible":true,"speaking":true},
		{"frame":3,"hit":true,"faceVisible":true,"speaking":"true"},
		{"frame":2,"hit":true,"speaking":true},
		{"frame":1,"hit":true,"reason":"口播"}
	]}`, []editHitFrame{{Index: 1}, {Index: 2}, {Index: 3}, {Index: 4}})
	if err != nil {
		t.Fatal(err)
	}
	for i, observation := range observations {
		if observation.Speaking != (i == 3) || observation.Index != i+1 {
			t.Fatalf("wrong joint evidence %+v", observation)
		}
	}
	in := replicaInput{ReferenceMode: "replica", ReferenceVideo: "source", ProductRefs: []string{"gift"}, ProductNote: "只换大礼盒印刷", Enhanced: true,
		Shots: []ReplicaShot{{EditWindow: EditWindow{0, 360}, Index: 1, Kind: "video", Mode: "reference", Keyframes: 3, Seconds: 12, Captions: true}},
	}
	for _, enhanced := range []bool{true, false} {
		if !enhanced {
			in.Enhanced = false
			in.Shots[0].Mode, in.Shots[0].Keyframes, in.Shots[0].Captions = "", 0, false
		}
		raw, _ := json.Marshal(in)
		plan, err := resolveReplicaPlan(context.Background(), "user-a", raw, durationAssets{duration: 12}, nil)
		if err != nil || !reflect.DeepEqual(plan.ReplicaShots, in.Shots) {
			t.Fatalf("frozen legacy plan changed %+v, %v", plan.ReplicaShots, err)
		}
	}
}
