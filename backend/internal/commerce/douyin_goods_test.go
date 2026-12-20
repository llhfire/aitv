package commerce

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type douyinTestServer struct {
	server       *httptest.Server
	mux          *http.ServeMux
	tikhubCalls  atomic.Int32
	justoneCalls atomic.Int32
	shareURL     atomic.Value
	itemID       atomic.Value
}

func newDouyinTestServer(t *testing.T, tikhubPayload, justonePayload func() map[string]any) *douyinTestServer {
	t.Helper()
	fixture := &douyinTestServer{}
	mux := http.NewServeMux()
	fixture.mux = mux
	mux.HandleFunc("/NyBSJhXLO-0/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://www.iesdouyin.com/share/video/7578707034951194850/", http.StatusFound)
	})
	mux.HandleFunc("/api/v1/douyin/app/v3/fetch_one_video_by_share_url", func(w http.ResponseWriter, r *http.Request) {
		fixture.tikhubCalls.Add(1)
		fixture.shareURL.Store(r.URL.Query().Get("share_url"))
		if got := r.Header.Get("Authorization"); got != "Bearer tikhub-token-fixture" {
			http.Error(w, "bad auth", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(tikhubPayload())
	})
	mux.HandleFunc("/api/douyin-ec/get-item-sku-info/v2", func(w http.ResponseWriter, r *http.Request) {
		fixture.justoneCalls.Add(1)
		fixture.itemID.Store(r.URL.Query().Get("itemId"))
		if got := r.URL.Query().Get("token"); got != "justone-token-fixture" {
			http.Error(w, "bad token", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(justonePayload())
	})
	fixture.server = httptest.NewServer(mux)
	t.Cleanup(fixture.server.Close)
	return fixture
}

func sampleAnchorExtra() map[string]any {
	anchorContent := map[string]any{
		"anchor_suffix": "已售20w+",
		"product_promise_info": map[string]any{
			"ProductPromiseDesc": "明天发货",
		},
		"promise_stats_info": `{"params":{"sku_cnt":5}}`,
	}
	anchorContentBytes, _ := json.Marshal(anchorContent)
	extra := []map[string]any{{
		"product_id":    json.RawMessage("3672003964410397034"),
		"promotion_id":  "3681004145537622341",
		"shop_id":       json.RawMessage("14345818"),
		"title":         "【消毒喷雾】贝可食消字号一喷消毒杀菌无需擦拭快速祛味净化无酒精",
		"elastic_title": "贝可食消消喷雾",
		"sales":         json.RawMessage("260994"),
		"comment_count": json.RawMessage("20955"),
		"tags":          []string{"明天发货", "评价2.1w"},
		"category": map[string]any{
			"FirstCName":  "母婴用品",
			"SecondCName": "婴童洗护",
			"ThirdCName":  "免洗消毒喷雾/凝胶",
		},
		"elastic_images": []map[string]any{{"url_list": []string{"https://img.example.test/main.jpg"}}},
		"anchor_content": string(anchorContentBytes),
	}}
	extraBytes, _ := json.Marshal(extra)
	return map[string]any{
		"aweme_id": json.RawMessage("7578707034951194850"),
		"desc":     "我也是问了院里朋友才买的！经口无毒 无色无味 家里有小孩宝宝直接喷",
		"author":   map[string]any{"nickname": "安仔妈妈的日常"},
		"anchor_info": map[string]any{
			"title_tag": "购物",
			"type":      3,
			"extra":     string(extraBytes),
		},
	}
}

func sampleTikHubSuccess() map[string]any {
	return map[string]any{
		"code": 200,
		"data": map[string]any{"aweme_detail": sampleAnchorExtra()},
	}
}

func sampleJustOneSuccess() map[string]any {
	return map[string]any{
		"code": 0,
		"data": map[string]any{
			"id":            json.RawMessage("3672003964410397034"),
			"name":          "【消毒喷雾】贝可食消字号一喷消毒杀菌无需擦拭快速祛味净化无酒精",
			"mainImg":       "https://p3-aio.ecombdimg.com/main.jpg",
			"salePrice":     5900,
			"originalPrice": 6900,
			"sellNum":       261024,
			"shopId":        json.RawMessage("14345818"),
			"category":      "",
			"skus": []map[string]any{
				{
					"id":        json.RawMessage("3399400430700546"),
					"price":     5900,
					"dealPrice": 5900,
					"salePropertyValues": []map[string]any{{
						"value": map[string]any{"ValueName": "消毒喷雾300ml"},
					}},
				},
				{
					"id":        json.RawMessage("3399400430700802"),
					"price":     9900,
					"dealPrice": 8900,
					"salePropertyValues": []map[string]any{{
						"value": map[string]any{"DisplayValueName": "消毒喷雾300ml*2"},
					}},
				},
			},
			"promotion_h5": map[string]any{
				"shop_info": map[string]any{
					"basic_info": map[string]any{
						"shop_name":  "贝可食婴童用品旗舰店",
						"grade_info": map[string]any{"score": 4.9},
					},
				},
				"head_figure_data": map[string]any{
					"media_list": []map[string]any{{
						"content_list": []map[string]any{
							{"url": "https://img.example.test/a.jpg"},
							{"url_list": []string{"https://img.example.test/b.jpg"}},
						},
					}},
				},
				"comment_data": map[string]any{
					"good_comment": map[string]any{
						"title_bar": map[string]any{"sum": 20956},
						"tag_list": []map[string]any{
							{"name": "回头客"},
							{"text": "适用年龄挺好"},
						},
					},
				},
				"product_support_info_data": map[string]any{
					"safety_content": map[string]any{
						"content_list": []map[string]any{{
							"coms": []map[string]any{{"text": "运费险"}, {"text": "·"}, {"text": "7天无理由退货"}, {"text": "运费险"}},
						}},
					},
					"logistics_content": map[string]any{
						"content_list": []map[string]any{
							{"coms": []map[string]any{{"text": "最快2小时发货，预计今天晚上发货"}}},
							{"coms": []map[string]any{{"text": "包邮"}}},
						},
					},
				},
			},
			"detail_info": map[string]any{
				"product_format": []map[string]any{{
					"format": []map[string]any{
						{"name": "品牌", "message": []map[string]any{{"desc": "贝可食"}}},
						{"name": "产地", "message": []map[string]any{{"desc": "中国大陆"}}},
					},
				}},
				"detail_imgs": []map[string]any{
					{"url_list": []string{"https://detail.example.test/1.jpg"}},
					{"url_list": []string{"https://detail.example.test/2.jpg"}},
				},
			},
		},
	}
}

func newTestDouyinClient(fixture *douyinTestServer) *DouyinGoodsClient {
	baseTransport := fixture.server.Client().Transport
	targetHost := strings.TrimPrefix(fixture.server.URL, "http://")
	return &DouyinGoodsClient{
		HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			clone := req.Clone(req.Context())
			clone.URL.Scheme = "http"
			clone.URL.Host = targetHost
			clone.Host = ""
			return baseTransport.RoundTrip(clone)
		})},
		ResolveTikHub: func(context.Context) (string, string, error) {
			return fixture.server.URL, "tikhub-token-fixture", nil
		},
		JustOneBase:  fixture.server.URL,
		JustOneToken: "justone-token-fixture",
		RetryDelay:   time.Millisecond,
	}
}

