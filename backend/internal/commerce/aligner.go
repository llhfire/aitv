package commerce

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
)

// TranscriptSegment is one timed chunk of spoken text from a raw video.
type TranscriptSegment struct {
	ID         string `json:"id,omitempty"`
	ResourceID string `json:"resourceId"`
	StartMs    int64  `json:"startMs"`
	EndMs      int64  `json:"endMs"`
	Text       string `json:"text"`
}

// SpeechSegment and ASRSegment alias TranscriptSegment so callers can pass
// manual transcripts and ASR results through distinct parameters.
type SpeechSegment = TranscriptSegment
type ASRSegment = TranscriptSegment

type preparedSegment struct {
	TranscriptSegment
	norm      string
	order     int
	firstSeen int
}

type alignLLMItem struct {
	ShotID           string   `json:"shotId"`
	SourceResourceID string   `json:"sourceResourceId"`
	StartMs          *int64   `json:"startMs"`
	EndMs            *int64   `json:"endMs"`
	SpokenText       string   `json:"spokenText"`
	OverlayText      string   `json:"overlayText"`
	Enabled          *bool    `json:"enabled"`
	Speed            *float64 `json:"speed"`
	PipResourceID    string   `json:"pipResourceId"`
	PipPosition      string   `json:"pipPosition"`
}

type alignLLMResponse struct {
	Items           []alignLLMItem      `json:"items"`
	RemovedSegments []EDLRemovedSegment `json:"removedSegments"`
	Subtitles       []EDLSubtitle       `json:"subtitles"`
}

// AlignTranscriptToStoryboard aligns raw-video transcripts to storyboard shots.
// When a text model is available it is asked to match lines semantically and
// detect repeated NG takes (keeping the last complete take); if the model is
// absent, errors, or returns incomplete/invalid data, a deterministic
// similarity + sequential split fallback always produces a legal EDL.
func AlignTranscriptToStoryboard(ctx context.Context, llm TextCompleter, shots []StoryboardShot, rawVideoIDs []string, speechSegments []SpeechSegment, asrSegments []ASRSegment) (CommerceEDL, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	segments := prepareAlignmentSegments(rawVideoIDs, speechSegments, asrSegments)
	if len(shots) == 0 {
		return finalizeEDL(nil, nil, nil), nil
	}
	if llm != nil {
		if edl, ok := tryLLMAlignment(ctx, llm, shots, rawVideoIDs, segments); ok {
			return edl, nil
		}
	}
	return deterministicAlignment(shots, rawVideoIDs, segments), nil
}

func finalizeEDL(removed []EDLRemovedSegment, items []EDLItem, subtitles []EDLSubtitle) CommerceEDL {
	if removed == nil {
		removed = []EDLRemovedSegment{}
	}
	if items == nil {
		items = []EDLItem{}
	}
	if subtitles == nil {
		subtitles = []EDLSubtitle{}
	}
	return CommerceEDL{
		AspectRatio:     "9:16",
		TargetFPS:       30,
		RemovedSegments: removed,
		Items:           items,
		Subtitles:       subtitles,
		UpdatedAt:       time.Now().UTC(),
	}
}

func prepareAlignmentSegments(rawVideoIDs []string, speechSegments []SpeechSegment, asrSegments []ASRSegment) []preparedSegment {
	source := speechSegments
	if len(source) == 0 {
		source = asrSegments
	}
	resourceOrder := map[string]int{}
	for index, id := range rawVideoIDs {
		if id != "" {
			if _, exists := resourceOrder[id]; !exists {
				resourceOrder[id] = index
			}
		}
	}
	fallbackResource := ""
	if len(rawVideoIDs) > 0 {
		fallbackResource = rawVideoIDs[0]
	}
	result := make([]preparedSegment, 0, len(source))
	for index, segment := range source {
		if segment.ResourceID == "" {
			segment.ResourceID = fallbackResource
		}
		if segment.StartMs < 0 {
			segment.StartMs = 0
		}
		if segment.EndMs <= segment.StartMs {
			segment.EndMs = segment.StartMs + 500
		}
		segment.Text = strings.TrimSpace(segment.Text)
		if _, exists := resourceOrder[segment.ResourceID]; !exists {
			resourceOrder[segment.ResourceID] = len(rawVideoIDs) + index
		}
		result = append(result, preparedSegment{
			TranscriptSegment: segment,
			norm:              normalizeMatchText(segment.Text),
			order:             resourceOrder[segment.ResourceID],
			firstSeen:         index,
		})
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].order != result[j].order {
			return result[i].order < result[j].order
		}
		if result[i].StartMs != result[j].StartMs {
			return result[i].StartMs < result[j].StartMs
		}
		if result[i].EndMs != result[j].EndMs {
			return result[i].EndMs < result[j].EndMs
		}
		return result[i].firstSeen < result[j].firstSeen
	})
	return result
}

