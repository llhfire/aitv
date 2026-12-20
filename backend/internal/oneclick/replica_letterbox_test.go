package oneclick

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestReplicaLetterboxRequiresConsistentNeutralBars(t *testing.T) {
	const w, h = 160, 240
	seed := func(top, bottom int) []byte {
		frame := bytes.Repeat([]byte{128}, w*h*3/2)
		for i := range w * h {
			if i < w*top || i >= w*(h-bottom) {
				frame[i] = 16
			}
		}
		return frame
	}
	stable := seed(32, 32)
	dark := seed(32, 32)
	dark[0] = 65
	tinted := seed(32, 32)
	tinted[w*h] = 148
	for name, middle := range map[string][]byte{
		"asymmetric": seed(32, 34), "tinted": tinted, "opening": seed(30, 30),
		"edge mark": dark, "absent": seed(0, 0), "fade": seed(120, 120),
	} {
		var b replicaLetterbox
		for i, frame := range [][]byte{stable, middle, stable} {
			b.observe(i, frame, w, h)
		}
		if b.rows != 0 {
			t.Fatalf("accepted %s as a fixed matte", name)
		}
	}
	var b replicaLetterbox
	b.observe(0, stable, w, h)
	b.observe(1, stable, w, h)
	candidate := bytes.Repeat([]byte{80}, w*h*3/2)
	b.restore(candidate, w, h)
	if b.rows != 32 || letterboxRows(candidate, w, h) != 32 || candidate[32*w] != 80 || candidate[w*h+32*w/4] != 80 || candidate[w*h*5/4+32*w/4] != 80 {
		t.Fatal("incorrect matte or active picture changed")
	}
}

func TestReplicaLetterboxWithNoCaptions(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	ctx := context.Background()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	s := newLongComposeStore()
	c, err := NewTOSComposer(s, root)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "source.mp4")
	runFFmpegFixture(t, ffmpeg, "-f", "lavfi", "-i", "color=white:s=360x400:r=30:d=1,pad=360:640:0:120:black", "-c:v", "libx264", path)
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s.data["src"] = longStored{data: body}
	s.data["raw"] = longStored{data: captionFixture(t, ffmpeg, 30, false)}
	const owner = "user-a"
	for _, id := range []string{"src", "raw"} {
		got, barsOnly, err := c.CleanReplicaCaptions(ctx, owner, "job", id, 24)
		if err != nil || got != id || barsOnly != (id == "src") {
			t.Fatalf("%s prepared as %q barsOnly=%t err=%v", id, got, barsOnly, err)
		}
	}
	id, err := c.RestoreReplicaCaptions(ctx, owner, "job", "src", "raw", 24)
	if err != nil || id == "raw" {
		t.Fatalf("restore %s %v", id, err)
	}
	part, err := c.readCaptionSource(ctx, owner, id, t.TempDir(), 24)
	if err != nil {
		t.Fatal(err)
	}
	if part.frames != 30 {
		t.Fatal("provider padding changed")
	}
	err = c.captionFrames(ctx, part, part.path, 30, func(i int, frame []byte) error {
		if letterboxRows(frame, 360, 640) != 120 || absCaption(int(frame[320*360])-165) > 5 {
			t.Fatalf("frame %d: missing black bars or wrong center", i)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
