package creativepreview

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"infinite-canvas/backend/internal/database"
)

type commerceRoundTripFunc func(*http.Request) (*http.Response, error)

func (f commerceRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type commerceTestEnv struct {
	t             *testing.T
	f             *canvasTaskFixture
	images        map[string][]byte
	tikhubCalls   atomic.Int32
	justoneCalls  atomic.Int32
	imageCalls    atomic.Int32
	feishuCalls   atomic.Int32
	tikhubFailure atomic.Bool
	justoneError  atomic.Int64
}

func commerceTestPNG(t *testing.T, red, green, blue byte) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetRGBA(x, y, color.RGBA{R: red, G: green, B: blue, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func newCommerceTestEnv(t *testing.T) *commerceTestEnv {
	t.Helper()
	f := newCanvasTaskFixture(t)
	if err := database.ConfigurePool(f.store.DB()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TIKHUB_TOKEN", "")
	t.Setenv("JUSTONE_TOKEN", "")
	t.Setenv("CREATIVE_ASR_ENDPOINT", "")
	t.Setenv("CREATIVE_ASR_API_KEY", "")
	t.Setenv("CREATIVE_ASR_MODEL", "")
	env := &commerceTestEnv{t: t, f: f, images: map[string][]byte{}}
	for index := 1; index <= 8; index++ {
		env.images[fmt.Sprintf("/goods/image-%d.png", index)] = commerceTestPNG(t, byte(40*index), byte(20*index), byte(10*index))
	}
	f.server.commerceHTTPClient = &http.Client{Transport: commerceRoundTripFunc(env.roundTrip)}
	return env
}

func (e *commerceTestEnv) roundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	e.serveMock(rec, req.Clone(req.Context()))
	return rec.Result(), nil
}

func commerceTestImageURL(index int) string {
	return fmt.Sprintf("https://img.mock.test/goods/image-%d.png", index)
}

func commerceTikHubPayload() map[string]any {
	images := make([]map[string]any, 0, 4)
	for index := 1; index <= 4; index++ {
		images = append(images, map[string]any{"url_list": []string{commerceTestImageURL(index)}})
	}
	anchorContent, _ := json.Marshal(map[string]any{
		"anchor_suffix":        "已售10w+",
		"product_promise_info": map[string]any{"ProductPromiseDesc": "明天发货"},
	})
	extra := []map[string]any{{
		"product_id":    json.RawMessage("3672003964410397034"),
		"promotion_id":  "3681004145537622341",
		"shop_id":       json.RawMessage("14345818"),
		"title":         "【消毒喷雾】贝可食消字号一喷消毒杀菌无需擦拭快速祛味净化无酒精",
		"elastic_title": "贝可食消消喷雾",
		"sales":         json.RawMessage("260994"),
		"comment_count": json.RawMessage("20955"),
		"category": map[string]any{
			"FirstCName": "母婴用品", "SecondCName": "婴童洗护", "ThirdCName": "免洗消毒喷雾/凝胶",
		},
		"elastic_images": images,
		"anchor_content": string(anchorContent),
	}}
	extraBytes, _ := json.Marshal(extra)
	return map[string]any{
		"code": 200,
		"data": map[string]any{"aweme_detail": map[string]any{
			"aweme_id": json.RawMessage("7578707034951194850"),
			"desc":     "我也是问了院里朋友才买的！经口无毒 无色无味 家里有小孩宝宝直接喷",
			"author":   map[string]any{"nickname": "安仔妈妈的日常"},
			"anchor_info": map[string]any{
				"title_tag": "购物", "type": 3, "extra": string(extraBytes),
			},
		}},
	}
}

func commerceJustOnePayload() map[string]any {
	return map[string]any{
		"code": 0,
		"data": map[string]any{
			"id":            json.RawMessage("3672003964410397034"),
			"name":          "【消毒喷雾】贝可食消字号一喷消毒杀菌无需擦拭快速祛味净化无酒精",
			"mainImg":       commerceTestImageURL(5),
			"salePrice":     5900,
			"originalPrice": 6900,
			"sellNum":       261024,
			"shopId":        json.RawMessage("14345818"),
			"category":      "母婴用品",
			"skus": []map[string]any{{
				"id":        json.RawMessage("3399400430700546"),
				"price":     5900,
				"dealPrice": 5900,
				"salePropertyValues": []map[string]any{{
					"value": map[string]any{"ValueName": "消毒喷雾300ml"},
				}},
			}},
			"promotion_h5": map[string]any{
				"shop_info": map[string]any{
					"basic_info": map[string]any{
						"shop_name": "贝可食婴童用品旗舰店", "grade_info": map[string]any{"score": 4.9},
					},
				},
				"head_figure_data": map[string]any{
					"media_list": []map[string]any{{"content_list": []map[string]any{
						{"url": commerceTestImageURL(6)},
						{"url_list": []string{commerceTestImageURL(7)}},
						{"url": commerceTestImageURL(8)},
						{"url": commerceTestImageURL(1)},
						{"url": commerceTestImageURL(2)},
						{"url": commerceTestImageURL(3)},
					}}},
				},
				"comment_data": map[string]any{
					"good_comment": map[string]any{
						"title_bar": map[string]any{"sum": 20956},
						"tag_list":  []map[string]any{{"name": "回头客"}, {"text": "好用"}},
					},
				},
				"product_support_info_data": map[string]any{
					"safety_content": map[string]any{"content_list": []map[string]any{{"coms": []map[string]any{{"text": "运费险"}}}}},
					"logistics_content": map[string]any{"content_list": []map[string]any{
						{"coms": []map[string]any{{"text": "最快2小时发货"}}},
						{"coms": []map[string]any{{"text": "包邮"}}},
					}},
				},
			},
			"detail_info": map[string]any{
				"detail_imgs": []map[string]any{{"url_list": []string{commerceTestImageURL(8)}}},
				"product_format": []map[string]any{{"format": []map[string]any{
					{"name": "品牌", "message": []map[string]any{{"desc": "贝可食"}}},
				}}},
			},
		},
	}
}

func (e *commerceTestEnv) serveMock(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/NyBSJhXLO-0/", "/OtherVideo/":
		http.Redirect(w, r, "https://www.douyin.com/video/7578707034951194850", http.StatusFound)
	case "/ShopProduct/":
		http.Redirect(w, r, "https://haohuo.jinritemai.com/views/product/item2?id=3672003964410397034", http.StatusFound)
	case "/MissingProduct/":
		http.Redirect(w, r, "https://haohuo.jinritemai.com/views/product/item2", http.StatusFound)
	case "/api/v1/douyin/app/v3/fetch_one_video_by_share_url":
		e.tikhubCalls.Add(1)
		if r.Header.Get("Authorization") != "Bearer tikhub-secret-token" {
			http.Error(w, "bad auth", http.StatusUnauthorized)
			return
		}
		if e.tikhubFailure.Load() {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":500,"message":"upstream failed https://api.tikhub.io?token=SECRET-LEAK"}`))
			return
		}
		writeCommerceMockJSON(w, commerceTikHubPayload())
	case "/api/douyin-ec/get-item-sku-info/v2":
		e.justoneCalls.Add(1)
		if r.URL.Query().Get("token") != "justone-secret-token" {
			http.Error(w, "bad token", http.StatusUnauthorized)
			return
		}
		if code := e.justoneError.Load(); code != 0 {
			writeCommerceMockJSON(w, map[string]any{"code": code, "message": "upstream failure SECRET-LEAK"})
			return
		}
		writeCommerceMockJSON(w, commerceJustOnePayload())
	case "/docx/PublicDoc":
		e.feishuCalls.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!DOCTYPE html><html><head><title>旧标题</title><meta property="og:title" content="消毒喷雾公开创作简报"></head><body><style>.x{color:red}</style><script>var secretUi="should-not-appear";</script><div><h1>一、产品简介</h1><p>贝可食消毒喷雾，主打经口无毒无色无味。</p><p>适合有小孩的家庭日常喷一喷。</p></div></body></html>`))
	case "/docx/PrivateDoc":
		e.feishuCalls.Add(1)
		http.Error(w, "forbidden", http.StatusForbidden)
	case "/docx/LoginDoc":
		e.feishuCalls.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><title>登录 - 飞书</title></head><body>请登录</body></html>`))
	default:
		if data, ok := e.images[r.URL.Path]; ok {
			e.imageCalls.Add(1)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(data)
			return
		}
		http.NotFound(w, r)
	}
}

func writeCommerceMockJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func (e *commerceTestEnv) enableExternalConfigs() {
	e.t.Helper()
	if err := e.f.store.SaveExternalConfig(e.f.ctx, e.f.a.ID, e.f.server.modelKeyDir, "tikhub", "", "tikhub-secret-token"); err != nil {
		e.t.Fatal(err)
	}
	if err := e.f.store.SaveExternalConfig(e.f.ctx, e.f.a.ID, e.f.server.modelKeyDir, "justone", "", "justone-secret-token"); err != nil {
		e.t.Fatal(err)
	}
}

func (e *commerceTestEnv) createProject(token, workspace, title string) map[string]any {
	e.t.Helper()
	body := map[string]any{}
	if title != "" {
		body["title"] = title
	}
	rec := e.f.request(http.MethodPost, "/api/commerce/projects", token, workspace, body)
	if rec.Code != http.StatusOK {
		e.t.Fatalf("create project: %d %s", rec.Code, rec.Body)
	}
	return decodeCanvasTaskData(e.t, rec)
}

func (e *commerceTestEnv) parseGoods(token, workspace, projectID, shareText string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/parse-goods", token, workspace, map[string]any{"shareText": shareText})
}

func commerceProjectID(t *testing.T, data map[string]any) string {
	t.Helper()
	id, _ := data["id"].(string)
	if id == "" {
		t.Fatalf("missing project id: %#v", data)
	}
	return id
}

