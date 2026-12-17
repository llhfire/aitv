package commerce

import (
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
	"unicode/utf8"

	"golang.org/x/net/html"
	"infinite-canvas/backend/internal/outbound"
)

const (
	maxFeishuHTMLBytes    = 4 << 20
	maxFeishuContentRunes = 30000
	maxFeishuTitleRunes   = 500
	feishuUserAgent       = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36 BeefTV-DocFetch/1.0"
)

var (
	ErrFeishuInvalidURL   = errors.New("飞书文档链接无效或不是公开飞书域名")
	ErrFeishuAuthRequired = errors.New("feishu_doc_auth_required: 该飞书文档需要登录或授权")
	ErrFeishuFetchFailed  = errors.New("飞书文档抓取失败")
)

var feishuAllowedDomains = []string{
	"feishu.cn",
	"larkoffice.com",
	"feishu.net",
	"larksuite.com",
}

var (
	feishuBlockTags = map[string]bool{
		"p": true, "div": true, "section": true, "article": true, "main": true,
		"header": true, "footer": true, "li": true, "ul": true, "ol": true,
		"tr": true, "table": true, "blockquote": true, "pre": true,
		"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
		"figure": true, "figcaption": true, "dt": true, "dd": true,
	}
	feishuEmbeddedTextRe  = regexp.MustCompile(`"(?:text|content|contentText|plain_text)"\s*:\s*"((?:[^"\\]|\\.)*)"`)
	feishuEmbeddedTitleRe = regexp.MustCompile(`"title"\s*:\s*"((?:[^"\\]|\\.)*)"`)
)

// FeishuDocResult is the extracted public document content.
type FeishuDocResult struct {
	Title     string `json:"title"`
	Content   string `json:"content"`
	SourceURL string `json:"sourceUrl"`
	Truncated bool   `json:"truncated"`
}

// NormalizeBriefText cleans plain text or Markdown imported as a creative
// brief: unifies line endings, removes invisible characters, trims each line
// and collapses runs of blank lines into a single paragraph break.
func NormalizeBriefText(raw string) string {
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.Map(func(r rune) rune {
		switch r {
		case '\ufeff', '\u200b', '\u200c', '\u200d', '\u2060':
			return -1
		case '\u00a0', '\u3000':
			return ' '
		case '\t':
			return ' '
		}
		if r < 0x20 && r != '\n' {
			return -1
		}
		return r
	}, text)
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	blankPending := false
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			if len(out) > 0 {
				blankPending = true
			}
			continue
		}
		if blankPending {
			out = append(out, "")
			blankPending = false
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func validateFeishuPublicURL(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" || len(trimmed) > 4096 {
		return nil, ErrFeishuInvalidURL
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" || parsed.Opaque != "" {
		return nil, ErrFeishuInvalidURL
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "" {
		return nil, ErrFeishuInvalidURL
	}
	for _, domain := range feishuAllowedDomains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return parsed, nil
		}
	}
	return nil, ErrFeishuInvalidURL
}

