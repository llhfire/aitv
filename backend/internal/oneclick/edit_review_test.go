package oneclick

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/jpeg"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEditReviewSamplesOnlyRetainedWindows(t *testing.T) {
	windows := []EditWindow{{45, 100}, {100, 164}, {199, 200}}
	indices, err := editReviewIndices(8, windows)
	if err != nil {
		t.Fatal(err)
	}
	for _, edge := range []int{45, 99, 100, 163, 199} {
		if !slices.Contains(indices, edge) {
			t.Fatalf("missing boundary frame %d in %v", edge, indices)
		}
	}
	for i, frame := range indices {
		if frame < 45 || (frame >= 164 && frame != 199) || (i > 0 && frame <= indices[i-1]) {
			t.Fatalf("incorrectly sampled padding or unordered frame %d in %v", frame, indices)
		}
	}
	for _, invalid := range [][]EditWindow{{{-1, 1}}, {{1, 1}}, {{1, 2}, {1, 10}}, {{0, 241}}} {
		if _, err := editReviewIndices(8, invalid); err == nil {
			t.Errorf("accepted invalid ranges %v", invalid)
		}
	}
	for _, duration := range []float64{math.NaN(), math.Inf(1), 0, 181} {
		if _, err := editReviewIndices(duration, nil); err == nil {
			t.Errorf("accepted invalid duration %v", duration)
		}
	}
	indices, err = editReviewIndices(31.533333, nil)
	if err != nil || len(indices) > editHitMaxFrames || indices[0] != 0 || indices[len(indices)-1] != 945 {
		t.Fatalf("fractional source lost coverage: %v, %v", indices, err)
	}
}

func TestEditReviewRejectsInvalidOrSensitiveVerdicts(t *testing.T) {
	frames := []editHitFrame{{Index: 1, Time: 0.4}}
	for _, results := range [][]hitFrameResult{nil, {{Index: 2, Reason: "通过"}}, {{Index: 1}}, {{Index: 1, Reason: "人物出框"}}} {
		if review, err := editReviewVerdict(frames, results); err == nil || review.Passed {
			t.Errorf("accepted incomplete or contradictory verdict %v", results)
		}
	}
	review, err := editReviewVerdict(frames, []hitFrameResult{{Index: 1, Hit: true, Reason: "字幕内容或时序变化、https://example.invalid/private、目标漏改"}})
	if err != nil || review.Passed || !slices.Equal(review.Issues, []string{"0.40 秒 字幕内容或时序变化", "0.40 秒 无法确认", "0.40 秒 目标漏改"}) {
		t.Fatalf("unexpected diagnostic %v %v", review, err)
	}
}

