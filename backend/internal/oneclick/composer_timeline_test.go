package oneclick

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func runFFmpegFixture(t *testing.T, ffmpeg string, args ...string) {
	t.Helper()
	cmd := exec.Command(ffmpeg, append([]string{"-hide_banner", "-loglevel", "error", "-nostdin"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg encoding unavailable: %v %s", err, out)
	}
}

func timelineCenterPixel(t *testing.T, ffmpeg, path string, at float64) [3]byte {
	t.Helper()
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-ss", fmt.Sprintf("%.3f", at), "-i", path, "-frames:v", "1", "-vf", "crop=2:2:360:360", "-f", "rawvideo", "-pix_fmt", "rgb24", "-")
	out, err := cmd.Output()
	if err != nil || len(out) < 3 {
		t.Fatalf("extract frame %.2fs failed: %v len=%d", at, err, len(out))
	}
	return [3]byte{out[0], out[1], out[2]}
}

func TestTOSComposerTimelinePreservesOriginalFramesAndAudio(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err = exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
	temp := t.TempDir()
	if err = os.Chmod(temp, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(temp, "source.mp4")
	runFFmpegFixture(t, ffmpeg,
		"-f", "lavfi", "-i", "color=c=red:s=160x160:r=10:d=4",
		"-f", "lavfi", "-i", "color=c=green:s=160x160:r=10:d=4",
		"-f", "lavfi", "-i", "color=c=blue:s=160x160:r=10:d=4",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=12",
		"-filter_complex", "[0:v][1:v][2:v]concat=n=3:v=1:a=0[v]",
		"-map", "[v]", "-map", "3:a",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "64k", "-shortest", source)
	edited := filepath.Join(temp, "edited.mp4")
	runFFmpegFixture(t, ffmpeg,
		"-f", "lavfi", "-i", "color=c=yellow:s=160x160:r=10:d=4",
		"-f", "lavfi", "-i", "sine=frequency=880:sample_rate=44100:duration=4",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "64k", "-shortest", edited)
	sourceData, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	editedData, err := os.ReadFile(edited)
	if err != nil {
		t.Fatal(err)
	}
	store := newLongComposeStore()
	store.data["source"] = longStored{data: sourceData, width: 160, height: 160, durationMs: 12000}
	store.data["edited"] = longStored{data: editedData, width: 160, height: 160, durationMs: 4000}
	composer, err := NewTOSComposer(store, temp)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	splitIDs, err := composer.SplitEditRanges(ctx, "user-a", "job-hit", "source", []EditHitSpan{{StartSec: 4, EndSec: 8}})
	if err != nil || len(splitIDs) != 1 {
		t.Fatalf("split ranges failed: %v %v", splitIDs, err)
	}
	splitPath := filepath.Join(temp, "split.mp4")
	if err = os.WriteFile(splitPath, store.data[splitIDs[0]].data, 0600); err != nil {
		t.Fatal(err)
	}
	splitInfo, err := composer.probeLong(ctx, splitPath)
	if err != nil || !splitInfo.video || math.Abs(splitInfo.duration-4) > 0.75 {
		t.Fatalf("split segment probe %+v %v", splitInfo, err)
	}
	merged, err := composer.ComposeEditedTimeline(ctx, "user-a", "job-hit", "source", 12, []EditedTimelineClip{{StartSec: 4, EndSec: 8, ResourceID: "edited"}})
	if err != nil || merged == "" {
		t.Fatalf("compose timeline failed: %v %v", merged, err)
	}
	mergedAgain, err := composer.ComposeEditedTimeline(ctx, "user-a", "job-hit", "source", 12, []EditedTimelineClip{{StartSec: 4, EndSec: 8, ResourceID: "edited"}})
	if err != nil || mergedAgain != merged {
		t.Fatalf("compose timeline not idempotent: %v %v", mergedAgain, err)
	}
	mergedPath := filepath.Join(temp, "merged.mp4")
	if err = os.WriteFile(mergedPath, store.data[merged].data, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := composer.probeLong(ctx, mergedPath)
	if err != nil || !info.video || !info.audio || math.Abs(info.duration-12) > 0.75 || info.width != 720 || info.height != 720 {
		t.Fatalf("merged timeline probe %+v %v", info, err)
	}
	red := timelineCenterPixel(t, ffmpeg, mergedPath, 2)
	if !(red[0] > 120 && red[0] > red[1]+60 && red[0] > red[2]+60) {
		t.Fatalf("non-hit first range changed: %v", red)
	}
	yellow := timelineCenterPixel(t, ffmpeg, mergedPath, 6)
	if !(yellow[0] > 120 && yellow[1] > 120 && yellow[2]+60 < yellow[0] && yellow[2]+60 < yellow[1]) {
		t.Fatalf("hit range was not replaced: %v", yellow)
	}
	blue := timelineCenterPixel(t, ffmpeg, mergedPath, 10)
	if !(blue[2] > 120 && blue[2] > blue[0]+60 && blue[2] > blue[1]+60) {
		t.Fatalf("non-hit trailing range changed: %v", blue)
	}
	audioHash := func(path string) string {
		t.Helper()
		hash, err := exec.Command(ffmpeg, "-v", "error", "-i", path, "-map", "0:a:0", "-c:a", "copy", "-f", "hash", "-").Output()
		if err != nil || len(hash) == 0 {
			t.Fatalf("hash AAC stream: %v", err)
		}
		return string(hash)
	}
	if audioHash(source) != audioHash(mergedPath) {
		t.Fatal("original AAC packets changed")
	}
	// The audio inside the edited slot must still be the original 440 Hz tone,
	// not the 880 Hz tone embedded in the edited clip.
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-i", mergedPath, "-ss", "6", "-t", "1", "-vn", "-ac", "1", "-ar", "8000", "-f", "f32le", "-")
	audio, err := cmd.Output()
	if err != nil || len(audio) < 8000*4 {
		t.Fatalf("extract audio failed: %v len=%d", err, len(audio))
	}
	samples := len(audio) / 4
	crossings := 0
	var previous float32
	for i := 0; i < samples; i++ {
		value := math.Float32frombits(binary.LittleEndian.Uint32(audio[i*4 : i*4+4]))
		if i > 0 && ((previous < 0 && value >= 0) || (previous >= 0 && value < 0)) {
			crossings++
		}
		previous = value
	}
	if crossings < 500 || crossings > 1300 {
		t.Fatalf("audio in edited slot crossing=%d, original soundtrack not restored", crossings)
	}
}

func TestTOSComposerTimelineRejectsInvalidInputs(t *testing.T) {
	temp := t.TempDir()
	if err := os.Chmod(temp, 0700); err != nil {
		t.Fatal(err)
	}
	composer, err := NewTOSComposer(newLongComposeStore(), temp)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cases := []struct {
		name  string
		total int
		clips []EditedTimelineClip
	}{
		{"too short total", 3, []EditedTimelineClip{{StartSec: 0, EndSec: 3, ResourceID: "edited"}}},
		{"no clips", 12, nil},
		{"zero length clip", 12, []EditedTimelineClip{{StartSec: 4, EndSec: 4, ResourceID: "edited"}}},
		{"over provider max", 40, []EditedTimelineClip{{StartSec: 0, EndSec: 31, ResourceID: "edited"}}},
		{"out of range", 12, []EditedTimelineClip{{StartSec: 10, EndSec: 13, ResourceID: "edited"}}},
		{"overlap", 12, []EditedTimelineClip{{StartSec: 0, EndSec: 5, ResourceID: "a"}, {StartSec: 4, EndSec: 9, ResourceID: "b"}}},
		{"bad resource", 12, []EditedTimelineClip{{StartSec: 0, EndSec: 4, ResourceID: "bad id"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := composer.ComposeEditedTimeline(ctx, "user-a", "job-hit", "source", tc.total, tc.clips); err == nil {
				t.Fatal("invalid input accepted")
			}
		})
	}
	if _, err := composer.SplitEditRanges(ctx, "user-a", "job-hit", "source", []EditHitSpan{{StartSec: 0, EndSec: 3}}); err == nil {
		t.Fatal("too short split accepted")
	}
	if _, err := composer.SplitEditRanges(ctx, "user-a", "job-hit", "source", []EditHitSpan{{StartSec: 0, EndSec: 31}}); err == nil {
		t.Fatal("over provider max split accepted")
	}
}

func TestTimelineChecksVideoCoverageIndependentlyOfAudio(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	store := newLongComposeStore()
	for _, item := range []struct {
		id, shape string
		seconds   int
	}{
		{"source", "160x160", 4}, {"short", "160x160", 3}, {"wide", "320x180", 4},
	} {
		path := filepath.Join(dir, item.id+".mp4")
		runFFmpegFixture(t, ffmpeg, "-f", "lavfi", "-i", fmt.Sprintf("color=c=red:s=%s:r=24:d=%d", item.shape, item.seconds),
			"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=4",
			"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac", path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		store.data[item.id] = longStored{data: data, width: 160, height: 160, durationMs: 4000}
	}
	composer, err := NewTOSComposer(store, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		id   string
		end  int
		pass bool
	}{
		{"short", 120, false}, {"short", 91, false}, {"wide", 120, false}, {"short", 90, true},
	} {
		id, err := composer.ComposeEditedTimeline(context.Background(), "user-a", "job-hit", "source", 4,
			[]EditedTimelineClip{{StartSec: 0, EndSec: 4, Windows: []EditWindow{{0, tt.end}}, ResourceID: tt.id}})
		if (err == nil) != tt.pass || (id != "") != tt.pass {
			t.Fatalf("clip %+v returned %q, %v", tt, id, err)
		}
	}
}
