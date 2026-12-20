package oneclick

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
)

type surfaceTestMedia struct{ trialMedia }

func (m surfaceTestMedia) TrackReplicaProducts(ctx context.Context, owner string, bases []string, product, brief string) (ReplicaTracking, error) {
	tr, err := m.trialMedia.TrackReplicaProducts(ctx, owner, bases, product, brief)
	if err != nil || len(tr.Frames) != 2 {
		return ReplicaTracking{}, ErrInvalid
	}
	tr.Product = "亮白色盒盖，正面浮雕示例牌"
	tr.Frames[0].Items[0].Face = "侧缘朝镜头，闭合"
	tr.Frames[0].Items[0].Occlusion = "手指遮住下缘"
	tr.Parts = []ReplicaPart{
		{ID: 1, Name: "外盖", Color: "亮白色", Material: "亮面塑料", Print: "示例牌", Seen: []int{1, 2}, PrintSeen: []int{2}, Box: []int{250, 300, 830, 750}},
		{ID: 1, Name: "侧缘底座", Color: "白色", Material: "亮面塑料", Print: "无印字", Seen: []int{1, 2}, PrintSeen: []int{}, Box: []int{230, 410, 270, 620}},
	}
	return tr, nil
}

func (m surfaceTestMedia) ReplicaPartCrop(_ context.Context, _, _, _ string, part ReplicaPart) (string, error) {
	if part.Name != "外盖" {
		return "", ErrInvalid
	}
	return "detail", nil
}

func TestReplicaHiddenSurfaceEditsOnlySourcePose(t *testing.T) {
	ctx := context.Background()
	s, offer := trialOfferFixture(t)
	q := s.queue
	if err := q.db.Model(&creativestudio.StageModel{}).Where("stage = ?", "image_edit").Update("model", "fixture-model").Error; err != nil {
		t.Fatal(err)
	}
	input := quoteTrialRequest(t, map[string]any{"sourceQuoteId": offer.ID}, trialSelection{Index: 2, Mode: "edit", Note: "只换手持金色圆盒为白色闭合气垫。随后转正展示示例牌。"})
	quote, _, err := s.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil {
		t.Fatal(err)
	}
	media := surfaceTestMedia{trialMedia{&replicaTestMedia{hitTimelineFake: &hitTimelineFake{longComposeFake: &longComposeFake{}}}}}
	provider := &testProvider{responses: map[string]string{"general_text": "白色目标外壳，展示示例牌正面"}}
	e := &Executor{Queue: q, Budget: s, Models: replicaTestModels{}, Assets: s.assets, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider, Composer: media, EditReviewer: media}
	if _, err = s.Confirm(ctx, "user-a", quote.ID); err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimQuoted(ctx, 30*time.Minute)
	if err != nil || claimed == nil {
		t.Fatal("claim", err)
	}
	if err = e.RunClaimed(ctx, claimed); err != nil {
		t.Fatal(err)
	}
	if len(provider.calls) != 4 {
		t.Fatal(len(provider.calls))
	}
	edge, face, video := provider.calls[1], provider.calls[2], provider.calls[3]
	if len(edge.References) != 1 || !strings.HasPrefix(edge.References[0], "base-") || strings.Contains(edge.Prompt, "示例牌") || strings.Contains(edge.Prompt, "图2") || !strings.Contains(edge.Prompt, "侧缘底座仅将原有可见区域改成白色") || !strings.Contains(edge.Prompt, "手指遮住下缘") {
		t.Fatal(edge.References, edge.Prompt)
	}
	if len(face.References) != 3 || !slices.Equal(face.References[1:], []string{"gift", "detail"}) || !strings.Contains(face.Prompt, "示例牌") {
		t.Fatal(face.References, face.Prompt)
	}
	if len(video.References) != 4 || video.References[1] != "gift" || !strings.Contains(video.Prompt, "示例牌") {
		t.Fatal(video.References, video.Prompt)
	}
}

