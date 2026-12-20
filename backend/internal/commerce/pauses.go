package commerce

import "fmt"

// CutPauses applies the ordered VAD gaps to the chosen takes, including a
// single ASR sentence spanning several speech islands. A generated hook
// may use the same asset as a take; only live clips are cut.
func (edl *CommerceEDL) CutPauses(pauses []EDLRemovedSegment) {
	if len(pauses) == 0 {
		return
	}
	bySource := make(map[string][]EDLRemovedSegment)
	for _, gap := range pauses {
		bySource[gap.SourceResourceID] = append(bySource[gap.SourceResourceID], gap)
	}
	items := make([]EDLItem, 0, len(edl.Items))
	type gapKey struct {
		source     string
		start, end int64
	}
	seen := map[gapKey]bool{}
	for _, r := range edl.RemovedSegments {
		seen[gapKey{r.SourceResourceID, r.StartMs, r.EndMs}] = true
	}
	bounds := make(map[string][2]int64)
	if edl.HasSourceSubtitles() {
		edl.Subtitles = []EDLSubtitle{}
	}
	for _, item := range edl.Items {
		if item.Kind != "live_clip" {
			items = append(items, item)
			continue
		}
		span, ok := bounds[item.SourceResourceID]
		if !ok || item.StartMs < span[0] {
			span[0] = item.StartMs
		}
		span[1] = max(span[1], item.EndMs)
		bounds[item.SourceResourceID] = span
		start := item.StartMs
		first := len(items)
		appendPart := func(end int64) {
			if start >= end {
				return
			}
			part := item
			part.StartMs, part.EndMs = start, end
			part.SourceSubtitles = nil
			for _, cue := range item.SourceSubtitles {
				if cue.EndMs > start && cue.StartMs < end {
					part.SourceSubtitles = append(part.SourceSubtitles, cue)
				}
			}
			if len(items) > first {
				part.ID = fmt.Sprintf("%s-part-%d", item.ID, len(items)-first+1)
			}
			items = append(items, part)
		}
		for _, gap := range bySource[item.SourceResourceID] {
			if gap.StartMs >= item.EndMs {
				break
			}
			if gap.EndMs <= start {
				continue
			}
			appendPart(gap.StartMs)
			start = max(start, gap.EndMs)
		}
		appendPart(item.EndMs)
	}
	// Include pauses already excluded at sentence boundaries in the review.
	for _, gap := range pauses {
		span, ok := bounds[gap.SourceResourceID]
		if !ok || gap.StartMs >= span[1] || gap.EndMs <= span[0] {
			continue
		}
		gap.StartMs, gap.EndMs = max(gap.StartMs, span[0]), min(gap.EndMs, span[1])
		key := gapKey{gap.SourceResourceID, gap.StartMs, gap.EndMs}
		if !seen[key] {
			edl.RemovedSegments = append(edl.RemovedSegments, gap)
			seen[key] = true
		}
	}
	edl.Items = items
	edl.RebuildSubtitles()
}
