package mediatools

import (
	"fmt"
	"math"
	"strings"

	"infinite-canvas/backend/internal/cut"
)

// FitVideo preserves the full picture; callers choose the frame rate and time base.
func FitVideo(width, height int) string {
	return fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1", width, height, width, height)
}

func VideoPTS(speed float64) string {
	if rate := cut.Speed(speed); rate != 1 {
		return fmt.Sprintf("(PTS-STARTPTS)/%.6f", rate)
	}
	return "PTS-STARTPTS"
}

// AudioTempoFilters breaks speeds outside FFmpeg's single atempo [0.5, 2.0] range
// into chained filters (e.g. 0.25 -> atempo=0.5,atempo=0.5; 4.0 -> atempo=2,atempo=2).
func AudioTempoFilters(speed float64) string {
	s := cut.Speed(speed)
	if math.Abs(s-1) < 1e-6 {
		return ""
	}
	var b strings.Builder
	for s > 2.0+1e-6 {
		b.WriteString(",atempo=2.000000")
		s /= 2.0
	}
	for s < 0.5-1e-6 {
		b.WriteString(",atempo=0.500000")
		s /= 0.5
	}
	fmt.Fprintf(&b, ",atempo=%.6f", s)
	return b.String()
}
