package commerce

import (
	"fmt"
	"strings"
)

var (
	validScriptSections = map[string]bool{"hook": true, "intro": true, "proof": true, "cta": true}
	validSlotTypes      = map[string]bool{"live_action": true, "product_pip": true, "ai_generated": true}
	validMediaKinds     = map[string]bool{"image": true, "video": true}
)

var aiPositionLabels = map[string]string{
	"opening_hook":  "开头钩子",
	"selling_point": "卖点可视化",
	"proof":         "卖点证明",
	"promo_hook":    "促销钩子",
	"cta":           "收尾转化",
	"custom":        "自定义植入",
}

func normalizeScriptSection(raw string, index, total int) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	if validScriptSections[value] {
		return value
	}
	return sectionForShotIndex(index, total)
}

func normalizeSlotType(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	if validSlotTypes[value] {
		return value
	}
	return ""
}

func normalizeMediaKind(raw, fallback string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	if validMediaKinds[value] {
		return value
	}
	return fallback
}

func normalizeAIStyle(raw, fallback string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		value = strings.ToLower(strings.TrimSpace(fallback))
	}
	if value == "" {
		value = "promo_hook"
	}
	return value
}

func aiStyleLabel(style string) string {
	style = strings.ToLower(strings.TrimSpace(style))
	if label, ok := hookStyleLabels[style]; ok {
		return label
	}
	switch style {
	case "custom":
		return "自定义风格"
	case "":
		return "通用风格"
	default:
		return style
	}
}

func defaultAIStyleForSection(section string) string {
	switch section {
	case "hook":
		return "live_contrast"
	case "proof":
		return "3d_visual"
	case "cta":
		return "promo_hook"
	default:
		return "anime"
	}
}

func defaultAIPositionForSection(section string) (string, string) {
	switch section {
	case "hook":
		return "opening_hook", aiPositionLabels["opening_hook"]
	case "proof":
		return "proof", aiPositionLabels["proof"]
	case "cta":
		return "promo_hook", aiPositionLabels["promo_hook"]
	case "intro":
		return "selling_point", aiPositionLabels["selling_point"]
	default:
		return "custom", aiPositionLabels["custom"]
	}
}

func sectionForAIPosition(position string) string {
	switch strings.ToLower(strings.TrimSpace(position)) {
	case "opening_hook", "hook":
		return "hook"
	case "promo_hook", "cta":
		return "cta"
	case "proof":
		return "proof"
	case "selling_point":
		return "intro"
	default:
		return "proof"
	}
}

func normalizePositionLabel(position, label string) string {
	position = strings.ToLower(strings.TrimSpace(position))
	if label = strings.TrimSpace(label); label != "" {
		return label
	}
	if known, ok := aiPositionLabels[position]; ok {
		return known
	}
	if position == "" {
		return aiPositionLabels["custom"]
	}
	return position
}