func TestFetchGoodsTwoStageLookupPreservesIDsAndNormalizesFields(t *testing.T) {
	fixture := newDouyinTestServer(t, sampleTikHubSuccess, sampleJustOneSuccess)
	client := newTestDouyinClient(fixture)
	shareText := "0.71 复制打开抖音，看看【安仔妈妈的日常的作品】 https://v.douyin.com/NyBSJhXLO-0/ C@H.iP :7pm"
	goods, err := client.FetchGoods(context.Background(), shareText)
	if err != nil {
		t.Fatal(err)
	}
	if got := fixture.shareURL.Load(); got != "https://v.douyin.com/NyBSJhXLO-0/" {
		t.Fatalf("share_url = %v", got)
	}
	if got := fixture.itemID.Load(); got != "3672003964410397034" {
		t.Fatalf("itemId = %v", got)
	}
	if goods.ProductID != "3672003964410397034" || goods.PromotionID != "3681004145537622341" || goods.ShopID != "14345818" || goods.AwemeID != "7578707034951194850" {
		t.Fatalf("IDs lost precision or changed: %#v", goods)
	}
	if goods.Title != "【消毒喷雾】贝可食消字号一喷消毒杀菌无需擦拭快速祛味净化无酒精" || goods.ShortTitle != "贝可食消消喷雾" {
		t.Fatalf("title fields: %#v", goods)
	}
	if goods.Category != "母婴用品 > 婴童洗护 > 免洗消毒喷雾/凝胶" {
		t.Fatalf("category fallback = %q", goods.Category)
	}
	if goods.SalePrice != 59 || goods.OriginalPrice != 69 || goods.Sold != 261024 || goods.CommentCount != 20956 {
		t.Fatalf("price/sales/comment = %v %v %v %v", goods.SalePrice, goods.OriginalPrice, goods.Sold, goods.CommentCount)
	}
	if goods.ShopName != "贝可食婴童用品旗舰店" || goods.ShopScore != 4.9 {
		t.Fatalf("shop fields: %#v", goods)
	}
	if goods.MainImage != "https://p3-aio.ecombdimg.com/main.jpg" || len(goods.Images) != 2 || goods.Images[0] != "https://img.example.test/a.jpg" {
		t.Fatalf("images: %#v", goods)
	}
	if len(goods.DetailImages) != 2 || goods.DetailImages[1] != "https://detail.example.test/2.jpg" {
		t.Fatalf("detail images: %#v", goods.DetailImages)
	}
	if len(goods.SKUs) != 2 || goods.SKUs[0].SKUID != "3399400430700546" || goods.SKUs[0].Name != "消毒喷雾300ml" || goods.SKUs[0].Price != 59 || goods.SKUs[0].DealPrice != 59 {
		t.Fatalf("skus: %#v", goods.SKUs)
	}
	if goods.SKUs[1].SKUID != "3399400430700802" || goods.SKUs[1].Name != "消毒喷雾300ml*2" || goods.SKUs[1].Price != 99 || goods.SKUs[1].DealPrice != 89 {
		t.Fatalf("second sku: %#v", goods.SKUs[1])
	}
	if len(goods.Services) != 2 || goods.Services[0] != "运费险" || goods.Services[1] != "7天无理由退货" {
		t.Fatalf("services: %#v", goods.Services)
	}
	if len(goods.Logistics) != 2 || goods.Logistics[0] != "最快2小时发货，预计今天晚上发货" || goods.Logistics[1] != "包邮" {
		t.Fatalf("logistics: %#v", goods.Logistics)
	}
	if len(goods.Attributes["品牌"]) != 1 || goods.Attributes["品牌"][0] != "贝可食" || goods.Attributes["产地"][0] != "中国大陆" {
		t.Fatalf("attributes: %#v", goods.Attributes)
	}
	if len(goods.CommentTags) != 2 || goods.CommentTags[0] != "回头客" || goods.CommentTags[1] != "适用年龄挺好" {
		t.Fatalf("comment tags: %#v", goods.CommentTags)
	}
	if goods.VideoDesc == "" || goods.AuthorName != "安仔妈妈的日常" || goods.AnchorSuffix != "已售20w+" || goods.ShipText != "明天发货" {
		t.Fatalf("anchor/video fields: %#v", goods)
	}
	if goods.Partial {
		t.Fatal("unexpected partial goods")
	}
}