func TestCommerceCapabilitiesSecurityAndProjectLifecycle(t *testing.T) {
	env := newCommerceTestEnv(t)
	f := env.f

	unauth := f.request(http.MethodGet, "/api/commerce/capabilities", "", "", nil)
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated capabilities = %d %s", unauth.Code, unauth.Body)
	}
	caps := f.request(http.MethodGet, "/api/commerce/capabilities", f.at, f.a.ID, nil)
	if caps.Code != http.StatusOK {
		t.Fatalf("capabilities: %d %s", caps.Code, caps.Body)
	}
	if caps.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" ||
		caps.Header().Get("X-Content-Type-Options") != "nosniff" ||
		caps.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("security headers missing: %#v", caps.Header())
	}
	capData := decodeCanvasTaskData(t, caps)
	for _, key := range []string{"tikhubConfigured", "justoneConfigured", "asrConfigured", "asrModel", "ffmpeg", "visionConfigured", "videoModelConfigured", "imageModelConfigured"} {
		if _, ok := capData[key]; !ok {
			t.Fatalf("capabilities missing %s: %#v", key, capData)
		}
	}
	if capData["tikhubConfigured"] != false || capData["justoneConfigured"] != false || capData["asrConfigured"] != false {
		t.Fatalf("external/asr unexpectedly configured: %#v", capData)
	}
	env.enableExternalConfigs()
	caps = f.request(http.MethodGet, "/api/commerce/capabilities", f.at, f.a.ID, nil)
	capData = decodeCanvasTaskData(t, caps)
	if capData["tikhubConfigured"] != true || capData["justoneConfigured"] != true {
		t.Fatalf("external configured flags missing: %#v", capData)
	}
	if strings.Contains(caps.Body.String(), "secret-token") {
		t.Fatalf("capabilities leaked token: %s", caps.Body)
	}

	noOrigin := canvasBindRequestWithoutOrigin(f, http.MethodPost, "/api/commerce/projects", f.at, f.a.ID, map[string]any{"title": "x"})
	if noOrigin.Code != http.StatusForbidden || canvasBindErrorReason(t, noOrigin) != "origin_forbidden" {
		t.Fatalf("missing origin = %d %s", noOrigin.Code, noOrigin.Body)
	}
	created := env.createProject(f.at, f.a.ID, "")
	projectID := commerceProjectID(t, created)
	if created["title"] != commerceDefaultProjectTitle || created["status"] != "draft" {
		t.Fatalf("default project = %#v", created)
	}
	rawJSON, _ := json.Marshal(created)
	for _, key := range []string{"storyboard", "rawVideoIds", "outputs"} {
		if !strings.Contains(string(rawJSON), `"`+key+`":[]`) {
			t.Fatalf("%s not serialized as []: %s", key, rawJSON)
		}
	}
	for _, key := range []string{"goods", "profile", "scriptPlan", "edl"} {
		if !strings.Contains(string(rawJSON), `"`+key+`":null`) {
			t.Fatalf("%s not serialized as null: %s", key, rawJSON)
		}
	}
	for _, key := range []string{"id", "title", "status", "shareText", "productId", "feishuUrl", "briefText", "selectedVersionId", "createdAt", "updatedAt"} {
		if _, ok := created[key]; !ok {
			t.Fatalf("project DTO missing %s: %#v", key, created)
		}
	}
	if _, err := time.Parse(time.RFC3339Nano, fmt.Sprint(created["createdAt"])); err != nil {
		t.Fatalf("createdAt not ISO time: %v %#v", err, created["createdAt"])
	}

	updateRec := f.request(http.MethodPut, "/api/commerce/projects/"+projectID, f.at, f.a.ID, map[string]any{
		"title":     "改后项目",
		"shareText": "https://v.douyin.com/NyBSJhXLO-0/",
		"productId": "3672003964410397034",
		"feishuUrl": "https://demo.feishu.cn/docx/PublicDoc",
		"briefText": "简报正文",
		"profile": map[string]any{
			"productName": "商品A", "targetAudience": "宝妈\n家庭用户",
			"coreSellingPoints": []string{"经口无毒", "无色无味"},
			"promoMechanism":    "限时机制\n赠品机制",
			"creatorPersona":    "真实宝妈", "avoidWords": []string{"最", "第一"},
		},
		"storyboard": []map[string]any{{
			"id": "shot-1", "order": 1, "section": "hook", "label": "开场", "durationSec": 3,
			"cameraNote": "近景", "actionNote": "展示商品", "spokenText": "口播", "overlayText": "花字",
			"soundEffect": "叮", "slotType": "live_action", "aiSuggestions": []any{}, "candidates": []any{},
			"selectedAssetId": "", "productImageResourceId": "",
		}},
		"rawVideoIds": []string{"raw-video-1"},
	})
	if updateRec.Code != http.StatusOK {
		t.Fatalf("update project: %d %s", updateRec.Code, updateRec.Body)
	}
	updated := decodeCanvasTaskData(t, updateRec)
	if updated["title"] != "改后项目" || updated["shareText"] != "https://v.douyin.com/NyBSJhXLO-0/" || updated["productId"] != "3672003964410397034" || updated["briefText"] != "简报正文" {
		t.Fatalf("updated base fields = %#v", updated)
	}
	profile, _ := updated["profile"].(map[string]any)
	if profile["productName"] != "商品A" || profile["targetAudience"] != "宝妈\n家庭用户" || profile["promoMechanism"] != "限时机制\n赠品机制" || profile["creatorPersona"] != "真实宝妈" {
		t.Fatalf("profile DTO = %#v", profile)
	}
	if points, _ := profile["coreSellingPoints"].([]any); len(points) != 2 || points[0] != "经口无毒" {
		t.Fatalf("profile coreSellingPoints = %#v", profile["coreSellingPoints"])
	}
	if avoid, _ := profile["avoidWords"].([]any); len(avoid) != 2 || avoid[0] != "最" {
		t.Fatalf("profile avoidWords = %#v", profile["avoidWords"])
	}
	storyboard, _ := updated["storyboard"].([]any)
	if len(storyboard) != 1 {
		t.Fatalf("storyboard = %#v", updated["storyboard"])
	}
	firstShot, _ := storyboard[0].(map[string]any)
	if firstShot["label"] != "开场" || firstShot["spokenText"] != "口播" || firstShot["slotType"] != "live_action" {
		t.Fatalf("storyboard shot mapping = %#v", firstShot)
	}
	if subs, ok := firstShot["aiSuggestions"].([]any); !ok || len(subs) != 0 {
		t.Fatalf("aiSuggestions not []: %#v", firstShot["aiSuggestions"])
	}
	if raw, _ := updated["rawVideoIds"].([]any); len(raw) != 1 || raw[0] != "raw-video-1" {
		t.Fatalf("rawVideoIds = %#v", updated["rawVideoIds"])
	}

	partial := f.request(http.MethodPut, "/api/commerce/projects/"+projectID, f.at, f.a.ID, map[string]any{"title": "局部标题"})
	if partial.Code != http.StatusOK {
		t.Fatalf("partial update: %d %s", partial.Code, partial.Body)
	}
	partialData := decodeCanvasTaskData(t, partial)
	if partialData["title"] != "局部标题" || partialData["briefText"] != "简报正文" || partialData["profile"] == nil || partialData["storyboard"] == nil {
		t.Fatalf("partial update lost fields: %#v", partialData)
	}
	badTitle := f.request(http.MethodPut, "/api/commerce/projects/"+projectID, f.at, f.a.ID, map[string]any{"title": "   "})
	if badTitle.Code != http.StatusBadRequest || canvasBindErrorReason(t, badTitle) != "invalid_params" {
		t.Fatalf("empty title accepted = %d %s", badTitle.Code, badTitle.Body)
	}

	list := f.request(http.MethodGet, "/api/commerce/projects", f.at, f.a.ID, nil)
	if list.Code != http.StatusOK {
		t.Fatalf("list projects: %d %s", list.Code, list.Body)
	}
	listData := decodeCanvasTaskData(t, list)
	projects, _ := listData["projects"].([]any)
	if len(projects) != 1 {
		t.Fatalf("project list = %#v", listData)
	}
	summary, _ := projects[0].(map[string]any)
	if summary["id"] != projectID || summary["title"] != "局部标题" || summary["status"] != "draft" ||
		summary["productTitle"] != "" || summary["coverResourceId"] != "" || summary["outputCount"] != float64(0) {
		t.Fatalf("project summary mapping = %#v", summary)
	}

	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		var body any
		if method == http.MethodPut {
			body = map[string]any{"title": "越权"}
		}
		foreign := f.request(method, "/api/commerce/projects/"+projectID, f.bt, f.b.ID, body)
		if foreign.Code != http.StatusNotFound || canvasBindErrorReason(t, foreign) != "not_found" {
			t.Fatalf("cross-user %s = %d %s", method, foreign.Code, foreign.Body)
		}
	}
	foreignList := decodeCanvasTaskData(t, f.request(http.MethodGet, "/api/commerce/projects", f.bt, f.b.ID, nil))
	if foreignProjects, _ := foreignList["projects"].([]any); len(foreignProjects) != 0 {
		t.Fatalf("cross-user list leaked projects: %#v", foreignList)
	}
	stillThere := f.request(http.MethodGet, "/api/commerce/projects/"+projectID, f.at, f.a.ID, nil)
	if stillThere.Code != http.StatusOK {
		t.Fatalf("project removed by foreign user: %d", stillThere.Code)
	}
	deleted := f.request(http.MethodDelete, "/api/commerce/projects/"+projectID, f.at, f.a.ID, nil)
	if deleted.Code != http.StatusOK {
		t.Fatalf("delete project: %d %s", deleted.Code, deleted.Body)
	}
	if deleteData := decodeCanvasTaskData(t, deleted); deleteData["deleted"] != true {
		t.Fatalf("delete payload = %#v", deleteData)
	}
	gone := f.request(http.MethodGet, "/api/commerce/projects/"+projectID, f.at, f.a.ID, nil)
	if gone.Code != http.StatusNotFound {
		t.Fatalf("deleted project still readable: %d", gone.Code)
	}
	unknown := f.request(http.MethodPatch, "/api/commerce/projects/"+projectID, f.at, f.a.ID, map[string]any{})
	if unknown.Code != http.StatusMethodNotAllowed {
		t.Fatalf("unknown method = %d %s", unknown.Code, unknown.Body)
	}
}

