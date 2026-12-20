package commerce

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	ErrDouyinResolve       = errors.New("无法从抖音短链识别商品或视频")
	ErrShareInputInvalid   = errors.New("未识别到有效的抖音分享链接或商品 ID")
	ErrDouyinGoodsNotFound = errors.New("该视频未挂载购物车商品")
	ErrDouyinUpstream      = errors.New("抖音商品数据服务异常")
	ErrDouyinAuth          = fmt.Errorf("%w: 商品数据接口授权无效", ErrDouyinUpstream)
	ErrDouyinQuota         = fmt.Errorf("%w: 商品数据接口额度不足", ErrDouyinUpstream)
	ErrDouyinRateLimit     = fmt.Errorf("%w: 商品数据接口请求限流", ErrDouyinUpstream)
)

var (
	shortDouyinURLRe     = regexp.MustCompile(`(?i)https?://v\.douyin\.com/[A-Za-z0-9\-_]+/?`)
	longDouyinURLRe      = regexp.MustCompile(`(?i)https?://(?:www\.|m\.)?douyin\.com/(?:share/)?(?:video|note)/[0-9]+[!-~]*`)
	iesDouyinShareURLRe  = regexp.MustCompile(`(?i)https?://(?:www\.|m\.)?iesdouyin\.com/share/(video|note)/([0-9]+)`)
	douyinModalIDURLRe   = regexp.MustCompile(`(?i)https?://(?:www\.|m\.)?douyin\.com/[!-~]*?[?&]modal_id=([0-9]+)`)
	douyinProductURLRe   = regexp.MustCompile(`(?i)https?://(?:www\.|m\.)?douyin\.com/product/([0-9]{15,22})`)
	jinritemaiURLRe      = regexp.MustCompile(`(?i)https?://(?:[a-z0-9-]+\.)*jinritemai\.com/[!-~]*`)
	pureProductIDRe      = regexp.MustCompile(`^[0-9]{15,22}$`)
	labeledProductIDRe   = regexp.MustCompile(`(?i)(?:商品\s*(?:id|编号)|product[_\s-]?id|item[_\s-]?id)\s*[:：=]?\s*([0-9]{15,22})`)
	schemeLessDouyinHost = regexp.MustCompile(`(?i)(^|[^a-z0-9._/\-])((?:[a-z0-9-]+\.)*(?:douyin|iesdouyin|jinritemai)\.com)`)
)

// DouyinGoodsClient looks up product details directly. Only video and note
// links need an additional provider to resolve the shopping anchor.
type DouyinGoodsClient struct {
	HTTPClient    *http.Client
	ResolveTikHub func(context.Context) (endpoint, token string, err error)
	JustOneBase   string
	JustOneToken  string
	RetryDelay    time.Duration
}

func NewDouyinGoodsClient(httpClient *http.Client) *DouyinGoodsClient {
	return &DouyinGoodsClient{HTTPClient: httpClient, RetryDelay: 500 * time.Millisecond}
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
	trimmed := sanitizeShareInput(input)
	if trimmed == "" {
		return "", "", ErrShareInputInvalid
	}
	if pureProductIDRe.MatchString(trimmed) {
		return trimmed, "", nil
	}
	normalized := schemeLessDouyinHost.ReplaceAllString(trimmed, "${1}https://${2}")
	if match := shortDouyinURLRe.FindString(normalized); match != "" {
		return "", trimSharePunctuation(match), nil
	}
	if match := longDouyinURLRe.FindString(normalized); match != "" {
		return "", trimSharePunctuation(match), nil
	}
	if parts := iesDouyinShareURLRe.FindStringSubmatch(normalized); len(parts) == 3 {
		return "", fmt.Sprintf("https://www.douyin.com/%s/%s", strings.ToLower(parts[1]), parts[2]), nil
	}
	if parts := douyinModalIDURLRe.FindStringSubmatch(normalized); len(parts) == 2 {
		return "", "https://www.douyin.com/video/" + parts[1], nil
	}
	if parts := douyinProductURLRe.FindStringSubmatch(normalized); len(parts) == 2 {
		return parts[1], "", nil
	}
	if match := jinritemaiURLRe.FindString(normalized); match != "" {
		if id := productIDFromJinritemaiURL(trimSharePunctuation(match)); id != "" {
			return id, "", nil
		}
	}
	if parts := labeledProductIDRe.FindStringSubmatch(trimmed); len(parts) == 2 {
		return parts[1], "", nil
	}
	return "", "", ErrShareInputInvalid
}