func TestFetchGoodsInputVariants(t *testing.T) {
	cases := []struct {
		name          string
		input         string
		wantShareURL  string
		wantTikHub    int32
		wantProductID string
	}{
		{name: "short link text", input: "看看这个 https://v.douyin.com/NyBSJhXLO-0/ 复制打开", wantShareURL: "https://v.douyin.com/NyBSJhXLO-0/", wantTikHub: 1, wantProductID: "3672003964410397034"},
		{name: "short link without scheme", input: "复制打开 v.douyin.com/NyBSJhXLO-0/ 看看", wantShareURL: "https://v.douyin.com/NyBSJhXLO-0/", wantTikHub: 1, wantProductID: "3672003964410397034"},
		{name: "video link", input: "https://www.douyin.com/video/7578707034951194850", wantShareURL: "https://www.douyin.com/video/7578707034951194850", wantTikHub: 1, wantProductID: "3672003964410397034"},
		{name: "video link followed by chinese text", input: "https://www.douyin.com/video/7578707034951194850复制此链接", wantShareURL: "https://www.douyin.com/video/7578707034951194850", wantTikHub: 1, wantProductID: "3672003964410397034"},
		{name: "note link", input: "https://www.douyin.com/note/7578707034951194850", wantShareURL: "https://www.douyin.com/note/7578707034951194850", wantTikHub: 1, wantProductID: "3672003964410397034"},
		{name: "discover modal link", input: "https://www.douyin.com/discover?modal_id=7578707034951194850", wantShareURL: "https://www.douyin.com/video/7578707034951194850", wantTikHub: 1, wantProductID: "3672003964410397034"},
		{name: "user modal link", input: "https://www.douyin.com/user/MS4wLjABAAAA?modal_id=7578707034951194850&vid=1", wantShareURL: "https://www.douyin.com/video/7578707034951194850", wantTikHub: 1, wantProductID: "3672003964410397034"},
		{name: "iesdouyin share link", input: "https://www.iesdouyin.com/share/video/7578707034951194850/?region=CN", wantShareURL: "https://www.douyin.com/video/7578707034951194850", wantTikHub: 1, wantProductID: "3672003964410397034"},
		{name: "mobile share link", input: "https://m.douyin.com/share/video/7578707034951194850", wantShareURL: "https://m.douyin.com/share/video/7578707034951194850", wantTikHub: 1, wantProductID: "3672003964410397034"},
		{name: "direct product id", input: "3672003964410397034", wantShareURL: "", wantTikHub: 0, wantProductID: "3672003964410397034"},
		{name: "labeled product id", input: "商品ID：3672003964410397034", wantShareURL: "", wantTikHub: 0, wantProductID: "3672003964410397034"},
		{name: "douyin product link", input: "https://www.douyin.com/product/3672003964410397034", wantShareURL: "", wantTikHub: 0, wantProductID: "3672003964410397034"},
		{name: "haohuo product link", input: "【抖音商城】https://haohuo.jinritemai.com/ecommerce/trade/detail/index.html?id=3672003964410397034&origin_type=604 复制此链接", wantShareURL: "", wantTikHub: 0, wantProductID: "3672003964410397034"},
		{name: "haohuo product link glued to chinese", input: "https://haohuo.jinritemai.com/views/product/item2?id=3672003964410397034复制此链接", wantShareURL: "", wantTikHub: 0, wantProductID: "3672003964410397034"},
		{name: "share text with zero width chars", input: "\ufeff复制打开抖音\u200b https://v.douyin.com/NyBSJhXLO-0/ ", wantShareURL: "https://v.douyin.com/NyBSJhXLO-0/", wantTikHub: 1, wantProductID: "3672003964410397034"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newDouyinTestServer(t, sampleTikHubSuccess, sampleJustOneSuccess)
			client := newTestDouyinClient(fixture)
			goods, err := client.FetchGoods(context.Background(), tc.input)
			if err != nil {
				t.Fatal(err)
			}
			if fixture.tikhubCalls.Load() != tc.wantTikHub {
				t.Fatalf("tikhub calls = %d, want %d", fixture.tikhubCalls.Load(), tc.wantTikHub)
			}
			if tc.wantTikHub > 0 {
				if got := fixture.shareURL.Load(); got != tc.wantShareURL {
					t.Fatalf("share_url = %v, want %s", got, tc.wantShareURL)
				}
			}
			if goods.ProductID != tc.wantProductID || fixture.justoneCalls.Load() != 1 {
				t.Fatalf("product=%s calls=%d", goods.ProductID, fixture.justoneCalls.Load())
			}
		})
	}
}