func isFeishuLoginPath(raw string) bool {
	lower := strings.ToLower(raw)
	for _, marker := range []string{
		"/accounts/page/login",
		"/accounts/login",
		"/suite/passport",
		"/passport/",
		"/auth/login",
		"/login",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// FetchPublicFeishuDoc fetches a public Feishu/Lark document. When client is
// nil the strict public-HTTPS client is used to block SSRF. Login or permission
// walls return ErrFeishuAuthRequired. Content is capped at 30,000 characters.
func FetchPublicFeishuDoc(ctx context.Context, client *http.Client, rawURL string) (FeishuDocResult, error) {
	parsed, err := validateFeishuPublicURL(rawURL)
	if err != nil {
		return FeishuDocResult{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if client == nil {
		client = outbound.StrictPublicHTTPSClient(30 * time.Second)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return FeishuDocResult{}, ErrFeishuInvalidURL
	}
	req.Header.Set("User-Agent", feishuUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return FeishuDocResult{}, fmt.Errorf("%w: %v", ErrFeishuFetchFailed, err)
	}
	defer resp.Body.Close()

	finalURL := parsed.String()
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		location := resp.Header.Get("Location")
		if isFeishuLoginPath(location) || strings.Contains(strings.ToLower(location), "accounts/page/login") {
			return FeishuDocResult{}, ErrFeishuAuthRequired
		}
		return FeishuDocResult{}, fmt.Errorf("%w: HTTP %d", ErrFeishuFetchFailed, resp.StatusCode)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return FeishuDocResult{}, ErrFeishuAuthRequired
	}
	if resp.StatusCode != http.StatusOK {
		return FeishuDocResult{}, fmt.Errorf("%w: HTTP %d", ErrFeishuFetchFailed, resp.StatusCode)
	}
	if isFeishuLoginPath(finalURL) {
		return FeishuDocResult{}, ErrFeishuAuthRequired
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFeishuHTMLBytes))
	if err != nil {
		return FeishuDocResult{}, fmt.Errorf("%w: 读取响应失败", ErrFeishuFetchFailed)
	}
	rawHTML := string(body)
	page := parseFeishuHTML(rawHTML)

	title := cleanInlineText(page.ogTitle)
	if title == "" {
		title = cleanInlineText(page.title)
	}
	if isFeishuAuthTitle(title) {
		return FeishuDocResult{}, ErrFeishuAuthRequired
	}
	content := NormalizeBriefText(page.bodyText)
	if content == "" || utf8.RuneCountInString(content) < 20 {
		jsonTitle, jsonContent := extractEmbeddedFeishuText(page.scripts, rawHTML)
		if title == "" {
			title = cleanInlineText(jsonTitle)
		}
		if jsonContent != "" {
			embedded := NormalizeBriefText(jsonContent)
			if utf8.RuneCountInString(embedded) > utf8.RuneCountInString(content) {
				content = embedded
			}
		}
	}
	if isFeishuAuthTitle(title) {
		return FeishuDocResult{}, ErrFeishuAuthRequired
	}
	if content == "" && (strings.Contains(strings.ToLower(rawHTML), "/accounts/page/login") || strings.Contains(rawHTML, "请登录")) {
		return FeishuDocResult{}, ErrFeishuAuthRequired
	}
	if title == "" {
		title = titleFromContent(content)
	}
	truncated := false
	if runes := []rune(content); len(runes) > maxFeishuContentRunes {
		content = string(runes[:maxFeishuContentRunes])
		truncated = true
	}
	if runes := []rune(title); len(runes) > maxFeishuTitleRunes {
		title = string(runes[:maxFeishuTitleRunes])
	}
	return FeishuDocResult{
		Title:     title,
		Content:   content,
		SourceURL: finalURL,
		Truncated: truncated,
	}, nil
}

func isFeishuAuthTitle(title string) bool {
	if title == "" {
		return false
	}
	lower := strings.ToLower(title)
	for _, marker := range []string{"登录", "无权限", "请登录", "sign in", "log in", "access denied", "permission denied"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func cleanInlineText(raw string) string {
	return strings.Join(strings.Fields(raw), " ")
}

func titleFromContent(content string) string {
	line := content
	if idx := strings.IndexByte(line, '\n'); idx >= 0 {
		line = line[:idx]
	}
	line = cleanInlineText(line)
	if runes := []rune(line); len(runes) > 80 {
		line = string(runes[:80])
	}
	if line == "" {
		return "飞书文档"
	}
	return line
}

type feishuPage struct {
	title    string
	ogTitle  string
	bodyText string
	scripts  []string
}

func parseFeishuHTML(rawHTML string) feishuPage {
	page := feishuPage{}
	root, err := html.Parse(strings.NewReader(rawHTML))
	if err != nil {
		page.bodyText = stripHTMLFallback(rawHTML)
		return page
	}
	var titleParts []string
	var body strings.Builder
	var walk func(n *html.Node, inHead bool)
	walk = func(n *html.Node, inHead bool) {
		if n.Type == html.TextNode {
			if !inHead {
				body.WriteString(n.Data)
			}
			return
		}
		if n.Type != html.ElementNode {
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				walk(child, inHead)
			}
			return
		}
		tag := strings.ToLower(n.Data)
		switch tag {
		case "script":
			page.scripts = append(page.scripts, nodeText(n))
			return
		case "style", "noscript", "template", "svg", "iframe", "canvas":
			return
		case "title":
			if text := cleanInlineText(nodeText(n)); text != "" {
				titleParts = append(titleParts, text)
			}
			return
		case "meta":
			attrs := nodeAttrs(n)
			prop := strings.ToLower(attrs["property"])
			name := strings.ToLower(attrs["name"])
			if page.ogTitle == "" && (prop == "og:title" || name == "title" || name == "twitter:title") {
				page.ogTitle = strings.TrimSpace(attrs["content"])
			}
			return
		case "br":
			if !inHead {
				body.WriteString("\n")
			}
			return
		}
		if tag == "head" {
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				walk(child, true)
			}
			return
		}
		if !inHead && feishuBlockTags[tag] {
			body.WriteString("\n")
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, inHead)
		}
		if !inHead && (tag == "td" || tag == "th") {
			body.WriteString(" ")
		}
		if !inHead && feishuBlockTags[tag] {
			body.WriteString("\n")
		}
	}
	walk(root, false)
	page.title = strings.Join(titleParts, " ")
	page.bodyText = body.String()
	return page
}

func nodeText(n *html.Node) string {
	var builder strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.TextNode {
			builder.WriteString(node.Data)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return builder.String()
}

func nodeAttrs(n *html.Node) map[string]string {
	attrs := make(map[string]string, len(n.Attr))
	for _, attr := range n.Attr {
		attrs[strings.ToLower(attr.Key)] = attr.Val
	}
	return attrs
}

func stripHTMLFallback(rawHTML string) string {
	var builder strings.Builder
	inTag := false
	for _, r := range rawHTML {
		switch r {
		case '<':
			inTag = true
			builder.WriteRune('\n')
		case '>':
			inTag = false
		default:
			if !inTag {
				builder.WriteRune(r)
			}
		}
	}
	decoded := html.UnescapeString(builder.String())
	return NormalizeBriefText(decoded)
}

func extractEmbeddedFeishuText(scripts []string, rawHTML string) (title, content string) {
	parts := []string{}
	seen := map[string]bool{}
	for _, script := range scripts {
		if title == "" {
			if match := feishuEmbeddedTitleRe.FindStringSubmatch(script); len(match) == 2 {
				title = decodeJSONStringFragment(match[1])
			}
		}
		for _, match := range feishuEmbeddedTextRe.FindAllStringSubmatch(script, 400) {
			if len(match) != 2 {
				continue
			}
			value := strings.TrimSpace(decodeJSONStringFragment(match[1]))
			if value == "" || seen[value] {
				continue
			}
			seen[value] = true
			parts = append(parts, value)
		}
	}
	if len(parts) > 0 {
		content = strings.Join(parts, "\n")
	}
	trimmed := strings.TrimSpace(rawHTML)
	if (content == "" || utf8.RuneCountInString(content) < 20) && (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) {
		if jsonTitle, jsonContent := extractJSONTextDocument(trimmed); jsonContent != "" {
			if title == "" {
				title = jsonTitle
			}
			content = jsonContent
		}
	}
	return title, content
}

func decodeJSONStringFragment(raw string) string {
	if unquoted, err := strconv.Unquote(`"` + raw + `"`); err == nil {
		return unquoted
	}
	return raw
}

func extractJSONTextDocument(raw string) (title, content string) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var root any
	if err := decoder.Decode(&root); err != nil {
		return "", ""
	}
	parts := []string{}
	seen := map[string]bool{}
	var walk func(any)
	walk = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			for key, child := range value {
				lower := strings.ToLower(key)
				if text, ok := child.(string); ok {
					trimmed := strings.TrimSpace(text)
					if lower == "title" && title == "" && trimmed != "" {
						title = trimmed
						continue
					}
					if (lower == "text" || lower == "content" || lower == "plain_text") && trimmed != "" && !seen[trimmed] {
						seen[trimmed] = true
						parts = append(parts, trimmed)
						continue
					}
				}
				walk(child)
			}
		case []any:
			for _, child := range value {
				walk(child)
			}
		}
	}
	walk(root)
	return title, strings.Join(parts, "\n")
}