func TestReviewEditPairedVideo(t *testing.T) {
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{
		"original":  {data: makeEditHitTestShotVideo(t, t.TempDir(), 8), kind: "video", mime: "video/mp4"},
		"candidate": {data: makeEditHitTestVideo(t, t.TempDir(), 8), kind: "video", mime: "video/mp4"},
		"pack":      {data: makeEditHitTestPNG(t), kind: "image", mime: "image/png"},
	}}
	var calls atomic.Int32
	var mode atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/chat/completions" || r.Method != http.MethodPost {
			t.Error("unexpected endpoint")
		}
		record := decodeHitRequest(t, r)
		if record.model != "qwen4-max" || record.auth != "Bearer fixture-key" || record.images != len(record.frames)+1 || len(record.frames) > editHitBatchFrames || !bytes.Contains(record.rawBody, []byte("只换礼盒")) {
			t.Error("wrong model, credentials, reference or batch")
		}
		switch mode.Load() {
		case 1:
			http.Error(w, "upstream private-message", http.StatusServiceUnavailable)
			return
		case 2:
			_, _ = io.WriteString(w, encodeHitChatResponse(t, `{"results":[]}`))
			return
		}
		results := make([]map[string]any, 0, len(record.frames))
		for i, sec := range record.frames {
			reason := "通过"
			if mode.Load() == 0 && sec == 1 {
				reason = "人物出框、口型或说话动作变化"
			}
			if mode.Load() == 0 && sec >= 6 {
				reason = "非目标误改"
			}
			results = append(results, map[string]any{"frame": i, "hit": reason != "通过", "reason": reason})
		}
		raw, _ := json.Marshal(map[string]any{"results": results})
		_, _ = io.WriteString(w, encodeHitChatResponse(t, string(raw)))
	}))
	defer server.Close()
	d, err := NewQwenEditHitDetector(editHitTestModels{endpoint: server.URL + "/v1", secret: "fixture-key"}, store)
	if err != nil {
		t.Fatal(err)
	}
	d.Client = server.Client()
	req := EditReviewRequest{Owner: "user-a", SourceVideo: "original", EditedVideo: "candidate", Prompt: "只换礼盒", ImageRefs: []string{"pack"}, Duration: 8, Windows: []EditWindow{{30, 120}, {180, 240}}}
	ctx := context.Background()
	for _, mutate := range []func(*EditReviewRequest){
		func(q *EditReviewRequest) { q.Owner = "user-b" },
		func(q *EditReviewRequest) { q.EditedVideo = "missing" },
		func(q *EditReviewRequest) { q.ImageRefs = []string{"original"} },
		func(q *EditReviewRequest) { q.SourceVideo = "pack" },
		func(q *EditReviewRequest) { q.Duration, q.Windows = 9, nil }, // Neither clip covers the requested end.
	} {
		bad := req
		mutate(&bad)
		if result, err := d.ReviewEdit(ctx, bad); err == nil || result.Passed {
			t.Fatal("accepted invalid owned input")
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := d.ReviewEdit(cancelled, req); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	if calls.Load() != 0 {
		t.Fatal("invalid input reached model")
	}
	// Inspect decoded JPEG pixels from the real FFmpeg output. The left
	// half changes from white to black, the right stays gray.
	pairs, err := d.reviewPairs(ctx, req, []int{30, 180})
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range pairs {
		data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(f.Data, "data:image/jpeg;base64,"))
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		w, h := img.Bounds().Dx(), img.Bounds().Dy()
		l, _, _, _ := img.At(w/4, h/2).RGBA()
		right, _, _, _ := img.At(w*3/4, h/2).RGBA()
		if w != 2*h || (i == 0 && l < 60000) || (i == 1 && l > 5000) || right < 28000 || right > 38000 {
			t.Fatalf("clip sides or timing mixed up at %v: %d %d", f.Time, l, right)
		}
	}
	result, err := d.ReviewEdit(ctx, req)
	if err != nil || result.Passed || !slices.Equal(result.Issues, []string{"1.00 秒 人物出框", "1.00 秒 口型或说话动作变化", "6.00 秒 非目标误改"}) {
		t.Fatalf("failed to identify issues: %+v %v", result, err)
	}
	mode.Store(3)
	// The source switches from white to black, the candidate remains gray.
	// A model willing to approve everything must not waive the missing cut.
	req.Windows = []EditWindow{{0, 120}, {120, 240}}
	blockedAt := calls.Load()
	result, err = d.ReviewEdit(ctx, req)
	if err != nil || result.Passed || !slices.Equal(result.Issues, []string{"4.00 秒 原片切点缺失"}) || calls.Load() != blockedAt {
		t.Fatalf("missing shot reached visual approval: %+v %v", result, err)
	}
	req.Windows = nil
	before := calls.Load()
	result, err = d.ReviewEdit(ctx, req)
	if err != nil || !result.Passed || len(result.Issues) != 0 || calls.Load()-before < 2 {
		t.Fatalf("unexpected multibatch verdict %+v %v", result, err)
	}
	req.Windows = []EditWindow{{1, 30}}
	for _, pending := range []int32{1, 2} {
		mode.Store(pending)
		before = calls.Load()
		result, err = d.ReviewEdit(ctx, req)
		if err == nil || result.Passed || strings.Contains(err.Error(), "private-message") || calls.Load() != before+1 {
			t.Fatalf("did not safely stop review on bad response: %+v %v", result, err)
		}
	}
}

func TestEditReviewCheckCuts(t *testing.T) {
	windows := []EditWindow{{11, 79}, {79, 227}, {249, 265}, {265, 290}}
	for _, tt := range []struct {
		cuts []int
		pass bool
	}{
		{[]int{5, 11, 78, 227, 230, 249, 267, 300}, true},
		{[]int{146, 265}, false},
		{[]int{79, 100, 265}, false},
		{[]int{79}, false},
		{[]int{77, 263}, true},
		{[]int{79, 270}, false},
	} {
		if err := checkEditCuts(windows, tt.cuts); (err == nil) != tt.pass {
			t.Errorf("cuts %v: %v", tt.cuts, err)
		}
	}
}