func TestExtractSKUNameUsesFirstSaleProperty(t *testing.T) {
	sku := map[string]any{
		"salePropertyValues": []any{
			map[string]any{"value": map[string]any{"DisplayValueName": "300ml 展示名", "ValueName": "300ml 原始名"}},
			map[string]any{"value": map[string]any{"ValueName": "第二属性"}},
		},
	}
	if got := extractSKUName(sku); got != "300ml 展示名" {
		t.Fatalf("extractSKUName = %q, want first property display name", got)
	}
	fallback := map[string]any{
		"salePropertyValues": []any{map[string]any{"value": map[string]any{"ValueName": "300ml"}}},
	}
	if got := extractSKUName(fallback); got != "300ml" {
		t.Fatalf("extractSKUName fallback = %q", got)
	}
}

func TestFetchGoodsMapsJustOneBusinessErrorCodes(t *testing.T) {
	cases := []struct {
		code int
		want error
	}{
		{code: 100, want: ErrDouyinAuth},
		{code: 600, want: ErrDouyinAuth},
		{code: 302, want: ErrDouyinRateLimit},
		{code: 303, want: ErrDouyinQuota},
		{code: 601, want: ErrDouyinQuota},
		{code: 602, want: ErrDouyinQuota},
		{code: 500, want: ErrDouyinUpstream},
	}
	for _, tc := range cases {
		fixture := newDouyinTestServer(t, sampleTikHubSuccess, func() map[string]any {
			return map[string]any{"code": tc.code, "message": "upstream detail"}
		})
		_, err := newTestDouyinClient(fixture).FetchGoods(context.Background(), "https://v.douyin.com/NyBSJhXLO-0/")
		if !errors.Is(err, tc.want) || !errors.Is(err, ErrDouyinUpstream) {
			t.Fatalf("code %d error = %v, want %v", tc.code, err, tc.want)
		}
	}
}

