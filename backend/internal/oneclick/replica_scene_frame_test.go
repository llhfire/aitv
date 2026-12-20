package oneclick

import (
	"bytes"
	"context"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func TestReplicaSceneFrameSelectsSharpInteriorBeforePadding(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "shot.mp4")
	// White-on-blue grid sharp only in frames 12 to 22, with much busier
	// red frames at the hard cut and in the entire discarded tail.
	runFFmpegFixture(t, ffmpeg, "-f", "lavfi", "-i", "color=blue:s=256x256:r=30:d=4",
		"-vf", "drawgrid=w=16:h=16:t=2:c=white,gblur=sigma=6:enable='not(between(n,12,22))',drawbox=c=red:t=fill:enable='lt(n,4)+gte(n,56)',drawgrid=w=6:h=6:t=2:c=white:enable='lt(n,4)+gte(n,56)'",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", path)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	store := &replicaMediaStore{newLongComposeStore(), &editHitTestStore{items: map[string]editHitTestStoreItem{}}}
	store.data["source"] = longStored{data: b}
	c, err := NewTOSComposer(store, dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := c.ReplicaSceneFrame(ctx, "user-b", "job", "source", 60); err == nil {
		t.Fatal("accepted unowned clip")
	}
	if _, err := c.ReplicaSceneFrame(ctx, "user-a", "job", "source", 121); err == nil {
		t.Fatal("accepted effective window past source")
	}
	frame, err := c.ReplicaSceneFrame(ctx, "user-a", "job", "source", 60)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(store.images.items[frame].data))
	if err != nil {
		t.Fatal(err)
	}
	red, _, blue, _ := img.At(8, 8).RGBA()
	edge, _, _, _ := img.At(16, 16).RGBA()
	if red > 12000 || blue < 50000 || edge < 50000 {
		t.Fatalf("expected sharp blue grid, center R/B=%d/%d, edge R=%d", red, blue, edge)
	}
}

func TestReplicaSceneCandidatesStayInsideShot(t *testing.T) {
	for frames := 1; frames <= 900; frames++ {
		ns := replicaCandidates(frames)
		if len(ns) == 0 || len(ns) > 17 {
			t.Fatalf("invalid sample count %v", ns)
		}
		for i, x := range ns {
			if x < 0 || x >= frames || i > 0 && x <= ns[i-1] || frames > 2 && (x == 0 || x == frames-1) {
				t.Fatalf("invalid candidates %v for shot length %d", ns, frames)
			}
		}
	}
}
