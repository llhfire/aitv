package oneclick

import (
	"fmt"
	"strings"
)

// combineEditPrompt merges the two user-facing edit fields into one prompt.
// Empty pieces are omitted so the upstream never receives a leading/trailing
// newline or a bare newline prompt.
func combineEditPrompt(productNote, extraNote string) string {
	note := strings.TrimSpace(productNote)
	extra := strings.TrimSpace(extraNote)
	if note == "" {
		return extra
	}
	if extra == "" {
		return note
	}
	return note + "\n" + extra
}

// ValidEditPrompt keeps prompt optimization, quotation and execution within
// the same combined UTF-8 input budget.
func ValidEditPrompt(productNote, extraNote string) bool {
	prompt := combineEditPrompt(productNote, extraNote)
	return prompt != "" && len(prompt) <= 12000
}

// Describe the same windows the splitter, reviewer and compositor consume.
// Adjacent windows mark a camera cut. A gap is padding, never a new shot.
func (p videoPlan) hitEditPrompt(base string, index int) string {
	span := p.EditSegments[index]
	duration := span.EndSec - span.StartSec
	var note strings.Builder
	fmt.Fprintf(&note, "\n\n【命中片段编辑】原片全长 %.3f 秒。", p.EditDuration)
	if hitPlanWholeVideo(p) {
		note.WriteString("本次输入为原片完整片段。")
	} else {
		fmt.Fprintf(&note, "本次为第 %d/%d 个命中片段，输入长 %d 秒。", index+1, len(p.EditSegments), duration)
	}
	note.WriteString("按输入视频原速等长返回，时间单位为秒，区间含起点不含终点。")
	interval := func(start, end int) string {
		return fmt.Sprintf("[%.3f,%.3f)", float64(start)/editFPS, float64(end)/editFPS)
	}
	offset := span.StartSec * editFPS
	var cuts, padding []string
	cursor, start := 0, 0
	windows := p.relativeWindows(index)
	for i, w := range windows {
		if w.StartFrame > cursor {
			padding = append(padding, interval(cursor, w.StartFrame))
		}
		if i == 0 || w.StartFrame > cursor {
			start = w.StartFrame
		} else {
			cuts = append(cuts, fmt.Sprintf("%.3f", float64(w.StartFrame)/editFPS))
		}
		cursor = w.EndFrame
		if i+1 == len(windows) || windows[i+1].StartFrame > cursor {
			fmt.Fprintf(&note, "\n有效段内时间 %s 对应原片 %s。", interval(start, cursor), interval(offset+start, offset+cursor))
		}
	}
	if cursor < duration*editFPS {
		padding = append(padding, interval(cursor, duration*editFPS))
	}
	if len(cuts) > 0 {
		fmt.Fprintf(&note, "\n保留段内切点 %s 秒，切点前后分别按原镜头编辑，不跨镜延续动作。", strings.Join(cuts, ", "))
	}
	if len(padding) > 0 {
		fmt.Fprintf(&note, "\n段内 %s 为补帧或空白，保持原样，不延展动作或挪动有效画面。", strings.Join(padding, "、"))
	}
	note.WriteString("\n只修改有效时间内指定目标的可见部分。商品图仅提供产品外观，禁止带入图中背景、台面或构图。所有镜头中同款产品外观一致，保留原有数量、透视、遮挡、光影和运动模糊。")
	note.WriteString("从首帧起逐帧保留原场景、画幅四边、机位、运镜、人物面容及动作、口型开合时刻和字幕花字的内容、位置与出入时间。禁止裁切、变速、增删镜头、添加转场或水印。")
	return segmentPrompt(base, note.String())
}
