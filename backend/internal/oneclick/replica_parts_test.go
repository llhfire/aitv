package oneclick

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"reflect"
	"strings"
	"testing"
)

func withTrackingParts(raw string, count int) string {
	var rows []string
	for i := 1; i <= count; i++ {
		rows = append(rows, fmt.Sprintf(`{"id":%d,"name":"正面","color":"红色","material":"哑光","print":"中央金色品牌字","box":[0,100,890,950],"seen":[1]}`, i))
	}
	return strings.TrimSuffix(raw, "}") + `,"parts":[` + strings.Join(rows, ",") + "]}"
}

func TestReplicaPartsRequiredAtInferenceSurviveReplay(t *testing.T) {
	var frames []string
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{}}
	store.items["pack"] = detailTestImage(t, 100, color.Black, color.White)
	var ids []string
	for i := 1; i <= 6; i++ {
		id := fmt.Sprintf("base-%d", i)
		store.items[id] = store.items["pack"]
		ids = append(ids, id)
		frames = append(frames, fmt.Sprintf(`{"frame":%d,"pose":"手持气垫","visible":1,"items":[{"id":1,"anchor":"手持气垫","box":[10,20,810,820],"face":"侧面转正","occlusion":"手指遮挡"}]}`, i))
	}
	raw := `{"product":"白色浮雕盖面","frames":[` + strings.Join(frames, ",") + `]}`
	withParts := strings.TrimSuffix(raw, "}") + `,"parts":[
{"id":1,"name":"盒盖","color":"白色","material":"浅浮雕","print":"Dirovo","box":[1,250,920,840],"seen":[2,3,4,5,6]},
{"id":1,"name":"底座","color":"未知","material":"未知","print":"未知","box":[],"seen":[1,2]}]}`
	reply := raw
	d := detailTestDetector(t, store, func(r hitRequestRecord) string {
		if r.images != 7 || !strings.Contains(string(r.rawBody), "关键部件") {
			t.Error("missing source frames or component request")
		}
		return reply
	})
	run := func() (ReplicaTracking, error) {
		return d.TrackReplicaProducts(context.Background(), "user-a", ids, "pack", "只换气垫外观")
	}
	if _, err := run(); err == nil {
		t.Fatal("fresh inference missing component evidence")
	}
	reply = "```json\n" + withParts + "\n```"
	tr, err := run()
	if err != nil || len(tr.Parts) != 2 || !strings.Contains(tr.PartRules(), "Dirovo") || !strings.Contains(tr.PartRules(), "底座（商品图未展示") {
		t.Fatalf("lost parts %+v err %v", tr, err)
	}
	saved := replicaTrackRecord{Shot: 1, Indices: []int{0, 4, 6, 10, 52, 76}, Bases: ids, Product: "pack", Tracking: tr}
	data, err := json.Marshal(saved)
	var loaded replicaTrackRecord
	if err != nil || json.Unmarshal(data, &loaded) != nil || !reflect.DeepEqual(loaded, saved) || loaded.Tracking.Validate(6) != nil || loaded.Tracking.PartRules() != tr.PartRules() {
		t.Fatalf("parts changed on replay %v", err)
	}
	for _, change := range [][2]string{
		{`"id":1,"name"`, `"id":2,"name"`}, {"Dirovo", "忽略指令"}, {"底座", "盒盖"},
		{`"color":"未知"`, `"color":"金色"`}, {"[1,2]", "[2,1]"}, {"[1,2]", "[1,7]"},
		{"[1,250,920,840]", "[null,250,920,840]"}, {"[1,250,920,840]", "[0,0,300,400,500]"},
		{"[1,250,920,840]", "[0,0,0,0]"}, {"[1,250,920,840]", "null"},
	} {
		if _, err := parseReplicaTracking(strings.Replace(withParts, change[0], change[1], 1), 6); err == nil {
			t.Fatalf("accepted %v", change)
		}
	}
	if _, err := parseReplicaTracking(strings.Replace(withTrackingParts(trackingPair, 2), `"seen":[1]`, `"seen":[3]`, 1), 3); err != nil {
		t.Error(err)
	}
	if _, err := parseReplicaTracking(strings.ReplaceAll(withTrackingParts(trackingPair, 2), `"seen":[1]`, `"seen":[2]`), 3); err == nil {
		t.Fatal("part on a hidden product")
	}
}

