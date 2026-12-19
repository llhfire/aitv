package creativepreview

import (
	"net/http"
	"strings"
	"testing"
)

func commerceSharePlanFixture() map[string]any {
	return map[string]any{
		"briefDigest": map[string]any{
			"brandName":             "贝可食",
			"productName":           "贝可食消毒喷雾",
			"productLink":           "https://v.douyin.com/NyBSJhXLO-0/",
			"requiredSellingPoints": []string{"经口无毒", "无色无味"},
			"mustShootShots":        []string{"手持产品对镜展示"},
			"complianceRules":       []string{"避免绝对化用语"},
		},
		"strategySummary": "围绕宝妈真实体验做痛点开场与卖点证明",
		"shootPrep": map[string]any{
			"scene":        "居家客厅",
			"outfit":       "休闲家居服",
			"lighting":     "自然光补光",
			"cameraParams": "4K 30fps",
			"audioNote":    "领夹麦",
			"props":        []string{"消毒喷雾"},
		},
		"complianceTips": []string{"避免绝对化用语"},
		"versions": []map[string]any{{
			"id":          "v1",
			"name":        "分享方案 A",
			"angle":       "反差开场",
			"summary":     "测试分享方案",
			"durationSec": 6,
			"oralScript":  "口播第一句\n口播第二句",
			"shots": []map[string]any{
				{
					"shotNo": "01", "timeRange": "00:00-00:03", "durationSec": 3,
					"camera": "特写", "action": "AI 反差开场", "spokenText": "口播第一句",
					"overlayHint": "反差开场", "section": "hook", "slotType": "ai_generated",
					"aiStyle": "live_contrast", "aiPrompt": "竖屏真人妈妈反差开场",
				},
				{
					"shotNo": "02", "timeRange": "00:03-00:06", "durationSec": 3,
					"camera": "中景", "action": "达人实拍展示商品", "spokenText": "口播第二句",
					"overlayHint": "卖点证明", "section": "cta", "slotType": "live_action",
				},
			},
			"videoSlots": []map[string]any{
				{
					"id": "slot-1", "order": 1, "shotNo": "01", "section": "hook",
					"startSec": 0, "durationSec": 3, "slotType": "ai_generated",
					"title": "AI 反差开场", "description": "AI 生成真人妈妈强反差开场画面",
					"spokenText": "口播第一句", "overlayText": "反差开场",
					"mediaKind": "video", "aiStyle": "live_contrast", "aiPrompt": "竖屏真人妈妈反差开场",
				},
				{
					"id": "slot-2", "order": 2, "shotNo": "02", "section": "cta",
					"startSec": 3, "durationSec": 3, "slotType": "live_action",
					"title": "实拍收口", "description": "达人展示商品并引导下单",
					"spokenText": "口播第二句", "overlayText": "卖点证明",
				},
			},
			"aiInsertions": []map[string]any{{
				"id": "ai-1", "slotId": "slot-1", "shotNo": "01",
				"position": "opening_hook", "positionLabel": "开头钩子",
				"style": "live_contrast", "styleLabel": "真人反差对比",
				"title": "AI 反差开场", "reason": "3 秒抓住停留",
				"prompt": "竖屏真人妈妈反差开场", "mediaKind": "video", "durationSec": 3,
			}},
		}},
	}
}

