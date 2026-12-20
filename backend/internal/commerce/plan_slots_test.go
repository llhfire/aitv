package commerce

import (
	"strings"
	"testing"
)

func TestNormalizeScriptPlanDerivesSlotsAIInsertionsAndOralScript(t *testing.T) {
	plan := ScriptPlan{
		StrategySummary: "测试策略",
		ComplianceTips:  []string{"避免绝对化用语"},
		Versions: []ScriptVersion{{
			Name:        "派生槽位版",
			Angle:       "反差开场",
			Summary:     "测试摘要",
			DurationSec: 0,
			Shots: []ScriptShot{
				{
					Label: "痛点开场", Section: "hook", DurationSec: 3,
					CameraNote: "特写", ActionNote: "妈妈拿着喷雾", SpokenText: "家里有娃的注意了",
					OverlayText: "有娃必看", SlotType: "ai_generated",
					AIStyle: "live_contrast", AIPrompt: "竖屏 9:16 真人妈妈反差开场",
				},
				{
					Label: "实拍收口", Section: "cta", DurationSec: 4,
					CameraNote: "中景", ActionNote: "指向购物车", SpokenText: "点击下方链接立即抢购",
					OverlayText: "点击抢购", SlotType: "live_action",
				},
			},
		}},
	}

	NormalizeScriptPlan(&plan)

	if len(plan.Versions) != 1 {
		t.Fatalf("versions = %d", len(plan.Versions))
	}
	version := plan.Versions[0]
	if version.ID != "version-1" {
		t.Fatalf("version id = %q", version.ID)
	}
	if version.OralScript != "家里有娃的注意了\n点击下方链接立即抢购" {
		t.Fatalf("oral script = %q", version.OralScript)
	}
	if len(version.VideoSlots) != 2 {
		t.Fatalf("video slots = %#v", version.VideoSlots)
	}
	first := version.VideoSlots[0]
	if first.ID == "" || first.ShotNo != "痛点开场" || first.Section != "hook" ||
		first.StartSec != 0 || first.DurationSec != 3 || first.SlotType != "ai_generated" ||
		first.MediaKind != "video" || first.AIStyle != "live_contrast" ||
		first.AIPrompt != "竖屏 9:16 真人妈妈反差开场" {
		t.Fatalf("first slot = %#v", first)
	}
	second := version.VideoSlots[1]
	if second.ShotNo != "实拍收口" || second.Section != "cta" ||
		second.StartSec != 3 || second.DurationSec != 4 || second.SlotType != "live_action" {
		t.Fatalf("second slot = %#v", second)
	}
	if version.DurationSec != 7 {
		t.Fatalf("version duration = %d", version.DurationSec)
	}
	if len(version.AIInsertions) != 1 {
		t.Fatalf("ai insertions = %#v", version.AIInsertions)
	}
	insertion := version.AIInsertions[0]
	if insertion.SlotID != first.ID || insertion.ShotNo != "痛点开场" ||
		insertion.Position != "opening_hook" || insertion.PositionLabel != "开头钩子" ||
		insertion.Style != "live_contrast" || insertion.Prompt != "竖屏 9:16 真人妈妈反差开场" ||
		insertion.MediaKind != "video" || insertion.DurationSec != 3 || insertion.Title == "" {
		t.Fatalf("ai insertion = %#v", insertion)
	}
	if version.Shots[0].SlotType != "ai_generated" || version.Shots[0].AIPrompt == "" ||
		version.Shots[0].Section != "hook" || version.Shots[1].SlotType != "live_action" {
		t.Fatalf("shots not synced from slots: %#v", version.Shots)
	}
}

