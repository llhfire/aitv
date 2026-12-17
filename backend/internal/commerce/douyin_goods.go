package commerce

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"infinite-canvas/backend/internal/outbound"
)

const (
	defaultTikHubBase  = "https://api.tikhub.io"
	defaultJustOneBase = "https://api.justoneapi.com"
	douyinMobileUA     = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"
	maxDouyinBodyBytes = 8 << 20
)

var (
	ErrShareInputInvalid   = errors.New("未识别到有效的抖音分享链接或商品 ID")
	ErrDouyinGoodsNotFound = errors.New("该视频未挂载购物车商品")
	ErrDouyinUpstream      = errors.New("抖音商品数据服务异常")
)

var (
	shortDouyinURLRe = regexp.MustCompile(`https?://v\.douyin\.com/[A-Za-z0-9\-_]+/?`)
	longDouyinURLRe  = regexp.MustCompile(`https?://(?:www\.|m\.)?douyin\.com/(?:video|note)/[0-9]+[^\s]*`)
	pureProductIDRe  = regexp.MustCompile(`^[0-9]{15,22}$`)
)

// DouyinGoodsClient chains the TikHub share-link lookup with the JustOneAPI
// SKU detail lookup. HTTPClient can be injected in tests; production defaults to
// the strict public-HTTPS client with per-request timeouts.
type DouyinGoodsClient struct {
	HTTPClient   *http.Client
	TikHubBase   string
	JustOneBase  string
	TikHubToken  string
	JustOneToken string
	RetryDelay   time.Duration
}

func NewDouyinGoodsClient(httpClient *http.Client) *DouyinGoodsClient {
	return &DouyinGoodsClient{HTTPClient: httpClient, RetryDelay: 500 * time.Millisecond}
}

func (c *DouyinGoodsClient) tikHubBase() string {
	if c != nil && strings.TrimSpace(c.TikHubBase) != "" {
		return strings.TrimRight(strings.TrimSpace(c.TikHubBase), "/")
	}
	return defaultTikHubBase
}

func (c *DouyinGoodsClient) justOneBase() string {
	if c != nil && strings.TrimSpace(c.JustOneBase) != "" {
		return strings.TrimRight(strings.TrimSpace(c.JustOneBase), "/")
	}
	return defaultJustOneBase
}

func (c *DouyinGoodsClient) httpClient() *http.Client {
	if c != nil && c.HTTPClient != nil {
		return c.HTTPClient
	}
	return outbound.StrictPublicHTTPSClient(0)
}

func (c *DouyinGoodsClient) retryDelay() time.Duration {
	if c != nil && c.RetryDelay > 0 {
		return c.RetryDelay
	}
	return 500 * time.Millisecond
}

func classifyDouyinInput(input string) (productID, shareURL string, err error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "", "", ErrShareInputInvalid
	}
	if pureProductIDRe.MatchString(trimmed) {
		return trimmed, "", nil
	}
	if match := shortDouyinURLRe.FindString(trimmed); match != "" {
		return "", trimSharePunctuation(match), nil
	}
	if match := longDouyinURLRe.FindString(trimmed); match != "" {
		return "", trimSharePunctuation(match), nil
	}
	return "", "", ErrShareInputInvalid
}

func trimSharePunctuation(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), ",.;:!?)）】。，；：")
}

// FetchGoods resolves a Douyin share text, long video/note link or bare 15–22
// digit product ID into normalized goods information.
func (c *DouyinGoodsClient) FetchGoods(ctx context.Context, input string) (GoodsInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	productID, shareURL, err := classifyDouyinInput(input)
	if err != nil {
		return GoodsInfo{}, err
	}
	var anchor douyinAnchorSummary
	if productID == "" {
		aweme, fetchErr := c.fetchVideoByShareURL(ctx, shareURL)
		if fetchErr != nil {
			return GoodsInfo{}, fetchErr
		}
		anchor, err = parseAnchorSummary(aweme)
		if err != nil {
			return GoodsInfo{}, err
		}
		productID = anchor.ProductID
	}
	if productID == "" {
		return GoodsInfo{}, ErrShareInputInvalid
	}
	data, code, msg, err := c.fetchJustOneDetail(ctx, productID)
	if err != nil {
		return GoodsInfo{}, err
	}
	if code == 202 {
		goods := anchor.goodsInfo()
		goods.ProductID = productID
		goods.Partial = true
		goods.Notice = "该商品暂不支持详情扩展，已保留挂车摘要信息"
		return goods, nil
	}
	goods, err := buildGoodsInfo(data, anchor, productID)
	if err != nil {
		return GoodsInfo{}, err
	}
	_ = msg
	return goods, nil
}

