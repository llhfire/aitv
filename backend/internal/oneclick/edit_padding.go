package oneclick

import (
	"context"
	"fmt"
	"strings"
)

// SplitEditWindows keeps the provider's whole-second clock but excludes every
// non-hit source frame and audio sample before encoding the upload.
func (c *TOSComposer) SplitEditWindows(ctx context.Context, owner, job, sourceID string, ranges []EditHitSpan, windows [][]EditWindow) ([]string, error) {
	if len(windows) == 0 || len(windows) != len(ranges) {
		return nil, ErrInvalid
	}
	return c.splitEditSourceRanges(ctx, owner, job, sourceID, ranges, false, windows)
}

func validateEditPadding(ranges []EditHitSpan, windows [][]EditWindow, frameCount int) error {
	cursor := 0
	for i, span := range ranges {
		if len(windows[i]) == 0 {
			return ErrInvalid
		}
		cursor = max(cursor, span.StartSec*editFPS)
		for _, w := range windows[i] {
			if w.StartFrame < cursor || w.EndFrame <= w.StartFrame || w.EndFrame > min(span.EndSec*editFPS, frameCount) {
				return ErrInvalid
			}
			cursor = w.EndFrame
		}
	}
	return nil
}

// Trim to the retained envelope before cloning its edges. Black out internal
// gaps in place. Audio gates use individual samples, not AAC packet boundaries.
func editPaddingFilters(span EditHitSpan, windows []EditWindow, width, height int) (string, string) {
	const sampleRate = 44100
	const samplesPerFrame = sampleRate / editFPS
	base, limit := span.StartSec*editFPS, span.EndSec*editFPS
	first, last := windows[0].StartFrame, windows[len(windows)-1].EndFrame
	var holes, audible []string
	start := first
	for i, w := range windows {
		if i+1 < len(windows) && windows[i+1].StartFrame == w.EndFrame {
			continue
		}
		audible = append(audible, fmt.Sprintf("between(n,%d,%d)", (start-base)*samplesPerFrame, (w.EndFrame-base)*samplesPerFrame-1))
		if i+1 < len(windows) {
			start = windows[i+1].StartFrame
			holes = append(holes, fmt.Sprintf("between(n,%d,%d)", w.EndFrame-first, start-first-1))
		}
	}
	vf := fmt.Sprintf("setpts=PTS-STARTPTS,fps=%d,trim=start_frame=%d:end_frame=%d,setpts=PTS-STARTPTS,scale=%d:%d,setsar=1,format=yuv420p", editFPS, first, last, width, height)
	if len(holes) != 0 {
		vf += fmt.Sprintf(",drawbox=x=0:y=0:w=iw:h=ih:color=black:t=fill:enable='%s'", strings.Join(holes, "+"))
	}
	vf += fmt.Sprintf(",tpad=start_mode=clone:start=%d:stop_mode=clone:stop=%d", first-base, limit-last)
	gate := strings.Join(audible, "+")
	af := fmt.Sprintf("aresample=%d:first_pts=0,aformat=channel_layouts=stereo,apad,atrim=start_sample=%d:end_sample=%d,asetpts=N/SR/TB,aeval='if(%s,val(0),0)|if(%s,val(1),0)':c=stereo", sampleRate, base*samplesPerFrame, limit*samplesPerFrame, gate, gate)
	return vf, af
}