func TestFetchGoodsResolvesDouyinMallShortLinkToProductID(t *testing.T) {
	fixture := newDouyinTestServer(t, sampleTikHubSuccess, sampleJustOneSuccess)
	fixture.mux.HandleFunc("/1dOR2ta-VxA/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://haohuo.jinritemai.com/ecommerce/trade/detail/index.html?id=3672003964410397034&origin_type=604&origin_id=99514375927_3672003964410397034", http.StatusFound)
	})
	client := newTestDouyinClient(fixture)
	shareText := "4.17 e@b.Nw 03/11 Oxs:/ 【抖音商城】https://v.douyin.com/1dOR2ta-VxA/ 香格里拉面包奶油夹心面包好吃解馋早餐网红休闲怀旧零食长按复制此条消息，打开抖音搜索，查看商品详情！:7pm"
	goods, err := client.FetchGoods(context.Background(), shareText)
	if err != nil {
		t.Fatal(err)
	}
	if fixture.tikhubCalls.Load() != 0 {
		t.Fatalf("tikhub should be skipped for mall short link, calls=%d", fixture.tikhubCalls.Load())
	}
	if fixture.justoneCalls.Load() != 1 || fixture.itemID.Load() != "3672003964410397034" {
		t.Fatalf("justone calls=%d itemId=%v", fixture.justoneCalls.Load(), fixture.itemID.Load())
	}
	if goods.ProductID != "3672003964410397034" || goods.Title == "" || goods.SalePrice != 59 {
		t.Fatalf("goods = %#v", goods)
	}
}

