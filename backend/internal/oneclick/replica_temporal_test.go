package oneclick

import (
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestReplicaTemporalTracks(t *testing.T) {
	a := ReplicaTrackItem{ID: 1, Anchor: "左手圆盒", Box: [4]int{100, 100, 400, 400}}
	b := ReplicaTrackItem{ID: 2, Box: [4]int{700, 100, 900, 400}}
	c := ReplicaTrackItem{ID: 1, Anchor: a.Anchor, Box: [4]int{300, 200, 700, 800}}
	d := b
	d.Reappeared = true
	indices := []int{2, 8, 11, 13}
	tracks := []ReplicaTrackFrame{{Items: []ReplicaTrackItem{a, b}}, {Items: []ReplicaTrackItem{d, c}}, {Items: []ReplicaTrackItem{}}, {Items: []ReplicaTrackItem{a}}}
	for _, n := range []int{0, 9, 12, 14} {
		if it := replicaItemsAt(n, indices, tracks); len(it) != 0 {
			t.Fatalf("invented box at %d, %v", n, it)
		}
	}
	at := replicaItemsAt(5, indices, tracks)
	if len(at) != 1 || at[0].ID != 1 || at[0].Box != [4]int{200, 150, 550, 600} || at[0].Anchor != a.Anchor {
		t.Fatalf("bad interpolation %v", at)
	}
	if !slices.Equal(replicaItemsAt(8, indices, tracks), tracks[1].Items) {
		t.Fatal("observed track replaced")
	}
}

func TestReplicaTemporalFlashReviewedOnce(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	clip := func(vf string) editHitTestStoreItem {
		path := filepath.Join(t.TempDir(), "sample.mp4")
		runFFmpegFixture(t, ffmpeg, "-f", "lavfi", "-i", "color=red:s=320x320:r=30:d=2", "-vf", vf, "-c:v", "libx264", "-pix_fmt", "yuv420p", path)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return editHitTestStoreItem{data: raw, kind: "video", mime: "video/mp4"}
	}
	red, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	// The left object flashes red only on frame 9. Right half and padding
	// remain red throughout. Neither should create an additional result.
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{
		"original": clip("null"),
		"edited":   clip("drawbox=x=0:y=0:w=160:h=320:color=blue:t=fill:enable='lt(n,30)*not(eq(n,9))'"),
		"target":   detailTestImage(t, 240, blue, red),
		"product":  detailTestImage(t, 120, blue, blue),
	}}
	var calls atomic.Int32
	d := detailTestDetector(t, store, func(rec hitRequestRecord) string {
		n := calls.Add(1)
		checkInspectionList(t, rec)
		if len(rec.frames) != 3 || rec.frames[3] != 0.3 || rec.images != 6 || !strings.Contains(strings.Join(rec.texts, " "), "时序专检，商品代号 A") {
			t.Errorf("unexpected frame set %v, images=%d", rec.frames, rec.images)
		}
		panels := detailTestPanels(t, rec)
		if len(panels) == 6 {
			for i, expected := range []color.RGBA{blue, red, blue} {
				detailTestColor(t, panels[4], i, expected)
			}
			for i, expected := range []color.RGBA{blue, red, red} {
				detailTestColor(t, panels[5], i, expected)
			}
		}
		prefix := "{\"results\":[{\"frame\":1,\"passed\":true,\"issues\":[]},{\"frame\":2,\"passed\":true,\"issues\":[]},{\"frame\":3,"
		if n == 1 {
			return prefix + "\"passed\":true,\"issues\":[]}]}"
		}
		return prefix + "\"passed\":false,\"issues\":[" + sampleInspection + "]}]}"
	})
	box := ReplicaTrackItem{ID: 1, Box: [4]int{10, 100, 480, 920}}
	r := ReplicaDetailRequest{Owner: "user-a", Source: "original", Candidate: "edited", Product: "product", Prompt: "复核左侧商品", Video: true, Frames: 30, Indices: []int{0, 29}, Tracks: []ReplicaTrackFrame{{Frame: 1, Items: []ReplicaTrackItem{box}}, {Frame: 2, Items: []ReplicaTrackItem{box}}}, approved: []replicaKey{{frame: 0, image: "target"}}}
	if v, err := d.ReviewReplicaDetail(t.Context(), r); err != nil || !v.Passed || calls.Load() != 1 {
		t.Fatalf("color must not reject: %+v %v, calls=%d", v, err, calls.Load())
	}
	if v, err := d.ReviewReplicaDetail(t.Context(), r); err != nil || v.Passed || len(v.Issues) != 1 || !strings.Contains(v.Issues[0], "商品 #1 时序") || !strings.Contains(v.Issues[0], "0.30") || calls.Load() != 2 {
		t.Fatalf("verdict %+v %v, calls=%d", v, err, calls.Load())
	}
}
