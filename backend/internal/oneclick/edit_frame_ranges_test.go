package oneclick

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestEditFramePlanUsesActualShotCutsAndKeepsFractionalTail(t *testing.T) {
	p := videoPlan{EditDuration: 31.533333}
	err := p.planEditWindows(EditHitPlan{
		Spans:      []EditHitSpan{{0, 15}, {27, 32}},
		ShotFrames: []int{3, 221, 289, 437, 477, 500, 534, 559, 591, 616, 642, 677, 708, 747, 799, 839, 889},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := [][]EditWindow{{{0, 3}, {3, 221}}, {{221, 289}, {289, 437}}, {{799, 839}, {839, 889}, {889, 946}}}
	if p.TotalSeconds != 32 || !reflect.DeepEqual(p.EditSegments, []EditHitSpan{{0, 8}, {7, 15}, {26, 32}}) || !reflect.DeepEqual(p.EditWindows, want) {
		t.Fatalf("unexpected frame/segment plan %+v", p)
	}
}

func TestEditFramePlanNeverWritesPadding(t *testing.T) {
	for _, tc := range []struct {
		duration float64
		hit      EditHitSpan
		cuts     []int
		want     EditWindow
	}{
		{4, EditHitSpan{1, 3}, nil, EditWindow{30, 90}},
		{4, EditHitSpan{1, 2}, []int{45}, EditWindow{30, 45}},
		{4.5, EditHitSpan{0, 5}, nil, EditWindow{0, 135}},
		{5.2, EditHitSpan{5, 6}, nil, EditWindow{150, 156}},
	} {
		p := videoPlan{EditDuration: tc.duration}
		if err := p.planEditWindows(EditHitPlan{Spans: []EditHitSpan{tc.hit}, ShotFrames: tc.cuts}); err != nil {
			t.Fatal(err)
		}
		if hitPlanWholeVideo(p) || !reflect.DeepEqual(p.EditWindows, [][]EditWindow{{tc.want}}) {
			t.Fatalf("unexpected padding %+v, want %+v", p, tc.want)
		}
	}
}

func TestEditTimelineFramesRejectOverlappingOrInvalidWindows(t *testing.T) {
	for _, windows := range [][]EditWindow{nil, {}, {{90, 120}}, {{115, 125}}, {{125, 121}}, {{121, 227}}, {{121, 155}, {145, 190}}} {
		_, err := editOverlayFilters([]EditedTimelineClip{
			{StartSec: 0, EndSec: 5, Windows: []EditWindow{{0, 121}}},
			{StartSec: 4, EndSec: 8, Windows: windows},
		}, 720, 720, 226)
		if err == nil {
			t.Fatalf("invalid windows accepted: %v", windows)
		}
	}
}

func TestEditTimelinePadsProviderOnlyAndMatchesEveryFrame(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	store := newLongComposeStore()
	for _, item := range []struct {
		id, color, duration string
		ms                  int
	}{{"source", "red", "7.533333", 7533}, {"first", "blue", "5", 5000}, {"short", "blue", "4", 4000}, {"last", "yellow", "4", 4000}} {
		path := filepath.Join(dir, item.id+".mp4")
		runFFmpegFixture(t, ffmpeg, "-f", "lavfi", "-i", "color=c="+item.color+":s=160x160:r=30", "-t", item.duration, "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		store.data[item.id] = longStored{data: data, width: 160, height: 160, durationMs: int64(item.ms)}
	}
	composer, err := NewTOSComposer(store, dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ids, err := composer.SplitEditRanges(ctx, "user-a", "job-hit", "source", []EditHitSpan{{0, 5}, {4, 8}})
	if err != nil || len(ids) != 2 {
		t.Fatalf("split ranges %v: %v", ids, err)
	}
	readFrames := func(id string) []byte {
		t.Helper()
		path := filepath.Join(dir, "result.mp4")
		if err := os.WriteFile(path, store.data[id].data, 0600); err != nil {
			t.Fatal(err)
		}
		frames, err := exec.Command(ffmpeg, "-v", "error", "-i", path, "-vf", "scale=1:1", "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		return frames
	}
	if count := len(readFrames(ids[1])) / 3; count != 120 {
		t.Fatalf("provider saw %d frames, want 120", count)
	}
	merged, err := composer.ComposeEditedTimeline(ctx, "user-a", "job-hit", "source", 8, []EditedTimelineClip{
		{StartSec: 0, EndSec: 5, ResourceID: "first", Windows: []EditWindow{{3, 131}}},
		{StartSec: 4, EndSec: 8, ResourceID: "last", Windows: []EditWindow{{131, 166}, {180, 226}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	frames := readFrames(merged)
	if len(frames) != 226*3 {
		t.Fatalf("result has %d frames, want 226", len(frames)/3)
	}
	for n := range 226 {
		pixel := frames[n*3 : n*3+3]
		blue := pixel[2] > 120
		yellow := pixel[1] > 120
		red := pixel[0] > 120 && !yellow && !blue
		if blue != (n >= 3 && n < 131) || yellow != (n >= 131 && n < 166 || n >= 180) || red != (n < 3 || n >= 166 && n < 180) {
			t.Fatalf("wrong frame %d: %v", n, pixel)
		}
	}

	// A replica input already starts at the selected frame and has cloned
	// padding. Offset it once and never let the hold leak past the hard cut.
	merged, err = composer.ComposeEditedTimeline(ctx, "user-a", "job-replica-start", "source", 8, []EditedTimelineClip{
		{StartSec: 1, EndSec: 4, ResourceID: "short", Windows: []EditWindow{{53, 91}}, Replica: true},
		{StartSec: 4, EndSec: 6, ResourceID: "last", Windows: []EditWindow{{131, 166}}, Replica: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	frames = readFrames(merged)
	if len(frames) != 226*3 {
		t.Fatalf("wrong frame count %d", len(frames)/3)
	}
	for n := range 226 {
		pixel := frames[n*3 : n*3+3]
		blue := pixel[2] > 120
		yellow := pixel[1] > 120
		if blue != (n >= 53 && n < 91) || yellow != (n >= 131 && n < 166) || !blue && !yellow && pixel[0] < 120 {
			t.Fatalf("misplaced result at frame %d: %v", n, pixel)
		}
	}
}
