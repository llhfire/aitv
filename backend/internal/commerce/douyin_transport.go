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
	"strings"
	"time"
)

func isDouyinHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	return host == "douyin.com" || strings.HasSuffix(host, ".douyin.com") ||
		host == "iesdouyin.com" || strings.HasSuffix(host, ".iesdouyin.com")
}

// An empty ID with no error is reserved for a confirmed video or note.
// Unknown redirects and network errors must never trigger a TikHub request.
func (c *DouyinGoodsClient) resolveShortLinkProductID(ctx context.Context, shareURL string) (string, error) {
	current, err := url.Parse(shareURL)
	if err != nil || !strings.EqualFold(current.Hostname(), "v.douyin.com") {
		return "", ErrDouyinResolve
	}
	current.Scheme = "https"
	client := *c.httpClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	requestCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for hop := 0; hop < 5; hop++ {
		req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, current.String(), nil)
		if err != nil {
			return "", ErrDouyinResolve
		}
		req.Header.Set("Accept", "text/html,application/xhtml+xml")
		req.Header.Set("User-Agent", douyinMobileUA)
		resp, err := client.Do(req)
		if err != nil {
			return "", douyinTransportError(requestCtx, err, "请求失败")
		}
		resp.Body.Close()
		if resp.StatusCode >= 500 {
			return "", fmt.Errorf("%w: HTTP %d", ErrDouyinUpstream, resp.StatusCode)
		}
		if resp.StatusCode < 300 || resp.StatusCode >= 400 {
			return "", ErrDouyinResolve
		}
		next, err := resp.Location()
		if err != nil || next.Scheme != "https" || next.User != nil {
			return "", ErrDouyinResolve
		}
		raw := next.String()
		if id := productIDFromShareURL(raw); id != "" {
			return id, nil
		}
		if !isDouyinHost(next.Hostname()) {
			return "", ErrDouyinResolve
		}
		for _, pattern := range []*regexp.Regexp{longDouyinURLRe, iesDouyinShareURLRe, douyinModalIDURLRe} {
			if match := pattern.FindStringIndex(raw); match != nil && match[0] == 0 {
				return "", nil
			}
		}
		current = next
	}
	return "", ErrDouyinResolve
}

func (c *DouyinGoodsClient) getJSON(ctx context.Context, endpoint string, headers map[string]string, timeout time.Duration) (map[string]any, error) {
	requestCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: 请求地址无效", ErrDouyinUpstream)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", douyinMobileUA)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, douyinTransportError(requestCtx, err, "请求失败")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDouyinBodyBytes))
	if err != nil {
		return nil, douyinTransportError(requestCtx, err, "读取响应失败")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		cause := ErrDouyinUpstream
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			cause = ErrDouyinAuth
		case http.StatusTooManyRequests:
			cause = ErrDouyinRateLimit
		}
		return nil, fmt.Errorf("%w: HTTP %d", cause, resp.StatusCode)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var payload map[string]any
	if err := decoder.Decode(&payload); err != nil {
		return nil, fmt.Errorf("%w: 响应 JSON 无法解析", ErrDouyinUpstream)
	}
	return payload, nil
}

// Upstream URLs can contain credentials. Only propagate controlled diagnostics.
func douyinTransportError(ctx context.Context, err error, phase string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return fmt.Errorf("%w: %s", ErrDouyinUpstream, phase)
}

func douyinBusinessError(cause error, code int64, valid bool) error {
	if !valid || code < 0 || code > 9999 {
		return fmt.Errorf("%w: 业务码异常", cause)
	}
	return fmt.Errorf("%w: code=%d", cause, code)
}
