package oneclick

import (
	"math"
	"slices"
)

type replicaHitSample struct {
	Frame int  `json:"frame"`
	Hit   bool `json:"hit"`
}

func denseReplicaSampling(seconds float64) bool {
	return seconds >= minEditDurationSec && seconds <= 12
}

// Keep negative samples too. Only adjacent observations on the same side of
// a cut can establish where the product entered or exited a shot.
func shortReplicaHits(results []hitFrameResult, frames []editHitFrame, duration float64) EditHitPlan {
	var p EditHitPlan
	for i, result := range results {
		frame := frames[i].SourceFrame
		p.Samples = append(p.Samples, replicaHitSample{frame, result.Hit})
		if result.Hit {
			sec := frame / editFPS
			p.Spans = append(p.Spans, EditHitSpan{sec, sec + 1})
		}
	}
	p.Spans = normalizeHitSpans(p.Spans, int(math.Ceil(duration-editDurationEpsilon)))
	return p
}

// Partition samples at hard cuts first. Even when the samples on both sides
// are positive, an unsampled intervening shot must pass through untouched.
func sampledReplicaWindows(hit EditHitPlan, frames int) []EditWindow {
	var windows []EditWindow
	samples := hit.Samples
	start := 0
	for _, end := range append(slices.Clone(hit.ShotFrames), frames) {
		n := 0
		for n < len(samples) && samples[n].Frame < end {
			n++
		}
		left := start
		for i, sample := range samples[:n] {
			right := end
			if i+1 < n {
				right = (sample.Frame + samples[i+1].Frame) / 2
			}
			if sample.Hit {
				if i > 0 && samples[i-1].Hit {
					windows[len(windows)-1].EndFrame = right
				} else {
					windows = append(windows, EditWindow{left, right})
				}
			}
			left = right
		}
		samples, start = samples[n:], end
	}
	return windows
}
