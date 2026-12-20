package oneclick

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"sync"
	"testing"

	"infinite-canvas/backend/internal/model"
)

type editHitTestStoreItem struct {
	data []byte
	kind string
	mime string
}

type editHitTestStore struct {
	mu    sync.Mutex
	items map[string]editHitTestStoreItem
}

func (s *editHitTestStore) OpenStream(_ context.Context, owner, id string, max int64) (*model.Resource, io.ReadCloser, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[id]
	if !ok || owner != "user-a" || int64(len(item.data)) > max {
		return nil, nil, 0, errors.New("not found")
	}
	return &model.Resource{ID: id, UserID: owner, Kind: item.kind, MimeType: item.mime, Status: model.ResourceStatusReady, Size: int64(len(item.data))},
		io.NopCloser(bytes.NewReader(item.data)), int64(len(item.data)), nil
}

type editHitTestModels struct {
	endpoint string
	secret   string
}

func (m editHitTestModels) Resolve(_ context.Context, stage string) (ResolvedModel, error) {
	if stage != "vision" {
		return ResolvedModel{}, errors.New("unexpected stage")
	}
	return ResolvedModel{Stage: "vision", Model: "qwen4-max", Version: 1, Endpoint: m.endpoint, Secret: m.secret}, nil
}

func makeEditHitTestVideo(t *testing.T, dir string, seconds int) []byte {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	path := filepath.Join(dir, "source.mp4")
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-f", "lavfi", "-i", "color=c=gray:size=160x160:rate=10:duration="+strconv.Itoa(seconds),
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg encoding unavailable: %v %s", err, out)
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		t.Fatal("cannot read generated video")
	}
	return data
}

func makeEditHitTestShotVideo(t *testing.T, dir string, seconds int) []byte {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	path := filepath.Join(dir, "shots.mp4")
	colors := []string{"white", "black", "white"}
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}
	for _, color := range colors {
		args = append(args, "-f", "lavfi", "-i", "color=c="+color+":size=160x160:rate=10:duration=4")
	}
	args = append(args,
		"-filter_complex", "[0:v][1:v][2:v]concat=n=3:v=1:a=0[v]",
		"-map", "[v]", "-t", strconv.Itoa(seconds),
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", path)
	cmd := exec.Command(ffmpeg, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg encoding unavailable: %v %s", err, out)
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		t.Fatal("cannot read generated video")
	}
	return data
}

func makeEditHitTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type hitRequestRecord struct {
	model   string
	auth    string
	frames  map[int]float64
	images  int
	texts   []string
	rawBody []byte
}

var hitFrameLabel = regexp.MustCompile(`帧 (\d+)，时间 ([0-9.]+) 秒`)

func decodeHitRequest(t *testing.T, r *http.Request) hitRequestRecord {
	t.Helper()
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal("read request body")
	}
	var payload struct {
		Model    string `json:"model"`
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal(raw, &payload) != nil || len(payload.Messages) == 0 {
		t.Fatal("invalid model payload")
	}
	record := hitRequestRecord{model: payload.Model, auth: r.Header.Get("Authorization"), frames: map[int]float64{}, rawBody: raw}
	for _, message := range payload.Messages {
		var parts []map[string]any
		if json.Unmarshal(message.Content, &parts) != nil {
			continue
		}
		for _, part := range parts {
			switch part["type"] {
			case "text":
				text, _ := part["text"].(string)
				record.texts = append(record.texts, text)
				if match := hitFrameLabel.FindStringSubmatch(text); len(match) == 3 {
					index, _ := strconv.Atoi(match[1])
					timeSec, _ := strconv.ParseFloat(match[2], 64)
					record.frames[index] = timeSec
				}
			case "image_url":
				record.images++
			}
		}
	}
	return record
}

func encodeHitChatResponse(t *testing.T, content string) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"message": map[string]any{"content": content}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func hitResultsJSON(hitFor func(frame int, timeSec float64) bool, record hitRequestRecord) string {
	results := make([]map[string]any, 0, len(record.frames))
	frames := make([]int, 0, len(record.frames))
	for frame := range record.frames {
		frames = append(frames, frame)
	}
	sort.Ints(frames)
	for _, frame := range frames {
		timeSec := record.frames[frame]
		results = append(results, map[string]any{"frame": frame, "hit": hitFor(frame, timeSec), "reason": "测试判定"})
	}
	raw, _ := json.Marshal(map[string]any{"results": results})
	return string(raw)
}

