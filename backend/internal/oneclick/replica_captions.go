package oneclick

import (
	"image"
	"math"
)

// Outlined captions are identified by short white runs enclosed on both sides by
// nearly black strokes. A large bright area, a single logo or a band of
// packaging text alone is insufficient evidence for removing any pixels.
type captionGlyph struct {
	box             image.Rectangle
	white, outlined []byte
	radius, shadow  int
	sums            []uint32
	core, halo      []byte
}

func detectCaption(yuv []byte, w, h int) *captionGlyph {
	if w < 160 || h < 160 {
		return nil
	}
	size := max(14, min(w, h)/20)
	edge := max(2, size/11)
	maxStroke := size / 3
	hist := make([]int, h)
	bright := make([]byte, w*h)
	best, center, rolling := 0, 0, 0
	for y := maxStroke; y < h-maxStroke; y++ {
		for x := maxStroke; x < w-maxStroke; x++ {
			p := y*w + x
			if yuv[p] < 198 {
				continue
			}
			chroma := w*h + y/2*(w/2) + x/2
			if absCaption(int(yuv[chroma])-128) > 22 || absCaption(int(yuv[chroma+w*h/4])-128) > 22 {
				continue
			}
			if !captionEnclosed(yuv, p, 1, maxStroke) && !captionEnclosed(yuv, p, w, maxStroke) {
				continue
			}
			hist[y]++
			bright[p] = 1
		}
		rolling += hist[y]
		if y >= size {
			rolling -= hist[y-size]
		}
		if rolling > best {
			best, center = rolling, y-size/2
		}
	}
	if best < size*size/2 || center < size || center >= h-size {
		return nil
	}
	cols := make([]int, w)
	for y := center - size/2; y <= center+size/2; y++ {
		for x, v := range bright[y*w : (y+1)*w] {
			cols[x] += int(v)
		}
	}
	left, right, bestScore := captionSpan(cols, size, false)
	if bestScore < size*size/2 && size/12 > 2 {
		// A thin horizontal stroke between two dense groups can split a
		// line after encoding. Only recover a link supported by ink, and
		// never move the boundaries of an already detected subtitle.
		left, right, bestScore = captionSpan(cols, size, true)
	}
	if bestScore < size*size/2 {
		return nil
	}
	margin := size / 3
	left, right = max(0, left-margin), min(w, right+margin+1)
	box := image.Rect(left, center-size, right, center+size)
	g := &captionGlyph{box: box, white: make([]byte, box.Dx()*box.Dy()), radius: edge}
	// Use the outlined strokes as seeds. Follow connected neutral ink to
	// fill junctions and long horizontal strokes that are not enclosed
	// along either axis. A dark outline separates these from the scene.
	g.outlined = make([]byte, len(g.white))
	var seeds []int
	add := func(x, y int) {
		if x < left || x >= right || y < center-size/2-edge || y > center+size/2+edge {
			return
		}
		offset := (y-box.Min.Y)*box.Dx() + x - left
		if offset < 0 || offset >= len(g.white) || g.white[offset] > 0 {
			return
		}
		p := y*w + x
		if yuv[p] < 90 {
			return
		}
		chroma := w*h + y/2*(w/2) + x/2
		if absCaption(int(yuv[chroma])-128) > 35 || absCaption(int(yuv[chroma+w*h/4])-128) > 35 {
			return
		}
		g.white[offset] = byte(min(255, (int(yuv[p])-16)*255/219))
		seeds = append(seeds, p)
	}
	for y := center - size/2; y <= center+size/2; y++ {
		for x := left; x < right; x++ {
			if bright[y*w+x] != 0 {
				g.outlined[(y-box.Min.Y)*box.Dx()+x-left] = 1
				add(x, y)
			}
		}
	}
	for i := 0; i < len(seeds); i++ {
		x, y := seeds[i]%w, seeds[i]/w
		add(x-1, y)
		add(x+1, y)
		add(x, y-1)
		add(x, y+1)
	}
	// Pale scenery between letters can itself be flanked by dark edges.
	// Reject its flood before judging ink density or erasing the subtitle.
	n := len(seeds)
	if n > box.Dx()*size*4/5 {
		n -= g.removeExterior(seeds[:0])
		retained := 0
		for _, v := range g.outlined {
			retained += int(v)
		}
		if retained < size*size/2 {
			return nil
		}
	}
	if n < box.Dx()*size/10 || n > box.Dx()*size*4/5 {
		return nil
	}
	return g
}

func captionEnclosed(luma []byte, p, step, limit int) bool {
	left, right := false, false
	for n := step; n <= limit*step; n += step {
		left = left || luma[p-n] < 54
		right = right || luma[p+n] < 54
		if left && right {
			return true
		}
	}
	return false
}