func TestCommerceGoodsProviderRequirements(t *testing.T) {
	env := newCommerceTestEnv(t)
	f := env.f
	t.Setenv("JUSTONE_TOKEN", "justone-secret-token")
	id := commerceProjectID(t, env.createProject(f.at, f.a.ID, ""))
	parse := func(input string) *httptest.ResponseRecorder {
		return env.parseGoods(f.at, f.a.ID, id, input)
	}
	requireProduct := func(input string) {
		t.Helper()
		rec := parse(input)
		if rec.Code != http.StatusOK || decodeCanvasTaskData(t, rec)["productId"] != "3672003964410397034" {
			t.Fatalf("product lookup failed for %s: %d %s", input, rec.Code, rec.Body)
		}
	}
	requireProduct("复制商品链接 v.douyin.com/ShopProduct/")
	requireProduct("3672003964410397034")

	video := parse("https://v.douyin.com/OtherVideo/")
	if video.Code != http.StatusServiceUnavailable || canvasBindErrorReason(t, video) != "external_config_missing" ||
		!strings.Contains(video.Body.String(), "TikHub") || strings.Contains(video.Body.String(), "JustOneAPI") {
		t.Fatalf("missing video config = %d %s", video.Code, video.Body)
	}
	if err := f.store.SaveExternalConfig(f.ctx, f.a.ID, f.server.modelKeyDir, "tikhub", "", "tikhub-secret-token"); err != nil {
		t.Fatal(err)
	}
	unresolved := parse("https://v.douyin.com/MissingProduct/")
	if unresolved.Code != http.StatusBadRequest || canvasBindErrorReason(t, unresolved) != "goods_resolve_failed" {
		t.Fatalf("unresolved product = %d %s", unresolved.Code, unresolved.Body)
	}

	// A missing settings key breaks encrypted video credentials, but the
	// independently configured product detail provider must still work.
	f.server.modelKeyDir = t.TempDir()
	requireProduct("https://www.douyin.com/product/3672003964410397034")
	broken := parse("https://www.douyin.com/video/7578707034951194850")
	if broken.Code != http.StatusInternalServerError || canvasBindErrorReason(t, broken) != "external_config_unavailable" ||
		strings.Contains(broken.Body.String(), f.server.modelKeyDir) || strings.Contains(broken.Body.String(), "secret-token") {
		t.Fatalf("broken video config = %d %s", broken.Code, broken.Body)
	}
	if env.tikhubCalls.Load() != 0 || env.justoneCalls.Load() != 3 {
		t.Fatalf("unexpected requests: tikhub %d justone %d", env.tikhubCalls.Load(), env.justoneCalls.Load())
	}
}