func TestReplicaHiddenSurfaceScopeAndSecondProduct(t *testing.T) {
	tr, err := (surfaceTestMedia{}).TrackReplicaProducts(context.Background(), "", []string{"a", "b"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, note := range []string{"仅换印字", "不要换成白色", "保留原色，只把商标换成白色"} {
		if got := tr.hiddenSurfaceRules(0, note); got == "" || strings.Contains(got, "改成白色") {
			t.Fatal(note, got)
		}
	}
	yes, no := true, false
	tr.Parts[0].Recolor = &yes
	tr.Parts[1].Recolor = &no
	if got := tr.hiddenSurfaceRules(0, ""); !strings.Contains(got, "亮白色") || !strings.Contains(got, "底座保持原有颜色") {
		t.Fatal(got)
	}
	tr.Frames[0].Items = append(tr.Frames[0].Items, ReplicaTrackItem{ID: 2, Face: "正面", Box: [4]int{540, 300, 760, 700}, Anchor: "右侧袋", Occlusion: "无"})
	if tr.hiddenSurfaceRules(0, "") != "" {
		t.Fatal("missing second product evidence")
	}
	tr.Parts = append(tr.Parts, ReplicaPart{ID: 2, Name: "袋身", Color: "白色", Material: "纸", Print: "示例牌", Box: []int{20, 20, 920, 920}, Seen: []int{1}, PrintSeen: []int{1}})
	if tr.Validate(2) != nil || tr.hiddenSurfaceRules(0, "") != "" {
		t.Fatal("lost visible mark on second product")
	}
}

func TestReplicaHiddenSurfaceUnknownRimUsesExplicitWholeColor(t *testing.T) {
	tr, err := (surfaceTestMedia{}).TrackReplicaProducts(context.Background(), "", []string{"a", "b"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	tr.Parts[0].Color = "浅白色"
	tr.Parts[0].Recolor = &yes
	tr.Parts[1] = ReplicaPart{ID: 1, Name: "侧缘底座", Color: "未知", Material: "未知", Print: "未知", Recolor: &yes, Seen: []int{1, 2}, PrintSeen: []int{}}
	const note = "只换手持金色圆盒为白色闭合气垫。盒盖为浅白浮雕，保留自然高光。"
	if err = tr.Validate(2); err != nil {
		t.Fatal(err)
	}
	for _, request := range []string{note, "整个圆盒换成白色", "整件改为白色"} {
		got := tr.hiddenSurfaceRules(0, request)
		if !strings.Contains(got, "侧缘底座仅将原有可见区域改成白色") || strings.Contains(got, "保持原有颜色") || strings.Contains(got, "示例牌") || strings.Contains(got, "未知") {
			t.Fatal(request, got)
		}
	}
	check := func(request string) {
		t.Helper()
		if got := tr.hiddenSurfaceRules(0, request); strings.Contains(got, "侧缘底座仅将") {
			t.Fatal(request, got)
		}
	}
	for _, request := range []string{"", "只换印字", "只换盒盖为白色", "把圆盒改成红色", "整件改成白色配金边", "圆盒改为白色，底座要金色", "不要把圆盒换成白色", "圆盒改为白色，保留底座原色"} {
		check(request)
	}
	tr.Parts[1].Recolor = &no
	check(note)
	tr.Parts[1].Recolor = &yes
	tr.Parts[0].Color = "白色金边"
	check(note)
	tr.Parts[0].Color = "浅白色"
	tr.Parts = append(tr.Parts, ReplicaPart{ID: 1, Name: "铰链", Color: "金色", Material: "金属", Print: "无印字", Recolor: &yes, Seen: []int{2}, Box: []int{100, 80, 270, 210}})
	check(note)
	tr.Parts[2].ID = 2
	tr.Parts[2].Color = "白色"
	tr.Frames[1].Items = append(tr.Frames[1].Items, ReplicaTrackItem{ID: 2, Face: "正面", Box: [4]int{540, 300, 760, 700}, Anchor: "左侧铰链", Occlusion: "无"})
	if err := tr.Validate(2); err != nil {
		t.Fatal(err)
	}
	check(note)
}
