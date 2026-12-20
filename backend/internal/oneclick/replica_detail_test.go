package oneclick

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"infinite-canvas/backend/internal/model"
)

func detailTestImage(t *testing.T, size int, left, right color.Color) editHitTestStoreItem {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(img, image.Rect(0, 0, size/2, size), image.NewUniform(left), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(size/2, 0, size, size), image.NewUniform(right), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return editHitTestStoreItem{data: buf.Bytes(), kind: "image", mime: "image/png"}
}

func detailTestDetector(t *testing.T, store *editHitTestStore, answer func(hitRequestRecord) string) *QwenEditHitDetector {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := decodeHitRequest(t, r)
		_, _ = io.WriteString(w, encodeHitChatResponse(t, answer(rec)))
	}))
	t.Cleanup(server.Close)
	d, err := NewQwenEditHitDetector(editHitTestModels{endpoint: server.URL, secret: "fixture"}, store)
	if err != nil {
		t.Fatal(err)
	}
	d.Client = server.Client()
	return d
}

func detailTestPanels(t *testing.T, record hitRequestRecord) []image.Image {
	t.Helper()
	var payload struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	var parts []struct {
		Image struct {
			URL string `json:"url"`
		} `json:"image_url"`
	}
	if err := json.Unmarshal(record.rawBody, &payload); err != nil || len(payload.Messages) != 2 || json.Unmarshal(payload.Messages[1].Content, &parts) != nil {
		t.Error("invalid detail request")
		return nil
	}
	var images []image.Image
	for _, p := range parts {
		if p.Image.URL == "" {
			continue
		}
		data := strings.TrimPrefix(p.Image.URL, "data:image/jpeg;base64,")
		img, err := jpeg.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
		if err != nil {
			t.Error(err)
			return nil
		}
		images = append(images, img)
	}
	return images
}

func detailTestColor(t *testing.T, panel image.Image, column int, want color.RGBA) {
	t.Helper()
	b := panel.Bounds()
	got := color.RGBAModel.Convert(panel.At(b.Dx()*(2*column+1)/6, b.Dy()/2)).(color.RGBA)
	if b.Dx() != b.Dy()*3 || absCaption(int(got.R)-int(want.R)) > 10 || absCaption(int(got.G)-int(want.G)) > 10 || absCaption(int(got.B)-int(want.B)) > 10 {
		t.Errorf("column %d: got %v on %v want %v", column, got, b, want)
	}
}

func TestReplicaDetailImageReviewsEachPhysicalObject(t *testing.T) {
	ctx := context.Background()
	red, green, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 255, 0, 255}, color.RGBA{0, 0, 255, 255}
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{
		"product": detailTestImage(t, 100, red, red),
		"scene":   detailTestImage(t, 1200, blue, green),
		"still":   detailTestImage(t, 600, green, blue),
	}}
	var calls atomic.Int32
	d := detailTestDetector(t, store, func(rec hitRequestRecord) string {
		checkInspectionList(t, rec)
		labels := strings.Join(rec.texts, "\n")
		if strings.Contains(labels, "关键帧 2 全景") || !strings.Contains(labels, "商品代号 A") || !strings.Contains(labels, "商品代号 B") {
			t.Error("still group numbers and physical identities must be separate")
		}
		if rec.model != "qwen4-max" || len(rec.frames) != 2 || rec.images != 3 {
			t.Errorf("missing object evidence: %v %v", rec.frames, rec.images)
		}
		imgs := detailTestPanels(t, rec)
		if len(imgs) == 3 {
			detailTestColor(t, imgs[1], 0, red)
			detailTestColor(t, imgs[1], 1, blue)
			detailTestColor(t, imgs[1], 2, green)
			detailTestColor(t, imgs[2], 0, red)
			detailTestColor(t, imgs[2], 1, green)
			detailTestColor(t, imgs[2], 2, blue)
		}
		if calls.Add(1) == 1 {
			return `{"results":[{"frame":1,"passed":true,"issues":[]}]}`
		}
		return `{"results":[{"frame":2,"passed":false,"issues":[` + sampleInspection + `]}, {"frame":1,"passed":true,"issues":[]}]}`
	})
	r := ReplicaDetailRequest{Owner: "user-a", Source: "scene", Candidate: "still", Product: "product", Prompt: "只换展示礼盒", Tracks: []ReplicaTrackFrame{{Frame: 2, Items: []ReplicaTrackItem{
		{ID: 1, Box: [4]int{0, 0, 240, 240}},
		{ID: 2, Box: [4]int{760, 760, 1000, 1000}},
	}}}}
	foreign := r
	foreign.Owner = "user-b"
	if _, err := d.ReviewReplicaDetail(ctx, foreign); err == nil || calls.Load() != 0 {
		t.Fatal("foreign image reached model")
	}
	stillWithTarget := r
	stillWithTarget.approved = []replicaKey{{frame: 0, image: "target"}}
	if err := stillWithTarget.validate(); err != ErrInvalid {
		t.Fatal("still review accepted video target")
	}
	if rv, err := d.ReviewReplicaDetail(ctx, r); err == nil || rv.Passed || calls.Load() != 1 {
		t.Fatal("missing second object passed")
	}
	rv, err := d.ReviewReplicaDetail(ctx, r)
	if err != nil || rv.Passed || calls.Load() != 2 || len(rv.Issues) != 1 || !strings.Contains(rv.Issues[0], "关键帧") || !strings.Contains(rv.Issues[0], "旧版文字") {
		t.Fatalf("verdict %+v, err=%v", rv, err)
	}
}