func resourceMaxEnds(segments []preparedSegment) map[string]int64 {
	bounds := map[string]int64{}
	for _, segment := range segments {
		if segment.ResourceID == "" {
			continue
		}
		if end, exists := bounds[segment.ResourceID]; !exists || segment.EndMs > end {
			bounds[segment.ResourceID] = segment.EndMs
		}
	}
	return bounds
}

func allowedResources(rawVideoIDs []string, shots []StoryboardShot, segments []preparedSegment) map[string]bool {
	allowed := map[string]bool{}
	for _, id := range rawVideoIDs {
		if id != "" {
			allowed[id] = true
		}
	}
	for _, segment := range segments {
		if segment.ResourceID != "" {
			allowed[segment.ResourceID] = true
		}
	}
	for _, shot := range shots {
		if shot.SelectedAssetID != "" {
			allowed[shot.SelectedAssetID] = true
		}
		if shot.ProductImageResourceID != "" {
			allowed[shot.ProductImageResourceID] = true
		}
		for _, candidate := range shot.Candidates {
			if candidate.ResourceID != "" {
				allowed[candidate.ResourceID] = true
			}
		}
	}
	return allowed
}

func isLiveShot(shot StoryboardShot) bool {
	switch shot.SlotType {
	case "", "live_action", "product_pip":
		return true
	default:
		return false
	}
}

func selectedSlotAsset(shot StoryboardShot) (resourceID, mediaKind string) {
	if shot.SelectedAssetID != "" {
		for _, candidate := range shot.Candidates {
			if candidate.ResourceID == shot.SelectedAssetID {
				return candidate.ResourceID, candidate.MediaKind
			}
		}
		return shot.SelectedAssetID, ""
	}
	for _, candidate := range shot.Candidates {
		if candidate.Selected && candidate.ResourceID != "" {
			return candidate.ResourceID, candidate.MediaKind
		}
	}
	for _, candidate := range shot.Candidates {
		if candidate.ResourceID != "" {
			return candidate.ResourceID, candidate.MediaKind
		}
	}
	return "", ""
}

func deriveEDLKind(shot StoryboardShot, mediaKind string) string {
	switch shot.SlotType {
	case "ai_generated":
		if strings.EqualFold(strings.TrimSpace(mediaKind), "image") {
			return "image_clip"
		}
		return "ai_clip"
	case "product_pip":
		return "live_clip"
	case "live_action", "":
		return "live_clip"
	default:
		return "live_clip"
	}
}

func defaultGeneratedItem(shot StoryboardShot, index int) EDLItem {
	durationMs := int64(shot.DurationSec) * 1000
	if durationMs <= 0 {
		durationMs = 3000
	}
	resourceID, mediaKind := selectedSlotAsset(shot)
	item := EDLItem{
		ID:               fmt.Sprintf("item-%d", index+1),
		ShotID:           shot.ID,
		Section:          shot.Section,
		Kind:             deriveEDLKind(shot, mediaKind),
		SourceResourceID: resourceID,
		StartMs:          0,
		EndMs:            durationMs,
		Speed:            1,
		Enabled:          true,
		SpokenText:       strings.TrimSpace(shot.SpokenText),
		OverlayText:      strings.TrimSpace(shot.OverlayText),
	}
	applyPip(&item, shot, "")
	return item
}

func applyPip(item *EDLItem, shot StoryboardShot, overridePosition string) {
	pipResource := strings.TrimSpace(shot.ProductImageResourceID)
	if pipResource == "" {
		pipResource = strings.TrimSpace(item.PipResourceID)
	}
	if pipResource == "" {
		return
	}
	item.PipResourceID = pipResource
	position := strings.TrimSpace(overridePosition)
	if position == "" {
		position = strings.TrimSpace(item.PipPosition)
	}
	if position == "" {
		position = "top_right"
	}
	item.PipPosition = position
}