func TestCommerceShareLifecycleAndPublicPage(t *testing.T) {
	env := newCommerceTestEnv(t)
	f := env.f
	env.enableExternalConfigs()

	projectID := commerceProjectID(t, env.createProject(f.at, f.a.ID, "分享测试项目"))
	if rec := env.parseGoods(f.at, f.a.ID, projectID, "https://v.douyin.com/NyBSJhXLO-0/"); rec.Code != http.StatusOK {
		t.Fatalf("parse goods: %d %s", rec.Code, rec.Body)
	}
	updateRec := f.request(http.MethodPut, "/api/commerce/projects/"+projectID, f.at, f.a.ID, map[string]any{
		"scriptPlan":        commerceSharePlanFixture(),
		"selectedVersionId": "v1",
	})
	if updateRec.Code != http.StatusOK {
		t.Fatalf("update script plan: %d %s", updateRec.Code, updateRec.Body)
	}
	updated := decodeCanvasTaskData(t, updateRec)
	if token, _ := updated["shareToken"].(string); token != "" {
		t.Fatalf("new project unexpectedly has share token: %q", token)
	}
	plan, _ := updated["scriptPlan"].(map[string]any)
	versions, _ := plan["versions"].([]any)
	if len(versions) != 1 {
		t.Fatalf("saved versions = %#v", plan["versions"])
	}
	version, _ := versions[0].(map[string]any)
	if version["oralScript"] != "口播第一句\n口播第二句" {
		t.Fatalf("oral script not persisted: %#v", version)
	}
	slots, _ := version["videoSlots"].([]any)
	insertions, _ := version["aiInsertions"].([]any)
	if len(slots) != 2 || len(insertions) != 1 {
		t.Fatalf("slots/insertions not persisted: slots=%#v insertions=%#v", slots, insertions)
	}

	foreignShare := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/share", f.bt, f.b.ID, nil)
	if foreignShare.Code != http.StatusNotFound {
		t.Fatalf("cross-user share create = %d %s", foreignShare.Code, foreignShare.Body)
	}

	shareRec := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/share", f.at, f.a.ID, nil)
	if shareRec.Code != http.StatusOK {
		t.Fatalf("create share: %d %s", shareRec.Code, shareRec.Body)
	}
	shared := decodeCanvasTaskData(t, shareRec)
	token, _ := shared["shareToken"].(string)
	if !validCommerceShareToken(token) {
		t.Fatalf("invalid share token: %q", token)
	}
	again := decodeCanvasTaskData(t, f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/share", f.at, f.a.ID, nil))
	if again["shareToken"] != token {
		t.Fatalf("share token changed on repeat create: %q != %q", again["shareToken"], token)
	}

	publicRec := f.request(http.MethodGet, "/api/commerce/share/"+token, "", "", nil)
	if publicRec.Code != http.StatusOK {
		t.Fatalf("public share api: %d %s", publicRec.Code, publicRec.Body)
	}
	if publicRec.Header().Get("Cache-Control") != "no-store" ||
		publicRec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		publicRec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("public share headers = %#v", publicRec.Header())
	}
	publicData := decodeCanvasTaskData(t, publicRec)
	if publicData["title"] != "分享测试项目" {
		t.Fatalf("public share title = %#v", publicData["title"])
	}
	if _, exists := publicData["id"]; exists {
		t.Fatalf("public share leaked internal project id: %#v", publicData)
	}
	if _, exists := publicData["shareToken"]; exists {
		t.Fatalf("public share leaked share token field: %#v", publicData)
	}
	publicPlan, _ := publicData["scriptPlan"].(map[string]any)
	if publicPlan == nil {
		t.Fatalf("public share missing script plan: %#v", publicData)
	}
	if digest, exists := publicPlan["briefDigest"]; exists {
		t.Fatalf("public share leaked internal brief digest: %#v", digest)
	}
	publicVersions, _ := publicPlan["versions"].([]any)
	if len(publicVersions) != 1 {
		t.Fatalf("public share versions = %#v", publicPlan["versions"])
	}
	publicVersion, _ := publicVersions[0].(map[string]any)
	if publicVersion["oralScript"] != "口播第一句\n口播第二句" {
		t.Fatalf("public share oral script = %#v", publicVersion["oralScript"])
	}
	if publicSlots, _ := publicVersion["videoSlots"].([]any); len(publicSlots) != 2 {
		t.Fatalf("public share slots = %#v", publicVersion["videoSlots"])
	}
	if publicInsertions, _ := publicVersion["aiInsertions"].([]any); len(publicInsertions) != 1 {
		t.Fatalf("public share insertions = %#v", publicVersion["aiInsertions"])
	}
	product, _ := publicData["product"].(map[string]any)
	if product == nil || product["title"] == "" {
		t.Fatalf("public share product missing: %#v", publicData["product"])
	}
	if images, _ := product["images"].([]any); len(images) == 0 {
		t.Fatalf("public share product images missing: %#v", product["images"])
	}
	for _, image := range product["images"].([]any) {
		value, _ := image.(string)
		if strings.HasPrefix(value, "local://") || strings.HasPrefix(value, "resource://") {
			t.Fatalf("public share leaked local image reference: %q", value)
		}
	}

	pageRec := f.request(http.MethodGet, "/s/commerce/"+token, "", "", nil)
	if pageRec.Code != http.StatusOK {
		t.Fatalf("public share page: %d %s", pageRec.Code, pageRec.Body)
	}
	if !strings.HasPrefix(pageRec.Header().Get("Content-Type"), "text/html") ||
		pageRec.Header().Get("X-Frame-Options") != "DENY" ||
		!strings.Contains(pageRec.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatalf("public share page headers = %#v", pageRec.Header())
	}
	if !strings.Contains(pageRec.Body.String(), "/commerce-share.js") ||
		!strings.Contains(pageRec.Body.String(), "/commerce-share.css") {
		t.Fatalf("public share page missing assets: %s", pageRec.Body.String())
	}
	scriptRec := f.request(http.MethodGet, "/commerce-share.js", "", "", nil)
	if scriptRec.Code != http.StatusOK || !strings.Contains(scriptRec.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("public share script = %d %#v", scriptRec.Code, scriptRec.Header())
	}
	badPage := f.request(http.MethodGet, "/s/commerce/short", "", "", nil)
	if badPage.Code != http.StatusNotFound {
		t.Fatalf("invalid share page = %d %s", badPage.Code, badPage.Body)
	}
	badAPI := f.request(http.MethodGet, "/api/commerce/share/short", "", "", nil)
	if badAPI.Code != http.StatusNotFound {
		t.Fatalf("invalid share api = %d %s", badAPI.Code, badAPI.Body)
	}

	revokeRec := f.request(http.MethodDelete, "/api/commerce/projects/"+projectID+"/share", f.at, f.a.ID, nil)
	if revokeRec.Code != http.StatusOK {
		t.Fatalf("revoke share: %d %s", revokeRec.Code, revokeRec.Body)
	}
	if tokenAfter, _ := decodeCanvasTaskData(t, revokeRec)["shareToken"].(string); tokenAfter != "" {
		t.Fatalf("revoke did not clear token: %q", tokenAfter)
	}
	afterRevoke := f.request(http.MethodGet, "/api/commerce/share/"+token, "", "", nil)
	if afterRevoke.Code != http.StatusNotFound {
		t.Fatalf("revoked share still readable: %d %s", afterRevoke.Code, afterRevoke.Body)
	}
	foreignRevoke := f.request(http.MethodDelete, "/api/commerce/projects/"+projectID+"/share", f.bt, f.b.ID, nil)
	if foreignRevoke.Code != http.StatusNotFound {
		t.Fatalf("cross-user share revoke = %d %s", foreignRevoke.Code, foreignRevoke.Body)
	}
}