type foreignTargetStore struct{ *editHitTestStore }

func (s foreignTargetStore) OpenStream(ctx context.Context, owner, id string, max int64) (*model.Resource, io.ReadCloser, int64, error) {
	res, body, size, err := s.editHitTestStore.OpenStream(ctx, owner, id, max)
	if res != nil && id == "foreign" {
		res.UserID = "user-b"
	}
	return res, body, size, err
}

func TestReplicaDetailVideoUsesMatchingClocksAndSkipsPadding(t *testing.T) {
	ctx := context.Background()
	ffmpeg, _ := requireFFmpeg(t)
	clip := func(fps, size int, after string) editHitTestStoreItem {
		path := filepath.Join(t.TempDir(), "movie.mp4")
		runFFmpegFixture(t, ffmpeg, "-f", "lavfi", "-i", fmt.Sprintf("color=black:s=%dx%d:r=%d:d=2", size, size, fps), "-vf", "drawbox=color="+after+":t=fill:enable='gte(t,1)'", "-c:v", "libx264", "-pix_fmt", "yuv420p", path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return editHitTestStoreItem{data: data, kind: "video", mime: "video/mp4"}
	}
	green, red := color.RGBA{0, 255, 0, 255}, color.RGBA{255, 0, 0, 255}
	white, blue := color.RGBA{255, 255, 255, 255}, color.RGBA{0, 0, 255, 255}
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{
		"product":  detailTestImage(t, 30, red, red),
		"target":   detailTestImage(t, 240, green, green),
		"original": clip(30, 480, "white"),
		"edited":   clip(24, 360, "blue"),
	}}
	store.items["foreign"] = store.items["target"]
	var calls atomic.Int32
	d := detailTestDetector(t, store, func(rec hitRequestRecord) string {
		calls.Add(1)
		checkInspectionList(t, rec)
		labels := strings.Join(rec.texts, "\n")
		if strings.Count(labels, "辅助全景") != 2 || strings.Contains(labels, "关键帧 ") || strings.Count(labels, "商品代号 A") != 2 {
			t.Error("repeated physical object should have one letter code and two numeric results")
		}
		if rec.frames[1] != 0.5 || rec.frames[2] != 1.1 || len(rec.frames) != 2 || rec.images != 4 {
			t.Errorf("unexpected time map %v or image count %d", rec.frames, rec.images)
		}
		imgs := detailTestPanels(t, rec)
		if len(imgs) == 4 {
			if imgs[0].Bounds().Size() != image.Pt(960, 480) || !strings.Contains(labels, "1.100 秒，左原片、中同帧目标图、右候选") {
				t.Error("target did not match the exact second observation")
			}
			for i, want := range []color.RGBA{white, green, blue} {
				detailTestColor(t, imgs[2], i, want)
			}
			for i, want := range []color.RGBA{red, white, blue} {
				detailTestColor(t, imgs[3], i, want)
			}
			for _, i := range []int{1, 2} {
				detailTestColor(t, imgs[1], i, color.RGBA{0, 0, 0, 255})
			}
		}
		return `{"results":[{"frame":1,"passed":true,"issues":[]},{"frame":2,"passed":true,"issues":[]}]}`
	})
	box := ReplicaTrackItem{ID: 1, Box: [4]int{80, 234, 420, 480}}
	r := ReplicaDetailRequest{Owner: "user-a", Source: "original", Candidate: "edited", Product: "product", Prompt: "复核礼盒商标", Video: true, Frames: 34, Indices: []int{15, 33}, Tracks: []ReplicaTrackFrame{{Frame: 1, Items: []ReplicaTrackItem{box}}, {Frame: 2, Items: []ReplicaTrackItem{box}}}}
	r.approved = []replicaKey{{frame: 33, image: "target"}}
	for _, bad := range [][]replicaKey{
		{{frame: 32, image: "target"}}, {{frame: 34, image: "target"}}, {{frame: 33, image: "../other"}},
		{{frame: 33, image: "product"}}, {{frame: 33, image: "original"}}, {{frame: 33, image: "edited"}},
		{{frame: 33, image: "target"}, {frame: 33, image: "other"}},
		{{frame: 15, image: "target"}, {frame: 33, image: "target"}},
		{{frame: 33, image: "target"}, {frame: 15, image: "other"}},
	} {
		invalid := r
		invalid.approved = bad
		if invalid.validate() != ErrInvalid {
			t.Fatalf("bad target accepted: %+v", bad)
		}
	}
	for _, bad := range [][]int{{15, 34}, {15}, {15, 15}, {33, 15}, {-1, 15}} {
		invalid := r
		invalid.Indices = bad
		if _, err := d.ReviewReplicaDetail(ctx, invalid); err == nil {
			t.Fatalf("unexpected pass on indices %v", bad)
		}
	}
	if rv, err := d.ReviewReplicaDetail(ctx, r); err != nil || !rv.Passed || calls.Load() != 1 {
		t.Fatalf("valid comparison %+v err=%v calls=%d", rv, err, calls.Load())
	}
	d.Store = foreignTargetStore{store}
	for _, id := range []string{"missing", "foreign"} {
		bad := r
		bad.approved = []replicaKey{{frame: 33, image: id}}
		exec := Executor{EditReviewer: d}
		rv, err := exec.checkTrackedCandidate(ctx, bad, func() (EditReviewResult, error) {
			return EditReviewResult{Passed: true}, nil
		})
		if err != nil || rv.Passed || len(rv.Issues) != 1 || rv.Issues[0] != "商品局部 · "+errDetailTarget.Error() || calls.Load() != 1 {
			t.Fatalf("missing or unowned target: %+v err=%v calls=%d", rv, err, calls.Load())
		}
	}
	r.Frames = 80
	r.Indices = []int{15, 70}
	r.approved = nil
	if rv, err := d.ReviewReplicaDetail(ctx, r); err == nil || rv.Passed || calls.Load() != 1 {
		t.Fatal("missing decoded frame reached model")
	}
}