func normalizeVideoSlotList(version *ScriptVersion) {
	cursor := 0
	seenIDs := map[string]bool{}
	for index := range version.VideoSlots {
		slot := &version.VideoSlots[index]
		slot.ID = strings.TrimSpace(slot.ID)
		if slot.ID == "" || seenIDs[slot.ID] {
			slot.ID = fmt.Sprintf("slot-%d", index+1)
		}
		for seenIDs[slot.ID] {
			slot.ID = fmt.Sprintf("%s-%d", slot.ID, index+1)
		}
		seenIDs[slot.ID] = true
		slot.Order = index + 1
		slot.ShotNo = strings.TrimSpace(slot.ShotNo)
		slot.Section = strings.ToLower(strings.TrimSpace(slot.Section))
		if !validScriptSections[slot.Section] {
			slot.Section = ""
		}
		slot.Title = strings.TrimSpace(slot.Title)
		slot.Description = strings.TrimSpace(slot.Description)
		slot.SpokenText = strings.TrimSpace(slot.SpokenText)
		slot.OverlayText = strings.TrimSpace(slot.OverlayText)
		slot.AIStyle = strings.ToLower(strings.TrimSpace(slot.AIStyle))
		slot.AIPrompt = strings.TrimSpace(slot.AIPrompt)
		slot.MediaKind = strings.ToLower(strings.TrimSpace(slot.MediaKind))

		shot := matchShotForSlot(version.Shots, slot, index)
		if shot != nil {
			if slot.ShotNo == "" {
				slot.ShotNo = shot.Label
			}
			if slot.Section == "" {
				slot.Section = shot.Section
			}
			if slot.Title == "" {
				slot.Title = shot.Label
			}
			if slot.Description == "" {
				slot.Description = firstNonEmpty(shot.ActionNote, shot.CameraNote)
			}
			if slot.SpokenText == "" {
				slot.SpokenText = shot.SpokenText
			}
			if slot.OverlayText == "" {
				slot.OverlayText = shot.OverlayText
			}
			if slot.AIPrompt == "" {
				slot.AIPrompt = shot.AIPrompt
			}
			if slot.AIStyle == "" {
				slot.AIStyle = shot.AIStyle
			}
			if slot.DurationSec <= 0 {
				slot.DurationSec = shot.DurationSec
			}
		}
		if slot.SlotType = normalizeSlotType(slot.SlotType); slot.SlotType == "" {
			if shot != nil && shot.SlotType != "" {
				slot.SlotType = shot.SlotType
			} else if slot.AIPrompt != "" {
				slot.SlotType = "ai_generated"
			} else {
				slot.SlotType = "live_action"
			}
		}
		if slot.Section == "" {
			slot.Section = sectionForShotIndex(index, len(version.VideoSlots))
		}
		if slot.Title == "" {
			slot.Title = fmt.Sprintf("槽位 %d", index+1)
		}
		if slot.DurationSec <= 0 {
			slot.DurationSec = 3
		}
		if slot.SlotType == "ai_generated" {
			slot.MediaKind = normalizeMediaKind(slot.MediaKind, "video")
			slot.AIStyle = normalizeAIStyle(slot.AIStyle, defaultAIStyleForSection(slot.Section))
		} else {
			slot.MediaKind = ""
			slot.AIStyle = ""
			slot.AIPrompt = ""
		}
		slot.StartSec = cursor
		cursor += slot.DurationSec
	}
}

func matchShotForSlot(shots []ScriptShot, slot *VideoSlot, slotIndex int) *ScriptShot {
	if slot != nil && slot.ShotNo != "" {
		for index := range shots {
			if strings.TrimSpace(shots[index].Label) == slot.ShotNo {
				return &shots[index]
			}
		}
	}
	if slotIndex >= 0 && slotIndex < len(shots) {
		return &shots[slotIndex]
	}
	return nil
}

func deriveVideoSlots(shots []ScriptShot) []VideoSlot {
	slots := make([]VideoSlot, 0, len(shots))
	cursor := 0
	for index, shot := range shots {
		slotType := normalizeSlotType(shot.SlotType)
		if slotType == "" && shot.AIPrompt != "" {
			slotType = "ai_generated"
		}
		if slotType == "" {
			slotType = "live_action"
		}
		duration := shot.DurationSec
		if duration <= 0 {
			duration = 3
		}
		slot := VideoSlot{
			ID:          fmt.Sprintf("slot-%d", index+1),
			Order:       index + 1,
			ShotNo:      shot.Label,
			Section:     shot.Section,
			StartSec:    cursor,
			DurationSec: duration,
			SlotType:    slotType,
			Title:       shot.Label,
			Description: firstNonEmpty(shot.ActionNote, shot.CameraNote),
			SpokenText:  shot.SpokenText,
			OverlayText: shot.OverlayText,
		}
		if slotType == "ai_generated" {
			slot.MediaKind = "video"
			slot.AIStyle = normalizeAIStyle(shot.AIStyle, defaultAIStyleForSection(shot.Section))
			slot.AIPrompt = shot.AIPrompt
		}
		slots = append(slots, slot)
		cursor += duration
	}
	return slots
}

func recomputeSlotTimeline(slots []VideoSlot) {
	seenIDs := map[string]bool{}
	cursor := 0
	for index := range slots {
		slot := &slots[index]
		slot.ID = strings.TrimSpace(slot.ID)
		if slot.ID == "" || seenIDs[slot.ID] {
			slot.ID = fmt.Sprintf("slot-%d", index+1)
		}
		for seenIDs[slot.ID] {
			slot.ID = fmt.Sprintf("%s-%d", slot.ID, index+1)
		}
		seenIDs[slot.ID] = true
		slot.Order = index + 1
		if slot.DurationSec <= 0 {
			slot.DurationSec = 3
		}
		slot.StartSec = cursor
		cursor += slot.DurationSec
	}
}

