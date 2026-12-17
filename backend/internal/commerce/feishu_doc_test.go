package commerce

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func staticHTTPResponse(req *http.Request, status int, body string, headers map[string]string) *http.Response {
	resp := &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}
	resp.Header.Set("Content-Type", "text/html; charset=utf-8")
	for key, value := range headers {
		resp.Header.Set(key, value)
	}
	return resp
}

func TestFetchPublicFeishuDocExtractsCleanContent(t *testing.T) {
	html := `<!DOCTYPE html>
<html><head>
<title>旧标题</title>
<meta property="og:title" content="公开文档 &amp; 指南">
</head><body>
<style>.noise { color: red; }</style>
<script>var secretUi = "should not appear";</script>
<div>
  <h1>一、产品简介</h1>
  <p>贝可食&amp;消毒喷雾 &lt;测试&gt;</p>
  <p></p>
  <p>   </p>
  <p>第二段&amp;内容</p>
</div>
<ul><li>要点一</li><li>要点二</li></ul>
</body></html>`
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "demo.feishu.cn" {
			t.Fatalf("unexpected host %s", req.URL.Host)
		}
		if !strings.Contains(req.Header.Get("User-Agent"), "Mozilla/5.0") {
			t.Fatal("missing browser user agent")
		}
		return staticHTTPResponse(req, http.StatusOK, html, nil), nil
	})}
	result, err := FetchPublicFeishuDoc(context.Background(), client, "https://demo.feishu.cn/docx/AbCdEf")
	if err != nil {
		t.Fatal(err)
	}
	if result.Title != "公开文档 & 指南" {
		t.Fatalf("title = %q", result.Title)
	}
	if !strings.Contains(result.Content, "一、产品简介") || !strings.Contains(result.Content, "贝可食&消毒喷雾 <测试>") || !strings.Contains(result.Content, "第二段&内容") || !strings.Contains(result.Content, "要点一") || !strings.Contains(result.Content, "要点二") {
		t.Fatalf("content missing pieces: %q", result.Content)
	}
	if strings.Contains(result.Content, "should not appear") || strings.Contains(result.Content, ".noise") {
		t.Fatalf("script/style leaked: %q", result.Content)
	}
	if strings.Contains(result.Content, "\n\n\n") {
		t.Fatalf("blank lines not collapsed: %q", result.Content)
	}
	if result.SourceURL != "https://demo.feishu.cn/docx/AbCdEf" || result.Truncated {
		t.Fatalf("result metadata: %#v", result)
	}
}

func TestFetchPublicFeishuDocRejectsInvalidHostsAndAuthWalls(t *testing.T) {
	ctx := context.Background()
	for _, rawURL := range []string{
		"",
		"http://demo.feishu.cn/docx/AbCd",
		"https://evil.example.test/docx/AbCd",
		"https://user:pass@demo.feishu.cn/docx/AbCd",
		"https://demo.feishu.cn/docx/AbCd#frag",
		"https://demo.feishu.cn.evil.test/docx/AbCd",
	} {
		if _, err := FetchPublicFeishuDoc(ctx, nil, rawURL); !errors.Is(err, ErrFeishuInvalidURL) {
			t.Fatalf("%s => %v", rawURL, err)
		}
	}

	loginTitleClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return staticHTTPResponse(req, http.StatusOK, `<html><head><title>登录 - 飞书</title></head><body>请登录</body></html>`, nil), nil
	})}
	if _, err := FetchPublicFeishuDoc(ctx, loginTitleClient, "https://demo.feishu.cn/docx/AbCd"); !errors.Is(err, ErrFeishuAuthRequired) {
		t.Fatalf("login title = %v", err)
	}

	noPermissionClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return staticHTTPResponse(req, http.StatusOK, `<html><head><title>无权限访问</title></head><body></body></html>`, nil), nil
	})}
	if _, err := FetchPublicFeishuDoc(ctx, noPermissionClient, "https://demo.feishu.cn/docx/AbCd"); !errors.Is(err, ErrFeishuAuthRequired) {
		t.Fatalf("no permission title = %v", err)
	}

	forbiddenClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return staticHTTPResponse(req, http.StatusForbidden, `forbidden`, nil), nil
	})}
	if _, err := FetchPublicFeishuDoc(ctx, forbiddenClient, "https://demo.feishu.cn/docx/AbCd"); !errors.Is(err, ErrFeishuAuthRequired) {
		t.Fatalf("403 = %v", err)
	}

	loginPathClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return staticHTTPResponse(req, http.StatusOK, `<html><body>redirecting</body></html>`, nil), nil
	})}
	if _, err := FetchPublicFeishuDoc(ctx, loginPathClient, "https://accounts.feishu.cn/accounts/page/login?app_id=1"); !errors.Is(err, ErrFeishuAuthRequired) {
		t.Fatalf("login path = %v", err)
	}
}

func TestFetchPublicFeishuDocAcceptsAllowedDomainsAndTruncates(t *testing.T) {
	body := `<html><head><title>长文档</title></head><body><p>` + strings.Repeat("啊", maxFeishuContentRunes+50) + `</p></body></html>`
	for _, host := range []string{"demo.larkoffice.com", "demo.feishu.net", "demo.larksuite.com", "feishu.cn"} {
		client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return staticHTTPResponse(req, http.StatusOK, body, nil), nil
		})}
		result, err := FetchPublicFeishuDoc(context.Background(), client, "https://"+host+"/docx/abc")
		if err != nil {
			t.Fatalf("%s: %v", host, err)
		}
		if !result.Truncated || utf8.RuneCountInString(result.Content) != maxFeishuContentRunes {
			t.Fatalf("%s: truncated=%v runes=%d", host, result.Truncated, utf8.RuneCountInString(result.Content))
		}
	}
}

func TestFetchPublicFeishuDocExtractsEmbeddedJSONText(t *testing.T) {
	html := `<html><head><title>文档</title></head><body>
<script>window.__DATA__ = {"title":"内嵌标题","content":"这是内嵌文档正文内容，用于验证脚本内嵌 JSON 文本块提取逻辑是否生效。","blocks":[{"text":"第二段内嵌内容，继续补充足够长度。"}]};</script>
</body></html>`
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return staticHTTPResponse(req, http.StatusOK, html, nil), nil
	})}
	result, err := FetchPublicFeishuDoc(context.Background(), client, "https://demo.feishu.cn/docx/embed")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Content, "这是内嵌文档正文内容") || !strings.Contains(result.Content, "第二段内嵌内容") {
		t.Fatalf("embedded JSON text missing: %q", result.Content)
	}
	if strings.Contains(result.Content, "__DATA__") {
		t.Fatalf("script wrapper leaked: %q", result.Content)
	}
}

func TestNormalizeBriefText(t *testing.T) {
	raw := "\ufeff\u3000第一行内容  \r\n\r\n\r\n  第二行\u200b内容\t\r\n\r\n第三段\r\n"
	got := NormalizeBriefText(raw)
	want := "第一行内容\n\n第二行内容\n\n第三段"
	if got != want {
		t.Fatalf("normalized = %q, want %q", got, want)
	}
	if NormalizeBriefText("   \n\n  ") != "" {
		t.Fatal("blank input should normalize to empty")
	}
}