func absCaption(n int) int { return max(n, -n) }

func (g *captionGlyph) ink(x, y int) byte {
	if x < g.box.Min.X || x >= g.box.Max.X || y < g.box.Min.Y || y >= g.box.Max.Y {
		return 0
	}
	return g.white[(y-g.box.Min.Y)*g.box.Dx()+x-g.box.Min.X]
}

func sameCaption(a, b *captionGlyph) bool {
	if a == nil || b == nil {
		return a == b
	}
	common, total := 0, 0
	box := a.box.Union(b.box)
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			left, right := a.ink(x, y) > 0, b.ink(x, y) > 0
			if left || right {
				total++
			}
			if left && right {
				common++
			}
		}
	}
	return common*100 >= total*72
}

type captionCue struct {
	EditWindow
	glyph *captionGlyph
}

// Each cue stores one shape rather than the clip. Collapse tiny compression
// variations, while preserving the exact first and last effective frames.
func appendCaption(cues []captionCue, n int, g *captionGlyph) []captionCue {
	if len(cues) > 0 {
		prev := &cues[len(cues)-1]
		base := prev.glyph
		if n == prev.EndFrame && sameCaption(base, g) {
			if base.sums == nil {
				base.sums = make([]uint32, len(base.white))
				for p, v := range base.white {
					base.sums[p] = uint32(v)
				}
			}
			for p := range base.white {
				x, y := base.box.Min.X+p%base.box.Dx(), base.box.Min.Y+p/base.box.Dx()
				base.sums[p] += uint32(g.ink(x, y))
			}
			prev.EndFrame = n + 1
			return cues
		}
		prev.finish()
	}
	if g == nil {
		return cues
	}
	return append(cues, captionCue{EditWindow{n, n + 1}, g})
}

// Suppress transient high-contrast objects visible behind the lettering.
// The timerange is unchanged, including one-frame gaps between lines.
func (cue *captionCue) finish() {
	g := cue.glyph
	for p, total := range g.sums {
		value := total / uint32(cue.EndFrame-cue.StartFrame)
		if value < 88 {
			value = 0
		}
		g.white[p] = byte(value)
	}
	g.sums = nil
}

// Grow only around the original glyph contours. A one-pixel feather on
// the outer boundary allows the new background to remain visible between
// strokes and around the wording.
func (g *captionGlyph) alpha(radius int) []byte {
	width := g.box.Dx()
	out := make([]byte, len(g.white))
	for p, ink := range g.white {
		if ink == 0 {
			continue
		}
		for dy := -radius; dy <= radius; dy++ {
			for dx := -radius; dx <= radius; dx++ {
				j := p + dy*width + dx
				if j < 0 || j >= len(out) || p%width+dx < 0 || p%width+dx >= width || out[j] == 255 {
					continue
				}
				dist := math.Sqrt(float64(dx*dx + dy*dy))
				a := max(0.0, min(1.0, float64(radius)+0.45-dist))
				out[j] = max(out[j], byte(a*255))
			}
		}
	}
	return out
}

// Remove connected ink reaching the side margins outside the detected line.
// Real outlined glyphs are separated from those margins by their dark stroke.
func (g *captionGlyph) removeExterior(q []int) int {
	w := g.box.Dx()
	add := func(p int) {
		if p < 0 || p >= len(g.white) || g.white[p] == 0 {
			return
		}
		g.white[p], g.outlined[p] = 0, 0
		q = append(q, p)
	}
	for p := 0; p < len(g.white); p += w {
		add(p)
		add(p + w - 1)
	}
	for i := 0; i < len(q); i++ {
		p := q[i]
		if p%w != 0 {
			add(p - 1)
		}
		if p%w != w-1 {
			add(p + 1)
		}
		add(p - w)
		add(p + w)
	}
	return len(q)
}

// Thin strokes may bridge dense columns. They cannot start or end a line,
// and do not count toward its score. Allow one character plus its normal inter-word gap.
func captionSpan(cols []int, size int, bridge bool) (left, right, bestScore int) {
	w := len(cols)
	start, last, linked, score := -1, 0, 0, 0
	for x := 0; x <= w; x++ {
		if start >= 0 && (x == w || x-linked > size/2 || x-last > size+size/2) {
			if last-start > size && absCaption(start+last-w) < size && score > bestScore {
				left, right, bestScore = start, last, score
			}
			start, score = -1, 0
		}
		if x == w {
			break
		}
		if cols[x] < max(2, size/12) {
			if bridge && cols[x] >= max(2, size/18) {
				linked = x
			}
			continue
		}
		if start < 0 {
			start = x
		}
		last, linked = x, x
		score += cols[x]
	}
	return left, right, bestScore
}