func TestFetchGoodsPartialOnJustOne202(t *testing.T) {
	fixture := newDouyinTestServer(t, sampleTikHubSuccess, func() map[string]any {
		return map[string]any{"code": 202, "message": "该商品不支持"}
	})
	client := newTestDouyinClient(fixture)
	goods, err := client.FetchGoods(context.Background(), "https://v.douyin.com/NyBSJhXLO-0/")
	if err != nil {
		t.Fatal(err)
	}
	if !goods.Partial || goods.Notice != "该商品暂不支持详情扩展，已保留挂车摘要信息" {
		t.Fatalf("partial flags: %#v", goods)
	}
	if goods.ProductID != "3672003964410397034" || goods.Title == "" || goods.Sold != 260994 || goods.MainImage == "" || goods.AnchorSuffix != "已售20w+" || goods.ShipText != "明天发货" {
		t.Fatalf("anchor summary not preserved: %#v", goods)
	}
	if len(goods.SKUs) != 0 || len(goods.Services) != 0 {
		t.Fatalf("partial goods should not invent detail fields: %#v", goods)
	}
}

func TestFetchGoodsRetriesJustOne301Once(t *testing.T) {
	var attempts atomic.Int32
	fixture := newDouyinTestServer(t, sampleTikHubSuccess, func() map[string]any {
		if attempts.Add(1) == 1 {
			return map[string]any{"code": 301, "message": "采集失败，请重试"}
		}
		return sampleJustOneSuccess()
	})
	client := newTestDouyinClient(fixture)
	goods, err := client.FetchGoods(context.Background(), "https://v.douyin.com/NyBSJhXLO-0/")
	if err != nil {
		t.Fatal(err)
	}
	if attempts.Load() != 2 || fixture.justoneCalls.Load() != 2 || goods.SalePrice != 59 {
		t.Fatalf("retry behavior attempts=%d calls=%d price=%v", attempts.Load(), fixture.justoneCalls.Load(), goods.SalePrice)
	}
}

func TestFetchGoodsReportsUpstreamErrors(t *testing.T) {
	ctx := context.Background()
	if _, err := (&DouyinGoodsClient{}).FetchGoods(ctx, "不是链接"); !errors.Is(err, ErrShareInputInvalid) {
		t.Fatalf("invalid input = %v", err)
	}
	tikhubBad := newDouyinTestServer(t, func() map[string]any {
		return map[string]any{"code": 400, "message": "bad request"}
	}, sampleJustOneSuccess)
	if _, err := newTestDouyinClient(tikhubBad).FetchGoods(ctx, "https://v.douyin.com/NyBSJhXLO-0/"); !errors.Is(err, ErrDouyinUpstream) {
		t.Fatalf("tikhub error = %v", err)
	}
	noAnchor := newDouyinTestServer(t, func() map[string]any {
		return map[string]any{"code": 200, "data": map[string]any{"aweme_detail": map[string]any{"aweme_id": "1"}}}
	}, sampleJustOneSuccess)
	if _, err := newTestDouyinClient(noAnchor).FetchGoods(ctx, "https://v.douyin.com/NyBSJhXLO-0/"); !errors.Is(err, ErrDouyinGoodsNotFound) {
		t.Fatalf("missing anchor = %v", err)
	}
	always301 := newDouyinTestServer(t, sampleTikHubSuccess, func() map[string]any {
		return map[string]any{"code": 301, "message": "retry"}
	})
	if _, err := newTestDouyinClient(always301).FetchGoods(ctx, "https://v.douyin.com/NyBSJhXLO-0/"); !errors.Is(err, ErrDouyinUpstream) {
		t.Fatalf("persistent 301 = %v", err)
	}
	if always301.justoneCalls.Load() != 2 {
		t.Fatalf("301 retry should only happen once, calls=%d", always301.justoneCalls.Load())
	}
	noToken := newTestDouyinClient(always301)
	noToken.JustOneToken = ""
	if _, err := noToken.FetchGoods(ctx, "3672003964410397034"); !errors.Is(err, ErrDouyinUpstream) || !strings.Contains(err.Error(), "Token") {
		t.Fatalf("missing token = %v", err)
	}
}
