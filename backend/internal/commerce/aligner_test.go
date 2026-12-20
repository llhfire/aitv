package commerce

import (
	"context"
	"errors"
	"testing"
)

func alignFixtureShots() []StoryboardShot {
	return []StoryboardShot{
		{ID: "shot-1", Order: 1, Section: "hook", Label: "开场", SpokenText: "我也是问了院里朋友才买的", OverlayText: "真实分享", DurationSec: 3, SlotType: "live_action"},
		{ID: "shot-2", Order: 2, Section: "intro", Label: "卖点", SpokenText: "经口无毒 无色无味", OverlayText: "无色无味", DurationSec: 4, SlotType: "live_action"},
		{ID: "shot-3", Order: 3, Section: "proof", Label: "证明", SpokenText: "家里有小孩宝宝直接喷", OverlayText: "宝宝可用", DurationSec: 4, SlotType: "product_pip", ProductImageResourceID: "img-product"},
		{ID: "shot-4", Order: 4, Section: "cta", Label: "成交", SpokenText: "点击下方链接立即抢购", OverlayText: "点击抢购", DurationSec: 3, SlotType: "live_action"},
	}
}

func alignFixtureSegments() []SpeechSegment {
	return []SpeechSegment{
		{ResourceID: "raw-1", StartMs: 0, EndMs: 2000, Text: "我也是问了院里"},
		{ResourceID: "raw-1", StartMs: 2000, EndMs: 3800, Text: "我也是问了院里朋友才买的"},
		{ResourceID: "raw-1", StartMs: 4200, EndMs: 5600, Text: "经口无毒，无色无味"},
		{ResourceID: "raw-1", StartMs: 6000, EndMs: 7600, Text: "家里有小孩宝宝直接喷"},
		{ResourceID: "raw-1", StartMs: 8000, EndMs: 9800, Text: "点击下方链接立即抢购"},
	}
}

func assertDeterministicAlignment(t *testing.T, edl CommerceEDL) {
	t.Helper()
	if edl.AspectRatio != "9:16" || edl.TargetFPS != 30 || edl.UpdatedAt.IsZero() {
		t.Fatalf("edl defaults wrong: %#v", edl)
	}
	if len(edl.Items) != 4 {
		t.Fatalf("items = %d: %#v", len(edl.Items), edl.Items)
	}
	if edl.Items[0].StartMs != 2000 || edl.Items[0].EndMs != 3800 || edl.Items[0].ShotID != "shot-1" {
		t.Fatalf("hook should keep last complete NG take: %#v", edl.Items[0])
	}
	if len(edl.RemovedSegments) != 1 {
		t.Fatalf("removed segments = %#v", edl.RemovedSegments)
	}
	removed := edl.RemovedSegments[0]
	if removed.StartMs != 0 || removed.EndMs != 2000 || removed.Reason != "ng_repeat" || removed.Text != "我也是问了院里" {
		t.Fatalf("removed NG take wrong: %#v", removed)
	}
	if edl.Items[1].StartMs != 4200 || edl.Items[1].EndMs != 5600 {
		t.Fatalf("intro times wrong: %#v", edl.Items[1])
	}
	if edl.Items[2].StartMs != 6000 || edl.Items[2].EndMs != 7600 || edl.Items[2].PipResourceID != "img-product" || edl.Items[2].PipPosition == "" {
		t.Fatalf("proof/PiP wrong: %#v", edl.Items[2])
	}
	if edl.Items[3].StartMs != 8000 || edl.Items[3].EndMs != 9800 {
		t.Fatalf("cta times wrong: %#v", edl.Items[3])
	}
	for _, item := range edl.Items {
		if item.Kind != "live_clip" || !item.Enabled || item.Speed != 1 || item.EndMs <= item.StartMs || item.StartMs < 0 || item.EndMs > 9800 {
			t.Fatalf("illegal item: %#v", item)
		}
	}
	if len(edl.Subtitles) != 4 {
		t.Fatalf("subtitles = %#v", edl.Subtitles)
	}
	if !edl.Subtitles[0].Highlight || edl.Subtitles[1].Highlight || !edl.Subtitles[3].Highlight {
		t.Fatalf("subtitle highlight wrong: %#v", edl.Subtitles)
	}
	if edl.Subtitles[1].Text != "经口无毒，无色无味" || edl.Subtitles[1].StartMs != 1800 || edl.Subtitles[1].EndMs != 3200 {
		t.Fatalf("subtitle should use output time after removing the rejected take: %#v", edl.Subtitles[1])
	}
}

func TestAlignDeterministicKeepsLastNGTakeAndBuildsEDL(t *testing.T) {
	edl, err := AlignTranscriptToStoryboard(context.Background(), nil, alignFixtureShots(), []string{"raw-1"}, alignFixtureSegments(), nil)
	if err != nil {
		t.Fatal(err)
	}
	assertDeterministicAlignment(t, edl)
}

