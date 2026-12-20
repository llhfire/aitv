package oneclick

import (
	"context"
	"slices"
)

const (
	riskSide  = 64
	riskBytes = riskSide * riskSide * 3
)

// ReplicaRiskFrames picks inspection candidates, not new cuts. The product
// tracker determines which parts are actually visible at these times.
// Even at 30 seconds the dense RGB pass reads less than 11 MiB of samples.
func (c *TOSComposer) ReplicaRiskFrames(ctx context.Context, owner, job, clip string, frames, limit int) ([]int, error) {
	if limit < 2 || limit > replicaMaxTrackFrames {
		return nil, ErrInvalid
	}
	data, err := c.replicaKeySamples(ctx, owner, job, clip, frames, nil)
	if err != nil {
		return nil, err
	}
	return chooseRiskFrames(data, min(limit, frames)), nil
}

// Combine the three most changed tiles with the full view. A small object
// entering at the edge can be significant even if the rest of the scene is
// static. Compare color channels and clip both codec noise and large flashes.
func riskDelta(a, b []byte) float64 {
	const tile = 8
	const row = 3 * riskSide
	var first, second, third, total int
	for y := 0; y < riskSide; y += tile {
		for x := 0; x < row; x += tile * 3 {
			s := 0
			for dy := range tile {
				start := (y+dy)*row + x
				for p := start; p < start+tile*3; p++ {
					d := int(a[p]) - int(b[p])
					s += min(76, max(0, d-4, -d-4))
				}
			}
			total += s
			switch {
			case s > first:
				first, second, third = s, first, second
			case s > second:
				second, third = s, second
			case s > third:
				third = s
			}
		}
	}
	return 0.7*float64(first+second+third)/(3*tile*tile*3) + 0.3*float64(total)/riskBytes
}

func chooseRiskFrames(data []byte, count int) []int {
	n := len(data) / riskBytes
	frame := func(i int) []byte { return data[i*riskBytes : (i+1)*riskBytes] }
	chosen := []int{0, n - 1}
	if count == 2 {
		return chosen
	}
	// Single-step changes catch a flash or re-entry. A four-frame baseline
	// also catches turns, favoring poses that settle just after the motion.
	scores := make([]float64, n)
	step := riskDelta(frame(0), frame(1))
	var peakMotion float64
	opening := 1
	for i := 1; i < n-1; i++ {
		next := riskDelta(frame(i), frame(i+1))
		turn := riskDelta(frame(i), frame(max(0, i-4)))
		scores[i] = 0.6*step + 0.4*turn + 0.35*max(0, turn-next)
		peakMotion = max(peakMotion, scores[i])
		if i <= editFPS/10 && scores[i] > scores[opening] {
			opening = i
		}
		// Between two fast motions, reward a brief hold (e.g. contact
		// with a face) distinct from both views half a second away.
		const reach = editFPS / 2
		if i >= reach && i+reach < n {
			left := riskDelta(frame(i), frame(i-reach))
			right := riskDelta(frame(i), frame(i+reach))
			scores[i] += max(0, min(left, right)-max(step, next))
		}
		step = next
	}
	// A fast initial turn can expose a side for only a few frames. Reserve
	// a second opening view only when its change is strong for this shot.
	if count >= 4 && scores[opening] >= max(8, 0.65*peakMotion) {
		chosen = append(chosen, opening)
	}
	// Suppress nearby peaks from one movement. For quiet footage or equal
	// scores, prefer the largest remaining gap.
	spacing := max(1, min(editFPS, n/count))
	for len(chosen) < count {
		best, gap, peak := 0, 0, -1.0
		for i := 1; i < n-1; i++ {
			dist := n
			for _, prev := range chosen {
				dist = min(dist, max(i-prev, prev-i))
			}
			if dist == 0 {
				continue
			}
			score := (1 + scores[i]) * float64(min(dist, spacing))
			if score > peak || score == peak && dist > gap {
				best, gap, peak = i, dist, score
			}
		}
		chosen = append(chosen, best)
	}
	slices.Sort(chosen)
	return chosen
}