func TestNormalizeScriptPlanKeepsExplicitSlotsAndRejectsIncompleteAI(t *testing.T) {
	plan := ScriptPlan{
		StrategySummary: "显式槽位",
		ComplianceTips:  []string{"合规"},
		Versions: []ScriptVersion{{
			Name: "显式槽位版", Angle: "角度", Summary: "摘要",
			Shots: []ScriptShot{
				{Label: "实拍开场", Section: "hook", DurationSec: 3, SpokenText: "开场"},
				{Label: "卖点证明", Section: "proof", DurationSec: 4, SpokenText: "卖点"},
			},
			VideoSlots: []VideoSlot{
				{ID: "slot-b", Order: 1, ShotNo: "实拍开场", Section: "hook", DurationSec: 3, SlotType: "live_action", Title: "实拍开场", Description: "达人实拍开场"},
				{ID: "slot-a", Order: 2, ShotNo: "卖点证明", Section: "proof", DurationSec: 4, SlotType: "ai_generated", Title: "AI 卖点证明", Description: "AI 生成卖点证明画面", MediaKind: "image", AIStyle: "3d_visual", AIPrompt: "竖屏 3D 成分可视化"},
			},
		}},
	}

	NormalizeScriptPlan(&plan)

	version := plan.Versions[0]
	if len(version.VideoSlots) != 2 || version.VideoSlots[0].ID != "slot-b" || version.VideoSlots[1].ID != "slot-a" {
		t.Fatalf("explicit slot ids/order changed: %#v", version.VideoSlots)
	}
	if version.VideoSlots[1].StartSec != 3 || version.VideoSlots[1].DurationSec != 4 {
		t.Fatalf("timeline not recomputed: %#v", version.VideoSlots[1])
	}
	if len(version.AIInsertions) != 1 {
		t.Fatalf("expected derived ai insertion for explicit ai slot: %#v", version.AIInsertions)
	}
	insertion := version.AIInsertions[0]
	if insertion.SlotID != "slot-a" || insertion.Position != "proof" || insertion.MediaKind != "image" ||
		insertion.Style != "3d_visual" || insertion.Prompt != "竖屏 3D 成分可视化" {
		t.Fatalf("derived insertion from explicit slot = %#v", insertion)
	}

	incomplete := ScriptVersion{
		OralScript: "有口播",
		Shots: []ScriptShot{
			{Label: "实拍开场", Section: "hook", DurationSec: 3, SpokenText: "开场"},
		},
		VideoSlots: []VideoSlot{
			{ID: "slot-1", Order: 1, ShotNo: "实拍开场", Section: "hook", DurationSec: 3, SlotType: "live_action", Title: "实拍开场", Description: "达人实拍开场"},
		},
	}
	if err := validateVersionSlots(0, incomplete); err == nil || !strings.Contains(err.Error(), "AI") {
		t.Fatalf("expected missing AI slot validation error, got %v", err)
	}
}

func TestBuildStoryboardFromScriptPrefillsAISuggestionFromPlanInsertion(t *testing.T) {
	version := sampleScriptPlan().Versions[0]
	goods := &GoodsInfo{Title: "贝可食消毒喷雾", Images: []string{"https://img.example.test/1.jpg"}}

	shots := BuildStoryboardFromScript(version, goods)
	if len(shots) != 5 {
		t.Fatalf("storyboard shots = %d", len(shots))
	}
	aiShot := shots[0]
	if aiShot.SlotType != "ai_generated" || aiShot.Section != "hook" {
		t.Fatalf("ai shot type/section = %#v", aiShot)
	}
	if len(aiShot.AISuggestions) != 1 {
		t.Fatalf("ai shot preset suggestions = %#v", aiShot.AISuggestions)
	}
	suggestion := aiShot.AISuggestions[0]
	if suggestion.Style != "live_contrast" || suggestion.Prompt != "竖屏 9:16，宝宝爬行场景中卡通细菌被喷雾净化，强反差开场" ||
		suggestion.MediaKind != "video" || suggestion.DurationSec != 3 || suggestion.Title != "AI 反差开场" ||
		suggestion.Reason != "3 秒抓住宝妈停留" || suggestion.StyleLabel == "" {
		t.Fatalf("preset ai suggestion = %#v", suggestion)
	}
	if shots[2].SlotType != "product_pip" {
		t.Fatalf("explicit product_pip slot not honored: %#v", shots[2])
	}

	withoutPrompt := version
	withoutPrompt.AIInsertions = nil
	shotsCopy := append([]ScriptShot(nil), version.Shots...)
	shotsCopy[0].AIPrompt = ""
	withoutPrompt.Shots = shotsCopy
	noPreset := BuildStoryboardFromScript(withoutPrompt, goods)
	if len(noPreset[0].AISuggestions) != 0 {
		t.Fatalf("ai shot without prompt should not prefill suggestion: %#v", noPreset[0].AISuggestions)
	}
}