func TestReplicaDetailCropOutwardAtNativeEdges(t *testing.T) {
	bounds := image.Rect(7, 11, 1008, 2012)
	if got := detailCrop(bounds, [4]int{0, 0, 500, 500}); got != image.Rect(7, 11, 559, 1113) {
		t.Fatalf("rounded box %v", got)
	}
	if got := detailCrop(bounds, [4]int{999, 999, 1000, 1000}); got != image.Rect(1005, 2008, 1008, 2012) {
		t.Fatalf("corner box %v", got)
	}
}

func TestReplicaDetailDistinguishesHiddenFromMissing(t *testing.T) {
	d := detailTestDetector(t, &editHitTestStore{}, func(_ hitRequestRecord) string {
		t.Error("invalid or empty details reached a model")
		return ""
	})
	r := ReplicaDetailRequest{Owner: "user-a", Source: "base", Candidate: "still", Product: "ref", Prompt: "复核商标", Tracks: []ReplicaTrackFrame{{Frame: 1, Items: []ReplicaTrackItem{}}}}
	if got, err := d.ReviewReplicaDetail(context.Background(), r); err != nil || !got.Passed {
		t.Fatalf("empty visibility %v %v", got, err)
	}
	for _, items := range [][]ReplicaTrackItem{
		nil, {{ID: 1, Box: [4]int{-1, 0, 100, 100}}}, {{ID: 1, Box: [4]int{20, 10, 20, 20}}}, {{ID: 1, Box: [4]int{2, 1, 1001, 200}}},
		{{ID: 1, Box: [4]int{0, 0, 100, 100}}, {ID: 2, Box: [4]int{0, 0, 100, 100}}},
		{{ID: 1, Box: [4]int{0, 0, 100, 100}}, {ID: 1, Box: [4]int{500, 0, 800, 500}}},
	} {
		r.Tracks[0].Items = items
		if got, err := d.ReviewReplicaDetail(context.Background(), r); err != ErrInvalid || got.Passed {
			t.Fatalf("accepted malformed evidence %v %v", items, err)
		}
	}
}

