package creativepreview

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type commerceLLMStub struct {
	t          *testing.T
	server     *httptest.Server
	key        string
	mu         sync.Mutex
	systems    []string
	users      []string
	authHeads  []string
	models     []string
	lastStatus int
}

func newCommerceLLMStub(t *testing.T, key string) *commerceLLMStub {
	t.Helper()
	stub := &commerceLLMStub{t: t, key: key}
	stub.server = httptest.NewServer(http.HandlerFunc(stub.serveHTTP))
	t.Cleanup(stub.server.Close)
	return stub
}

func commercePlanReply() string {
	versions := make([]map[string]any, 0, 3)
	for index := 1; index <= 3; index++ {
		shots := []map[string]any{
			{"label": "开场钩子", "section": "hook", "durationSec": 3, "cameraNote": "近景推镜", "actionNote": "手持产品对镜展示", "spokenText": "我也是问了院里朋友才买的", "overlayText": "真实分享", "soundEffect": "叮", "slotType": "ai_generated", "aiStyle": "live_contrast", "aiPrompt": "竖屏 9:16 真人妈妈手持消毒喷雾强反差开场"},
			{"label": "痛点引入", "section": "intro", "durationSec": 3, "cameraNote": "中景", "actionNote": "展示使用场景", "spokenText": "家里有小孩真的要注意", "overlayText": "宝妈必看", "soundEffect": "转场", "slotType": "live_action"},
			{"label": "卖点证明", "section": "proof", "durationSec": 4, "cameraNote": "特写", "actionNote": "喷洒演示", "spokenText": "经口无毒无色无味", "overlayText": "经口无毒", "soundEffect": "", "certificateNote": "检测报告放桌面右侧", "slotType": "product_pip"},
			{"label": "行动引导", "section": "cta", "durationSec": 3, "cameraNote": "近景", "actionNote": "指向下方链接", "spokenText": "点击下方链接立即抢购", "overlayText": "点击抢购", "soundEffect": "叮", "slotType": "live_action"},
		}
		slots := []map[string]any{
			{"id": "slot-1", "order": 1, "shotNo": "开场钩子", "section": "hook", "startSec": 0, "durationSec": 3, "slotType": "ai_generated", "title": "AI 反差开场", "description": "AI 生成真人妈妈强反差开场画面", "spokenText": "我也是问了院里朋友才买的", "overlayText": "真实分享", "mediaKind": "video", "aiStyle": "live_contrast", "aiPrompt": "竖屏 9:16 真人妈妈手持消毒喷雾强反差开场"},
			{"id": "slot-2", "order": 2, "shotNo": "痛点引入", "section": "intro", "startSec": 3, "durationSec": 3, "slotType": "live_action", "title": "痛点引入", "description": "达人展示居家使用场景", "spokenText": "家里有小孩真的要注意", "overlayText": "宝妈必看"},
			{"id": "slot-3", "order": 3, "shotNo": "卖点证明", "section": "proof", "startSec": 6, "durationSec": 4, "slotType": "product_pip", "title": "卖点证明", "description": "商品图画中画展示喷洒演示", "spokenText": "经口无毒无色无味", "overlayText": "经口无毒"},
			{"id": "slot-4", "order": 4, "shotNo": "行动引导", "section": "cta", "startSec": 10, "durationSec": 3, "slotType": "live_action", "title": "行动引导", "description": "达人指向下方链接引导下单", "spokenText": "点击下方链接立即抢购", "overlayText": "点击抢购"},
		}
		insertions := []map[string]any{
			{"id": "ai-1", "slotId": "slot-1", "shotNo": "开场钩子", "position": "opening_hook", "positionLabel": "开头钩子", "style": "live_contrast", "styleLabel": "真人强反差", "title": "AI 反差开场", "reason": "3 秒抓住宝妈停留", "prompt": "竖屏 9:16 真人妈妈手持消毒喷雾强反差开场", "mediaKind": "video", "durationSec": 3},
		}
		versions = append(versions, map[string]any{
			"id": fmt.Sprintf("v%d", index), "name": fmt.Sprintf("策略版本%d", index), "angle": "痛点开场",
			"summary": fmt.Sprintf("第 %d 套差异化策略", index), "durationSec": 13,
			"oralScript": "我也是问了院里朋友才买的，家里有小孩真的要注意。经口无毒无色无味，点击下方链接立即抢购。",
			"shots":      shots, "videoSlots": slots, "aiInsertions": insertions,
		})
	}
	payload := map[string]any{
		"profile": map[string]any{
			"productName": "贝可食消毒喷雾", "targetAudience": []string{"宝妈", "家庭用户"},
			"coreSellingPoints": []string{"经口无毒", "无色无味"}, "mustMentionMechanism": []string{"消字号认证"},
			"mustMentionPrice": []string{"到手价59元"}, "promoMechanism": "限时到手价59元",
			"creatorPersona": "真实宝妈", "forbiddenWords": []string{"最", "第一"},
		},
		"scriptPlan": map[string]any{
			"summary":    "文档要求突出宝妈家庭场景、经口无毒与 59 元到手价。",
			"oralScript": "家里有小孩真的要注意，贝可食消毒喷雾经口无毒无色无味，现在点击下方链接立即抢购。",
			"briefDigest": map[string]any{
				"brandName": "贝可食", "productName": "贝可食消毒喷雾",
				"requiredSellingPoints": []string{"经口无毒", "无色无味"},
				"mustShootShots":        []string{"手持产品对镜展示", "喷洒演示"},
				"complianceRules":       []string{"避免绝对化用语"},
			},
			"strategySummary": "围绕宝妈真实体验做痛点开场与卖点证明",
			"publishCopies":   []string{"宝妈家庭消毒好物", "免洗无毒更省心", "经口无毒检测报告公开", "59 元到手快囤", "有娃家庭必备喷雾"},
			"topics":          map[string]any{"required": []string{"#母婴好物"}, "optional": []string{"#消毒喷雾", "#宝妈日常"}},
			"shootPrep": map[string]any{
				"scenes": []string{"居家客厅"}, "outfits": []string{"休闲家居服"}, "lighting": []string{"自然光补光"},
				"phoneSettings": []string{"4K 30fps"}, "audio": []string{"领夹麦"}, "props": []string{"消毒喷雾", "儿童玩具"},
			},
			"complianceTips": []string{"避免绝对化用语"},
			"versions":       versions,
		},
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

func commerceHookReply() string {
	payload := []map[string]any{
		{"id": "hook-anime", "style": "anime", "styleLabel": "动漫风", "title": "动漫开场", "reason": "吸引年轻宝妈", "mediaKind": "image", "prompt": "竖屏 9:16 动漫风消毒喷雾开场", "durationSec": 3},
		{"id": "hook-live", "style": "live_contrast", "styleLabel": "真人强反差", "title": "真人反差开场", "reason": "真实感强", "mediaKind": "video", "prompt": "竖屏 9:16 真人宝妈反差开场", "durationSec": 3},
		{"id": "hook-3d", "style": "3d_visual", "styleLabel": "3D 成分可视化", "title": "3D 可视化", "reason": "突出成分", "mediaKind": "video", "prompt": "竖屏 9:16 3D 成分可视化开场", "durationSec": 4},
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

func (s *commerceLLMStub) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
		http.NotFound(w, r)
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	var req struct {
		Model    string `json:"model"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(body, &req)
	system, user := "", ""
	for _, message := range req.Messages {
		if message.Role == "system" {
			system = message.Content
		}
		if message.Role == "user" {
			user = message.Content
		}
	}
	s.mu.Lock()
	s.systems = append(s.systems, system)
	s.users = append(s.users, user)
	s.authHeads = append(s.authHeads, r.Header.Get("Authorization"))
	s.models = append(s.models, req.Model)
	s.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+s.key {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	reply := "{}"
	switch {
	case strings.Contains(system, "视觉钩子"):
		reply = commerceHookReply()
	case strings.Contains(system, "编导与投流素材策划"):
		reply = commercePlanReply()
	case strings.Contains(system, "粗剪对齐"):
		reply = "无法对齐"
	default:
		reply = canvasTaskTextOutput
	}
	writeCommerceMockJSON(w, map[string]any{
		"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": reply}}},
	})
}

func (s *commerceLLMStub) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.systems)
}

func TestCommercePlanStoryboardAndHooks(t *testing.T) {
	env := newCommerceTestEnv(t)
	f := env.f
	env.enableExternalConfigs()
	projectID := commerceProjectID(t, env.createProject(f.at, f.a.ID, ""))
	parsedRec := env.parseGoods(f.at, f.a.ID, projectID, "https://v.douyin.com/NyBSJhXLO-0/")
	if parsedRec.Code != http.StatusOK {
		t.Fatalf("prepare goods: %d %s", parsedRec.Code, parsedRec.Body)
	}
	parsed := decodeCanvasTaskData(t, parsedRec)
	goods, _ := parsed["goods"].(map[string]any)
	imported, _ := goods["importedImageResourceIds"].([]any)
	if len(imported) == 0 {
		t.Fatalf("goods missing imported images: %#v", goods)
	}
	productImageID, _ := imported[0].(string)

	const llmKey = "llm-secret-key"
	llm := newCommerceLLMStub(t, llmKey)
	f.verifyStage("general_text", "mock-text-model", llm.server.URL+"/v1", llmKey)

	planRec := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/generate-plan", f.at, f.a.ID, map[string]any{"extraRequirements": "突出消字号认证"})
	if planRec.Code != http.StatusOK {
		t.Fatalf("generate plan: %d %s", planRec.Code, planRec.Body)
	}
	if strings.Contains(planRec.Body.String(), llmKey) {
		t.Fatalf("plan response leaked model key: %s", planRec.Body)
	}
	planned := decodeCanvasTaskData(t, planRec)
	if planned["status"] != "planned" {
		t.Fatalf("planned status = %#v", planned["status"])
	}
	profile, _ := planned["profile"].(map[string]any)
	if profile["productName"] != "贝可食消毒喷雾" || profile["targetAudience"] != "宝妈\n家庭用户" ||
		profile["promoMechanism"] != "限时到手价59元" || profile["creatorPersona"] != "真实宝妈" {
		t.Fatalf("plan profile DTO = %#v", profile)
	}
	if points, _ := profile["coreSellingPoints"].([]any); len(points) != 2 || points[1] != "无色无味" {
		t.Fatalf("plan coreSellingPoints = %#v", profile["coreSellingPoints"])
	}
	if avoid, _ := profile["avoidWords"].([]any); len(avoid) != 2 || avoid[1] != "第一" {
		t.Fatalf("plan avoidWords = %#v", profile["avoidWords"])
	}
	scriptPlan, _ := planned["scriptPlan"].(map[string]any)
	if scriptPlan == nil || scriptPlan["strategySummary"] != "围绕宝妈真实体验做痛点开场与卖点证明" {
		t.Fatalf("script plan = %#v", scriptPlan)
	}
	shootPrep, _ := scriptPlan["shootPrep"].(map[string]any)
	if shootPrep["scene"] != "居家客厅" || shootPrep["outfit"] != "休闲家居服" || shootPrep["lighting"] != "自然光补光" ||
		shootPrep["cameraParams"] != "4K 30fps" || shootPrep["audioNote"] != "领夹麦" {
		t.Fatalf("shootPrep DTO = %#v", shootPrep)
	}
	if props, _ := shootPrep["props"].([]any); len(props) != 2 || props[0] != "消毒喷雾" {
		t.Fatalf("shootPrep props = %#v", shootPrep["props"])
	}
	if scriptPlan["summary"] == "" || scriptPlan["oralScript"] == "" {
		t.Fatalf("script summary/oralScript = %#v", scriptPlan)
	}
	if copies, _ := scriptPlan["publishCopies"].([]any); len(copies) != 5 {
		t.Fatalf("publishCopies = %#v", scriptPlan["publishCopies"])
	}
	topics, _ := scriptPlan["topics"].(map[string]any)
	if req, _ := topics["required"].([]any); len(req) != 1 || req[0] != "#母婴好物" {
		t.Fatalf("topics = %#v", scriptPlan["topics"])
	}
	versions, _ := scriptPlan["versions"].([]any)
	if len(versions) != 3 {
		t.Fatalf("script versions = %#v", scriptPlan["versions"])
	}
	version, _ := versions[0].(map[string]any)
	if version["id"] != "v1" || version["name"] != "策略版本1" || version["durationSec"] != float64(13) {
		t.Fatalf("version DTO = %#v", version)
	}
	scriptShots, _ := version["shots"].([]any)
	if len(scriptShots) != 4 {
		t.Fatalf("script shots = %#v", version["shots"])
	}
	scriptShot, _ := scriptShots[0].(map[string]any)
	if scriptShot["shotNo"] != "开场钩子" || scriptShot["timeRange"] != "00:00-00:03" || scriptShot["durationSec"] != float64(3) ||
		scriptShot["camera"] != "近景推镜" || scriptShot["action"] != "手持产品对镜展示" ||
		scriptShot["spokenText"] != "我也是问了院里朋友才买的" || scriptShot["overlayHint"] != "真实分享" ||
		scriptShot["soundEffect"] != "叮" {
		t.Fatalf("script shot DTO = %#v", scriptShot)
	}
	if llm.callCount() != 1 {
		t.Fatalf("plan llm calls = %d", llm.callCount())
	}
	llm.mu.Lock()
	if llm.authHeads[0] != "Bearer "+llmKey || llm.models[0] != "mock-text-model" || !strings.Contains(llm.users[0], "突出消字号认证") {
		t.Fatalf("plan llm request = auth %q model %q user %q", llm.authHeads[0], llm.models[0], llm.users[0])
	}
	llm.mu.Unlock()

	unknownVersion := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/select-version", f.at, f.a.ID, map[string]any{"versionId": "nope"})
	if unknownVersion.Code != http.StatusNotFound || canvasBindErrorReason(t, unknownVersion) != "version_not_found" {
		t.Fatalf("unknown version = %d %s", unknownVersion.Code, unknownVersion.Body)
	}
	selectedRec := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/select-version", f.at, f.a.ID, map[string]any{"versionId": "v1"})
	if selectedRec.Code != http.StatusOK {
		t.Fatalf("select version: %d %s", selectedRec.Code, selectedRec.Body)
	}
	selected := decodeCanvasTaskData(t, selectedRec)
	if selected["selectedVersionId"] != "v1" {
		t.Fatalf("selectedVersionId = %#v", selected["selectedVersionId"])
	}
	storyboard, _ := selected["storyboard"].([]any)
	if len(storyboard) != 4 {
		t.Fatalf("storyboard shots = %#v", selected["storyboard"])
	}
	sections := []string{"hook", "intro", "proof", "cta"}
	for index, rawShot := range storyboard {
		shot, _ := rawShot.(map[string]any)
		if shot["section"] != sections[index] || shot["id"] != fmt.Sprintf("shot-%d", index+1) || shot["order"] != float64(index+1) {
			t.Fatalf("storyboard shot %d = %#v", index, shot)
		}
		if shot["aiSuggestions"] == nil || shot["candidates"] == nil {
			t.Fatalf("storyboard arrays null on shot %d: %#v", index, shot)
		}
	}
	proofShot, _ := storyboard[2].(map[string]any)
	if proofShot["slotType"] != "product_pip" || proofShot["productImageResourceId"] != productImageID {
		t.Fatalf("proof shot product pip = %#v", proofShot)
	}

	hookShot, _ := storyboard[0].(map[string]any)
	hookShotID, _ := hookShot["id"].(string)
	hookShot["label"] = "改后开场"
	hookShot["spokenText"] = "改后口播"
	saveRec := f.request(http.MethodPut, "/api/commerce/projects/"+projectID+"/storyboard", f.at, f.a.ID, map[string]any{"storyboard": storyboard})
	if saveRec.Code != http.StatusOK {
		t.Fatalf("save storyboard: %d %s", saveRec.Code, saveRec.Body)
	}
	savedStory := decodeCanvasTaskData(t, saveRec)
	savedShots, _ := savedStory["storyboard"].([]any)
	savedHook, _ := savedShots[0].(map[string]any)
	if savedHook["label"] != "改后开场" || savedHook["spokenText"] != "改后口播" || savedStory["selectedVersionId"] != "v1" {
		t.Fatalf("saved storyboard = %#v", savedStory)
	}
	missingStory := f.request(http.MethodPut, "/api/commerce/projects/"+projectID+"/storyboard", f.at, f.a.ID, map[string]any{})
	if missingStory.Code != http.StatusBadRequest {
		t.Fatalf("missing storyboard accepted = %d %s", missingStory.Code, missingStory.Body)
	}

	hooksRec := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/suggest-hooks", f.at, f.a.ID, map[string]any{"shotId": hookShotID})
	if hooksRec.Code != http.StatusOK {
		t.Fatalf("suggest hooks: %d %s", hooksRec.Code, hooksRec.Body)
	}
	hooksData := decodeCanvasTaskData(t, hooksRec)
	hooksShots, _ := hooksData["storyboard"].([]any)
	hooksFirst, _ := hooksShots[0].(map[string]any)
	suggestions, _ := hooksFirst["aiSuggestions"].([]any)
	if len(suggestions) != 3 {
		t.Fatalf("hook suggestions = %#v", hooksFirst["aiSuggestions"])
	}
	firstSuggestion, _ := suggestions[0].(map[string]any)
	if firstSuggestion["id"] != "hook-anime" || firstSuggestion["style"] != "anime" || firstSuggestion["styleLabel"] != "动漫风" ||
		firstSuggestion["title"] != "动漫开场" || firstSuggestion["mediaKind"] != "image" || firstSuggestion["durationSec"] != float64(3) ||
		firstSuggestion["prompt"] != "竖屏 9:16 动漫风消毒喷雾开场" || firstSuggestion["reason"] != "吸引年轻宝妈" {
		t.Fatalf("hook suggestion DTO = %#v", firstSuggestion)
	}
	if llm.callCount() != 2 {
		t.Fatalf("hook llm calls = %d", llm.callCount())
	}
	unknownShot := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/suggest-hooks", f.at, f.a.ID, map[string]any{"shotId": "shot-missing"})
	if unknownShot.Code != http.StatusNotFound || canvasBindErrorReason(t, unknownShot) != "shot_not_found" {
		t.Fatalf("unknown hook shot = %d %s", unknownShot.Code, unknownShot.Body)
	}
}