func sanitizeShareInput(input string) string {
	cleaned := strings.Map(func(r rune) rune {
		switch r {
		case '\u200b', '\u200c', '\u200d', '\ufeff':
			return -1
		}
		return r
	}, input)
	return strings.TrimSpace(cleaned)
}

func productIDFromJinritemaiURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	for _, key := range []string{"id", "product_id", "productId", "item_id", "itemId"} {
		value := strings.TrimSpace(parsed.Query().Get(key))
		if pureProductIDRe.MatchString(value) {
			return value
		}
	}
	for _, segment := range strings.Split(parsed.Path, "/") {
		if segment = strings.TrimSpace(segment); pureProductIDRe.MatchString(segment) {
			return segment
		}
	}
	return ""
}

func productIDFromShareURL(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Hostname() == "" {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "douyin.com" || strings.HasSuffix(host, ".douyin.com") {
		parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
		if len(parts) == 2 && parts[0] == "product" && pureProductIDRe.MatchString(parts[1]) {
			return parts[1]
		}
		return ""
	}
	if host == "jinritemai.com" || strings.HasSuffix(host, ".jinritemai.com") {
		return productIDFromJinritemaiURL(parsed.String())
	}
	return ""
}

func trimSharePunctuation(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), ",.;:!?)）】」』》>。，；：")
}

