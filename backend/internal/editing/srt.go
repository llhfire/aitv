package editing

import (
	"fmt"
	"strings"

	"infinite-canvas/backend/internal/cut"
)

// FormatSRTTimestamp 将毫秒时间格式化为 SRT 时间戳 hh:mm:ss,mmm。
func FormatSRTTimestamp(ms int64) string { return cut.SRTTimestamp(ms) }

func BuildSubtitleSRT(subtitles []Subtitle) string {
	if len(subtitles) == 0 {
		return ""
	}
	var out strings.Builder
	for i, clip := range subtitles {
		fmt.Fprintf(&out, "%d\n%s --> %s\n%s\n\n",
			i+1,
			FormatSRTTimestamp(clip.StartMs),
			FormatSRTTimestamp(clip.StartMs+clip.DurationMs),
			clip.Text)
	}
	return out.String()
}
