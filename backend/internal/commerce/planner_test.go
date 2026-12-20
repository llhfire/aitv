package commerce

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

type fakeCompleter struct {
	calls  int
	system string
	user   string
	reply  string
	err    error
}

func (f *fakeCompleter) Complete(_ context.Context, systemPrompt, userPrompt string) (string, error) {
	f.calls++
	f.system = systemPrompt
	f.user = userPrompt
	if f.err != nil {
		return "", f.err
	}
	return f.reply, nil
}

func sampleScriptPlan() ScriptPlan {
	shots := []ScriptShot{
		{Label: "痛点开场", Section: "hook", DurationSec: 3, CameraNote: "近景", ActionNote: "妈妈拿着喷雾", SpokenText: "家里有娃的注意了", OverlayText: "有娃必看", SoundEffect: "叮", SlotType: "ai_generated", AIStyle: "live_contrast", AIPrompt: "竖屏 9:16，宝宝爬行场景中卡通细菌被喷雾净化，强反差开场"},
		{Label: "痛点放大", Section: "intro", DurationSec: 4, CameraNote: "特写", ActionNote: "展示玩具细菌", SpokenText: "玩具细菌真的很难搞", OverlayText: "细菌焦虑", SoundEffect: "紧张", SlotType: "live_action"},
		{Label: "产品展示", Section: "proof", DurationSec: 5, CameraNote: "中景", ActionNote: "喷一喷", SpokenText: "贝可食消毒喷雾免洗无毒", OverlayText: "免洗无毒", SoundEffect: "轻快", SlotType: "product_pip"},
		{Label: "成分证明", Section: "proof", DurationSec: 5, CameraNote: "微距", ActionNote: "展示检测报告", SpokenText: "经口无毒无色无味", OverlayText: "权威检测", SoundEffect: "强调", SlotType: "live_action"},
		{Label: "引导成交", Section: "cta", DurationSec: 4, CameraNote: "中近景", ActionNote: "指向购物车", SpokenText: "点击下方链接立即抢购", OverlayText: "点击抢购", SoundEffect: "收尾", SlotType: "live_action"},
	}
	slots := []VideoSlot{
		{ID: "slot-1", Order: 1, ShotNo: "痛点开场", Section: "hook", StartSec: 0, DurationSec: 3, SlotType: "ai_generated", Title: "AI 反差开场", Description: "AI 生成细菌净化强反差画面", SpokenText: "家里有娃的注意了", OverlayText: "有娃必看", MediaKind: "video", AIStyle: "live_contrast", AIPrompt: "竖屏 9:16，宝宝爬行场景中卡通细菌被喷雾净化，强反差开场"},
		{ID: "slot-2", Order: 2, ShotNo: "痛点放大", Section: "intro", StartSec: 3, DurationSec: 4, SlotType: "live_action", Title: "痛点放大", Description: "达人展示玩具细菌", SpokenText: "玩具细菌真的很难搞", OverlayText: "细菌焦虑"},
		{ID: "slot-3", Order: 3, ShotNo: "产品展示", Section: "proof", StartSec: 7, DurationSec: 5, SlotType: "product_pip", Title: "产品展示", Description: "商品图画中画展示喷一喷", SpokenText: "贝可食消毒喷雾免洗无毒", OverlayText: "免洗无毒"},
		{ID: "slot-4", Order: 4, ShotNo: "成分证明", Section: "proof", StartSec: 12, DurationSec: 5, SlotType: "live_action", Title: "成分证明", Description: "达人展示检测报告", SpokenText: "经口无毒无色无味", OverlayText: "权威检测"},
		{ID: "slot-5", Order: 5, ShotNo: "引导成交", Section: "cta", StartSec: 17, DurationSec: 4, SlotType: "live_action", Title: "引导成交", Description: "指向购物车引导下单", SpokenText: "点击下方链接立即抢购", OverlayText: "点击抢购"},
	}
	insertions := []AIInsertion{
		{ID: "ai-1", SlotID: "slot-1", ShotNo: "痛点开场", Position: "opening_hook", PositionLabel: "开头钩子", Style: "live_contrast", StyleLabel: "真人强反差", Title: "AI 反差开场", Reason: "3 秒抓住宝妈停留", Prompt: "竖屏 9:16，宝宝爬行场景中卡通细菌被喷雾净化，强反差开场", MediaKind: "video", DurationSec: 3},
	}
	versions := make([]ScriptVersion, 0, 3)
	angles := []string{"机制向", "养肤向", "遮瑕向"}
	for _, angle := range angles {
		versions = append(versions, ScriptVersion{
			ID:           "",
			Name:         angle + "版",
			Angle:        angle,
			Summary:      angle + "策略摘要",
			DurationSec:  21,
			OralScript:   "家里有娃的注意了，玩具细菌真的很难搞。贝可食消毒喷雾免洗无毒，经口无毒无色无味，点击下方链接立即抢购。",
			Shots:        shots,
			VideoSlots:   slots,
			AIInsertions: insertions,
		})
	}
	shots[2].CertificateNote = "画面右下角展示检测报告"
	return ScriptPlan{
		Summary:       "文档强调宝宝家庭场景、免洗无毒卖点与 59 元到手价。",
		OralScript:    "家里有娃的注意了，玩具细菌真的很难搞。贝可食消毒喷雾免洗无毒无色无味，经口无毒，现在点击下方链接立即抢购。",
		PublishCopies: []string{"宝妈必备消毒喷雾", "免洗无毒太省心", "经口无毒检测更安心", "家里有娃快囤", "59 元到手冲冲冲"},
		Topics:        ScriptTopics{Required: []string{"#母婴好物"}, Optional: []string{"#消毒喷雾", "#宝妈日常"}},
		BriefDigest: BriefDigest{
			ProductName:           "贝可食消毒喷雾",
			RequiredSellingPoints: []string{"经口无毒", "无色无味"},
			MustShootShots:        []string{"展示检测报告"},
			ComplianceRules:       []string{"避免绝对化用语"},
		},
		StrategySummary: "以宝妈痛点切入，结合成分证明与促销转化",
		ShootPrep: ShootPrep{
			Scenes:        []string{"家庭客厅"},
			Outfits:       []string{"浅色居家服"},
			Lighting:      []string{"5600K 主光"},
			PhoneSettings: []string{"4K 60fps 主摄"},
			Audio:         []string{"领夹麦"},
			Props:         []string{"消毒喷雾", "玩具"},
		},
		ComplianceTips: []string{"避免绝对化用语", "不承诺医疗功效"},
		Versions:       versions,
	}
}

