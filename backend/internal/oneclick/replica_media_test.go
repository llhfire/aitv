package oneclick

import (
	"bytes"
	"context"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/model"
)

type replicaMediaStore struct {
	*longComposeStore
	images *editHitTestStore
}

func (s *replicaMediaStore) OpenStream(ctx context.Context, owner, id string, max int64) (*model.Resource, io.ReadCloser, int64, error) {
	if _, ok := s.images.items[id]; ok {
		return s.images.OpenStream(ctx, owner, id, max)
	}
	return s.longComposeStore.OpenStream(ctx, owner, id, max)
}
func (s *replicaMediaStore) StoreStream(ctx context.Context, owner, kind, name, mime string, size int64, width, height int, duration int64, body io.Reader, key *string) (*model.Resource, bool, error) {
	if kind == "image" {
		b, err := io.ReadAll(body)
		s.images.items[*key] = editHitTestStoreItem{data: b, kind: kind, mime: mime}
		return &model.Resource{ID: *key, UserID: owner, Kind: kind, Status: model.ResourceStatusReady, Size: size}, true, err
	}
	return s.longComposeStore.StoreStream(ctx, owner, kind, name, mime, size, width, height, duration, body, key)
}

type replicaReadOnly struct {
	*replicaMediaStore
	wrong bool
}