// alignShotsAndSlots guarantees a one-to-one correspondence between execution
// shots and timeline slots so selecting a plan produces a complete storyboard.
func alignShotsAndSlots(version *ScriptVersion, explicitSlots bool) {
	claimed := make([]bool, len(version.VideoSlots))
	shotMatched := make([]bool, len(version.Shots))
	for shotIndex := range version.Shots {
		shot := &version.Shots[shotIndex]
		matchIndex := -1
		for slotIndex := range version.VideoSlots {
			if claimed[slotIndex] {
				continue
			}
			if strings.TrimSpace(version.VideoSlots[slotIndex].ShotNo) == shot.Label {
				matchIndex = slotIndex
				break
			}
		}
		if matchIndex < 0 && shotIndex < len(version.VideoSlots) && !claimed[shotIndex] {
			matchIndex = shotIndex
		}
		if matchIndex < 0 {
			continue
		}
		claimed[matchIndex] = true
		shotMatched[shotIndex] = true
		slot := &version.VideoSlots[matchIndex]
		if slot.ShotNo == "" {
			slot.ShotNo = shot.Label
		}
		if slot.Section == "" {
			slot.Section = shot.Section
		}
		if slot.SlotType == "" {
			slot.SlotType = shot.SlotType
		}
		if slot.SlotType == "" {
			slot.SlotType = "live_action"
		}
		if explicitSlots && shot.DurationSec <= 0 && slot.DurationSec > 0 {
			shot.DurationSec = slot.DurationSec
		}
		if slot.DurationSec <= 0 {
			slot.DurationSec = shot.DurationSec
		}
		if slot.DurationSec <= 0 {
			slot.DurationSec = 3
		}
	}
	for shotIndex := range version.Shots {
		if shotMatched[shotIndex] {
			continue
		}
		shot := version.Shots[shotIndex]
		derived := deriveVideoSlots([]ScriptShot{shot})
		if len(derived) > 0 {
			derived[0].ShotNo = shot.Label
			version.VideoSlots = append(version.VideoSlots, derived[0])
			claimed = append(claimed, true)
		}
	}
	for slotIndex := range version.VideoSlots {
		if claimed[slotIndex] {
			continue
		}
		slot := &version.VideoSlots[slotIndex]
		label := strings.TrimSpace(slot.Title)
		if label == "" {
			label = fmt.Sprintf("镜头 %d", len(version.Shots)+1)
		}
		label = uniqueShotLabel(version.Shots, label)
		slot.ShotNo = label
		if !validScriptSections[slot.Section] {
			slot.Section = sectionForShotIndex(len(version.Shots), len(version.Shots)+1)
		}
		duration := slot.DurationSec
		if duration <= 0 {
			duration = 3
		}
		slotType := normalizeSlotType(slot.SlotType)
		if slotType == "" {
			slotType = "live_action"
		}
		shot := ScriptShot{
			Label:       label,
			Section:     slot.Section,
			DurationSec: duration,
			CameraNote:  "按槽位说明实拍",
			ActionNote:  slot.Description,
			SpokenText:  slot.SpokenText,
			OverlayText: slot.OverlayText,
			SlotType:    slotType,
		}
		if slotType == "ai_generated" {
			shot.CameraNote = "AI 生成画面"
			shot.AIStyle = slot.AIStyle
			shot.AIPrompt = slot.AIPrompt
		} else if slotType == "product_pip" {
			shot.CameraNote = "商品图画中画"
		} else {
			shot.CameraNote = "按槽位说明实拍"
		}
		version.Shots = append(version.Shots, shot)
	}
	recomputeSlotTimeline(version.VideoSlots)
}

func uniqueShotLabel(shots []ScriptShot, base string) string {
	label := strings.TrimSpace(base)
	if label == "" {
		label = fmt.Sprintf("镜头 %d", len(shots)+1)
	}
	exists := func(candidate string) bool {
		for _, shot := range shots {
			if shot.Label == candidate {
				return true
			}
		}
		return false
	}
	if !exists(label) {
		return label
	}
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("%s (%d)", label, suffix)
		if !exists(candidate) {
			return candidate
		}
	}
}