func deterministicAlignment(shots []StoryboardShot, rawVideoIDs []string, segments []preparedSegment) CommerceEDL {
	items := make([]EDLItem, 0, len(shots))
	removed := []EDLRemovedSegment{}
	subtitles := []EDLSubtitle{}
	bounds := resourceMaxEnds(segments)
	cursor := 0
	lastResource := ""
	if len(rawVideoIDs) > 0 {
		lastResource = rawVideoIDs[0]
	}
	lastEnd := int64(0)

	for shotIndex, shot := range shots {
		if !isLiveShot(shot) {
			item := defaultGeneratedItem(shot, shotIndex)
			items = append(items, item)
			subtitles = appendSubtitleForItem(subtitles, item)
			continue
		}
		if cursor >= len(segments) {
			durationMs := int64(shot.DurationSec) * 1000
			if durationMs <= 0 {
				durationMs = 3000
			}
			resourceID := lastResource
			start, end := nextSyntheticWindow(resourceID, lastEnd, durationMs, bounds)
			item := EDLItem{
				ID:               fmt.Sprintf("item-%d", shotIndex+1),
				ShotID:           shot.ID,
				Section:          shot.Section,
				Kind:             "live_clip",
				SourceResourceID: resourceID,
				StartMs:          start,
				EndMs:            end,
				Speed:            1,
				Enabled:          true,
				SpokenText:       strings.TrimSpace(shot.SpokenText),
				OverlayText:      strings.TrimSpace(shot.OverlayText),
			}
			applyPip(&item, shot, "")
			items = append(items, item)
			subtitles = appendSubtitleForItem(subtitles, item)
			lastEnd = end
			continue
		}
		shotNorm := normalizeMatchText(shot.SpokenText)
		chosen := cursor
		if shotNorm != "" {
			bestScore := 0.0
			bestIndex := cursor
			for index := cursor; index < len(segments); index++ {
				score := textSimilarity(shotNorm, segments[index].norm)
				if score > bestScore {
					bestScore = score
					bestIndex = index
				}
			}
			if bestScore >= 0.35 {
				chosen = bestIndex
				threshold := bestScore * 0.85
				if threshold < 0.42 {
					threshold = 0.42
				}
				for chosen+1 < len(segments) {
					nextScore := textSimilarity(shotNorm, segments[chosen+1].norm)
					if nextScore < threshold {
						break
					}
					chosen++
				}
			}
		}
		for index := cursor; index < chosen; index++ {
			skipped := segments[index]
			reason := "ng_repeat"
			similarity := 0.0
			if shotNorm != "" {
				similarity = textSimilarity(shotNorm, skipped.norm)
			}
			if isSilenceSegment(skipped) {
				reason = "silence"
			} else if similarity < 0.42 {
				reason = "ng_off_script"
			}
			removed = append(removed, EDLRemovedSegment{
				SourceResourceID: skipped.ResourceID,
				StartMs:          skipped.StartMs,
				EndMs:            skipped.EndMs,
				Reason:           reason,
				Text:             skipped.Text,
			})
		}
		segment := segments[chosen]
		spoken := segment.Text
		if spoken == "" {
			spoken = strings.TrimSpace(shot.SpokenText)
		}
		item := EDLItem{
			ID:               fmt.Sprintf("item-%d", shotIndex+1),
			ShotID:           shot.ID,
			Section:          shot.Section,
			Kind:             "live_clip",
			SourceResourceID: segment.ResourceID,
			StartMs:          segment.StartMs,
			EndMs:            segment.EndMs,
			Speed:            1,
			Enabled:          true,
			SpokenText:       spoken,
			OverlayText:      strings.TrimSpace(shot.OverlayText),
		}
		applyPip(&item, shot, "")
		items = append(items, item)
		subtitles = appendSubtitleForItem(subtitles, item)
		cursor = chosen + 1
		lastResource = segment.ResourceID
		lastEnd = segment.EndMs
	}
	return finalizeEDL(removed, items, subtitles)
}