func TestQwenEditHitDetectorReturnsWholeSecondSpans(t *testing.T) {
	dir := t.TempDir()
	video := makeEditHitTestVideo(t, dir, 6)
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{
		"source":  {data: video, kind: "video", mime: "video/mp4"},
		"product": {data: makeEditHitTestPNG(t), kind: "image", mime: "image/png"},
	}}
	var mu sync.Mutex
	var requests []hitRequestRecord
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture-key" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		record := decodeHitRequest(t, r)
		mu.Lock()
		requests = append(requests, record)
		mu.Unlock()
		content := hitResultsJSON(func(_ int, timeSec float64) bool { return timeSec >= 3 }, record)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, encodeHitChatResponse(t, content))
	}))
	defer server.Close()
	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "1")
	detector, err := NewQwenEditHitDetector(editHitTestModels{endpoint: server.URL + "/v1", secret: "fixture-key"}, store)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := detector.DetectHits(context.Background(), EditHitRequest{
		Owner: "user-a", SourceVideo: "source", ImageRefs: []string{"product"},
		Prompt: "把女人手里的大礼盒替换为图片1中的产品", Duration: 6,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Spans) != 1 || plan.Spans[0].StartSec != 3 || plan.Spans[0].EndSec != 6 {
		t.Fatalf("spans = %#v, want [{3 6}]", plan.Spans)
	}
	if len(plan.ShotFrames) != 0 {
		t.Fatalf("continuous shot produced cuts %v", plan.ShotFrames)
	}
	if len(requests) != 1 {
		t.Fatalf("requests = %d", len(requests))
	}
	req := requests[0]
	if req.model != "qwen4-max" || req.auth != "Bearer fixture-key" || len(req.frames) != 6 || req.images != 7 {
		t.Fatalf("request summary model=%q auth=%q frames=%d images=%d", req.model, req.auth, len(req.frames), req.images)
	}
	joined := ""
	for _, text := range req.texts {
		joined += text + "\n"
	}
	for _, needle := range []string{"把女人手里的大礼盒替换为图片1中的产品", "小包装", "图片1"} {
		if !bytes.Contains([]byte(joined), []byte(needle)) {
			t.Fatalf("instruction missing %q", needle)
		}
	}
	if !bytes.Contains(req.rawBody, []byte("data:image/jpeg;base64,")) || !bytes.Contains(req.rawBody, []byte("data:image/png;base64,")) {
		t.Fatal("frames or reference image were not sent as data URLs")
	}
	// Cross-owner requests are rejected before any model call.
	if _, err := detector.DetectHits(context.Background(), EditHitRequest{
		Owner: "user-b", SourceVideo: "source", Prompt: "替换", Duration: 6,
	}); err == nil {
		t.Fatal("cross-owner source accepted")
	}
}

func TestQwenEditHitDetectorDetectsShotCutsAndPlansByShot(t *testing.T) {
	dir := t.TempDir()
	video := makeEditHitTestShotVideo(t, dir, 12)
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{
		"source": {data: video, kind: "video", mime: "video/mp4"},
	}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record := decodeHitRequest(t, r)
		content := hitResultsJSON(func(int, float64) bool { return true }, record)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, encodeHitChatResponse(t, content))
	}))
	defer server.Close()
	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "1")
	detector, err := NewQwenEditHitDetector(editHitTestModels{endpoint: server.URL + "/v1", secret: "fixture-key"}, store)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := detector.DetectHits(context.Background(), EditHitRequest{
		Owner: "user-a", SourceVideo: "source", Prompt: "替换礼盒", Duration: 12,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Spans) != 1 || plan.Spans[0] != (EditHitSpan{StartSec: 0, EndSec: 12}) {
		t.Fatalf("spans = %#v", plan.Spans)
	}
	if len(plan.ShotFrames) != 2 || plan.ShotFrames[0] != 120 || plan.ShotFrames[1] != 240 {
		t.Fatalf("shot cuts = %v, want [120 240]", plan.ShotFrames)
	}
	segments, err := planHitEditSegments(plan.Spans, 12, wholeSecondCuts(plan.ShotFrames))
	if err != nil {
		t.Fatal(err)
	}
	want := []EditHitSpan{{StartSec: 0, EndSec: 4}, {StartSec: 4, EndSec: 8}, {StartSec: 8, EndSec: 12}}
	if fmt.Sprint(segments) != fmt.Sprint(want) {
		t.Fatalf("segments = %v, want %v", segments, want)
	}
}

