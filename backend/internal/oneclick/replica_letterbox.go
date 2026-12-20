package oneclick

// A source matte must be symmetric, neutral, and have a sharp, fixed
// boundary throughout the active shot. Ambiguous footage stays untouched.
type replicaLetterbox struct {
	rows int
}

func (b *replicaLetterbox) observe(i int, frame []byte, w, h int) {
	if i > 0 && b.rows == 0 {
		return
	}
	rows := letterboxRows(frame, w, h)
	if i == 0 {
		b.rows = rows
	} else if b.rows != rows {
		b.rows = 0
	}
}

func letterboxRows(frame []byte, w, h int) int {
	// Allow small H.264 ringing at the edge, but require nearly black
	// luma across the entire row, followed by a clear step to the image.
	boundary := func(start, step int) int {
		for n, y := 0, start; n <= h/4; n, y = n+1, y+step {
			lit, sum := 0, 0
			for _, pixel := range frame[y*w : (y+1)*w] {
				sum += int(pixel)
				if pixel >= 48 {
					lit++
				}
			}
			if lit > 0 || sum > 18*w || sum < 14*w {
				if n >= max(12, h/40) && n%2 == 0 && lit*3 >= w {
					return n
				}
				return 0
			}
		}
		return 0
	}
	rows := boundary(0, 1)
	if rows == 0 || boundary(h-1, -1) != rows {
		return 0
	}
	for _, plane := range []int{w * h, w * h * 5 / 4} {
		size := rows * w / 4
		for _, start := range []int{plane, plane + w*h/4 - size} {
			for _, pixel := range frame[start : start+size] {
				if pixel < 120 || pixel > 136 {
					return 0
				}
			}
		}
	}
	return rows
}

func (b replicaLetterbox) restore(frame []byte, w, h int) {
	if b.rows == 0 {
		return
	}
	fill := func(plane []byte, size int, value byte) {
		for i := range size {
			plane[i], plane[len(plane)-1-i] = value, value
		}
	}
	fill(frame[:w*h], b.rows*w, 16)
	fill(frame[w*h:w*h*5/4], b.rows*w/4, 128)
	fill(frame[w*h*5/4:], b.rows*w/4, 128)
}
