package oneclick

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestReplicaInputUsesApprovedColorEvidenceAndKeepsTiming(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "clip.mp4")
	runFFmpegFixture(t, ffmpeg, "-f", "lavfi", "-i", "color=c=black:s=160x160:r=30:d=1",
		"-f", "lavfi", "-i", "sine=frequency=400:sample_rate=44100:duration=1",
		"-vf", "drawbox=x=40:y=40:w=80:h=80:color=red:t=fill:enable='lt(n,20)'",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", path)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	store := &replicaMediaStore{newLongComposeStore(), &editHitTestStore{items: map[string]editHitTestStoreItem{}}}
	store.data["source"] = longStored{data: original}
	c, err := NewTOSComposer(store, dir)
	if err != nil {
		t.Fatal(err)
	}
	item := ReplicaTrackItem{ID: 1, Anchor: "手中盒子", Box: [4]int{250, 250, 750, 750}, Face: "正面", Occlusion: "无"}
	recolor := true
	part := ReplicaPart{ID: 1, Name: "盒盖", Recolor: &recolor, Box: []int{0, 0, 1000, 1000}, Seen: []int{1, 2}, Color: "白色", Material: "纸质", Print: "无字"}
	tr := ReplicaTracking{Product: "白色包装", Parts: []ReplicaPart{part}, Frames: []ReplicaTrackFrame{{1, "静止", []ReplicaTrackItem{item}}, {2, "静止", []ReplicaTrackItem{item}}}}
	take := replicaTake{source: "source", keys: []replicaKey{{frame: 0, image: "target"}}, indices: []int{0, 19}, tracking: tr}
	prepare := func(shot replicaTake) (string, error) {
		return c.PrepareReplicaInput(context.Background(), "user-a", "job", shot, 20)
	}
	if _, err = prepare(take); err == nil {
		t.Fatal("accepted missing target")
	}
	setTarget := func(id string, col color.Color) {
		img := image.NewRGBA(image.Rect(0, 0, 160, 160))
		for y := range 160 {
			for x := range 160 {
				img.Set(x, y, col)
			}
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		store.images.items[id] = editHitTestStoreItem{data: b.Bytes(), kind: "image", mime: "image/png"}
	}
	setTarget("target", color.White)
	recolor = false
	if id, err := prepare(take); err != nil || id != take.source {
		t.Fatalf("recolored protected object %q %v", id, err)
	}
	recolor = true
	id, err := prepare(take)
	if err != nil || id == take.source {
		t.Fatalf("missing reference %q %v", id, err)
	}
	if !bytes.Equal(store.data["source"].data, original) {
		t.Fatal("replaced source")
	}
	checkDir := t.TempDir()
	ctx := context.Background()
	src, err := c.readCaptionSource(ctx, "user-a", id, checkDir, 30)
	if err != nil {
		t.Fatal(err)
	}
	info, err := c.probeLong(ctx, src.path)
	if err != nil || !info.audio || src.frames != 30 {
		t.Fatalf("bad timeline %+v %v", info, err)
	}
	err = c.captionFrames(ctx, src, src.path, 30, func(i int, frame []byte) error {
		_, _, _, v := inputColor(frame, src, 40, 40)
		_, _, _, bg := inputColor(frame, src, 10, 10)
		if v < 45 || v > 70 || absCaption(bg) > 3 {
			t.Errorf("incorrect reference or padding frame %d chroma %d background %d", i, v, bg)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	c.store = &replicaReadOnly{replicaMediaStore: store}
	if again, err := prepare(take); err != nil || again != id {
		t.Fatal("cached input missing", again, err)
	}
	setTarget("unchanged", color.RGBA{255, 0, 0, 255})
	take.keys[0].image = "unchanged"
	if same, err := prepare(take); err != nil || same != take.source {
		t.Fatal("unchanged target did not preserve clip", same, err)
	}
	take.indices[1] = 20
	if _, err := prepare(take); err == nil {
		t.Fatal("used provider padding for tracking")
	}
}

func TestReplicaInputPreservesAmbiguousCells(t *testing.T) {
	src := captionSource{width: 160, height: 160}
	it := ReplicaTrackItem{ID: 1, Box: [4]int{100, 100, 900, 900}}
	other := ReplicaTrackItem{ID: 2, Box: [4]int{600, 600, 800, 800}}
	var p inputPalette
	for i := range p.selected {
		p.selected[i] = true
	}
	for _, test := range []struct {
		name    string
		y, u, v byte
		change  bool
	}{
		{"gold", 130, 100, 145, true}, {"skin", 108, 114, 156, false}, {"highlight", 228, 100, 145, false}, {"gray", 120, 128, 128, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			frame := bytes.Repeat([]byte{test.y}, 160*160)
			frame = append(frame, bytes.Repeat([]byte{test.u}, 80*80)...)
			frame = append(frame, bytes.Repeat([]byte{test.v}, 80*80)...)
			frame[80*160+80] = test.y + 8
			n := p.soften(src, frame, it, []ReplicaTrackItem{it, other})
			if (n > 0) != test.change || (frame[80*160+80] < test.y+8) != test.change {
				t.Fatalf("unexpected change %d", n)
			}
			for _, x := range []int{4, 9, 55} {
				_, _, u, v := inputColor(frame, src, x, x)
				if u != int(test.u)-128 || v != int(test.v)-128 {
					t.Errorf("changed background, edge or overlap at %d", x)
				}
			}
		})
	}
}
