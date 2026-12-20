package oneclick

import (
	"bytes"
	"context"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// Two lines of artificial white strokes, separated by a one-frame blank.
// No font installation or customer assets are needed.
func captionFixture(t *testing.T, ffmpeg string, fps int, withText bool) []byte {
	t.Helper()
	const w, h = 360, 640
	var raw bytes.Buffer
	for f := 0; f < fps; f++ {
		data := bytes.Repeat([]byte{128}, w*h*3/2)
		if withText && f != 10 {
			count := 12
			if f > 10 {
				count = 24
			}
			for y := 400; y < 418; y++ {
				for x := 0; x < count*6; x++ {
					value := byte(16)
					if x%6 >= 2 && x%6 < 4 && y >= 402 && y < 416 {
						value = 235
					}
					data[y*w+w/2-count*3+x] = value
				}
			}
		}
		if !withText {
			for i := 0; i < w*h; i++ {
				data[i] = 165
			}
		}
		raw.Write(data)
	}
	out := filepath.Join(t.TempDir(), "clip.mp4")
	rate := "30"
	if fps == 24 {
		rate = "24"
	}
	cmd := exec.Command(ffmpeg, "-v", "error", "-nostdin", "-f", "rawvideo", "-pix_fmt", "yuv420p", "-video_size", "360x640", "-r", rate, "-i", "pipe:0", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=1", "-c:v", "libx264", "-preset", "ultrafast", "-crf", "10", "-c:a", "aac", out)
	cmd.Stdin = &raw
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, msg)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestReplicaCaptionTimingAndRoundTrip(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	ctx := context.Background()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	s := newLongComposeStore()
	s.data["clip"] = longStored{data: captionFixture(t, ffmpeg, 30, true)}
	s.data["candidate"] = longStored{data: captionFixture(t, ffmpeg, 24, false)}
	c, err := NewTOSComposer(s, root)
	if err != nil {
		t.Fatal(err)
	}
	const owner = "user-a"
	const n = 24
	if _, _, err := c.CleanReplicaCaptions(ctx, "other", "job", "clip", n); err == nil {
		t.Fatal("accepted foreign resource")
	}
	if _, err := c.ReplicaCaptionWindows(ctx, owner, "clip", 31); err == nil {
		t.Fatal("accepted short source")
	}
	assertCues := func(id string, want []EditWindow) {
		t.Helper()
		got, err := c.ReplicaCaptionWindows(ctx, owner, id, n)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("captions on %s: %v, want %v, err=%v", id, got, want, err)
		}
	}
	want := []EditWindow{{0, 10}, {11, n}}
	assertCues("clip", want)
	clean, _, err := c.CleanReplicaCaptions(ctx, owner, "job", "clip", n)
	if err != nil {
		t.Fatal(err)
	}
	assertCues(clean, nil)
	if id, _, err := c.CleanReplicaCaptions(ctx, owner, "job", clean, n); err != nil || id != clean {
		t.Fatalf("no-text clip: %q %v", id, err)
	}
	restored, err := c.RestoreReplicaCaptions(ctx, owner, "job", "clip", "candidate", n)
	if err != nil {
		t.Fatal(err)
	}
	assertCues(restored, want)
	if s.byKey[mediaPartKey("replica-caption-v1:job:clip::24")] != clean || s.byKey[mediaPartKey("replica-caption-v3:job:clip:candidate:24")] != restored {
		t.Fatal("cleanup must reuse the previous cache while repainting bypasses stale results")
	}
	audio := func(path string) []byte {
		data, err := exec.Command(ffmpeg, "-v", "error", "-nostdin", "-i", path, "-map", "0:a", "-c:a", "copy", "-f", "adts", "pipe:1").Output()
		if err != nil || len(data) == 0 {
			t.Fatalf("audio stream: %v", err)
		}
		return data
	}
	source, err := c.readCaptionSource(ctx, owner, "clip", t.TempDir(), n)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{clean, restored} {
		part, err := c.readCaptionSource(ctx, owner, id, t.TempDir(), n)
		if err != nil {
			t.Fatal(err)
		}
		if part.frames != 30 || !bytes.Equal(audio(part.path), audio(source.path)) {
			t.Fatal("source audio or padded duration changed")
		}
		err = c.captionFrames(ctx, part, part.path, part.frames, func(i int, frame []byte) error {
			stroke, margin := int(frame[408*360+182]), int(frame[408*360+102])
			if id == clean && absCaption(stroke-128) > 10 {
				t.Fatalf("stroke still visible at %d: %d", i, stroke)
			}
			if id == restored && (absCaption(margin-165) > 10 || i == 10 && absCaption(stroke-165) > 10 || i != 10 && stroke < 198) {
				t.Fatalf("frame %d: stroke=%d background=%d", i, stroke, margin)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// One small opening in the compressed border connects the last stroke to a
// pale hand and a bright, unoutlined section of the package. Cleanup can
// follow the opening, but repaint must never outline the leaked pixels.
func TestReplicaCaptionRepaintRejectsBackgroundLeak(t *testing.T) {
	const w, h = 540, 960
	src := bytes.Repeat([]byte{128}, w*h*3/2)
	for y := 694; y <= 724; y++ {
		for x := 204; x < 340; x++ {
			value := byte(141)
			if x >= 210 && x < 330 && y >= 700 && y < 721 {
				value = 16
				if (x-210)%10 >= 3 && (x-210)%10 <= 6 && y >= 703 && y < 718 {
					value = 232
				}
			}
			if x >= 327 && x <= 331 && y == 710 {
				value = 151
			}
			if x >= 332 && y >= 703 && y <= 715 {
				value = 221
			}
			src[y*w+x] = value
		}
	}
	g := detectCaption(src, w, h)
	if g == nil || g.ink(334, 710) == 0 {
		t.Fatal("fixture did not reproduce the edge leak")
	}
	out := bytes.Repeat([]byte{129}, len(src))
	for pass := 0; pass < 2; pass++ {
		g.paint(out, w, h)
		if out[710*w+324] < 215 || out[710*w+327] > 55 {
			t.Fatalf("missing stroke or outline: %d / %d", out[710*w+324], out[710*w+327])
		}
		for y := 692; y < 729; y++ {
			for x := 331; x < 340; x++ {
				if out[y*w+x] != 129 {
					t.Fatalf("painted background at (%d,%d)", x, y)
				}
			}
		}
	}
}

func TestReplicaCaptionRepaintKeepsBoldIntersection(t *testing.T) {
	// The thick intersection has outline evidence on both sides, but none
	// directly at its center. Exercise the painter independent of OCR.
	const w, h = 60, 40
	g := captionGlyph{box: image.Rect(0, 0, w, h), radius: 2, white: make([]byte, w*h), outlined: make([]byte, w*h)}
	for y := 16; y <= 24; y++ {
		for x := 24; x <= 36; x++ {
			g.white[y*w+x] = 255
			if x == 24 || x == 36 {
				g.outlined[y*w+x] = 1
			}
		}
	}
	dst := bytes.Repeat([]byte{119}, w*h*3/2)
	g.paint(dst, w, h)
	if dst[20*w+30] < 215 {
		t.Fatal("lost bright intersection at center")
	}
}