func (s *replicaReadOnly) LookupReadyByUploadKey(ctx context.Context, owner, key string) (*model.Resource, error) {
	id, ok := s.byKey[key]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	v := s.data[id]
	if s.wrong {
		owner = "foreign"
	}
	return &model.Resource{ID: id, UserID: owner, Kind: "video", MimeType: "video/mp4", Size: int64(len(v.data)), Width: v.width, Height: v.height, DurationMs: v.durationMs, UploadKey: &key, Status: model.ResourceStatusReady}, nil
}
func (*replicaReadOnly) StoreStream(context.Context, string, string, string, string, int64, int, int, int64, io.Reader, *string) (*model.Resource, bool, error) {
	return nil, false, ErrConflict
}
func TestReplicaMediaFrameSplitAndComposition(t *testing.T) {
	ffmpeg, ffprobe := requireFFmpeg(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(dir, "source.mp4")
	runFFmpegFixture(t, ffmpeg, "-f", "lavfi", "-i", "color=c=red:s=160x160:r=30:d=5",
		"-f", "lavfi", "-i", "sine=frequency=433:sample_rate=44100:duration=4.95",
		"-vf", "drawbox=c=blue:t=fill:enable='between(n,65,76)'",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", source)
	src, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	store := &replicaMediaStore{newLongComposeStore(), &editHitTestStore{items: map[string]editHitTestStoreItem{}}}
	store.data["source"] = longStored{data: src}
	c, err := NewTOSComposer(store, dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const owner = "user-a"
	w, h, err := c.ReplicaSize(ctx, owner, "source")
	if err != nil || w != 160 || h != 160 {
		t.Fatalf("size %dx%d %v", w, h, err)
	}
	if _, err = c.ReplicaFrame(ctx, "other", "job", "source", 65); err == nil {
		t.Fatal("foreign frame readable")
	}
	if _, err = c.ReplicaFrame(ctx, owner, "job", "source", 150); err == nil {
		t.Fatal("accepted frame after end")
	}
	id, err := c.ReplicaFrame(ctx, owner, "job", "source", 65)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(store.images.items[id].data))
	if err != nil {
		t.Fatal(err)
	}
	red, _, blue, _ := img.At(80, 80).RGBA()
	if red >= blue {
		t.Fatal("wrong source frame")
	}
	still, err := c.ReplicaStill(ctx, owner, "job", id, 3, w, h)
	if err != nil {
		t.Fatal(err)
	}
	if x, err := c.ReplicaStill(ctx, owner, "job", id, 3, w, h); err != nil || x != still {
		t.Fatal("still idempotence", x, err)
	}
	if _, err = c.ReplicaStill(ctx, owner, "job", id, 3, w, 90); err == nil {
		t.Fatal("aspect mismatch accepted")
	}
	store.images.items["other"] = editHitTestStoreItem{data: makeEditHitTestPNG(t), kind: "image", mime: "image/png"}
	other, err := c.ReplicaStill(ctx, owner, "job", "other", 3, w, h)
	if err != nil || other == still {
		t.Fatalf("stale still %v %v", other, err)
	}
	hold, err := c.ReplicaStill(ctx, owner, "job", id, 41, w, h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReplicaStill(ctx, owner, "job", id, 901, w, h); err == nil {
		t.Fatal("accepted hold >30s")
	}
	ranges := [][]EditWindow{{{0, 3}}, {{65, 77}}, {{91, 132}}}
	clips, err := c.SplitReplicaWindows(ctx, owner, "job", "source", []int{0, 4, 0}, ranges)
	if err != nil || len(clips) != 3 || clips[0] != "" || clips[1] == "" || clips[2] != "" {
		t.Fatalf("split: %+v %v", clips, err)
	}
	readonly := &replicaReadOnly{replicaMediaStore: store}
	c.store = readonly
	if again, err := c.SplitReplicaWindows(ctx, owner, "job", "source", []int{0, 4, 0}, ranges); err != nil || again[1] != clips[1] {
		t.Fatalf("resume attempted second upload %v %v", again, err)
	}
	if again, err := c.ReplicaStill(ctx, owner, "job", id, 3, w, h); err != nil || again != still {
		t.Fatalf("still not reused %v %v", again, err)
	}
	readonly.wrong = true
	if _, err := c.SplitReplicaWindows(ctx, owner, "job", "source", []int{0, 4, 0}, ranges); err == nil {
		t.Fatal("foreign cached clip accepted")
	}
	c.store = store
	write := func(id string) string {
		t.Helper()
		p := filepath.Join(dir, id+".mp4")
		if err := os.WriteFile(p, store.data[id].data, 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	checkBlue := func(p string, n int, want func(int) bool) {
		t.Helper()
		out, err := exec.Command(ffmpeg, "-v", "error", "-i", p, "-vf", "scale=1:1", "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
		if err != nil || len(out) != 3*n {
			t.Fatalf("frames=%d %v", len(out)/3, err)
		}
		for i := range n {
			if (out[i*3+2] > out[i*3]) != want(i) {
				t.Fatalf("frame %d=%v", i, out[i*3:i*3+3])
			}
		}
	}
	checkBlue(write(clips[1]), 120, func(int) bool { return true })
	// Place the blue dynamic shot into a different interval so reversed
	// offsets, skipped frames and leaking tail padding are all observable.
	timeline := []EditedTimelineClip{
		{Replica: true, StartSec: 0, EndSec: 1, Windows: ranges[0], ResourceID: still},
		{Replica: true, StartSec: 0, EndSec: 1, Windows: []EditWindow{{8, 20}}, ResourceID: clips[1]},
		{Replica: true, Still: true, StartSec: 3, EndSec: 5, Windows: ranges[2], ResourceID: hold},
	}
	result, err := c.ComposeEditedTimeline(ctx, owner, "job", "source", 5, timeline)
	if err != nil {
		t.Fatal(err)
	}
	final := write(result)
	checkBlue(final, 150, func(i int) bool { return i < 3 || (i >= 8 && i < 20) || (i >= 65 && i < 77) || (i >= 91 && i < 132) })
	hash := func(p string) []byte {
		t.Helper()
		b, err := exec.Command(ffprobe, "-v", "error", "-select_streams", "a:0", "-show_entries", "packet=pts_time,duration_time,data_hash", "-show_data_hash", "sha256", "-of", "csv=p=0", p).Output()
		if err != nil || len(b) == 0 {
			t.Fatalf("audio %v", err)
		}
		return b
	}
	if !bytes.Equal(hash(source), hash(final)) {
		t.Fatal("AAC timing or payload changed")
	}
	timeline[2].ResourceID = clips[1]
	if _, err := c.ComposeEditedTimeline(ctx, owner, "job", "source", 5, timeline); err == nil {
		t.Fatal("accepted padded dynamic clip as an exact still")
	}
	timeline[2].ResourceID = hold
	timeline[0].ResourceID = other
	if next, err := c.ComposeEditedTimeline(ctx, owner, "job", "source", 5, timeline); err != nil || next == result {
		t.Fatalf("stale result %v %v", next, err)
	}
}