func (c *DouyinGoodsClient) fetchVideoByShareURL(ctx context.Context, shareURL string) (map[string]any, error) {
	if c == nil || strings.TrimSpace(c.TikHubToken) == "" {
		return nil, fmt.Errorf("%w: TikHub Token 未配置", ErrDouyinUpstream)
	}
	query := url.Values{"share_url": {shareURL}}
	endpoint := c.tikHubBase() + "/api/v1/douyin/app/v3/fetch_one_video_by_share_url?" + query.Encode()
	payload, err := c.getJSON(ctx, endpoint, map[string]string{"Authorization": "Bearer " + c.TikHubToken}, 60*time.Second)
	if err != nil {
		return nil, err
	}
	code, ok := intValue(payload["code"])
	if !ok || code != 200 {
		return nil, fmt.Errorf("%w: TikHub 返回 code=%v %s", ErrDouyinUpstream, valueOrEmpty(payload["code"]), stringValue(payload["message"]))
	}
	data := mapValue(payload["data"])
	aweme := mapValue(data["aweme_detail"])
	if len(aweme) == 0 {
		return nil, fmt.Errorf("%w: TikHub 未返回视频详情", ErrDouyinUpstream)
	}
	return aweme, nil
}

func (c *DouyinGoodsClient) fetchJustOneDetail(ctx context.Context, productID string) (map[string]any, int64, string, error) {
	if c == nil || strings.TrimSpace(c.JustOneToken) == "" {
		return nil, 0, "", fmt.Errorf("%w: JustOneAPI Token 未配置", ErrDouyinUpstream)
	}
	query := url.Values{"itemId": {productID}, "token": {c.JustOneToken}}
	endpoint := c.justOneBase() + "/api/douyin-ec/get-item-sku-info/v2?" + query.Encode()
	for attempt := 0; attempt < 2; attempt++ {
		payload, err := c.getJSON(ctx, endpoint, nil, 120*time.Second)
		if err != nil {
			return nil, 0, "", err
		}
		code, _ := intValue(payload["code"])
		message := stringValue(payload["message"])
		if message == "" {
			message = stringValue(payload["msg"])
		}
		if code == 0 {
			data := mapValue(payload["data"])
			if len(data) == 0 {
				return nil, 0, message, fmt.Errorf("%w: JustOneAPI 未返回商品详情", ErrDouyinUpstream)
			}
			return data, 0, message, nil
		}
		if code == 202 {
			return nil, 202, message, nil
		}
		if code == 301 && attempt == 0 {
			timer := time.NewTimer(c.retryDelay())
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, code, message, ctx.Err()
			case <-timer.C:
			}
			continue
		}
		return nil, code, message, fmt.Errorf("%w: JustOneAPI 返回 code=%d %s", ErrDouyinUpstream, code, message)
	}
	return nil, 0, "", fmt.Errorf("%w: JustOneAPI 重试后仍失败", ErrDouyinUpstream)
}