func nextSyntheticWindow(resourceID string, lastEnd, durationMs int64, bounds map[string]int64) (int64, int64) {
	maxEnd, known := bounds[resourceID]
	if !known || maxEnd <= 0 {
		start := lastEnd
		if start < 0 {
			start = 0
		}
		if durationMs <= 0 {
			durationMs = 1000
		}
		return start, start + durationMs
	}
	if lastEnd < maxEnd {
		start := lastEnd
		end := start + durationMs
		if end > maxEnd {
			end = maxEnd
		}
		if end > start {
			return start, end
		}
	}
	end := maxEnd
	start := end - durationMs
	if start < 0 {
		start = 0
	}
	if end <= start {
		end = start + 1
	}
	return start, end
}

func isSilenceSegment(segment preparedSegment) bool {
	if segment.norm == "" {
		return true
	}
	fillers := map[rune]bool{'嗯': true, '啊': true, '哦': true, '呃': true, '额': true, '唔': true, '哈': true, '哎': true, '诶': true, '呀': true, '噢': true}
	for _, r := range segment.norm {
		if !fillers[r] {
			return false
		}
	}
	return true
}

func appendSubtitleForItem(subtitles []EDLSubtitle, item EDLItem) []EDLSubtitle {
	text := strings.TrimSpace(item.SpokenText)
	if text == "" {
		return subtitles
	}
	return append(subtitles, EDLSubtitle{
		StartMs:   item.StartMs,
		EndMs:     item.EndMs,
		Text:      text,
		Highlight: item.Section == "hook" || item.Section == "cta",
	})
}

func tryLLMAlignment(ctx context.Context, llm TextCompleter, shots []StoryboardShot, rawVideoIDs []string, segments []preparedSegment) (CommerceEDL, bool) {
	systemPrompt := `你是短视频粗剪对齐助手。只输出一个严格的 JSON 对象，不要输出 Markdown 代码块或解释。
输入包含分镜 shots（每个镜头有 id、section、spokenText、slotType）与实拍素材口播分段 segments（resourceId、startMs、endMs、text）。
请完成：
1. 将每个 slotType 为 live_action 或 product_pip 的镜头匹配到实拍口播分段的精确 [startMs, endMs]，sourceResourceId 必须来自输入素材。
2. 识别重复的 NG 句（同一句话录了多遍），默认保留最后一遍完整表达；被跳过的片段放入 removedSegments，reason 使用 ng_repeat、silence 或 ng_off_script。
3. 为每个镜头输出一个 items 条目（ai_generated 镜头可使用其 selectedAssetId 或 slots 候选素材，时间从 0 开始），items 按分镜顺序排列。
4. 输出 subtitles 字幕（时间与对应源片段一致，hook/cta 或关键促销信息 highlight=true），可选输出 overlayText 花字。
JSON 结构：
{"items":[{"shotId":"","sourceResourceId":"","startMs":0,"endMs":3000,"spokenText":"","overlayText":"","enabled":true,"speed":1}],"removedSegments":[{"sourceResourceId":"","startMs":0,"endMs":1000,"reason":"ng_repeat","text":""}],"subtitles":[{"startMs":0,"endMs":3000,"text":"","highlight":false}]}
所有时间单位为毫秒，startMs < endMs 且不得超出对应素材的已知时间范围。`
	shotPrompt := make([]map[string]any, 0, len(shots))
	for _, shot := range shots {
		entry := map[string]any{
			"id":          shot.ID,
			"order":       shot.Order,
			"section":     shot.Section,
			"label":       shot.Label,
			"spokenText":  shot.SpokenText,
			"overlayText": shot.OverlayText,
			"slotType":    shot.SlotType,
			"durationSec": shot.DurationSec,
		}
		if resourceID, mediaKind := selectedSlotAsset(shot); resourceID != "" {
			entry["selectedAssetId"] = resourceID
			entry["selectedMediaKind"] = mediaKind
		}
		if shot.ProductImageResourceID != "" {
			entry["productImageResourceId"] = shot.ProductImageResourceID
		}
		shotPrompt = append(shotPrompt, entry)
	}
	shotJSON, _ := json.Marshal(shotPrompt)
	segmentJSON, _ := json.Marshal(segmentsPayload(segments))
	rawIDsJSON, _ := json.Marshal(rawVideoIDs)
	userPrompt := strings.Join([]string{
		"rawVideoIds: " + string(rawIDsJSON),
		"shots: " + string(shotJSON),
		"segments: " + string(segmentJSON),
	}, "\n")
	raw, err := llm.Complete(ctx, systemPrompt, userPrompt)
	if err != nil {
		return CommerceEDL{}, false
	}
	payload, err := extractLLMJSONPayload(raw)
	if err != nil {
		return CommerceEDL{}, false
	}
	var response alignLLMResponse
	if err := json.Unmarshal([]byte(payload), &response); err != nil {
		return CommerceEDL{}, false
	}
	return validateAndBuildLLMAlignment(shots, rawVideoIDs, segments, response)
}