func TestGenerateProjectPlanStrictJSONAndValidation(t *testing.T) {
	ctx := context.Background()
	goods := GoodsInfo{
		ProductID: "3672003964410397034",
		Title:     "贝可食消毒喷雾",
		Category:  "母婴用品",
		SalePrice: 59,
		SKUs:      []GoodsSKU{{SKUID: "1", Name: "300ml", Price: 59, DealPrice: 59}},
	}
	inputProfile := ProductBriefProfile{
		CreatorPersona:   "成分党宝妈测评",
		MustMentionPrice: []string{"59元到手"},
		ForbiddenWords:   []string{"根治"},
	}
	payload := struct {
		Profile    ProductBriefProfile `json:"profile"`
		ScriptPlan ScriptPlan          `json:"scriptPlan"`
	}{
		Profile: ProductBriefProfile{
			TargetAudience:    []string{"有宝宝的家庭"},
			CoreSellingPoints: []string{"免洗无毒", "无色无味"},
		},
		ScriptPlan: sampleScriptPlan(),
	}
	encoded, _ := json.Marshal(payload)
	fake := &fakeCompleter{reply: "好的，结果如下：\n```json\n" + string(encoded) + "\n```"}
	profile, plan, err := GenerateProjectPlan(ctx, fake, goods, " 口播要突出宝宝安全\r\n\r\n", inputProfile)
	if err != nil {
		t.Fatal(err)
	}
	if fake.calls != 1 || !strings.Contains(fake.user, "贝可食消毒喷雾") || !strings.Contains(fake.user, "口播要突出宝宝安全") {
		t.Fatalf("prompt missing context: %s", fake.user)
	}
	if !strings.Contains(fake.system, "3 套") || !strings.Contains(fake.system, "complianceTips") ||
		!strings.Contains(fake.system, "oralScript") || !strings.Contains(fake.system, "publishCopies") {
		t.Fatalf("system prompt missing instructions: %s", fake.system)
	}
	if !strings.Contains(fake.user, "非美妆类目") {
		t.Fatalf("non-beauty direction hint missing: %s", fake.user)
	}
	if profile.CreatorPersona != "成分党宝妈测评" || len(profile.MustMentionPrice) != 1 || profile.MustMentionPrice[0] != "59元到手" {
		t.Fatalf("profile merge failed: %#v", profile)
	}
	if len(profile.TargetAudience) != 1 || profile.TargetAudience[0] != "有宝宝的家庭" || len(profile.CoreSellingPoints) != 2 {
		t.Fatalf("generated profile lost: %#v", profile)
	}
	if len(plan.Versions) != 3 || plan.Versions[0].ID != "version-1" || plan.Versions[2].Name != "遮瑕向版" {
		t.Fatalf("versions normalized wrong: %#v", plan.Versions)
	}
	if len(plan.ShootPrep.Scenes) != 1 || len(plan.ComplianceTips) != 2 {
		t.Fatalf("shoot prep/compliance missing: %#v", plan)
	}
	if plan.Summary == "" || plan.OralScript == "" || len(plan.PublishCopies) != 5 || len(plan.Topics.Required) != 1 {
		t.Fatalf("new script plan fields missing: %#v", plan)
	}
	if plan.Versions[0].Shots[2].CertificateNote == "" {
		t.Fatalf("certificate note lost: %#v", plan.Versions[0].Shots[2])
	}
}