func (c *DouyinGoodsClient) getJSON(ctx context.Context, endpoint string, headers map[string]string, timeout time.Duration) (map[string]any, error) {
	requestCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDouyinUpstream, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", douyinMobileUA)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: 请求失败: %v", ErrDouyinUpstream, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDouyinBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("%w: 读取响应失败: %v", ErrDouyinUpstream, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: HTTP %d", ErrDouyinUpstream, resp.StatusCode)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var payload map[string]any
	if err := decoder.Decode(&payload); err != nil {
		return nil, fmt.Errorf("%w: 响应 JSON 无法解析", ErrDouyinUpstream)
	}
	return payload, nil
}

type douyinAnchorSummary struct {
	ProductID    string
	PromotionID  string
	ShopID       string
	AwemeID      string
	Title        string
	ShortTitle   string
	Category     string
	AnchorSuffix string
	ShipText     string
	Image        string
	Images       []string
	VideoDesc    string
	AuthorName   string
	Sales        int64
	CommentCount int64
}

func parseAnchorSummary(aweme map[string]any) (douyinAnchorSummary, error) {
	anchorInfo := mapValue(aweme["anchor_info"])
	if len(anchorInfo) == 0 {
		return douyinAnchorSummary{}, ErrDouyinGoodsNotFound
	}
	extra, err := decodeAnchorExtra(anchorInfo["extra"])
	if err != nil || len(extra) == 0 {
		return douyinAnchorSummary{}, ErrDouyinGoodsNotFound
	}
	productID := idString(extra["product_id"])
	if productID == "" {
		return douyinAnchorSummary{}, ErrDouyinGoodsNotFound
	}
	summary := douyinAnchorSummary{
		ProductID:    productID,
		PromotionID:  idString(extra["promotion_id"]),
		ShopID:       idString(extra["shop_id"]),
		AwemeID:      idString(aweme["aweme_id"]),
		Title:        stringValue(extra["title"]),
		ShortTitle:   stringValue(extra["elastic_title"]),
		Category:     categoryFromExtra(extra["category"]),
		Sales:        int64Value(extra["sales"]),
		CommentCount: int64Value(extra["comment_count"]),
		VideoDesc:    stringValue(aweme["desc"]),
		AuthorName:   stringValue(mapValue(aweme["author"])["nickname"]),
	}
	if summary.Title == "" {
		summary.Title = summary.ShortTitle
	}
	anchorContent := mapValue(decodeFlexible(extra["anchor_content"]))
	summary.AnchorSuffix = stringValue(anchorContent["anchor_suffix"])
	if promise := mapValue(anchorContent["product_promise_info"]); len(promise) > 0 {
		summary.ShipText = stringValue(promise["ProductPromiseDesc"])
	}
	for _, image := range extractExtraImages(extra) {
		if image != "" {
			summary.Images = append(summary.Images, image)
			if summary.Image == "" {
				summary.Image = image
			}
		}
	}
	if summary.Image == "" {
		summary.Image = stringValue(extra["image"])
		if summary.Image != "" {
			summary.Images = append(summary.Images, summary.Image)
		}
	}
	return summary, nil
}

func (a douyinAnchorSummary) goodsInfo() GoodsInfo {
	images := append([]string{}, a.Images...)
	if len(images) == 0 && a.Image != "" {
		images = []string{a.Image}
	}
	return GoodsInfo{
		ProductID:    a.ProductID,
		PromotionID:  a.PromotionID,
		ShopID:       a.ShopID,
		AwemeID:      a.AwemeID,
		Title:        a.Title,
		ShortTitle:   a.ShortTitle,
		Category:     a.Category,
		Sold:         a.Sales,
		CommentCount: a.CommentCount,
		MainImage:    a.Image,
		Images:       images,
		DetailImages: []string{},
		SKUs:         []GoodsSKU{},
		Services:     []string{},
		Logistics:    []string{},
		Attributes:   map[string][]string{},
		CommentTags:  []string{},
		VideoDesc:    a.VideoDesc,
		AuthorName:   a.AuthorName,
		AnchorSuffix: a.AnchorSuffix,
		ShipText:     a.ShipText,
	}
}

func decodeAnchorExtra(raw any) (map[string]any, error) {
	if raw == nil {
		return nil, nil
	}
	decoded := decodeFlexible(raw)
	switch value := decoded.(type) {
	case []any:
		if len(value) == 0 {
			return nil, nil
		}
		return mapValue(value[0]), nil
	case map[string]any:
		return value, nil
	default:
		return nil, errors.New("anchor extra malformed")
	}
}

func decodeFlexible(raw any) any {
	text, ok := raw.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return raw
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return raw
	}
	return decoded
}

func extractExtraImages(extra map[string]any) []string {
	images := []string{}
	list := sliceValue(extra["elastic_images"])
	for _, item := range list {
		entry := mapValue(item)
		if url := firstString(entry["url_list"]); url != "" {
			images = append(images, url)
		} else if direct := stringValue(entry["url"]); direct != "" {
			images = append(images, direct)
		}
	}
	return images
}

func categoryFromExtra(raw any) string {
	category := mapValue(decodeFlexible(raw))
	parts := make([]string, 0, 4)
	for _, key := range []string{"FirstCName", "SecondCName", "ThirdCName", "FourthCName"} {
		if part := strings.TrimSpace(stringValue(category[key])); part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, " > ")
}