func TestCommerceParseGoodsCacheImagesAndRedaction(t *testing.T) {
	env := newCommerceTestEnv(t)
	f := env.f
	projectID := commerceProjectID(t, env.createProject(f.at, f.a.ID, ""))

	missing := env.parseGoods(f.at, f.a.ID, projectID, "https://v.douyin.com/NyBSJhXLO-0/")
	if missing.Code != http.StatusServiceUnavailable || canvasBindErrorReason(t, missing) != "external_config_missing" {
		t.Fatalf("unconfigured goods parse = %d %s", missing.Code, missing.Body)
	}
	if !strings.Contains(missing.Body.String(), "/admin/models") || !strings.Contains(missing.Body.String(), "JustOneAPI") || strings.Contains(missing.Body.String(), "TikHub") {
		t.Fatalf("missing config message lacks admin hint: %s", missing.Body)
	}
	env.enableExternalConfigs()
	invalid := env.parseGoods(f.at, f.a.ID, projectID, "不是抖音链接")
	if invalid.Code != http.StatusBadRequest || canvasBindErrorReason(t, invalid) != "invalid_share_text" {
		t.Fatalf("invalid share input = %d %s", invalid.Code, invalid.Body)
	}
	parsedRec := env.parseGoods(f.at, f.a.ID, projectID, "https://v.douyin.com/NyBSJhXLO-0/")
	if parsedRec.Code != http.StatusOK {
		t.Fatalf("parse goods: %d %s", parsedRec.Code, parsedRec.Body)
	}
	parsed := decodeCanvasTaskData(t, parsedRec)
	goods, _ := parsed["goods"].(map[string]any)
	if goods == nil {
		t.Fatalf("goods missing: %#v", parsed)
	}
	if goods["productId"] != "3672003964410397034" || goods["title"] != "【消毒喷雾】贝可食消字号一喷消毒杀菌无需擦拭快速祛味净化无酒精" ||
		goods["price"] != float64(59) || goods["originalPrice"] != float64(69) ||
		goods["shopName"] != "贝可食婴童用品旗舰店" || goods["shopScore"] != float64(4.9) ||
		goods["category"] != "母婴用品" || goods["anchorSuffix"] != "已售10w+" {
		t.Fatalf("goods DTO mapping = %#v", goods)
	}
	if _, ok := goods["skus"].([]any); !ok {
		t.Fatalf("goods skus not array: %#v", goods["skus"])
	}
	if attrs, ok := goods["attributes"].(map[string]any); !ok || attrs == nil {
		t.Fatalf("goods attributes not object: %#v", goods["attributes"])
	}
	imported, _ := goods["importedImageResourceIds"].([]any)
	if len(imported) != 5 {
		t.Fatalf("expected 5 imported goods images, got %d: %#v", len(imported), imported)
	}
	seenIDs := map[string]bool{}
	for _, rawID := range imported {
		id, _ := rawID.(string)
		if id == "" || seenIDs[id] {
			t.Fatalf("invalid imported image id: %#v", imported)
		}
		seenIDs[id] = true
		res, err := f.tos.LookupResource(f.ctx, f.a.ID, id)
		if err != nil || res == nil || res.Kind != "image" || res.MimeType != "image/png" || res.Size <= 0 {
			t.Fatalf("imported image %s not stored for owner: %v %#v", id, err, res)
		}
	}
	if parsed["title"] != goods["title"] || parsed["productId"] != goods["productId"] || parsed["shareText"] != "https://v.douyin.com/NyBSJhXLO-0/" {
		t.Fatalf("project not updated from goods: %#v", parsed)
	}
	if env.tikhubCalls.Load() != 1 || env.justoneCalls.Load() != 1 {
		t.Fatalf("external calls = tikhub %d justone %d", env.tikhubCalls.Load(), env.justoneCalls.Load())
	}
	for _, secret := range []string{"tikhub-secret-token", "justone-secret-token", "api.tikhub.io", "api.justoneapi.com"} {
		if strings.Contains(parsedRec.Body.String(), secret) {
			t.Fatalf("parse response leaked %q: %s", secret, parsedRec.Body)
		}
	}
	imageCallsAfterFirst := env.imageCalls.Load()

	againRec := env.parseGoods(f.at, f.a.ID, projectID, "https://v.douyin.com/NyBSJhXLO-0/")
	if againRec.Code != http.StatusOK {
		t.Fatalf("cached parse goods: %d %s", againRec.Code, againRec.Body)
	}
	againGoods, _ := decodeCanvasTaskData(t, againRec)["goods"].(map[string]any)
	if env.tikhubCalls.Load() != 1 || env.justoneCalls.Load() != 1 {
		t.Fatalf("cache miss called upstream: tikhub %d justone %d", env.tikhubCalls.Load(), env.justoneCalls.Load())
	}
	if againImported, _ := againGoods["importedImageResourceIds"].([]any); len(againImported) != 5 || againImported[0] != imported[0] {
		t.Fatalf("cached project parse lost imported images: %#v", againImported)
	}
	if env.imageCalls.Load() != imageCallsAfterFirst {
		t.Fatalf("same-project cache re-downloaded images: %d -> %d", imageCallsAfterFirst, env.imageCalls.Load())
	}

	otherProject := env.createProject(f.bt, f.b.ID, "另一个账号")
	otherID := commerceProjectID(t, otherProject)
	otherRec := env.parseGoods(f.bt, f.b.ID, otherID, "https://v.douyin.com/NyBSJhXLO-0/")
	if otherRec.Code != http.StatusOK {
		t.Fatalf("other tenant parse goods: %d %s", otherRec.Code, otherRec.Body)
	}
	otherGoods, _ := decodeCanvasTaskData(t, otherRec)["goods"].(map[string]any)
	otherImported, _ := otherGoods["importedImageResourceIds"].([]any)
	if len(otherImported) != 5 || otherImported[0] == imported[0] {
		t.Fatalf("cross-tenant imported images reused: %#v", otherImported)
	}
	if env.tikhubCalls.Load() != 1 || env.justoneCalls.Load() != 1 {
		t.Fatalf("cache miss for other tenant: tikhub %d justone %d", env.tikhubCalls.Load(), env.justoneCalls.Load())
	}
	for _, rawID := range otherImported {
		id, _ := rawID.(string)
		if res, err := f.tos.LookupResource(f.ctx, f.b.ID, id); err != nil || res == nil || res.Kind != "image" {
			t.Fatalf("other tenant image %s not owned by B: %v %#v", id, err, res)
		}
		if res, err := f.tos.LookupResource(f.ctx, f.a.ID, id); err == nil && res != nil {
			t.Fatalf("other tenant image %s readable by A", id)
		}
	}

	env.tikhubFailure.Store(true)
	upstreamErr := env.parseGoods(f.at, f.a.ID, projectID, "https://v.douyin.com/OtherVideo/")
	if upstreamErr.Code != http.StatusBadGateway || canvasBindErrorReason(t, upstreamErr) != "goods_fetch_failed" {
		t.Fatalf("upstream failure = %d %s", upstreamErr.Code, upstreamErr.Body)
	}
	if strings.Contains(upstreamErr.Body.String(), "SECRET-LEAK") || strings.Contains(upstreamErr.Body.String(), "api.tikhub.io") {
		t.Fatalf("upstream error leaked internal URL/token: %s", upstreamErr.Body)
	}
	foreignParse := env.parseGoods(f.bt, f.b.ID, projectID, "https://v.douyin.com/OtherVideo/")
	if foreignParse.Code != http.StatusNotFound {
		t.Fatalf("cross-user parse goods = %d %s", foreignParse.Code, foreignParse.Body)
	}

	env.tikhubFailure.Store(false)
	env.justoneError.Store(601)
	quotaErr := env.parseGoods(f.at, f.a.ID, projectID, "https://v.douyin.com/NyBSJhXLO-0/?quota=1")
	if quotaErr.Code != http.StatusServiceUnavailable || canvasBindErrorReason(t, quotaErr) != "goods_quota_exhausted" {
		t.Fatalf("justone quota error = %d %s", quotaErr.Code, quotaErr.Body)
	}
	if strings.Contains(quotaErr.Body.String(), "SECRET-LEAK") {
		t.Fatalf("quota error leaked upstream message: %s", quotaErr.Body)
	}
	env.justoneError.Store(0)
}