func segmentsPayload(segments []preparedSegment) []map[string]any {
	result := make([]map[string]any, 0, len(segments))
	for _, segment := range segments {
		result = append(result, map[string]any{
			"id":         segment.ID,
			"resourceId": segment.ResourceID,
			"startMs":    segment.StartMs,
			"endMs":      segment.EndMs,
			"text":       segment.Text,
		})
	}
	return result
}

func validateAndBuildLLMAlignment(shots []StoryboardShot, rawVideoIDs []string, segments []preparedSegment, response alignLLMResponse) (CommerceEDL, bool) {
	shotsByID := make(map[string]StoryboardShot, len(shots))
	for _, shot := range shots {
		shotsByID[shot.ID] = shot
	}
	bounds := resourceMaxEnds(segments)
	allowed := allowedResources(rawVideoIDs, shots, segments)
	byShotID := make(map[string]alignLLMItem, len(response.Items))
	for _, item := range response.Items {
		if _, ok := shotsByID[item.ShotID]; !ok {
			return CommerceEDL{}, false
		}
		if _, duplicate := byShotID[item.ShotID]; duplicate {
			return CommerceEDL{}, false
		}
		byShotID[item.ShotID] = item
	}
	liveCount := 0
	for _, shot := range shots {
		if !isLiveShot(shot) {
			continue
		}
		liveCount++
		llmItem, ok := byShotID[shot.ID]
		if !ok {
			return CommerceEDL{}, false
		}
		if !validLLMItemTimes(llmItem, bounds) {
			return CommerceEDL{}, false
		}
		if strings.TrimSpace(llmItem.SourceResourceID) == "" {
			return CommerceEDL{}, false
		}
		if len(allowed) > 0 && !allowed[strings.TrimSpace(llmItem.SourceResourceID)] {
			return CommerceEDL{}, false
		}
	}
	if liveCount == 0 && len(response.Items) == 0 {
		return CommerceEDL{}, false
	}
	items := make([]EDLItem, 0, len(shots))
	for index, shot := range shots {
		llmItem, hasItem := byShotID[shot.ID]
		if !hasItem {
			item := defaultGeneratedItem(shot, index)
			items = append(items, item)
			continue
		}
		startMs := int64(0)
		endMs := int64(0)
		if llmItem.StartMs != nil {
			startMs = *llmItem.StartMs
		}
		if llmItem.EndMs != nil {
			endMs = *llmItem.EndMs
		}
		resourceID := strings.TrimSpace(llmItem.SourceResourceID)
		_, mediaKind := selectedSlotAsset(shot)
		if !isLiveShot(shot) && resourceID == "" {
			resourceID, mediaKind = selectedSlotAsset(shot)
		}
		if !isLiveShot(shot) && (startMs < 0 || endMs <= startMs) {
			durationMs := int64(shot.DurationSec) * 1000
			if durationMs <= 0 {
				durationMs = 3000
			}
			startMs = 0
			endMs = durationMs
		}
		if !isLiveShot(shot) {
			if startMs < 0 {
				startMs = 0
			}
			if endMs <= startMs {
				durationMs := int64(shot.DurationSec) * 1000
				if durationMs <= 0 {
					durationMs = 3000
				}
				endMs = startMs + durationMs
			}
		}
		enabled := true
		if llmItem.Enabled != nil {
			enabled = *llmItem.Enabled
		}
		speed := 1.0
		if llmItem.Speed != nil && *llmItem.Speed > 0 {
			speed = *llmItem.Speed
		}
		spoken := strings.TrimSpace(llmItem.SpokenText)
		if spoken == "" {
			spoken = strings.TrimSpace(shot.SpokenText)
		}
		overlay := strings.TrimSpace(llmItem.OverlayText)
		if overlay == "" {
			overlay = strings.TrimSpace(shot.OverlayText)
		}
		item := EDLItem{
			ID:               fmt.Sprintf("item-%d", index+1),
			ShotID:           shot.ID,
			Section:          shot.Section,
			Kind:             deriveEDLKind(shot, mediaKind),
			SourceResourceID: resourceID,
			StartMs:          startMs,
			EndMs:            endMs,
			Speed:            speed,
			Enabled:          enabled,
			SpokenText:       spoken,
			OverlayText:      overlay,
			PipResourceID:    strings.TrimSpace(llmItem.PipResourceID),
			PipPosition:      strings.TrimSpace(llmItem.PipPosition),
		}
		if !isLiveShot(shot) && item.PipResourceID == "" {
			applyPip(&item, shot, "")
		} else {
			applyPip(&item, shot, llmItem.PipPosition)
		}
		items = append(items, item)
	}
	removed := []EDLRemovedSegment{}
	for _, segment := range response.RemovedSegments {
		resourceID := strings.TrimSpace(segment.SourceResourceID)
		if resourceID == "" || segment.StartMs < 0 || segment.EndMs <= segment.StartMs {
			continue
		}
		if len(allowed) > 0 && !allowed[resourceID] {
			continue
		}
		if maxEnd, known := bounds[resourceID]; known && segment.EndMs > maxEnd {
			continue
		}
		segment.SourceResourceID = resourceID
		segment.Reason = strings.TrimSpace(segment.Reason)
		if segment.Reason == "" {
			segment.Reason = "ng_repeat"
		}
		segment.Text = strings.TrimSpace(segment.Text)
		removed = append(removed, segment)
	}
	sort.SliceStable(removed, func(i, j int) bool {
		if removed[i].SourceResourceID != removed[j].SourceResourceID {
			return removed[i].SourceResourceID < removed[j].SourceResourceID
		}
		return removed[i].StartMs < removed[j].StartMs
	})
	subtitles := []EDLSubtitle{}
	for _, subtitle := range response.Subtitles {
		subtitle.Text = strings.TrimSpace(subtitle.Text)
		if subtitle.Text == "" || subtitle.StartMs < 0 || subtitle.EndMs <= subtitle.StartMs {
			continue
		}
		subtitles = append(subtitles, subtitle)
	}
	if len(subtitles) == 0 {
		for _, item := range items {
			subtitles = appendSubtitleForItem(subtitles, item)
		}
	} else {
		sort.SliceStable(subtitles, func(i, j int) bool {
			if subtitles[i].StartMs != subtitles[j].StartMs {
				return subtitles[i].StartMs < subtitles[j].StartMs
			}
			return subtitles[i].EndMs < subtitles[j].EndMs
		})
	}
	return finalizeEDL(removed, items, subtitles), true
}