// A tilted hand-held package can extend far below a track that ends at
// the right edge. The comparison still needs the lower print at full size.
func TestReplicaDetailKeepsEdgeContextAndProductScope(t *testing.T) {
	const width, height = 720, 1280
	makeFrame := func(mark color.Color) editHitTestStoreItem {
		frame := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.Draw(frame, frame.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(frame, image.Rect(156, 1008, 180, 1032), image.NewUniform(mark), image.Point{}, draw.Src)
		var buf bytes.Buffer
		if err := png.Encode(&buf, frame); err != nil {
			t.Fatal(err)
		}
		return editHitTestStoreItem{data: buf.Bytes(), kind: "image", mime: "image/png"}
	}
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{
		"product": detailTestImage(t, 50, color.Black, color.Black),
		"base":    makeFrame(color.Black),
		"still":   makeFrame(color.RGBA{255, 0, 0, 255}),
	}}
	d := detailTestDetector(t, store, func(rec hitRequestRecord) string {
		imgs := detailTestPanels(t, rec)
		if len(imgs) != 2 || imgs[0].Bounds().Size() != image.Pt(width*2, height) {
			t.Error("edge track lost native full-frame context")
		} else {
			before := color.RGBAModel.Convert(imgs[0].At(168, 1020)).(color.RGBA)
			after := color.RGBAModel.Convert(imgs[0].At(width+168, 1020)).(color.RGBA)
			if before.R > 12 || after.R < 240 || after.G > 12 {
				t.Errorf("lost outside-crop print %v %v", before, after)
			}
		}
		var wire struct {
			Messages []struct {
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		var rules string
		if json.Unmarshal(rec.rawBody, &wire) != nil || len(wire.Messages) < 1 || json.Unmarshal(wire.Messages[0].Content, &rules) != nil {
			t.Error("missing system instructions")
		}
		if strings.Contains(rules, "逐对对照嘴唇") || strings.Contains(rules, "口型只描述") || !strings.Contains(rules, "不得在此报告口型") || !strings.Contains(rules, "真实遮挡") || !strings.Contains(rules, "不得把局部裁边") || !strings.Contains(rules, "中栏旧商标") || !strings.Contains(rules, "原片决定使用状态") {
			t.Error("wrong scope for the local product inspection")
		}
		return `{"results":[{"frame":1,"passed":false,"issues":[` + sampleInspection + `]}]}`
	})
	req := ReplicaDetailRequest{Owner: "user-a", Source: "base", Candidate: "still", Product: "product", Prompt: "保留嘴形和提绳，变更商标", Tracks: []ReplicaTrackFrame{{Frame: 2, Items: []ReplicaTrackItem{{ID: 3, Box: [4]int{45, 228, 1000, 608}}}}}}
	verdict, err := d.ReviewReplicaDetail(context.Background(), req)
	if err != nil || verdict.Passed || len(verdict.Issues) != 1 || !strings.Contains(verdict.Issues[0], "商品 #3") {
		t.Fatalf("physical product attribution lost: %+v %v", verdict, err)
	}
}

func TestReplicaDetailKeepsOneHighResolutionMaster(t *testing.T) {
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{
		"product":   detailTestImage(t, 1280, color.Black, color.White),
		"scene":     detailTestImage(t, 256, color.White, color.Black),
		"candidate": detailTestImage(t, 256, color.Black, color.White),
	}}
	d := detailTestDetector(t, store, func(r hitRequestRecord) string {
		imgs := detailTestPanels(t, r)
		if len(imgs) != 4 || imgs[0].Bounds().Size() != image.Pt(1280, 1280) || len(r.frames) != 2 {
			t.Error("master must retain native size and not create another group")
		}
		return `{"results":[{"frame":1,"passed":true,"issues":[]},{"frame":2,"passed":true,"issues":[]}]}`
	})
	result, err := d.ReviewReplicaDetail(context.Background(), ReplicaDetailRequest{Owner: "user-a", Source: "scene", Candidate: "candidate", Product: "product", Prompt: "核对包装文字", Tracks: []ReplicaTrackFrame{{Frame: 1, Items: []ReplicaTrackItem{{ID: 1, Box: [4]int{0, 0, 450, 700}}, {ID: 2, Box: [4]int{500, 0, 990, 700}}}}}})
	if err != nil || !result.Passed {
		t.Fatal(result, err)
	}
}