func TestGenerateProjectPlanBeautyDirectionHint(t *testing.T) {
	beauty := GoodsInfo{Title: "轻透控油持妆粉底液", Category: "美妆护肤"}
	if hint := plannerDirectionHint(beauty); !strings.Contains(hint, "机制向") || !strings.Contains(hint, "养肤向") || !strings.Contains(hint, "遮瑕向") {
		t.Fatalf("beauty hint = %q", hint)
	}
	other := GoodsInfo{Title: "厨房收纳架", Category: "家居日用"}
	if hint := plannerDirectionHint(other); !strings.Contains(hint, "自适应") || strings.Contains(hint, "遮瑕向") {
		t.Fatalf("non-beauty hint = %q", hint)
	}
}

func TestGenerateProjectPlanRejectsInvalidOrIncompleteJSON(t *testing.T) {
	ctx := context.Background()
	goods := GoodsInfo{Title: "消毒喷雾"}
	profile := ProductBriefProfile{TargetAudience: []string{"宝妈"}, CoreSellingPoints: []string{"无毒"}, CreatorPersona: "宝妈"}

	cases := []struct {
		name  string
		reply string
		err   error
	}{
		{name: "llm error", reply: "", err: errors.New("timeout")},
		{name: "not json", reply: "我觉得这样写比较好"},
		{name: "empty object", reply: `{}`},
		{name: "missing versions", reply: `{"profile":{"targetAudience":["宝妈"],"coreSellingPoints":["无毒"],"creatorPersona":"宝妈"},"scriptPlan":{"summary":"总结","oralScript":"口播","strategySummary":"策略","shootPrep":{"scenes":["客厅"]},"complianceTips":["合规"],"publishCopies":["a","b","c","d","e"],"topics":{"required":["#必带"]},"versions":[]}}`},
		{name: "missing summary", reply: `{"profile":{"targetAudience":["宝妈"],"coreSellingPoints":["无毒"],"creatorPersona":"宝妈"},"scriptPlan":{"oralScript":"口播","strategySummary":"策略","shootPrep":{"scenes":["客厅"]},"complianceTips":["合规"],"publishCopies":["a","b","c","d","e"],"topics":{"required":["#必带"]},"versions":[{"name":"版本","summary":"摘要","durationSec":5,"shots":[{"label":"镜头","durationSec":5,"spokenText":"口播"}]}]}}`},
		{name: "missing publish copies", reply: `{"profile":{"targetAudience":["宝妈"],"coreSellingPoints":["无毒"],"creatorPersona":"宝妈"},"scriptPlan":{"summary":"总结","oralScript":"口播","strategySummary":"策略","shootPrep":{"scenes":["客厅"]},"complianceTips":["合规"],"topics":{"required":["#必带"]},"versions":[{"name":"版本","summary":"摘要","durationSec":5,"shots":[{"label":"镜头","durationSec":5,"spokenText":"口播"}]}]}}`},
		{name: "missing compliance", reply: `{"profile":{"targetAudience":["宝妈"],"coreSellingPoints":["无毒"],"creatorPersona":"宝妈"},"scriptPlan":{"summary":"总结","oralScript":"口播","strategySummary":"策略","shootPrep":{"scenes":["客厅"]},"publishCopies":["a","b","c","d","e"],"topics":{"required":["#必带"]},"versions":[{"name":"版本","summary":"摘要","durationSec":5,"shots":[{"label":"镜头","durationSec":5,"spokenText":"口播"}]}]}}`},
		{name: "shot without duration", reply: `{"profile":{"targetAudience":["宝妈"],"coreSellingPoints":["无毒"],"creatorPersona":"宝妈"},"scriptPlan":{"summary":"总结","oralScript":"口播","strategySummary":"策略","shootPrep":{"scenes":["客厅"]},"complianceTips":["合规"],"publishCopies":["a","b","c","d","e"],"topics":{"required":["#必带"]},"versions":[{"name":"版本","summary":"摘要","durationSec":5,"shots":[{"label":"镜头","durationSec":0,"spokenText":"口播"}]}]}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeCompleter{reply: tc.reply, err: tc.err}
			if _, _, err := GenerateProjectPlan(ctx, fake, goods, "简报", profile); !errors.Is(err, ErrPlanGeneration) {
				t.Fatalf("error = %v", err)
			}
		})
	}
	if _, _, err := GenerateProjectPlan(ctx, nil, goods, "简报", profile); !errors.Is(err, ErrLLMUnavailable) {
		t.Fatalf("nil llm = %v", err)
	}
}

func TestBuildStoryboardFromScriptSectionsAndSlots(t *testing.T) {
	version := ScriptVersion{ID: "v1", Name: "测试版", Shots: []ScriptShot{
		{Label: "开场", DurationSec: 3, SpokenText: "开场"},
		{Label: "引入", DurationSec: 4, SpokenText: "引入"},
		{Label: "证明一", DurationSec: 0, SpokenText: "证明"},
		{Label: "证明二", DurationSec: 5, SpokenText: "证明二"},
		{Label: "成交", DurationSec: 3, SpokenText: "成交"},
	}}
	goods := &GoodsInfo{Title: "消毒喷雾", Images: []string{"https://img.example.test/1.jpg"}}
	shots := BuildStoryboardFromScript(version, goods)
	if len(shots) != 5 {
		t.Fatalf("shot count = %d", len(shots))
	}
	wantSections := []string{"hook", "intro", "proof", "proof", "cta"}
	wantSlots := []string{"live_action", "live_action", "product_pip", "product_pip", "live_action"}
	for index, shot := range shots {
		if shot.ID != fmt.Sprintf("shot-%d", index+1) || shot.Order != index+1 {
			t.Fatalf("shot order/id wrong at %d: %#v", index, shot)
		}
		if shot.Section != wantSections[index] || shot.SlotType != wantSlots[index] {
			t.Fatalf("shot %d section/slot = %s/%s, want %s/%s", index, shot.Section, shot.SlotType, wantSections[index], wantSlots[index])
		}
		if shot.AISuggestions == nil || shot.Candidates == nil {
			t.Fatalf("shot %d slices should be initialized", index)
		}
	}
	if shots[2].DurationSec != 3 {
		t.Fatalf("zero duration should default to 3, got %d", shots[2].DurationSec)
	}
	if shots[1].Label != "引入" || shots[4].Label != "成交" {
		t.Fatalf("labels not copied: %#v", shots)
	}

	withoutImage := BuildStoryboardFromScript(version, nil)
	for _, shot := range withoutImage {
		if shot.SlotType != "live_action" {
			t.Fatalf("without goods image proof shots should stay live_action: %#v", shot)
		}
	}
	single := BuildStoryboardFromScript(ScriptVersion{Shots: []ScriptShot{{Label: "唯一镜头", DurationSec: 3}}}, goods)
	if len(single) != 1 || single[0].Section != "hook" {
		t.Fatalf("single shot storyboard = %#v", single)
	}
}

func TestGenerateHookSuggestionsStylesAndValidation(t *testing.T) {
	ctx := context.Background()
	project := CommerceProject{
		Goods:   GoodsInfo{Title: "贝可食消毒喷雾", SalePrice: 59, Attributes: map[string][]string{"品牌": {"贝可食"}}},
		Profile: ProductBriefProfile{TargetAudience: []string{"宝妈"}, CoreSellingPoints: []string{"免洗无毒"}},
		Storyboard: []StoryboardShot{
			{ID: "shot-1", Order: 1, Section: "hook", SpokenText: "家里有娃的注意了", DurationSec: 3, SlotType: "live_action"},
			{ID: "shot-2", Order: 2, Section: "proof", SpokenText: "经口无毒无色无味", DurationSec: 5, SlotType: "product_pip"},
		},
	}
	reply := `[
		{"style":"anime","styleLabel":"","title":"动漫风开场","reason":"吸引年轻妈妈","mediaKind":"","prompt":"竖屏 9:16 动漫风格，宝宝爬行场景，方形卡通病毒被喷雾净化","durationSec":0},
		{"style":"live_contrast","styleLabel":"真人强反差","title":"真人强反差","reason":"对比强烈","mediaKind":"image","prompt":"真人妈妈手持贝可食消毒喷雾，前后对比画面","durationSec":4},
		{"style":"3d_visual","styleLabel":"3D 成分可视化","title":"3D 成分可视化","reason":"可视化原理","mediaKind":"video","prompt":"3D 微距展示喷雾分子包裹细菌","durationSec":3},
		{"style":"promo_hook","styleLabel":"强促销钩子","title":"强促销钩子","reason":"直接转化","mediaKind":"video","prompt":"竖屏促销画面，59 元大字花字，产品特写","durationSec":3}
	]`
	fake := &fakeCompleter{reply: "```json\n" + reply + "\n```"}
	suggestions, err := GenerateHookSuggestions(ctx, fake, project, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(suggestions) != 4 {
		t.Fatalf("suggestions = %d", len(suggestions))
	}
	if suggestions[0].StyleLabel != "动漫风" || suggestions[0].MediaKind != "video" || suggestions[0].DurationSec != 3 || suggestions[0].ID == "" {
		t.Fatalf("first suggestion defaults wrong: %#v", suggestions[0])
	}
	if suggestions[1].MediaKind != "image" || suggestions[1].DurationSec != 4 {
		t.Fatalf("second suggestion: %#v", suggestions[1])
	}
	if !strings.Contains(fake.system, "Seedance") || !strings.Contains(fake.user, "贝可食消毒喷雾") || !strings.Contains(fake.user, "家里有娃的注意了") {
		t.Fatalf("hook prompt context missing: %s / %s", fake.system, fake.user)
	}

	if _, err = GenerateHookSuggestions(ctx, fake, project, "shot-2"); err != nil {
		t.Fatal(err)
	}
	if _, err = GenerateHookSuggestions(ctx, fake, project, "missing"); !errors.Is(err, ErrShotNotFound) {
		t.Fatalf("missing shot = %v", err)
	}
	if _, err = GenerateHookSuggestions(ctx, nil, project, "shot-1"); !errors.Is(err, ErrLLMUnavailable) {
		t.Fatalf("nil llm = %v", err)
	}
	invalid := &fakeCompleter{reply: `[{"style":"anime","title":"缺少提示词"}]`}
	if _, err = GenerateHookSuggestions(ctx, invalid, project, "shot-1"); !errors.Is(err, ErrHookGeneration) {
		t.Fatalf("invalid suggestion = %v", err)
	}
	notJSON := &fakeCompleter{reply: "无法生成"}
	if _, err = GenerateHookSuggestions(ctx, notJSON, project, "shot-1"); !errors.Is(err, ErrHookGeneration) {
		t.Fatalf("non-json = %v", err)
	}
}
