package oneclick

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestReplicaCroppedRimRejectsFrontDespiteReportedPrint(t *testing.T) {
	disc := ReplicaTrackItem{ID: 1, Box: [4]int{0, 650, 115, 790}, Anchor: "手持开盖盒", Face: "仅露侧缘", Occlusion: "出框与手部遮住大部"}
	band := ReplicaTrackItem{ID: 2, Box: [4]int{400, 350, 600, 465}, Anchor: "手持粉扑", Face: "绒面贴脸，织带朝镜头", Occlusion: "手指压住织带上下"}
	tr := ReplicaTracking{
		Product: "浅色气垫",
		Frames: []ReplicaTrackFrame{{Frame: 1, Pose: "举扑贴脸", Items: []ReplicaTrackItem{disc, band}},
			{Frame: 2, Pose: "手持盒再次展示", Items: []ReplicaTrackItem{{ID: 1, Box: [4]int{0, 550, 420, 900}, Anchor: disc.Anchor, Face: "镜盖左翻，粉盘正面朝镜头", Occlusion: "手指遮住盒缘"}}}},
		Parts: []ReplicaPart{
			{ID: 1, Name: "粉盘底座", Color: "浅粉", Material: "塑料", Print: "中央浮雕", Box: []int{500, 600, 600, 700}, Seen: []int{1, 2}, PrintSeen: []int{1, 2}},
			{ID: 1, Name: "镜盖", Color: "白色", Material: "银镜", Print: "无印字", Box: []int{400, 50, 900, 500}, Seen: []int{2}},
			{ID: 2, Name: "粉扑织带", Color: "白色", Material: "织物", Print: "竖排灰字", Box: []int{10, 300, 210, 700}, Seen: []int{1}, PrintSeen: []int{1}},
		},
	}
	if err := tr.Validate(2); err != nil {
		t.Fatal(err)
	}
	for _, face := range []string{"仅粉盘侧缘露出，朝右上", "粉盘侧缘朝右上，盖出框", "仅露内盒左缘，正面偏右"} {
		tr.Frames[0].Items[0].Face = face
		if p, ok := tr.FeaturedPart(1); !ok || p.ID != 2 {
			t.Fatalf("wrong crop for %s: %+v", face, p)
		}
		if p, ok := tr.FeaturedPart(2); !ok || p.Name != "粉盘底座" {
			t.Fatal("reappearing front near the frame boundary lost its mark", p)
		}
		review := ReplicaDetailRequest{Tracks: tr.Frames[:1], Parts: tr.Parts}
		if got := review.partCloseups(); !slices.Equal(got, []int{0, 0, 1}) {
			t.Fatal("review asked for hidden face", got)
		}
		for _, sel := range []int{-1, 0} {
			prompt := trackedPrompt("换包装", tr, []int{0, 32}, sel)
			for _, want := range []string{"此刻不画镜盖", "穿指", "同角度旋转", "印字面不可见"} {
				if !strings.Contains(prompt, want) {
					t.Fatalf("missing %s in %s", want, prompt)
				}
			}
		}
	}
	tr.Parts[0].Name = "侧壁"
	if p, ok := tr.FeaturedPart(1); !ok || p.Name != "侧壁" {
		t.Fatal("explicitly visible side print was suppressed", p)
	}
}

func TestReplicaPartPrintCoverageIndependentOfZoomSize(t *testing.T) {
	for _, area := range [][]int{{0, 0, 990, 990}, {30, 100, 32, 120}} {
		p := ReplicaPart{ID: 1, Name: "标签", Color: "墨绿", Material: "纸", Print: "中央白字", Box: area, Seen: []int{1}, PrintSeen: []int{}}
		if !p.hasPrint() || p.printArea() != 0 {
			t.Fatal("crop bounds must not invalidate print evidence")
		}
		if strings.Contains(p.viewRule(1, ReplicaTrackItem{ID: 1}), p.Print) {
			t.Fatal("occluded print forced into the prompt")
		}
	}
}

func TestReplicaPartRecolorScopeRoundTrip(t *testing.T) {
	for _, choice := range []string{"true", "false"} {
		raw := strings.Replace(withTrackingParts(trackingSingle, 1), `"seen":[1]`, `"seen":[1],"printSeen":[],"recolor":`+choice, 1)
		tr, err := parseReplicaTracking(raw, 1)
		if err != nil {
			t.Fatal(err)
		}
		var restored ReplicaTracking
		saved, err := json.Marshal(tr)
		if err != nil || json.Unmarshal(saved, &restored) != nil {
			t.Fatal("tracking roundtrip failed")
		}
		p := restored.Parts[0]
		want := choice == "true"
		if p.Recolor == nil || *p.Recolor != want || strings.Contains(p.description(), p.Color) != want || strings.Contains(p.viewRule(1, tr.Frames[0].Items[0]), p.Color) != want {
			t.Fatal("wrong color scope", choice, p)
		}
	}
}

func TestReplicaRecolorKeepsGripWithoutSourceFinish(t *testing.T) {
	tr, err := parseReplicaTracking(trackingPair, 3)
	if err != nil {
		t.Fatal(err)
	}
	replace := true
	tr.Parts = []ReplicaPart{
		{ID: 1, Name: "粉盘", Color: "白色", Material: "塑料", Print: "无印字", Box: []int{500, 300, 900, 800}, Seen: []int{1, 2, 3}},
		{ID: 2, Name: "织带", Color: "白色", Material: "织物", Print: "深灰竖排字", Box: []int{300, 100, 510, 550}, Seen: []int{1, 3}, PrintSeen: []int{3}, Recolor: &replace},
	}
	items := tr.Frames[0].Items
	items[0].Box = [4]int{45, 525, 470, 815}
	items[1].Box = [4]int{225, 655, 425, 765}
	items[1].Face, items[1].Occlusion = "白面朝上金带横绕", "红袖右手指压粉扑"
	for _, p := range []string{tr.Summary(), trackedPrompt("编辑", tr, []int{0, 5, 12}, 0)} {
		if strings.Contains(p, "金带") || !strings.Contains(p, "白面朝上织带横绕") || !strings.Contains(p, "红袖") {
			t.Fatal("source finish or lost pose", p)
		}
	}
	for _, detailed := range []bool{true, false} {
		p := trackInstruction(tr, []int{0, 5, 12}, 0, detailed)
		if !strings.Contains(p, "#2仍在#1范围内") || !strings.Contains(p, "织带沿原片可见轮廓原位换成白色") || strings.Contains(p, "深灰竖排字") {
			t.Fatal("missing grip or incorrect print", p)
		}
	}
	replace = false
	if !strings.Contains(tr.Summary(), "金带横绕") || items[1].Face != "白面朝上金带横绕" {
		t.Fatal("protected color or original track changed")
	}
	items[1].Box = items[0].Box
	if tr.Frames[0].pressedWithin(items[1]) != 0 {
		t.Fatal("identical bounds are not evidence of pressure")
	}
	items[1].Box = [4]int{415, 655, 570, 765}
	if tr.Frames[0].pressedWithin(items[1]) != 0 {
		t.Fatal("partially overlapping items were pinned")
	}
	items[1].Box, items[1].Occlusion = [4]int{225, 655, 425, 765}, "无"
	if tr.Frames[0].pressedWithin(items[1]) != 0 {
		t.Fatal("inferred pressure from containment alone")
	}
}
