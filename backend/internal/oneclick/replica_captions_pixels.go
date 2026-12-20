package oneclick

import "image"

func (g *captionGlyph) paint(frame []byte, w, h int) {
	if g.shadow > 0 {
		g.paintShadow(frame, w, h)
		return
	}
	if g.core == nil {
		g.core = g.outlineAlpha()
	}
	a := g.core
	for p, alpha := range a {
		if alpha == 0 {
			continue
		}
		x, y := g.box.Min.X+p%g.box.Dx(), g.box.Min.Y+p/g.box.Dx()
		target := 16 + max(0, int(g.white[p])-145)*219/110
		frame[y*w+x] = captionBlend(frame[y*w+x], target, int(alpha))
	}
	g.chroma(frame, w, h, a, true)
}

func captionBlend(before byte, target, alpha int) byte {
	return byte((int(before)*(255-alpha) + target*alpha + 127) / 255)
}

func (g *captionGlyph) chroma(frame []byte, w, h int, alpha []byte, paint bool) {
	rect := image.Rect(g.box.Min.X/2, g.box.Min.Y/2, (g.box.Max.X+1)/2, (g.box.Max.Y+1)/2)
	chroma := make([]byte, rect.Dx()*rect.Dy())
	for i, a := range alpha {
		x, y := (g.box.Min.X+i%g.box.Dx())/2-rect.Min.X, (g.box.Min.Y+i/g.box.Dx())/2-rect.Min.Y
		n := y*rect.Dx() + x
		if paint {
			chroma[n] += a / 4
		} else {
			chroma[n] = max(chroma[n], a)
		}
	}
	for _, off := range []int{w * h, w*h + w*h/4} {
		if !paint {
			captionFill(frame[off:off+w*h/4], w/2, rect, chroma)
			continue
		}
		for i, a := range chroma {
			x, y := rect.Min.X+i%rect.Dx(), rect.Min.Y+i/rect.Dx()
			at := off + y*(w/2) + x
			frame[at] = captionBlend(frame[at], 128, int(a))
		}
	}
}

func (g *captionGlyph) erase(frame []byte, w, h int) {
	if g.halo == nil {
		if g.shadow > 0 {
			g.halo = g.shadowMask(true)
		} else {
			g.halo = g.alpha(g.radius + 2)
		}
	}
	a := g.halo
	captionFill(frame[:w*h], w, g.box, a)
	g.chroma(frame, w, h, a, false)
	captionTexture(frame, w, h, g.box, a)
}

// Interpolate the background between opposing clean samples outside the
// stroke. Weight short low-contrast continuations more heavily to avoid
// smearing garment or box edges across the entire line.
func captionFill(plane []byte, stride int, box image.Rectangle, a []byte) {
	width := box.Dx()
	offsets := [4]int{1, width, width - 1, width + 1}
	for p, alpha := range a {
		if alpha == 0 {
			continue
		}
		x, y := p%width, p/width
		pos := (y+box.Min.Y)*stride + x + box.Min.X
		total, weight := 0., 0.
		for k, d := range offsets {
			dx, dy := [4]int{1, 0, -1, 1}[k], [4]int{0, 1, 1, 1}[k]
			var v [2]int
			var distance [2]int
			for side, sign := range [2]int{-1, 1} {
				for n := 1; n <= box.Dy(); n++ {
					j := sign * n
					if x+j*dx < 0 || x+j*dx >= width || y+j*dy < 0 || y+j*dy >= box.Dy() {
						break
					}
					if a[p+j*d] != 0 {
						continue
					}
					v[side] = int(plane[pos+j*(dy*stride+dx)])
					distance[side] = n
					break
				}
			}
			l, r := distance[0], distance[1]
			if l == 0 || r == 0 {
				continue
			}
			scale := float64((l + r) * (l + r) * (16 + absCaption(v[0]-v[1])))
			if k >= 2 {
				scale *= 2
			}
			total += float64(v[0]*r+v[1]*l) / float64(l+r) / scale
			weight += 1 / scale
		}
		if weight > 0 {
			plane[pos] = captionBlend(plane[pos], int(total/weight+0.5), int(alpha))
		}
	}
	// Relax seams from discrete ray directions while keeping the edge
	// samples outside the individual glyphs untouched.
	for pass := 0; pass < 8; pass++ {
		for p, alpha := range a {
			if alpha == 0 || p < width || p >= len(a)-width || p%width == 0 || p%width == width-1 {
				continue
			}
			i := (p/width+box.Min.Y)*stride + p%width + box.Min.X
			plane[i] = byte((int(plane[i-1]) + int(plane[i+1]) + int(plane[i-stride]) + int(plane[i+stride]) + 2) / 4)
		}
	}
}

