package oneclick

import "image"

const (
	minShadowFrames = 8
	minShadowLines  = 3
	maxShadowLines  = 12
)

// A soft shadow cannot identify a subtitle in a single frame. Accept only
// consecutive, stable lines with two clear text changes on the same baseline.
// Static packaging print, isolated highlights and partial tracks fail closed.
func confirmedShadowLines(lines []captionCue) bool {
	if len(lines) < minShadowLines || len(lines) > maxShadowLines {
		return false
	}
	for i, c := range lines {
		if c.EndFrame-c.StartFrame < minShadowFrames {
			return false
		}
		if i == 0 {
			continue
		}
		a, b := lines[i-1].glyph, c.glyph
		if absCaption(a.box.Min.Y-b.box.Min.Y) > a.radius || absCaption(a.box.Dx()-b.box.Dx()) < a.radius*4 {
			return false
		}
		hits, total := 0, 0
		for p, v := range a.white {
			if v == 0 {
				continue
			}
			total++
			if b.ink(a.box.Min.X+p%a.box.Dx(), a.box.Min.Y+p/a.box.Dx()) > 0 {
				hits++
			}
		}
		if 3*hits >= total {
			return false
		}
	}
	return true
}

// Find small centered lettering whose white strokes have a darker, offset
// shadow. Keep the mask local to the ink, never flood-fill pale fingers.
func shadowLine(frame []byte, w, h int) *captionGlyph {
	size := w / 20
	d := max(2, size/9)
	top, bottom := h*2/3, h*7/8
	left, right := w/8, w-w/8
	best, center, rolling := 0, 0, 0
	hist := make([]int, h)
	var seeds []int
	for y := top; y < bottom; y++ {
		for x := left; x < right; x++ {
			p := y*w + x
			if frame[p] < 204 || int(frame[p])-int(frame[p+d*(w+1)]) < 46 {
				continue
			}
			chroma := w*h + y/2*(w/2) + x/2
			if absCaption(int(frame[chroma])-128) > 22 || absCaption(int(frame[chroma+w*h/4])-128) > 22 {
				continue
			}
			seeds = append(seeds, p)
			hist[y]++
		}
		rolling += hist[y] - hist[y-size]
		if rolling > best {
			best = rolling
			center = y - size/2
		}
	}
	if best < size*size/2 {
		return nil
	}
	cols := make([]int, w)
	for _, p := range seeds {
		if absCaption(p/w-center) <= size/2 {
			cols[p%w]++
		}
	}
	start, end, score := -1, 0, 0
	for x := left; x <= right; x++ {
		if start >= 0 && (x == right || x-end > size/2) {
			span := end - start + 1
			if span >= 5*size && span <= 12*size && absCaption(start+end-w) <= d*2 && score >= span*size/12 && score <= span*size/4 {
				return shadowInk(frame, w, h, start, end, center, size, d)
			}
			start, score = -1, 0
		}
		if cols[x] > 0 {
			if start < 0 {
				start = x
			}
			end = x
			score += cols[x]
		}
	}
	return nil
}

// Only after locating the line, include the dim antialiased edges. Require
// both local contrast and near-neutral chroma even inside the line.
func shadowInk(frame []byte, w, h, start, end, center, size, d int) *captionGlyph {
	b := image.Rect(start-size/3, center-size, end+size/3+1, center+size)
	g := &captionGlyph{box: b, white: make([]byte, b.Dx()*b.Dy()), radius: max(2, size/12), shadow: d}
	for y := center - size/2; y <= center+size/2+d/2; y++ {
		for x := start - d; x <= end+d; x++ {
			p := y*w + x
			v := int(frame[p])
			if v < 168 {
				continue
			}
			chroma := w*h + y/2*(w/2) + x/2
			if absCaption(int(frame[chroma])-128) > 26 || absCaption(int(frame[chroma+w*h/4])-128) > 26 {
				continue
			}
			dark := min(frame[p+d*(w+1)], frame[p+(d/2)*(w+1)], frame[p+w*d], frame[p+d])
			if v-int(dark) < 35 {
				continue
			}
			at := (y-b.Min.Y)*b.Dx() + x - b.Min.X
			g.white[at] = byte(min(255, (v-160)*255/64))
		}
	}
	return g
}

// The original letters have a translucent shadow below and to the right.
// Derive its footprint from the strokes, without sampling the old background.
func (g *captionGlyph) shadowMask(clean bool) []byte {
	width := g.box.Dx()
	mask := g.alpha(g.radius + 1)
	shifted := make([]byte, len(mask))
	for p, a := range mask {
		j := p + g.shadow*(width+1)
		if j < len(mask) && p%width+g.shadow < width {
			shifted[j] = a
		}
	}
	if clean {
		for i := range shifted {
			shifted[i] = max(shifted[i], mask[i])
		}
		return shifted
	}
	// Smooth the edge of the shadow separately from the white ink.
	out := make([]byte, len(shifted))
	r := g.radius
	for y := r; y < g.box.Dy()-r; y++ {
		for x := r; x < width-r; x++ {
			total := 0
			for row := y - r; row <= y+r; row++ {
				for _, v := range shifted[row*width+x-r : row*width+x+r+1] {
					total += int(v)
				}
			}
			out[y*width+x] = byte(total / ((2*r + 1) * (2*r + 1)))
		}
	}
	return out
}

func (g *captionGlyph) paintShadow(frame []byte, w, h int) {
	if g.core == nil {
		g.core = g.shadowMask(false)
	}
	for p, a := range g.core {
		if a == 0 && g.white[p] == 0 {
			continue
		}
		x, y := g.box.Min.X+p%g.box.Dx(), g.box.Min.Y+p/g.box.Dx()
		i := y*w + x
		v := captionBlend(frame[i], 16, int(a)/3)
		frame[i] = captionBlend(v, 235, int(g.white[p]))
	}
	g.chroma(frame, w, h, g.white, true)
}
