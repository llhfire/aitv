package oneclick

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestReplicaKeyframesChronologyAndPadding(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "clip.mp4")
	runFFmpegFixture(t, ffmpeg, "-f", "lavfi", "-i", "color=gray:s=160x160:r=30:d=4", "-vf", "drawgrid=w=8:h=8:t=2:c=black:enable='between(n,27,30)+gte(n,60)'", "-c:v", "libx264", path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	store := newLongComposeStore()
	store.data["clip"] = longStored{data: data}
	c, err := NewTOSComposer(store, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{2, 3} {
		frames, err := c.ReplicaKeyframes(context.Background(), "user-a", "job", "clip", 60, n)
		if err != nil || len(frames) != n || !slices.IsSorted(frames) || frames[0] > 9 || frames[n-1] >= 60 || frames[n-1] < 47 || n == 3 && (frames[1] < 27 || frames[1] > 30) {
			t.Fatalf("frames=%v err=%v", frames, err)
		}
	}
	for _, bad := range []struct {
		owner         string
		frames, count int
	}{{"other", 60, 2}, {"user-a", 121, 2}, {"user-a", 60, 1}, {"user-a", 60, 4}, {"user-a", 2, 3}} {
		if _, err := c.ReplicaKeyframes(context.Background(), bad.owner, "job", "clip", bad.frames, bad.count); err == nil {
			t.Fatal("invalid selection accepted")
		}
	}
}
