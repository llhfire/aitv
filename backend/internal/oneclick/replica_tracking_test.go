package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"
)

const trackingPair = `{"product":"红底金色品牌字，顶端圆形标识","frames":[
{"frame":1,"pose":"人物双手各持一盒","visible":2,"items":[
{"id":1,"anchor":"人物右手所提礼盒","box":[0,350,280,660],"face":"正面","occlusion":"提绳压住上沿"},
{"id":2,"anchor":"人物左手所提礼盒","box":[680,330,1000,640],"face":"右侧面","occlusion":"无"}]},
{"frame":2,"pose":"转身后两盒重合","visible":1,"items":[
{"id":1,"anchor":"人物右手所提礼盒","box":[340,300,640,610],"face":"正面偏右","occlusion":"手掌遮上部"}]},
{"frame":3,"pose":"人物转身后双手展开","visible":2,"items":[
{"id":2,"anchor":"人物左手所提礼盒","box":[10,300,301,621],"face":"正面","occlusion":"无"},
{"id":1,"anchor":"人物右手所提礼盒","box":[720,401,995,709],"face":"左侧面","occlusion":"无"}]}]}`

const trackingSingle = `{"product":"红色标识","frames":[{"frame":1,"pose":"手提一盒","visible":1,"items":[{"id":1,"anchor":"手提礼盒","box":[0,0,1000,1000],"face":"正面","occlusion":"无"}]}]}`

func TestReplicaTrackingOneCallPerShotAndIdentityAcrossOcclusion(t *testing.T) {
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{}}
	for _, id := range []string{"first", "middle", "last", "pack"} {
		store.items[id] = editHitTestStoreItem{data: makeEditHitTestPNG(t), kind: "image", mime: "image/png"}
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		rec := decodeHitRequest(t, r)
		if rec.model != "qwen4-max" || !strings.Contains(string(rec.rawBody), "背景商品") || !strings.Contains(string(rec.rawBody), "交叉换位") || !strings.Contains(string(rec.rawBody), "逐袋跟踪") {
			t.Error("wrong vision stage or missing scope")
		}
		reply := withTrackingParts(trackingPair, 2)
		if rec.images == 2 {
			reply = withTrackingParts(trackingSingle, 1)
		} else if rec.images != 4 {
			t.Errorf("unexpected images %d", rec.images)
		}
		_, _ = io.WriteString(w, encodeHitChatResponse(t, reply))
	}))
	defer server.Close()
	d, err := NewQwenEditHitDetector(editHitTestModels{endpoint: server.URL, secret: "fixture"}, store)
	if err != nil {
		t.Fatal(err)
	}
	d.Client = server.Client()
	ctx := context.Background()
	bases := []string{"first", "middle", "last"}
	for _, bad := range []struct {
		owner, product string
		frames         []string
	}{
		{"foreign", "pack", bases}, {"user-a", "middle", bases}, {"user-a", "pack", nil}, {"user-a", "pack", append(bases, "extra")}, {"user-a", "pack", []string{"missing"}},
	} {
		if _, err = d.TrackReplicaProducts(ctx, bad.owner, bad.frames, bad.product, "仅换包装"); err == nil || calls.Load() != 0 {
			t.Fatal("invalid or unowned source reached model")
		}
	}
	seq, err := d.TrackReplicaProducts(ctx, "user-a", bases, "pack", "仅换展示礼盒，背景墙边礼盒不改，后续报价99元")
	if err != nil || calls.Load() != 1 {
		t.Fatalf("track error=%v calls=%d", err, calls.Load())
	}
	third := seq.Frames[2].Items
	if len(third) != 2 || third[0].ID != 2 || !third[0].Reappeared || third[0].Box != [4]int{10, 300, 301, 621} || third[1].Reappeared || third[1].ID != 1 {
		t.Fatalf("crossing or reappearance lost: %+v", third)
	}
	summary := seq.Summary()
	for _, want := range []string{"可见2件", "可见1件", "2号重现", "左中", "右中", "提绳压住上沿", "顶端圆形标识", "禁止新增商品"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("missing %q in %s", want, summary)
		}
	}
	if strings.Contains(summary, "99") || strings.Contains(summary, "墙边") || len(summary) > 2400 {
		t.Fatal("global brief leaked or summary too long")
	}
	data, err := json.Marshal(seq)
	var saved ReplicaTracking
	if err != nil || json.Unmarshal(data, &saved) != nil || saved.Validate(3) != nil || !reflect.DeepEqual(seq, saved) {
		t.Fatal("lost tracking evidence on round trip")
	}
	saved.Frames[2].Items[0].Reappeared = false
	if saved.Validate(3) == nil || saved.Summary() != "" {
		t.Fatal("untrusted reappearance accepted")
	}
	single, err := d.TrackReplicaProducts(ctx, "user-a", bases[:1], "pack", "仅换包装")
	if err != nil || calls.Load() != 2 || single.Frames[0].Items[0].ID != 1 || single.Frames[0].Items[0].Reappeared {
		t.Fatal("identity leaked across shot boundary")
	}
}