func buildGoodsInfo(data map[string]any, anchor douyinAnchorSummary, productID string) (GoodsInfo, error) {
	if len(data) == 0 {
		return GoodsInfo{}, fmt.Errorf("%w: 商品详情为空", ErrDouyinUpstream)
	}
	goods := GoodsInfo{
		ProductID:     idString(data["id"]),
		PromotionID:   anchor.PromotionID,
		ShopID:        idString(data["shopId"]),
		AwemeID:       anchor.AwemeID,
		Title:         stringValue(data["name"]),
		ShortTitle:    anchor.ShortTitle,
		Category:      strings.TrimSpace(stringValue(data["category"])),
		SalePrice:     floatValue(data["salePrice"]) / 100,
		OriginalPrice: floatValue(data["originalPrice"]) / 100,
		Sold:          int64Value(data["sellNum"]),
		MainImage:     stringValue(data["mainImg"]),
		Images:        []string{},
		DetailImages:  []string{},
		SKUs:          []GoodsSKU{},
		Services:      []string{},
		Logistics:     []string{},
		Attributes:    map[string][]string{},
		CommentTags:   []string{},
		VideoDesc:     anchor.VideoDesc,
		AuthorName:    anchor.AuthorName,
		AnchorSuffix:  anchor.AnchorSuffix,
		ShipText:      anchor.ShipText,
	}
	if goods.ProductID == "" {
		goods.ProductID = productID
	}
	if goods.Title == "" {
		goods.Title = anchor.Title
	}
	if goods.ShopID == "" {
		goods.ShopID = anchor.ShopID
	}
	if goods.MainImage == "" {
		goods.MainImage = anchor.Image
	}
	if goods.Category == "" || goods.Category == "0" {
		goods.Category = anchor.Category
	}
	if goods.Sold == 0 && anchor.Sales > 0 {
		goods.Sold = anchor.Sales
	}
	if goods.CommentCount == 0 {
		goods.CommentCount = anchor.CommentCount
	}

	promotionH5 := mapValue(data["promotion_h5"])
	shopBasic := mapValue(mapValue(promotionH5["shop_info"])["basic_info"])
	if shopName := stringValue(shopBasic["shop_name"]); shopName != "" {
		goods.ShopName = shopName
	} else {
		goods.ShopName = stringValue(data["shopName"])
	}
	if score := floatValue(mapValue(shopBasic["grade_info"])["score"]); score > 0 {
		goods.ShopScore = score
	}
	supportInfo := mapValue(promotionH5["product_support_info_data"])
	goods.Services = extractSupportTexts(supportInfo["safety_content"])
	goods.Logistics = extractSupportTexts(supportInfo["logistics_content"])
	goods.Images = extractHeadImages(promotionH5)
	if len(goods.Images) == 0 {
		if goods.MainImage != "" {
			goods.Images = []string{goods.MainImage}
		} else if len(anchor.Images) > 0 {
			goods.Images = append([]string{}, anchor.Images...)
		}
	}
	goodComment := mapValue(mapValue(promotionH5["comment_data"])["good_comment"])
	if commentSum := int64Value(mapValue(goodComment["title_bar"])["sum"]); commentSum > 0 {
		goods.CommentCount = commentSum
	}
	goods.CommentTags = extractCommentTags(goodComment["tag_list"])

	detailInfo := mapValue(data["detail_info"])
	goods.Attributes = extractAttributes(detailInfo["product_format"])
	goods.DetailImages = extractDetailImages(detailInfo["detail_imgs"])
	goods.SKUs = extractSKUs(data["skus"])
	return goods, nil
}

func extractSupportTexts(raw any) []string {
	result := []string{}
	seen := map[string]bool{}
	content := mapValue(raw)
	for _, block := range sliceValue(content["content_list"]) {
		blockMap := mapValue(block)
		for _, item := range sliceValue(blockMap["coms"]) {
			text := strings.TrimSpace(stringValue(mapValue(item)["text"]))
			if text == "" || text == "·" || seen[text] {
				continue
			}
			seen[text] = true
			result = append(result, text)
		}
	}
	return result
}

func extractHeadImages(promotionH5 map[string]any) []string {
	images := []string{}
	mediaList := sliceValue(mapValue(promotionH5["head_figure_data"])["media_list"])
	for _, media := range mediaList {
		for _, item := range sliceValue(mapValue(media)["content_list"]) {
			entry := mapValue(item)
			image := stringValue(entry["url"])
			if image == "" {
				image = firstString(entry["url_list"])
			}
			if image != "" {
				images = append(images, image)
			}
		}
	}
	return images
}

func extractCommentTags(raw any) []string {
	tags := []string{}
	seen := map[string]bool{}
	for _, item := range sliceValue(raw) {
		var label string
		if text, ok := item.(string); ok {
			label = strings.TrimSpace(text)
		} else {
			entry := mapValue(item)
			for _, key := range []string{"text", "name", "title", "tag_name", "tagName", "label"} {
				if value := strings.TrimSpace(stringValue(entry[key])); value != "" {
					label = value
					break
				}
			}
		}
		if label != "" && !seen[label] {
			seen[label] = true
			tags = append(tags, label)
		}
	}
	return tags
}

