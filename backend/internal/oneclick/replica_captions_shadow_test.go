package oneclick

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// Three center-aligned lines over a moving hand, with a light gray shadow
// rather than a black border. Nearby print and moving highlights are decoys.
func shadowFixture(n, count, offset int) []byte {
	const w, h = 540, 960
	frame := bytes.Repeat([]byte{128}, w*h*3/2)
	rect := func(left, top, width, height int, v byte) {
		for y := top; y < top+height; y++ {
			for x := left; x < left+width; x++ {
				frame[y*w+x] = v
			}
		}
	}
	rect(20+n, 720, 38, 66, 180)
	rect(26+n, 725, 25, 18, 222)
	for i := 0; i < 5; i++ {
		rect(155+12*i, 801, 3, 21, 226)
	}
	for i := 0; i < count; i++ {
		x := 269 - (count-1)*13/2 + i*13 + offset
		rect(x+3, 745, 2, 20, 93)
		rect(x, 742, 2, 20, 229)
	}
	return frame
}

func TestReplicaCaptionShadowSequence(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	c := TOSComposer{ffmpeg: ffmpeg}
	const w, h = 540, 960
	src := captionSource{path: filepath.Join(t.TempDir(), "soft.mp4"), width: w, height: h, frames: 36}
	var raw bytes.Buffer
	for n := 0; n < 36; n++ {
		raw.Write(shadowFixture(n, []int{13, 16, 21}[n/12], 0))
	}
	cmd := exec.Command(ffmpeg, "-nostdin", "-v", "error", "-f", "rawvideo", "-pix_fmt", "yuv420p", "-s", "540x960", "-r", "30", "-i", "pipe:0", "-c:v", "libx264", "-crf", "15", "-preset", "veryfast", src.path)
	cmd.Stdin = &raw
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	ctx := context.Background()
	if cues, err := c.captionCues(ctx, src, 24); err != nil || len(cues) > 0 {
		t.Fatalf("padding or two labels confirmed: %v %v", cues, err)
	}
	cues, err := c.captionCues(ctx, src, 33)
	if err != nil {
		t.Fatal(err)
	}
	var got []EditWindow
	for _, cue := range cues {
		got = append(got, cue.EditWindow)
	}
	if !slices.Equal(got, []EditWindow{{0, 12}, {12, 24}, {24, 33}}) {
		t.Fatalf("shadow timing: %v", got)
	}
	frame := shadowFixture(0, 13, 0)
	g := cues[0].glyph
	const stroke = 750*w + 269
	// A fine vertical mark between two strokes must survive both passes.
	frame[stroke+9] = 182
	before := bytes.Clone(frame)
	g.erase(frame, w, h)
	if frame[stroke] > 150 || frame[stroke+9] != 182 || frame[750*w+30] != before[750*w+30] || frame[805*w+155] != 226 {
		t.Fatalf("erasure: stroke=%d, between=%d, hand=%d, print=%d", frame[stroke], frame[stroke+9], frame[750*w+30], frame[805*w+155])
	}
	g.paint(frame, w, h)
	if frame[stroke] < 205 || frame[stroke+3] >= 128 || frame[750*w+30] != before[750*w+30] || frame[805*w+155] != 226 {
		t.Fatalf("paint: stroke=%d shadow=%d", frame[stroke], frame[stroke+3])
	}
}

func TestReplicaCaptionShadowRejectsPrintAndGlare(t *testing.T) {
	for _, tc := range []struct {
		name            string
		counts, offsets [3]int
	}{
		{"single label", [3]int{13, 13, 13}, [3]int{}},
		{"drifting print", [3]int{13, 13, 13}, [3]int{0, 3, -3}},
		{"increasing reflections", [3]int{13, 15, 17}, [3]int{}},
		{"off center", [3]int{13, 16, 21}, [3]int{40, 40, 40}},
		{"hand only", [3]int{}, [3]int{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var lines []captionCue
			for n := 0; n < 30; n++ {
				g := shadowLine(shadowFixture(n, tc.counts[n/10], tc.offsets[n/10]), 540, 960)
				if g == nil {
					return
				}
				lines = appendCaption(lines, n, g)
			}
			lines[len(lines)-1].finish()
			if confirmedShadowLines(lines) {
				t.Fatal("would erase non-caption pixels")
			}
		})
	}
}