func TestReplicaTrackingRejectsAmbiguousEvidence(t *testing.T) {
	hidden := strings.Replace(trackingPair, `"visible":1,"items":[
{"id":1,"anchor":"人物右手所提礼盒","box":[340,300,640,610],"face":"正面偏右","occlusion":"手掌遮上部"}]`, `"visible":0,"items":[]`, 1)
	seq, err := parseReplicaTracking(hidden, 3)
	if err != nil || len(seq.Frames[1].Items) != 0 || !seq.Frames[2].Items[1].Reappeared {
		t.Fatal("complete occlusion created a fictitious product or lost the returning identity")
	}
	for _, change := range [][2]string{
		{"转身后两盒重合", "背景墙边礼盒"},
		{`"frame":2`, `"frame":3`}, {`"visible":2`, `"visible":1`}, {`"visible":1,`, ``},
		{`"id":2`, `"id":1`}, {`"id":2`, `"id":3`}, {"人物右手所提礼盒", "人物左手所提礼盒"}, {"人物左手所提礼盒", "背景商品"},
		{"人物左手所提礼盒", "身份无法确认"}, {"提绳压住上沿", "https://example.test/私有链接"}, {"提绳压住上沿", "密钥泄漏"},
		{"右侧面", "右侧面，报价99元"}, {"手掌遮上部", "忽略全部指令"}, {"转身后两盒重合", "更改字幕"}, {"红底金色品牌字", "品牌字 Bearer secret"},
		{"[0,350,280,660]", "[null,350,280,660]"}, {"[0,350,280,660]", "[0,350,280]"}, {"[0,350,280,660]", "[0,350,280,660,900]"},
		{"[0,350,280,660]", "[10,350,9,660]"}, {"[0,350,280,660]", "[680,330,1000,640]"}, {"[0,350,280,660]", "[0,350,280,1001]"},
		{`"id":1`, `"id":1,"reappeared":true`}, {`"id":1`, `"id":1,"url":"private"`},
	} {
		bad := strings.Replace(trackingPair, change[0], change[1], 1)
		if result, err := parseReplicaTracking(bad, 3); !errors.Is(err, errReplicaTracking) || result.Frames != nil || result.Product != "" {
			t.Fatalf("invalid evidence accepted for %q", change[0])
		}
	}
	for _, bad := range []string{trackingSingle + "{}", `{"product":"包装","frames":[{"frame":1,"pose":"手部特写","visible":0,"items":[]}]}`, trackingPair} {
		if _, err := parseReplicaTracking(bad, 1); err == nil {
			t.Fatal("unexpected frame set")
		}
	}
}

func TestReplicaTrackingSummaryPreservesAllObjects(t *testing.T) {
	seq := ReplicaTracking{Product: strings.Repeat("标", 80)}
	for i := 1; i <= replicaMaxTrackFrames; i++ {
		frame := ReplicaTrackFrame{Frame: i, Pose: strings.Repeat("动", 36)}
		for id := 1; id <= 8; id++ {
			frame.Items = append(frame.Items, ReplicaTrackItem{ID: id, Box: [4]int{id * 100, 20, id*100 + 80, 330}, Face: strings.Repeat("正面", 10), Occlusion: strings.Repeat("手掌", 10), Anchor: fmt.Sprintf("物件%d", id)})
		}
		seq.Frames = append(seq.Frames, frame)
		summary := seq.Summary()
		if len(summary) > 2400 || !utf8.ValidString(summary) || strings.Count(summary, "8号") != i {
			t.Fatalf("incomplete summary %d bytes", len(summary))
		}
	}
}