func validLLMItemTimes(item alignLLMItem, bounds map[string]int64) bool {
	if item.StartMs == nil || item.EndMs == nil {
		return false
	}
	start, end := *item.StartMs, *item.EndMs
	if start < 0 || end <= start {
		return false
	}
	resourceID := strings.TrimSpace(item.SourceResourceID)
	if maxEnd, known := bounds[resourceID]; known && end > maxEnd {
		return false
	}
	return true
}

func normalizeMatchText(text string) string {
	var builder strings.Builder
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

func textSimilarity(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	ra, rb := []rune(a), []rune(b)
	grams := func(runes []rune) map[string]int {
		counts := map[string]int{}
		if len(runes) < 2 {
			counts[string(runes)] = 1
			return counts
		}
		for index := 0; index < len(runes)-1; index++ {
			counts[string(runes[index:index+2])]++
		}
		return counts
	}
	ga, gb := grams(ra), grams(rb)
	total := 0
	shared := 0
	for gram, count := range ga {
		total += count
		if other, ok := gb[gram]; ok {
			if other < count {
				shared += other
			} else {
				shared += count
			}
		}
	}
	for _, count := range gb {
		total += count
	}
	score := 0.0
	if total > 0 {
		score = 2 * float64(shared) / float64(total)
	}
	if strings.Contains(a, b) || strings.Contains(b, a) {
		shorter, longer := len(ra), len(rb)
		if shorter > longer {
			shorter, longer = longer, shorter
		}
		containment := 0.65 + 0.35*float64(shorter)/float64(longer)
		if containment > score {
			score = containment
		}
	}
	return score
}