// FetchGoods resolves a Douyin share text, long video/note link, 抖音商城 short
// link or bare 15–22 digit product ID into normalized goods information.
func (c *DouyinGoodsClient) FetchGoods(ctx context.Context, input string) (GoodsInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	productID, shareURL, err := classifyDouyinInput(input)
	if err != nil {
		return GoodsInfo{}, err
	}
	if shortDouyinURLRe.MatchString(shareURL) {
		productID, err = c.resolveShortLinkProductID(ctx, shareURL)
		if err != nil {
			return GoodsInfo{}, fmt.Errorf("抖音短链: %w", err)
		}
	}
	var anchor douyinAnchorSummary
	if productID == "" {
		aweme, fetchErr := c.fetchVideoByShareURL(ctx, shareURL)
		if fetchErr != nil {
			return GoodsInfo{}, fmt.Errorf("TikHub: %w", fetchErr)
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
	data, code, err := c.fetchJustOneDetail(ctx, productID)
	if err != nil {
		return GoodsInfo{}, fmt.Errorf("JustOneAPI: %w", err)
	}
	if code == 202 {
		goods := anchor.goodsInfo()
		goods.ProductID = productID
		goods.Partial = true
		if goods.Title != "" || goods.MainImage != "" || len(goods.Images) > 0 {
			goods.Notice = "该商品暂不支持详情扩展，已保留挂车摘要信息"
		} else {
			goods.Notice = "该商品暂不支持详情扩展，请手动填写商品信息"
		}
		return goods, nil
	}
	goods, err := buildGoodsInfo(data, anchor, productID)
	if err != nil {
		return GoodsInfo{}, err
	}
	return goods, nil
}

func (c *DouyinGoodsClient) fetchVideoByShareURL(ctx context.Context, shareURL string) (map[string]any, error) {
	if c == nil || c.ResolveTikHub == nil {
		return nil, fmt.Errorf("%w: TikHub 未配置", ErrDouyinUpstream)
	}
	base, token, err := c.ResolveTikHub(ctx)
	if err != nil {
		return nil, err
	}
	if base = strings.TrimRight(strings.TrimSpace(base), "/"); base == "" {
		base = defaultTikHubBase
	}
	if strings.TrimSpace(token) == "" {
		return nil, fmt.Errorf("%w: TikHub Token 未配置", ErrDouyinUpstream)
	}
	query := url.Values{"share_url": {shareURL}}
	endpoint := base + "/api/v1/douyin/app/v3/fetch_one_video_by_share_url?" + query.Encode()
	payload, err := c.getJSON(ctx, endpoint, map[string]string{"Authorization": "Bearer " + token}, 60*time.Second)
	if err != nil {
		return nil, err
	}
	code, ok := intValue(payload["code"])
	if !ok || code != 200 {
		return nil, douyinBusinessError(ErrDouyinUpstream, code, ok)
	}
	data := mapValue(payload["data"])
	aweme := mapValue(data["aweme_detail"])
	if len(aweme) == 0 {
		return nil, fmt.Errorf("%w: TikHub 未返回视频详情", ErrDouyinUpstream)
	}
	return aweme, nil
}

func (c *DouyinGoodsClient) fetchJustOneDetail(ctx context.Context, productID string) (map[string]any, int64, error) {
	if c == nil || strings.TrimSpace(c.JustOneToken) == "" {
		return nil, 0, fmt.Errorf("%w: JustOneAPI Token 未配置", ErrDouyinUpstream)
	}
	query := url.Values{"itemId": {productID}, "token": {c.JustOneToken}}
	endpoint := c.justOneBase() + "/api/douyin-ec/get-item-sku-info/v2?" + query.Encode()
	for attempt := 0; attempt < 2; attempt++ {
		payload, err := c.getJSON(ctx, endpoint, nil, 120*time.Second)
		if err != nil {
			return nil, 0, err
		}
		code, ok := intValue(payload["code"])
		if !ok {
			return nil, 0, douyinBusinessError(ErrDouyinUpstream, code, false)
		}
		if code == 0 {
			data := mapValue(payload["data"])
			if len(data) == 0 {
				return nil, 0, fmt.Errorf("%w: JustOneAPI 未返回商品详情", ErrDouyinUpstream)
			}
			return data, 0, nil
		}
		if code == 202 {
			return nil, 202, nil
		}
		if code == 301 && attempt == 0 {
			timer := time.NewTimer(c.retryDelay())
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, code, ctx.Err()
			case <-timer.C:
			}
			continue
		}
		cause := ErrDouyinUpstream
		switch code {
		case 100, 401, 600:
			cause = ErrDouyinAuth
		case 302:
			cause = ErrDouyinRateLimit
		case 303, 601, 602:
			cause = ErrDouyinQuota
		}
		return nil, code, douyinBusinessError(cause, code, true)
	}
	return nil, 0, fmt.Errorf("%w: JustOneAPI 重试后仍失败", ErrDouyinUpstream)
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
	salePrice := floatValue(data["salePrice"])
	if salePrice <= 0 {
		salePrice = floatValue(data["price_verified"])
	}
	sold := int64Value(data["sellNum"])
	if sold <= 0 {
		sold = int64Value(data["sell_num_verified"])
	}
	goods := GoodsInfo{
		ProductID:     idString(data["id"]),
		PromotionID:   anchor.PromotionID,
		ShopID:        idString(data["shopId"]),
		AwemeID:       anchor.AwemeID,
		Title:         stringValue(data["name"]),
		ShortTitle:    anchor.ShortTitle,
		Category:      strings.TrimSpace(stringValue(data["category"])),
		SalePrice:     salePrice / 100,
		OriginalPrice: floatValue(data["originalPrice"]) / 100,
		Sold:          sold,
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
	if goods.Title == "" {
		goods.Title = stringValue(mapValue(mapValue(promotionH5["basic_info_data"])["title_info"])["title"])
	}
	if goods.Title == "" {
		goods.Title = anchor.Title
	}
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
	if goods.MainImage == "" && len(goods.Images) > 0 {
		goods.MainImage = goods.Images[0]
	}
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
	for _, property := range sliceValue(sku["salePropertyValues"]) {
		propMap := mapValue(property)
		value := mapValue(propMap["value"])
		label := stringValue(value["DisplayValueName"])
		if label == "" {
			label = stringValue(value["ValueName"])
		}
		if label == "" {
			label = stringValue(propMap["ValueName"])
		}
		if label = strings.TrimSpace(label); label != "" {
			return label
		}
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