func TestAlignUsesLLMWhenCompleteAndValid(t *testing.T) {
	reply := "```json\n" + `{
		"items": [
			{"shotId":"shot-1","sourceResourceId":"raw-1","startMs":500,"endMs":2500,"spokenText":"开场口播","overlayText":"花字开场","enabled":true,"speed":1.2},
			{"shotId":"shot-2","sourceResourceId":"raw-1","startMs":4300,"endMs":5700,"spokenText":"","overlayText":""},
			{"shotId":"shot-3","sourceResourceId":"raw-1","startMs":6100,"endMs":7700,"overlayText":"宝宝可用"},
			{"shotId":"shot-4","sourceResourceId":"raw-1","startMs":8100,"endMs":9600,"enabled":false}
		],
		"removedSegments": [
			{"sourceResourceId":"raw-1","startMs":0,"endMs":400,"reason":"silence","text":"嗯"}
		],
		"subtitles": [
			{"startMs":500,"endMs":2500,"text":"自定义字幕","highlight":true}
		]
	}` + "\n```"
	fake := &fakeCompleter{reply: reply}
	edl, err := AlignTranscriptToStoryboard(context.Background(), fake, alignFixtureShots(), []string{"raw-1"}, alignFixtureSegments(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if fake.calls != 1 {
		t.Fatalf("llm calls = %d", fake.calls)
	}
	if len(edl.Items) != 4 || edl.Items[0].StartMs != 500 || edl.Items[0].EndMs != 2500 || edl.Items[0].Speed != 1.2 || edl.Items[0].SpokenText != "开场口播" || edl.Items[0].OverlayText != "花字开场" {
		t.Fatalf("llm item not used: %#v", edl.Items)
	}
	if edl.Items[1].SpokenText != "经口无毒 无色无味" || edl.Items[2].PipResourceID != "img-product" {
		t.Fatalf("fallback fields on llm item: %#v", edl.Items[1:3])
	}
	if edl.Items[3].Enabled {
		t.Fatalf("disabled flag not honored: %#v", edl.Items[3])
	}
	if len(edl.RemovedSegments) != 1 || edl.RemovedSegments[0].Reason != "silence" {
		t.Fatalf("llm removed segments wrong: %#v", edl.RemovedSegments)
	}
	if len(edl.Subtitles) != 1 || edl.Subtitles[0].StartMs != 0 || edl.Subtitles[0].EndMs != 1667 || edl.Subtitles[0].Text != "自定义字幕" || !edl.Subtitles[0].Highlight {
		t.Fatalf("llm subtitles wrong: %#v", edl.Subtitles)
	}
}

func TestAlignFallsBackWhenLLMIncompleteInvalidOrError(t *testing.T) {
	cases := []struct {
		name string
		fake *fakeCompleter
	}{
		{name: "llm error", fake: &fakeCompleter{err: errors.New("model unavailable")}},
		{name: "not json", fake: &fakeCompleter{reply: "无法对齐"}},
		{name: "missing shot", fake: &fakeCompleter{reply: `{"items":[{"shotId":"shot-1","sourceResourceId":"raw-1","startMs":500,"endMs":2500}]}`}},
		{name: "item out of bounds", fake: &fakeCompleter{reply: `{"items":[
			{"shotId":"shot-1","sourceResourceId":"raw-1","startMs":500,"endMs":2500},
			{"shotId":"shot-2","sourceResourceId":"raw-1","startMs":4300,"endMs":5700},
			{"shotId":"shot-3","sourceResourceId":"raw-1","startMs":6100,"endMs":7700},
			{"shotId":"shot-4","sourceResourceId":"raw-1","startMs":8100,"endMs":99999}]}`}},
		{name: "unknown resource", fake: &fakeCompleter{reply: `{"items":[
			{"shotId":"shot-1","sourceResourceId":"other-video","startMs":500,"endMs":2500},
			{"shotId":"shot-2","sourceResourceId":"raw-1","startMs":4300,"endMs":5700},
			{"shotId":"shot-3","sourceResourceId":"raw-1","startMs":6100,"endMs":7700},
			{"shotId":"shot-4","sourceResourceId":"raw-1","startMs":8100,"endMs":9600}]}`}},
		{name: "unknown shot", fake: &fakeCompleter{reply: `{"items":[
			{"shotId":"shot-1","sourceResourceId":"raw-1","startMs":500,"endMs":2500},
			{"shotId":"ghost","sourceResourceId":"raw-1","startMs":500,"endMs":1000},
			{"shotId":"shot-2","sourceResourceId":"raw-1","startMs":4300,"endMs":5700},
			{"shotId":"shot-3","sourceResourceId":"raw-1","startMs":6100,"endMs":7700},
			{"shotId":"shot-4","sourceResourceId":"raw-1","startMs":8100,"endMs":9600}]}`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			edl, err := AlignTranscriptToStoryboard(context.Background(), tc.fake, alignFixtureShots(), []string{"raw-1"}, alignFixtureSegments(), nil)
			if err != nil {
				t.Fatal(err)
			}
			assertDeterministicAlignment(t, edl)
		})
	}
}

func TestAlignHandlesMissingSegmentsAndGeneratedShots(t *testing.T) {
	ctx := context.Background()
	empty, err := AlignTranscriptToStoryboard(ctx, nil, nil, nil, nil, nil)
	if err != nil || len(empty.Items) != 0 || len(empty.RemovedSegments) != 0 || len(empty.Subtitles) != 0 || empty.AspectRatio != "9:16" || empty.TargetFPS != 30 {
		t.Fatalf("empty edl: %#v %v", empty, err)
	}

	shots := []StoryboardShot{
		{ID: "shot-1", Order: 1, Section: "hook", SpokenText: "第一句", DurationSec: 3, SlotType: "live_action"},
		{ID: "shot-2", Order: 2, Section: "proof", SpokenText: "AI 画面旁白", DurationSec: 4, SlotType: "ai_generated", SelectedAssetID: "asset-1", Candidates: []SlotAssetCandidate{{ResourceID: "asset-1", MediaKind: "image", Selected: true}}},
		{ID: "shot-3", Order: 3, Section: "cta", SpokenText: "第二句", DurationSec: 4, SlotType: "live_action"},
	}
	segments := []SpeechSegment{{ResourceID: "raw-1", StartMs: 0, EndMs: 1000, Text: "第一句"}}
	edl, err := AlignTranscriptToStoryboard(ctx, nil, shots, []string{"raw-1"}, segments, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(edl.Items) != 3 {
		t.Fatalf("items = %#v", edl.Items)
	}
	if edl.Items[0].StartMs != 0 || edl.Items[0].EndMs != 1000 || edl.Items[0].Kind != "live_clip" {
		t.Fatalf("first item: %#v", edl.Items[0])
	}
	if edl.Items[1].Kind != "image_clip" || edl.Items[1].SourceResourceID != "asset-1" || edl.Items[1].StartMs != 0 || edl.Items[1].EndMs != 4000 {
		t.Fatalf("ai image item: %#v", edl.Items[1])
	}
	third := edl.Items[2]
	if third.StartMs < 0 || third.EndMs <= third.StartMs || third.EndMs > 1000 || third.StartMs >= third.EndMs {
		t.Fatalf("synthetic final item out of bounds: %#v", third)
	}
	if len(edl.Subtitles) != 3 {
		t.Fatalf("subtitles = %#v", edl.Subtitles)
	}

	videoShot := shots[1]
	videoShot.Candidates = []SlotAssetCandidate{{ResourceID: "asset-2", MediaKind: "video", Selected: true}}
	videoShot.SelectedAssetID = "asset-2"
	generated, err := AlignTranscriptToStoryboard(ctx, nil, []StoryboardShot{videoShot}, nil, nil, nil)
	if err != nil || len(generated.Items) != 1 || generated.Items[0].Kind != "ai_clip" || generated.Items[0].SourceResourceID != "asset-2" {
		t.Fatalf("ai video item: %#v %v", generated, err)
	}
}

func TestAlignPrefersSpeechSegmentsOverASRSegments(t *testing.T) {
	shots := []StoryboardShot{{ID: "shot-1", Order: 1, Section: "hook", SpokenText: "实测文本", DurationSec: 3, SlotType: "live_action"}}
	speech := []SpeechSegment{{ResourceID: "raw-1", StartMs: 100, EndMs: 900, Text: "实测文本"}}
	asr := []ASRSegment{{ResourceID: "raw-1", StartMs: 0, EndMs: 500, Text: "识别文本"}}
	edl, err := AlignTranscriptToStoryboard(context.Background(), nil, shots, []string{"raw-1"}, speech, asr)
	if err != nil {
		t.Fatal(err)
	}
	if len(edl.Items) != 1 || edl.Items[0].SpokenText != "实测文本" || edl.Items[0].StartMs != 100 || edl.Items[0].EndMs != 900 {
		t.Fatalf("speech segments should win: %#v", edl.Items)
	}

	onlyASR, err := AlignTranscriptToStoryboard(context.Background(), nil, []StoryboardShot{{ID: "shot-2", SpokenText: "识别文本", DurationSec: 3}}, []string{"raw-1"}, nil, asr)
	if err != nil || len(onlyASR.Items) != 1 || onlyASR.Items[0].StartMs != 0 || onlyASR.Items[0].EndMs != 500 {
		t.Fatalf("asr fallback: %#v %v", onlyASR, err)
	}
}