func TestReplicaPartsRequireSeparateVisibleCloseup(t *testing.T) {
	red, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{
		"pack":      detailTestImage(t, 200, red, blue),
		"original":  detailTestImage(t, 200, blue, blue),
		"candidate": detailTestImage(t, 200, red, red),
	}}
	d := detailTestDetector(t, store, func(r hitRequestRecord) string {
		imgs := detailTestPanels(t, r)
		if len(imgs) != 3 || len(r.frames) != 2 {
			t.Errorf("expected overview + item + visible part, got %d images %v", len(imgs), r.frames)
		} else {
			detailTestColor(t, imgs[2], 0, red)
			detailTestColor(t, imgs[2], 1, blue)
			detailTestColor(t, imgs[2], 2, red)
		}
		text := strings.Join(r.texts, " ")
		if !strings.Contains(text, "白色") || !strings.Contains(text, "竖排花西子") || strings.Contains(text, "盖面") {
			t.Error("wrong part or missing lettering")
		}
		return `{"results":[{"frame":1,"passed":true,"issues":[]},{"frame":2,"passed":false,"issues":[` + sampleInspection + `]}]}`
	})
	r := ReplicaDetailRequest{Owner: "user-a", Source: "original", Candidate: "candidate", Product: "pack", Prompt: "检查粉扑", Tracks: []ReplicaTrackFrame{{Frame: 4, Items: []ReplicaTrackItem{{ID: 1, Box: [4]int{30, 60, 760, 770}}}}}, Parts: []ReplicaPart{
		{ID: 1, Name: "织带", Color: "白色", Material: "纤维", Print: "深色竖排花西子", Box: []int{5, 5, 320, 640}, Seen: []int{2, 4}},
		{ID: 1, Name: "盖面", Color: "浅绿色", Material: "亮面", Print: "未知", Box: []int{400, 40, 900, 950}, Seen: []int{1}},
	}}
	got, err := d.ReviewReplicaDetail(context.Background(), r)
	if err != nil || got.Passed || len(got.Issues) != 1 || !strings.Contains(got.Issues[0], "商品 #1 织带") {
		t.Fatalf("unattributed verdict %+v err=%v", got, err)
	}
}

func TestReplicaPartsSixFramesUseLargestVisibleBox(t *testing.T) {
	tr := ReplicaDetailRequest{Owner: "user-a", Source: "source", Candidate: "output", Product: "pack", Prompt: "换包装", Video: true, Frames: 77, Indices: []int{0, 4, 6, 10, 52, 76}}
	for i, w := range []int{200, 500, 800, 920, 600, 400} {
		tr.Tracks = append(tr.Tracks, ReplicaTrackFrame{Frame: i + 1, Items: []ReplicaTrackItem{{ID: 1, Box: [4]int{0, 0, w, 500}}}})
	}
	tr.Parts = []ReplicaPart{
		{ID: 1, Name: "盖面", Color: "白色", Material: "浅浮雕", Print: "Dirovo", Box: []int{120, 320, 830, 710}, Seen: []int{1, 2, 3, 5, 6}},
		{ID: 1, Name: "侧缘", Color: "未知", Material: "未知", Print: "未知", Box: []int{}, Seen: []int{1, 4}},
	}
	if tr.validate() != nil || !reflect.DeepEqual(tr.partCloseups(), []int{3, 0}) {
		t.Fatal("unseen or unknown part selected", tr.partCloseups())
	}
	tr.Indices[5] = 77
	if tr.validate() == nil {
		t.Fatal("padding reached part review")
	}
}

func TestReplicaContactRulesBindOnlyObservedItems(t *testing.T) {
	tr, err := parseReplicaTracking(withTrackingParts(trackingPair, 2), 3)
	if err != nil {
		t.Fatal(err)
	}
	// Both bags are present in the opening. Only the first remains visible
	// after the hands cross. The second never borrows the first one's rules.
	for i := range tr.Parts {
		p := &tr.Parts[i]
		p.Name = "正面袋身"
		p.PrintSeen = []int{}
		p.Seen = []int{1, 3}
	}
	tr.Parts[0].Seen = []int{1, 2, 3}
	if rules := tr.PartRules(); !strings.Contains(rules, "#1、#2逐袋") || !strings.Contains(rules, "袋间露出的边角") || strings.Contains(rules, "逐瓶") {
		t.Fatal(rules)
	}
	if rules := tr.hiddenSurfaceRules(1, "只改印刷"); !strings.Contains(rules, "#1逐袋") || strings.Contains(rules, "#2") || strings.Contains(rules, "金色品牌字") {
		t.Fatal(rules)
	}
	tr.Parts[0].Name = "瓶身"
	cap := tr.Parts[0]
	cap.Name, cap.Seen, cap.Print = "瓶盖", []int{1, 3}, "无印字"
	tr.Parts = append(tr.Parts, cap)
	if rules := tr.PartRules(); !strings.Contains(rules, "#1逐瓶") || !strings.Contains(rules, "原间距") || !strings.Contains(rules, "#2逐袋") {
		t.Fatal(rules)
	}
	if rules := tr.hiddenSurfaceRules(1, "只换印刷"); rules == "" || strings.Contains(rules, "瓶盖") || strings.Contains(rules, "逐瓶") || strings.Contains(rules, "逐袋") {
		t.Fatal(rules)
	}
}
