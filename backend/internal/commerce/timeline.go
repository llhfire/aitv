package commerce

import (
	"sort"
	"strings"

	"infinite-canvas/backend/internal/cut"
)

// SourceWindow is independent of placement; even two shots from the same
// resource can have different trims and playback rates.
func (item EDLItem) SourceWindow() cut.Window {
	w := cut.Window{In: max(0, item.StartMs), Out: item.EndMs, Rate: item.Speed}
	if strings.EqualFold(strings.TrimSpace(item.Kind), "image_clip") {
		w.In, w.Rate = 0, 1
		if w.Out <= 0 {
			w.Out = 3000
		}
	}
	return w
}

func (item *EDLItem) UseSpokenCaption() {
	text := strings.TrimSpace(item.SpokenText)
	if text == "" {
		return
	}
	w := item.SourceWindow()
	item.SourceSubtitles = []EDLSubtitle{{StartMs: w.In, EndMs: w.Out, Text: text, Highlight: item.Section == "hook" || item.Section == "cta"}}
}

func (edl CommerceEDL) HasSourceSubtitles() bool {
	for _, item := range edl.Items {
		if len(item.SourceSubtitles) > 0 {
			return true
		}
	}
	return false
}

// RebuildSubtitles materializes the output track from immutable source cues.
// A separately authored global track has no source bindings and stays intact.
func (edl *CommerceEDL) RebuildSubtitles() {
	if !edl.HasSourceSubtitles() {
		return
	}
	var cursor int64
	cues := make([]EDLSubtitle, 0, len(edl.Items))
	for _, item := range edl.Items {
		if !item.Enabled {
			continue
		}
		w := item.SourceWindow()
		w.Offset = cursor
		cues = w.AppendCues(cues, item.SourceSubtitles)
		cursor += w.Duration()
	}
	sort.SliceStable(cues, func(i, j int) bool {
		if cues[i].StartMs != cues[j].StartMs {
			return cues[i].StartMs < cues[j].StartMs
		}
		return cues[i].EndMs < cues[j].EndMs
	})
	edl.Subtitles = cues
}

// Keep hook captions relative to the replaced clip, not the original asset.
func (item *EDLItem) ReplaceVisual(kind, resource string, fallbackMs int64) {
	w := item.SourceWindow()
	duration := w.Duration()
	if duration == 0 {
		duration = fallbackMs
	}
	item.SourceSubtitles = w.AppendCues(nil, item.SourceSubtitles)
	item.Kind, item.SourceResourceID = kind, resource
	item.StartMs, item.EndMs, item.Speed, item.Enabled = 0, duration, 1, true
}

type alignmentCue struct {
	ShotID string `json:"shotId"`
	cut.Cue
}

// A cue without a shot id can only be assigned when its source range
// identifies exactly one shot. Two separate takes often both begin at zero.
func bindCaptions(items []EDLItem, subtitles []alignmentCue) {
	matched := false
	for _, sub := range subtitles {
		sub.Text = strings.TrimSpace(sub.Text)
		if sub.Text == "" || sub.EndMs <= sub.StartMs || sub.StartMs < 0 {
			continue
		}
		index := -1
		for i, item := range items {
			if sub.ShotID != "" && item.ShotID != sub.ShotID {
				continue
			}
			w := item.SourceWindow()
			if sub.ShotID == "" && (sub.StartMs < w.In || sub.EndMs > w.Out) {
				continue
			}
			if _, ok := w.Project(sub.Cue); !ok {
				continue
			}
			if index >= 0 {
				index = -1
				break
			}
			index = i
		}
		if index >= 0 {
			items[index].SourceSubtitles = append(items[index].SourceSubtitles, sub.Cue)
			matched = true
		}
	}
	if !matched {
		for i := range items {
			items[i].UseSpokenCaption()
		}
	}
}
