package oneclick

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"infinite-canvas/backend/internal/mediatools"
)

// EditWindow is a half-open range on the original 30 fps composition timeline.
// Its segment may include extra context before or after this range.
type EditWindow struct {
	StartFrame int `json:"startFrame"`
	EndFrame   int `json:"endFrame"`
}

const editFPS = 30

func editFrameCount(seconds float64) int {
	return int(math.Round(seconds * editFPS))
}

func wholeSecondCuts(frames []int) []int {
	cuts := make([]int, len(frames))
	for i, frame := range frames {
		cuts[i] = (frame + editFPS/2) / editFPS
	}
	return cuts
}

// Samples describe second-wide slots. Refine each edge only if a real camera
// cut lies within half a sample, preserving the very first and last frames.
func editBoundary(sec, total, frames int, cuts []int) int {
	if sec == 0 {
		return 0
	}
	if sec == total {
		return frames
	}
	target, best, distance := sec*editFPS, sec*editFPS, editFPS/2+1
	for _, cut := range cuts {
		d := max(cut-target, target-cut)
		if cut < target+editFPS/2 && d < distance {
			best, distance = cut, d
		}
	}
	return min(best, frames)
}

// Provider ranges are whole seconds. If adjacent ranges meet at e.g. 7.37 s,
// both may contain second 7, but their frame windows meet at frame 221.
func (p *videoPlan) planEditWindows(hit EditHitPlan) error {
	total := int(math.Ceil(p.EditDuration - editDurationEpsilon))
	frames := editFrameCount(p.EditDuration)
	contexts, err := planHitEditSegments(hit.Spans, total, wholeSecondCuts(hit.ShotFrames))
	if err != nil {
		return err
	}
	boundary := func(sec int) int { return editBoundary(sec, total, frames, hit.ShotFrames) }
	windows := hitWindows(hit, total, frames)
	p.HitMode, p.TotalSeconds = true, total
	for _, span := range contexts {
		var section []EditWindow
		left, right := boundary(span.StartSec), boundary(span.EndSec)
		for _, w := range windows {
			start, end := max(left, w.StartFrame), min(right, w.EndFrame)
			if start < end {
				section = append(section, EditWindow{start, end})
			}
		}
		if len(section) == 0 {
			continue
		}
		span.StartSec = min(span.StartSec, section[0].StartFrame/editFPS)
		span.EndSec = max(span.EndSec, (section[len(section)-1].EndFrame+editFPS-1)/editFPS)
		if span.EndSec-span.StartSec > hitEditSegmentMaxSec {
			// The two partial edge seconds can push an otherwise valid
			// 30-second request over the limit. Split at a nearby whole second.
			mid := (span.StartSec + span.EndSec) / 2
			var first, second []EditWindow
			for _, w := range section {
				if w.StartFrame < mid*editFPS {
					first = append(first, EditWindow{w.StartFrame, min(w.EndFrame, mid*editFPS)})
				}
				if w.EndFrame > mid*editFPS {
					second = append(second, EditWindow{max(w.StartFrame, mid*editFPS), w.EndFrame})
				}
			}
			if len(first) > 0 {
				p.EditSegments = append(p.EditSegments, EditHitSpan{span.StartSec, mid})
				p.EditWindows = append(p.EditWindows, first)
			}
			span.StartSec, section = mid, second
		}
		if len(section) > 0 {
			p.EditSegments = append(p.EditSegments, span)
			p.EditWindows = append(p.EditWindows, section)
		}
	}
	if len(p.EditSegments) == 0 || len(p.EditSegments) > maxLongSegments {
		return &sub2APIVideoValidationError{message: "原片命中范围无法分为 1 至 12 个有效片段"}
	}
	return nil
}

// Edit and replica must use identical cut positions even if their paid
// requests are grouped and padded differently.
func hitWindows(hit EditHitPlan, total, frames int) []EditWindow {
	cuts := slices.Clone(hit.ShotFrames)
	slices.Sort(cuts)
	var windows []EditWindow
	for _, h := range normalizeHitSpans(hit.Spans, total) {
		start := editBoundary(h.StartSec, total, frames, cuts)
		end := editBoundary(h.EndSec, total, frames, cuts)
		for _, cut := range cuts {
			if cut > start && cut < end {
				windows = append(windows, EditWindow{start, cut})
				start = cut
			}
		}
		if start < end {
			windows = append(windows, EditWindow{start, end})
		}
	}
	return windows
}

// Give all streams the same time base. Overlaying at absolute positions keeps
// short results from shifting later shots and never freezes a generated frame.
func editOverlayFilters(clips []EditedTimelineClip, width, height, frames int) ([]string, error) {
	normalize := fmt.Sprintf("setpts=PTS-STARTPTS,fps=%d,%s,format=yuv420p,settb=1/%d", editFPS, mediatools.FitVideo(width, height), editFPS)
	filters := []string{fmt.Sprintf("[0:v:0]%s,setpts=N[base0]", normalize)}
	cursor := 0
	for i, clip := range clips {
		first, end := clip.StartSec*editFPS, min(clip.EndSec*editFPS, frames)
		windows := clip.Windows
		offset := first
		if clip.Replica {
			if len(windows) != 1 {
				return nil, ErrInvalid
			}
			offset = windows[0].StartFrame
		}
		if windows == nil {
			windows = []EditWindow{{first, end}}
		}
		if len(windows) == 0 {
			return nil, ErrInvalid
		}
		var ranges []string
		for j, window := range windows {
			if window.StartFrame < max(cursor, first) || window.EndFrame > end || window.StartFrame >= window.EndFrame {
				return nil, ErrInvalid
			}
			if j == 0 || window.StartFrame > cursor {
				first = window.StartFrame
			}
			cursor = window.EndFrame
			if j+1 == len(windows) || windows[j+1].StartFrame != cursor {
				// Older FFmpeg versions count overlay n from when the second
				// stream becomes available. t stays on the base stream's clock.
				// Half-frame boundaries tolerate time-base rounding.
				ranges = append(ranges, fmt.Sprintf("between(t*%d,%.1f,%.1f)", editFPS, float64(first)-0.5, float64(cursor)-0.5))
			}
		}
		filters = append(filters,
			fmt.Sprintf("[%d:v:0]%s,setpts=N+%d[edit%d]", i+1, normalize, offset, i),
			fmt.Sprintf("[base%d][edit%d]overlay=eof_action=pass:repeatlast=0:enable='%s'[base%d]", i, i, strings.Join(ranges, "+"), i+1))
	}
	return append(filters, fmt.Sprintf("[base%d]trim=end_frame=%d,setpts=PTS-STARTPTS[v]", len(clips), frames)), nil
}
