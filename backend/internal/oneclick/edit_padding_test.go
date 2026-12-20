package oneclick

import (
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestSplitEditWindowsExcludesAllNonHitsBeforeUpload(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(dir, "source.mp4")
	// Every red frame is excluded. Only the two short yellow and blue
	// sections may reach the provider, even as padding.
	runFFmpegFixture(t, ffmpeg, "-f", "lavfi", "-i", "color=c=red:s=160x160:r=30:d=5",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=5",
		"-vf", "drawbox=c=yellow:t=fill:enable='between(n,39,56)',drawbox=c=blue:t=fill:enable='between(n,94,127)'",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", source)
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	store := newLongComposeStore()
	store.data["source"] = longStored{data: data, width: 160, height: 160, durationMs: 5000}
	composer, err := NewTOSComposer(store, dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	split := func(wins []EditWindow) string {
		t.Helper()
		ids, err := composer.SplitEditWindows(ctx, "user-a", "job", "source", []EditHitSpan{{1, 5}}, [][]EditWindow{wins})
		if err != nil || len(ids) != 1 {
			t.Fatalf("split failed %v %v", ids, err)
		}
		return ids[0]
	}
	windows := []EditWindow{{39, 41}, {41, 57}, {94, 128}}
	id := split(windows)
	if split(windows) != id || split([]EditWindow{{40, 57}, {94, 128}}) == id {
		t.Fatal("window-aware idempotency failed")
	}
	path := filepath.Join(dir, "upload.mp4")
	if err := os.WriteFile(path, store.data[id].data, 0600); err != nil {
		t.Fatal(err)
	}
	frames, err := exec.Command(ffmpeg, "-v", "error", "-i", path, "-vf", "scale=1:1", "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
	if err != nil || len(frames) != 120*3 {
		t.Fatalf("decoded frames %d err %v", len(frames)/3, err)
	}
	audio, err := exec.Command(ffmpeg, "-v", "error", "-i", path, "-vn", "-ac", "1", "-ar", "44100", "-f", "s16le", "-").Output()
	if err != nil || len(audio) < 4*44100*2 {
		t.Fatalf("decoded samples %d err %v", len(audio)/2, err)
	}
	const perFrame = 44100 / editFPS
	for n := range 120 {
		pixel := frames[n*3 : n*3+3]
		yellow := pixel[0] > 120 && pixel[1] > 120 && pixel[2] < 20
		black := max(pixel[0], pixel[1], pixel[2]) < 20
		blue := pixel[2] > 120 && max(pixel[0], pixel[1]) < 20
		if yellow != (n < 27) || black != (n >= 27 && n < 64) || blue != (n >= 64) {
			t.Fatalf("unexpected frame %d %v", n, pixel)
		}
		// Compare the middle of every frame, away from AAC transform overlap.
		peak := 0
		for j := n*perFrame + 500; j < (n+1)*perFrame-500; j++ {
			sample := int(int16(binary.LittleEndian.Uint16(audio[j*2:])))
			peak = max(peak, sample, -sample)
		}
		audible := n >= 9 && n < 27 || n >= 64 && n < 98
		if (audible && peak < 1000) || (!audible && peak > 10) {
			t.Fatalf("wrong audio at frame %d, peak %d", n, peak)
		}
	}
}

func TestEditPaddingRejectsEmptyOverlappingAndOutOfBounds(t *testing.T) {
	ranges := []EditHitSpan{{0, 5}, {4, 8}}
	for _, bad := range [][]EditWindow{nil, {}, {{119, 140}}, {{120, 130}}, {{142, 142}}, {{143, 150}, {147, 154}}, {{142, 227}}} {
		if err := validateEditPadding(ranges, [][]EditWindow{{{0, 141}}, bad}, 226); err == nil {
			t.Fatalf("accepted invalid %v", bad)
		}
	}
	if _, err := (*TOSComposer)(nil).SplitEditWindows(context.Background(), "user-a", "job", "source", ranges, nil); err == nil {
		t.Fatal("no windows accepted")
	}
}