func TestCommerceFeishuImport(t *testing.T) {
	env := newCommerceTestEnv(t)
	f := env.f
	projectID := commerceProjectID(t, env.createProject(f.at, f.a.ID, "飞书项目"))

	foreign := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/fetch-feishu", f.bt, f.b.ID, map[string]any{"url": "https://demo.feishu.cn/docx/PublicDoc"})
	if foreign.Code != http.StatusNotFound {
		t.Fatalf("foreign fetch feishu = %d %s", foreign.Code, foreign.Body)
	}
	if env.feishuCalls.Load() != 0 {
		t.Fatalf("foreign request reached feishu: %d", env.feishuCalls.Load())
	}
	rec := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/fetch-feishu", f.at, f.a.ID, map[string]any{"url": "https://demo.feishu.cn/docx/PublicDoc"})
	if rec.Code != http.StatusOK {
		t.Fatalf("fetch feishu: %d %s", rec.Code, rec.Body)
	}
	data := decodeCanvasTaskData(t, rec)
	brief, _ := data["briefText"].(string)
	if data["feishuUrl"] != "https://demo.feishu.cn/docx/PublicDoc" || !strings.Contains(brief, "消毒喷雾公开创作简报") ||
		!strings.Contains(brief, "经口无毒无色无味") || !strings.Contains(brief, "小孩的家庭") {
		t.Fatalf("feishu import result = %#v", data)
	}
	if strings.Contains(brief, "should-not-appear") || strings.Contains(brief, ".x{") {
		t.Fatalf("feishu import leaked script/style: %q", brief)
	}
	authRec := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/fetch-feishu", f.at, f.a.ID, map[string]any{"url": "https://demo.feishu.cn/docx/PrivateDoc"})
	if authRec.Code != http.StatusUnprocessableEntity || canvasBindErrorReason(t, authRec) != "feishu_auth_required" {
		t.Fatalf("feishu auth wall = %d %s", authRec.Code, authRec.Body)
	}
	if !strings.Contains(authRec.Body.String(), "该飞书文档需要登录权限，请在飞书开启「互联网获得链接的人可阅读」或直接粘贴正文/导入 Markdown") {
		t.Fatalf("feishu auth message = %s", authRec.Body)
	}
	loginRec := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/fetch-feishu", f.at, f.a.ID, map[string]any{"url": "https://demo.feishu.cn/docx/LoginDoc"})
	if loginRec.Code != http.StatusUnprocessableEntity || canvasBindErrorReason(t, loginRec) != "feishu_auth_required" {
		t.Fatalf("feishu login wall = %d %s", loginRec.Code, loginRec.Body)
	}
	badURL := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/fetch-feishu", f.at, f.a.ID, map[string]any{"url": "http://evil.example.test/doc"})
	if badURL.Code != http.StatusBadRequest || canvasBindErrorReason(t, badURL) != "invalid_feishu_url" {
		t.Fatalf("invalid feishu url = %d %s", badURL.Code, badURL.Body)
	}
	empty := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/fetch-feishu", f.at, f.a.ID, map[string]any{"url": "  "})
	if empty.Code != http.StatusBadRequest {
		t.Fatalf("empty feishu url = %d %s", empty.Code, empty.Body)
	}
}