func reconcileAIInsertions(version *ScriptVersion) {
	insertions := make([]AIInsertion, 0, len(version.AIInsertions))
	coveredSlots := map[string]bool{}
	for index, raw := range version.AIInsertions {
		item := AIInsertion{
			ID:            strings.TrimSpace(raw.ID),
			SlotID:        strings.TrimSpace(raw.SlotID),
			ShotNo:        strings.TrimSpace(raw.ShotNo),
			Position:      strings.ToLower(strings.TrimSpace(raw.Position)),
			PositionLabel: strings.TrimSpace(raw.PositionLabel),
			Style:         strings.ToLower(strings.TrimSpace(raw.Style)),
			StyleLabel:    strings.TrimSpace(raw.StyleLabel),
			Title:         strings.TrimSpace(raw.Title),
			Reason:        strings.TrimSpace(raw.Reason),
			Prompt:        strings.TrimSpace(raw.Prompt),
			MediaKind:     strings.ToLower(strings.TrimSpace(raw.MediaKind)),
			DurationSec:   raw.DurationSec,
		}
		if item.ID == "" {
			item.ID = fmt.Sprintf("ai-%d", index+1)
		}
		target := findSlotForInsertion(version.VideoSlots, item)
		if target == nil {
			section := sectionForAIPosition(item.Position)
			if item.ShotNo != "" {
				for shotIndex := range version.Shots {
					if version.Shots[shotIndex].Label == item.ShotNo {
						section = version.Shots[shotIndex].Section
						break
					}
				}
			}
			duration := item.DurationSec
			if duration <= 0 {
				duration = 3
			}
			title := item.Title
			if title == "" {
				title = fmt.Sprintf("AI 植入槽位 %d", len(version.VideoSlots)+1)
			}
			style := normalizeAIStyle(item.Style, defaultAIStyleForSection(section))
			mediaKind := normalizeMediaKind(item.MediaKind, "video")
			newSlot := VideoSlot{
				ID:          fmt.Sprintf("slot-%d", len(version.VideoSlots)+1),
				Order:       len(version.VideoSlots) + 1,
				ShotNo:      item.ShotNo,
				Section:     section,
				DurationSec: duration,
				SlotType:    "ai_generated",
				Title:       title,
				Description: item.Reason,
				MediaKind:   mediaKind,
				AIStyle:     style,
				AIPrompt:    item.Prompt,
			}
			version.VideoSlots = append(version.VideoSlots, newSlot)
			target = &version.VideoSlots[len(version.VideoSlots)-1]
		}
		target.SlotType = "ai_generated"
		if target.AIPrompt == "" {
			target.AIPrompt = item.Prompt
		}
		if target.AIStyle == "" {
			target.AIStyle = normalizeAIStyle(item.Style, defaultAIStyleForSection(target.Section))
		}
		if target.MediaKind == "" {
			target.MediaKind = normalizeMediaKind(item.MediaKind, "video")
		}
		if target.Title == "" {
			target.Title = item.Title
		}
		if target.ShotNo == "" {
			target.ShotNo = item.ShotNo
		}
		item.SlotID = target.ID
		if item.ShotNo == "" {
			item.ShotNo = target.ShotNo
		}
		if item.Title == "" {
			item.Title = target.Title
		}
		if item.Prompt == "" {
			item.Prompt = target.AIPrompt
		} else if target.AIPrompt == "" {
			target.AIPrompt = item.Prompt
		}
		if item.Style == "" {
			item.Style = target.AIStyle
		}
		if item.MediaKind == "" {
			item.MediaKind = target.MediaKind
		}
		if item.DurationSec <= 0 {
			item.DurationSec = target.DurationSec
		}
		if item.DurationSec <= 0 {
			item.DurationSec = 3
		}
		if item.Position == "" {
			item.Position, _ = defaultAIPositionForSection(target.Section)
		}
		if item.PositionLabel == "" {
			item.PositionLabel = normalizePositionLabel(item.Position, "")
		}
		item.Style = normalizeAIStyle(item.Style, defaultAIStyleForSection(target.Section))
		item.StyleLabel = normalizeStyleLabel(item.Style, item.StyleLabel)
		item.MediaKind = normalizeMediaKind(item.MediaKind, "video")
		coveredSlots[target.ID] = true
		insertions = append(insertions, item)
	}
	for slotIndex := range version.VideoSlots {
		slot := &version.VideoSlots[slotIndex]
		if slot.SlotType != "ai_generated" || coveredSlots[slot.ID] {
			continue
		}
		position, positionLabel := defaultAIPositionForSection(slot.Section)
		style := normalizeAIStyle(slot.AIStyle, defaultAIStyleForSection(slot.Section))
		slot.AIStyle = style
		slot.MediaKind = normalizeMediaKind(slot.MediaKind, "video")
		title := strings.TrimSpace(slot.Title)
		if title == "" {
			title = fmt.Sprintf("AI 植入 %d", len(insertions)+1)
		}
		insertions = append(insertions, AIInsertion{
			ID:            fmt.Sprintf("ai-%s", slot.ID),
			SlotID:        slot.ID,
			ShotNo:        slot.ShotNo,
			Position:      position,
			PositionLabel: positionLabel,
			Style:         style,
			StyleLabel:    aiStyleLabel(style),
			Title:         title,
			Reason:        "AI 生成画面用于强化该槽位的视觉冲击与信息传达",
			Prompt:        slot.AIPrompt,
			MediaKind:     slot.MediaKind,
			DurationSec:   slot.DurationSec,
		})
	}
	recomputeSlotTimeline(version.VideoSlots)
	version.AIInsertions = insertions
}

