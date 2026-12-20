// Package cut maps half-open media ranges onto the output timeline in milliseconds.
// It has no knowledge of files, projects, providers or render jobs.
package cut

import (
	"fmt"
	"math"
	"strings"
)

func Speed(rate float64) float64 {
	if rate <= 0 || math.IsInf(rate, 0) || math.IsNaN(rate) || math.Abs(rate-1) < 1e-6 {
		return 1
	}
	return rate
}

func SourceDuration(ms int64, rate float64) int64 {
	if s := Speed(rate); s != 1 {
		return int64(math.Round(float64(ms) * s))
	}
	return ms
}

func PlaybackDuration(ms int64, rate float64) int64 {
	if ms <= 0 {
		return 0
	}
	return max(1, int64(math.Round(float64(ms)/Speed(rate))))
}

type Cue struct {
	StartMs   int64  `json:"startMs"`
	EndMs     int64  `json:"endMs"`
	Text      string `json:"text"`
	Highlight bool   `json:"highlight"`
}

// Window keeps trim points on the source clock and the destination offset separate.
type Window struct {
	In, Out, Offset int64
	Rate            float64
}

func (w Window) Duration() int64 { return PlaybackDuration(w.Out-w.In, w.Rate) }

// Project clips a source cue to the used range before applying speed and offset.
func (w Window) Project(c Cue) (Cue, bool) {
	a, b := max(c.StartMs, w.In), min(c.EndMs, w.Out)
	if b <= a {
		return Cue{}, false
	}
	c.StartMs = w.Offset + PlaybackDuration(a-w.In, w.Rate)
	c.EndMs = w.Offset + PlaybackDuration(b-w.In, w.Rate)
	return c, c.EndMs > c.StartMs
}

func (w Window) AppendCues(dst, source []Cue) []Cue {
	for _, cue := range source {
		if c, ok := w.Project(cue); ok && strings.TrimSpace(c.Text) != "" {
			dst = append(dst, c)
		}
	}
	return dst
}

func SRTTimestamp(ms int64) string {
	ms = max(0, ms)
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}