func TestQwenEditHitDetectorBatchesLongVideos(t *testing.T) {
	dir := t.TempDir()
	video := makeEditHitTestVideo(t, dir, 14)
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{
		"source": {data: video, kind: "video", mime: "video/mp4"},
	}}
	var mu sync.Mutex
	var requests []hitRequestRecord
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record := decodeHitRequest(t, r)
		mu.Lock()
		requests = append(requests, record)
		mu.Unlock()
		content := hitResultsJSON(func(int, float64) bool { return true }, record)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, encodeHitChatResponse(t, content))
	}))
	defer server.Close()
	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "1")
	detector, err := NewQwenEditHitDetector(editHitTestModels{endpoint: server.URL + "/v1", secret: "fixture-key"}, store)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := detector.DetectHits(context.Background(), EditHitRequest{
		Owner: "user-a", SourceVideo: "source", Prompt: "替换礼盒", Duration: 14,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Spans) != 1 || plan.Spans[0].StartSec != 0 || plan.Spans[0].EndSec != 14 {
		t.Fatalf("spans = %#v, want [{0 14}]", plan.Spans)
	}
	if len(requests) != 2 {
		t.Fatalf("batch requests = %d, want 2", len(requests))
	}
	seen := map[int]bool{}
	for _, record := range requests {
		if len(record.frames) > editHitBatchFrames {
			t.Fatalf("batch too large: %d", len(record.frames))
		}
		for frame := range record.frames {
			if seen[frame] {
				t.Fatalf("duplicate frame %d across batches", frame)
			}
			seen[frame] = true
		}
	}
	if len(seen) != 14 {
		t.Fatalf("frames seen = %d, want 14", len(seen))
	}
}

func TestQwenEditHitDetectorHandlesNoHitsAndInvalidResponses(t *testing.T) {
	dir := t.TempDir()
	video := makeEditHitTestVideo(t, dir, 5)
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{
		"source": {data: video, kind: "video", mime: "video/mp4"},
	}}
	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "1")
	mode := "none"
	secret := "secret-fixture-token"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record := decodeHitRequest(t, r)
		content := hitResultsJSON(func(int, float64) bool { return false }, record)
		if mode == "invalid" {
			content = "not json " + secret + " raw-private-body"
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, encodeHitChatResponse(t, content))
	}))
	defer server.Close()
	detector, err := NewQwenEditHitDetector(editHitTestModels{endpoint: server.URL + "/v1", secret: secret}, store)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := detector.DetectHits(context.Background(), EditHitRequest{
		Owner: "user-a", SourceVideo: "source", Prompt: "替换礼盒", Duration: 5,
	})
	if err != nil || len(plan.Spans) != 0 {
		t.Fatalf("no-hit spans = %#v err=%v", plan.Spans, err)
	}
	mode = "invalid"
	_, err = detector.DetectHits(context.Background(), EditHitRequest{
		Owner: "user-a", SourceVideo: "source", Prompt: "替换礼盒", Duration: 5,
	})
	if err == nil {
		t.Fatal("invalid response must return an error")
	}
	for _, unsafe := range []string{secret, "raw-private-body", server.URL} {
		if bytes.Contains([]byte(err.Error()), []byte(unsafe)) {
			t.Fatalf("error leaked %q: %q", unsafe, err.Error())
		}
	}
	if _, err := detector.DetectHits(context.Background(), EditHitRequest{
		Owner: "user-a", SourceVideo: "missing", Prompt: "替换礼盒", Duration: 5,
	}); err == nil {
		t.Fatal("missing source must fail")
	}
	if _, err := detector.DetectHits(context.Background(), EditHitRequest{
		Owner: "user-a", SourceVideo: "source", ImageRefs: []string{"missing"}, Prompt: "替换礼盒", Duration: 5,
	}); err == nil {
		t.Fatal("missing reference image must fail")
	}
	if _, err := detector.DetectHits(context.Background(), EditHitRequest{
		Owner: "user-a", SourceVideo: "source", Prompt: "   ", Duration: 5,
	}); err == nil {
		t.Fatal("empty prompt must fail")
	}
}

func TestHitSpansFromSamplesMergesAdjacentSeconds(t *testing.T) {
	frames := []editHitFrame{{Index: 1, Time: 0}, {Index: 2, Time: 1}, {Index: 3, Time: 2}, {Index: 4, Time: 3}, {Index: 5, Time: 4}}
	results := []hitFrameResult{{Index: 1, Hit: true}, {Index: 2, Hit: true}, {Index: 3, Hit: false}, {Index: 4, Hit: true}, {Index: 5, Hit: true}}
	spans := hitSpansFromSamples(results, frames, 4.6)
	if len(spans) != 2 || spans[0] != (EditHitSpan{0, 2}) || spans[1] != (EditHitSpan{3, 5}) {
		t.Fatalf("spans = %#v", spans)
	}
}