func findSlotForInsertion(slots []VideoSlot, item AIInsertion) *VideoSlot {
	if item.SlotID != "" {
		for index := range slots {
			if slots[index].ID == item.SlotID {
				return &slots[index]
			}
		}
	}
	if item.ShotNo != "" {
		for index := range slots {
			if slots[index].ShotNo == item.ShotNo {
				return &slots[index]
			}
		}
	}
	position := strings.ToLower(strings.TrimSpace(item.Position))
	switch position {
	case "opening_hook", "hook":
		if len(slots) > 0 {
			return &slots[0]
		}
	case "promo_hook", "cta":
		for index := len(slots) - 1; index >= 0; index-- {
			if slots[index].Section == "cta" {
				return &slots[index]
			}
		}
		if len(slots) > 0 {
			return &slots[len(slots)-1]
		}
	case "proof", "selling_point":
		section := sectionForAIPosition(position)
		for index := range slots {
			if slots[index].Section == section {
				return &slots[index]
			}
		}
	}
	return nil
}

func normalizeStyleLabel(style, label string) string {
	if label = strings.TrimSpace(label); label != "" {
		return label
	}
	return aiStyleLabel(style)
}

func syncShotFieldsFromSlots(version *ScriptVersion, explicitSlots bool) {
	// Every slot must have a shot so the storyboard can execute the whole
	// timeline, including AI slots that were appended during reconciliation.
	for slotIndex := range version.VideoSlots {
		slot := &version.VideoSlots[slotIndex]
		matched := -1
		if slot.ShotNo != "" {
			for shotIndex := range version.Shots {
				if version.Shots[shotIndex].Label == slot.ShotNo {
					matched = shotIndex
					break
				}
			}
		}
		if matched < 0 {
			label := strings.TrimSpace(slot.ShotNo)
			if label == "" {
				label = uniqueShotLabel(version.Shots, firstNonEmpty(slot.Title, fmt.Sprintf("镜头 %d", len(version.Shots)+1)))
			}
			section := slot.Section
			if !validScriptSections[section] {
				section = sectionForShotIndex(len(version.Shots), len(version.Shots)+1)
			}
			duration := slot.DurationSec
			if duration <= 0 {
				duration = 3
			}
			slotType := normalizeSlotType(slot.SlotType)
			if slotType == "" {
				slotType = "live_action"
			}
			cameraNote := "按槽位说明实拍"
			if slotType == "ai_generated" {
				cameraNote = "AI 生成画面"
			} else if slotType == "product_pip" {
				cameraNote = "商品图画中画"
			}
			version.Shots = append(version.Shots, ScriptShot{
				Label:       label,
				Section:     section,
				DurationSec: duration,
				CameraNote:  cameraNote,
				ActionNote:  slot.Description,
				SpokenText:  slot.SpokenText,
				OverlayText: slot.OverlayText,
				SlotType:    slotType,
				AIStyle:     slot.AIStyle,
				AIPrompt:    slot.AIPrompt,
			})
			slot.ShotNo = label
		}
	}
	for shotIndex := range version.Shots {
		shot := &version.Shots[shotIndex]
		var slot *VideoSlot
		for slotIndex := range version.VideoSlots {
			if version.VideoSlots[slotIndex].ShotNo == shot.Label {
				slot = &version.VideoSlots[slotIndex]
				break
			}
		}
		if slot == nil {
			continue
		}
		if validScriptSections[slot.Section] {
			shot.Section = slot.Section
		}
		if explicitSlots || slot.SlotType == "ai_generated" {
			if slotType := normalizeSlotType(slot.SlotType); slotType != "" {
				shot.SlotType = slotType
			}
		}
		if slot.SlotType == "ai_generated" {
			if shot.AIPrompt == "" {
				shot.AIPrompt = slot.AIPrompt
			}
			if shot.AIStyle == "" {
				shot.AIStyle = slot.AIStyle
			}
			if shot.SlotType != "ai_generated" {
				shot.SlotType = "ai_generated"
			}
		} else if explicitSlots {
			shot.AIPrompt = ""
			shot.AIStyle = ""
		}
	}
}