func extractAttributes(raw any) map[string][]string {
	attributes := map[string][]string{}
	for _, group := range sliceValue(raw) {
		groupMap := mapValue(group)
		for _, field := range sliceValue(groupMap["format"]) {
			attr := mapValue(field)
			name := strings.TrimSpace(stringValue(attr["name"]))
			if name == "" {
				continue
			}
			values := []string{}
			for _, message := range sliceValue(attr["message"]) {
				value := strings.TrimSpace(stringValue(mapValue(message)["desc"]))
				if value == "" {
					value = strings.TrimSpace(stringValue(mapValue(message)["value"]))
				}
				if value != "" {
					values = append(values, value)
				}
			}
			if len(values) == 0 {
				if value := strings.TrimSpace(stringValue(attr["value"])); value != "" {
					values = append(values, value)
				}
			}
			if len(values) > 0 {
				attributes[name] = append(attributes[name], values...)
			}
		}
	}
	return attributes
}

func extractDetailImages(raw any) []string {
	images := []string{}
	for _, item := range sliceValue(raw) {
		entry := mapValue(item)
		image := firstString(entry["url_list"])
		if image == "" {
			image = stringValue(entry["url"])
		}
		if image != "" {
			images = append(images, image)
		}
	}
	return images
}

func extractSKUs(raw any) []GoodsSKU {
	skus := []GoodsSKU{}
	for _, item := range sliceValue(raw) {
		sku := mapValue(item)
		name := extractSKUName(sku)
		skus = append(skus, GoodsSKU{
			SKUID:     idString(sku["id"]),
			Name:      name,
			Price:     floatValue(sku["price"]) / 100,
			DealPrice: floatValue(sku["dealPrice"]) / 100,
		})
	}
	return skus
}

func extractSKUName(sku map[string]any) string {
	labels := []string{}
	properties := sliceValue(sku["salePropertyValues"])
	for _, property := range properties {
		propMap := mapValue(property)
		value := mapValue(propMap["value"])
		label := stringValue(value["ValueName"])
		if label == "" {
			label = stringValue(value["DisplayValueName"])
		}
		if label == "" {
			label = stringValue(propMap["ValueName"])
		}
		if label := strings.TrimSpace(label); label != "" {
			labels = append(labels, label)
		}
	}
	if len(labels) > 0 {
		return strings.Join(labels, " / ")
	}
	if name := strings.TrimSpace(stringValue(sku["name"])); name != "" {
		return name
	}
	return strings.TrimSpace(stringValue(sku["title"]))
}

func mapValue(raw any) map[string]any {
	if value, ok := raw.(map[string]any); ok {
		return value
	}
	if text, ok := raw.(string); ok && strings.TrimSpace(text) != "" {
		if decoded := decodeFlexible(text); decoded != nil {
			if value, ok := decoded.(map[string]any); ok {
				return value
			}
		}
	}
	return map[string]any{}
}

func sliceValue(raw any) []any {
	if value, ok := raw.([]any); ok {
		return value
	}
	return nil
}

func firstString(raw any) string {
	for _, item := range sliceValue(raw) {
		if value := strings.TrimSpace(stringValue(item)); value != "" {
			return value
		}
	}
	return ""
}

func stringValue(raw any) string {
	switch value := raw.(type) {
	case string:
		return value
	case json.Number:
		return value.String()
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case int:
		return strconv.Itoa(value)
	case int64:
		return strconv.FormatInt(value, 10)
	}
	return ""
}

func idString(raw any) string {
	return strings.TrimSpace(stringValue(raw))
}

func intValue(raw any) (int64, bool) {
	switch value := raw.(type) {
	case json.Number:
		if parsed, err := value.Int64(); err == nil {
			return parsed, true
		}
		if parsed, err := value.Float64(); err == nil {
			return int64(parsed), true
		}
	case string:
		if parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64); err == nil {
			return parsed, true
		}
	case float64:
		return int64(value), true
	case int64:
		return value, true
	}
	return 0, false
}

func int64Value(raw any) int64 {
	value, _ := intValue(raw)
	return value
}

func floatValue(raw any) float64 {
	switch value := raw.(type) {
	case json.Number:
		if parsed, err := value.Float64(); err == nil {
			return parsed
		}
	case string:
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
			return parsed
		}
	case float64:
		return value
	case int64:
		return float64(value)
	}
	return 0
}

func valueOrEmpty(raw any) any {
	if raw == nil {
		return ""
	}
	return raw
}
