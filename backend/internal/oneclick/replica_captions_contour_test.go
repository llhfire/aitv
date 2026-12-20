package oneclick

import (
	"bytes"
	"testing"
)

func TestReplicaCaptionThinStrokeBetweenWords(t *testing.T) {
	const w, h = 720, 720
	src := bytes.Repeat([]byte{128}, w*h*3/2)
	// Each dense half is off center. A plain gap or an isolated highlight
	// must not turn those halves into one subtitle.
	for y := 400; y < 434; y++ {
		for x := 205; x < 515; x++ {
			if x >= 345 && x < 375 {
				continue
			}
			v := byte(16)
			if (x-205)%10 >= 3 && (x-205)%10 < 7 && y >= 403 && y < 431 {
				v = 235
			}
			src[y*w+x] = v
		}
	}
	if detectCaption(src, w, h) != nil {
		t.Fatal("bridged a blank gap")
	}
	for y := 414; y < 420; y++ {
		for x := 346; x < 374; x++ {
			if y == 416 || y == 417 {
				src[y*w+x] = 235
			}
		}
	}
	if detectCaption(src, w, h) != nil {
		t.Fatal("bridged an unoutlined reflection")
	}
	for y := 414; y < 420; y++ {
		for x := 346; x < 374; x++ {
			if y != 416 && y != 417 {
				src[y*w+x] = 16
			}
		}
	}
	g := detectCaption(src, w, h)
	if g == nil {
		t.Fatal("lost central two-pixel outlined stroke")
	}
	out := bytes.Repeat([]byte{120}, len(src))
	g.paint(out, w, h)
	for _, x := range []int{209, 360, 509} {
		if out[416*w+x] < 220 {
			t.Fatalf("lost stroke at %d", x)
		}
	}
	if out[416*w+201] != 120 {
		t.Fatal("paint expanded beyond the lettering")
	}
}

func TestReplicaCaptionKeepsPaleBackdropOutsideOutline(t *testing.T) {
	const w, h = 720, 720
	src := bytes.Repeat([]byte{128}, w*h*3/2)
	// White background visible between dark-edged letters can itself seed
	// the flood. It connects to the outside margin above the letters.
	for y := 360; y < 470; y++ {
		for x := 100; x < 620; x++ {
			v := byte(222)
			if x >= 210 && x < 510 && (x-210)%20 < 10 && y >= 400 && y < 432 {
				v = 16
				if (x-210)%20 >= 2 && (x-210)%20 < 8 && y >= 402 && y < 430 {
					v = 235
				}
			}
			src[y*w+x] = v
		}
	}
	g := detectCaption(src, w, h)
	if g == nil {
		t.Fatal("lost closed contours against pale background")
	}
	dst := bytes.Repeat([]byte{125}, len(src))
	g.paint(dst, w, h)
	for x := 210; x < 510; x += 20 {
		if dst[410*w+x+4] < 220 || dst[410*w+x+14] != 125 {
			t.Fatalf("wrong ink or backdrop at %d", x)
		}
	}
}