func deriveOralScript(version *ScriptVersion) string {
	lines := make([]string, 0, len(version.Shots))
	for _, shot := range version.Shots {
		if text := strings.TrimSpace(shot.SpokenText); text != "" {
			lines = append(lines, text)
		}
	}
	if len(lines) == 0 {
		for _, slot := range version.VideoSlots {
			if text := strings.TrimSpace(slot.SpokenText); text != "" {
				lines = append(lines, text)
			}
		}
	}
	return strings.Join(lines, "\n")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func validateVersionSlots(index int, version ScriptVersion) error {
	if strings.TrimSpace(version.OralScript) == "" {
		return fmt.Errorf("第 %d 套脚本缺少达人口播文案脚本", index+1)
	}
	if len(version.VideoSlots) == 0 {
		return fmt.Errorf("第 %d 套脚本缺少视频槽位规划", index+1)
	}
	aiSlots := 0
	slotIDs := map[string]bool{}
	for slotIndex, slot := range version.VideoSlots {
		if slot.DurationSec <= 0 {
			return fmt.Errorf("第 %d 套脚本第 %d 个槽位缺少时长", index+1, slotIndex+1)
		}
		if !validSlotTypes[slot.SlotType] {
			return fmt.Errorf("第 %d 套脚本第 %d 个槽位类型无效", index+1, slotIndex+1)
		}
		if strings.TrimSpace(slot.Title) == "" {
			return fmt.Errorf("第 %d 套脚本第 %d 个槽位缺少标题", index+1, slotIndex+1)
		}
		slotIDs[slot.ID] = true
		if slot.SlotType != "ai_generated" {
			continue
		}
		aiSlots++
		if strings.TrimSpace(slot.AIPrompt) == "" {
			return fmt.Errorf("第 %d 套脚本第 %d 个 AI 槽位缺少生成提示词", index+1, slotIndex+1)
		}
		if !validMediaKinds[slot.MediaKind] {
			return fmt.Errorf("第 %d 套脚本第 %d 个 AI 槽位素材类型无效", index+1, slotIndex+1)
		}
	}
	if aiSlots == 0 {
		return fmt.Errorf("第 %d 套脚本缺少 AI 生成视频槽位", index+1)
	}
	if len(version.AIInsertions) == 0 {
		return fmt.Errorf("第 %d 套脚本缺少 AI 元素植入说明", index+1)
	}
	for insertionIndex, insertion := range version.AIInsertions {
		if strings.TrimSpace(insertion.Prompt) == "" || strings.TrimSpace(insertion.Title) == "" {
			return fmt.Errorf("第 %d 套脚本第 %d 条 AI 植入缺少标题或提示词", index+1, insertionIndex+1)
		}
		if !validMediaKinds[insertion.MediaKind] || insertion.DurationSec <= 0 {
			return fmt.Errorf("第 %d 套脚本第 %d 条 AI 植入缺少有效素材类型或时长", index+1, insertionIndex+1)
		}
		if insertion.SlotID != "" && !slotIDs[insertion.SlotID] {
			return fmt.Errorf("第 %d 套脚本第 %d 条 AI 植入未关联时间轴槽位", index+1, insertionIndex+1)
		}
	}
	return nil
}