// Bring back only the fine luminance variation from neighbouring material
// of similar brightness. The low frequencies and all chroma remain filled
// from the scene immediately adjoining each outline.
func captionTexture(frame []byte, w, height int, b image.Rectangle, a []byte) {
	size := w * height
	y := frame[:size]
	for i, v := range a {
		if v == 0 {
			continue
		}
		x, row := b.Min.X+i%b.Dx(), b.Min.Y+i/b.Dx()
		if x < 4 || x >= w-4 {
			continue
		}
		// Strongly coloured or high contrast product designs are not a
		// reliable source of fine grain. Never duplicate their printed edges.
		c := size + row/2*(w/2) + x/2
		if absCaption(int(frame[c])-128)+absCaption(int(frame[c+size/4])-128) > 55 {
			continue
		}
		p := row*w + x
		best, noise := 44, 0
		for _, off := range []int{b.Dy(), -b.Dy()} {
			ny := row + off
			if ny < 4 || ny >= height-4 || ny >= b.Min.Y-3 && ny <= b.Max.Y+3 {
				continue
			}
			at := p + off*w
			other := size + ny/2*(w/2) + x/2
			if absCaption(int(frame[c])-int(frame[other]))+absCaption(int(frame[c+size/4])-int(frame[other+size/4])) > 18 {
				continue
			}
			local := 0
			for dy := -3; dy <= 3; dy += 2 {
				for dx := -3; dx <= 3; dx += 2 {
					local += int(y[at+dy*w+dx])
				}
			}
			local /= 16
			diff := absCaption(local - int(y[p]))
			if diff < best {
				best = diff
				noise = max(-24, min(24, int(y[at])-local))
			}
			if best < 12 {
				break
			}
		}
		strength := min(32, 44-best)
		y[p] = byte(max(16, min(235, int(y[p])+noise*strength*int(v)/(32*255))))
	}
}

// The cleanup flood can cross a faint, compressed border into skin or a
// wrapper. Do not use its low-luminance fringe as seeds for a new outline.
func (g *captionGlyph) outlineAlpha() []byte {
	const bright = 210
	width := g.box.Dx()
	ink := captionGlyph{box: g.box, white: make([]byte, len(g.white))}
	for p, v := range g.white {
		if v < bright {
			continue
		}
		// A real stroke has nearby bright ink and at least one source pixel
		// enclosed by a dark stroke. Reject isolated glints and unbounded paper.
		neighbors, anchored := 0, false
		x, y := p%width, p/width
		for row := max(0, y-g.radius); row <= min(g.box.Dy()-1, y+g.radius); row++ {
			for col := max(0, x-g.radius); col <= min(width-1, x+g.radius); col++ {
				i := row*width + col
				if g.white[i] >= bright {
					neighbors++
					anchored = anchored || g.outlined[i] != 0
				}
			}
		}
		if neighbors >= g.radius*3 && (anchored || g.insideJunction(x, y)) {
			ink.white[p] = v
		}
	}
	return ink.alpha(g.radius)
}

// Bold intersections can be wider than the local dark-edge search. Require
// actual ink on opposite sides before bridging such an interior gap.
func (g *captionGlyph) insideJunction(x, y int) bool {
	w := g.box.Dx()
	left, right, up, down := false, false, false, false
	for d := g.radius + 1; d <= 4*g.radius; d++ {
		for delta := -g.radius; delta <= g.radius; delta++ {
			if y+delta >= 0 && y+delta < g.box.Dy() {
				row := (y+delta)*w + x
				left = left || x >= d && g.outlined[row-d] > 0
				right = right || x+d < w && g.outlined[row+d] > 0
			}
			if x+delta >= 0 && x+delta < w {
				col := y*w + x + delta
				up = up || y >= d && g.outlined[col-d*w] > 0
				down = down || y+d < g.box.Dy() && g.outlined[col+d*w] > 0
			}
			if left && right || up && down {
				return true
			}
		}
	}
	return false
}
