package creativepreview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

const canvasSafetyReasonHint = "内容或参考素材触发平台安全审核，请调整提示词或移除品牌商标后重试"
const canvasRateLimitReasonHint = "上游算力当前触发限流"

var canvasRateLimitMarkers = []string{"710022004", "429", "rate limit", "rate_limit", "too many requests", "throttl"}

func isCanvasRateLimitError(code, msg string) bool {
	haystack := strings.ToLower(strings.TrimSpace(code) + " " + strings.TrimSpace(msg))
	for _, marker := range canvasRateLimitMarkers {
		if strings.Contains(haystack, marker) {
			return true
		}
	}
	return false
}

var canvasUpstreamStripPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)https?://[^\s"'<>]+`),
	regexp.MustCompile(`(?i)\bsk-[a-z0-9_-]{4,}`),
	regexp.MustCompile(`(?i)\bBearer\s+[a-z0-9._~+/=-]+`),
	regexp.MustCompile(`(?i)\brequest[_-]?id\b\s*[:=]?\s*[a-z0-9._:-]*`),
	regexp.MustCompile(`(?i)\breq[_-][a-z0-9._-]+`),
}

func sanitizeCanvasUpstreamReason(code, msg string) string {
	rawCode, rawMsg := strings.TrimSpace(code), strings.TrimSpace(msg)
	cleanCode, cleanMsg := rawCode, rawMsg
	for _, pattern := range canvasUpstreamStripPatterns {
		cleanCode = pattern.ReplaceAllString(cleanCode, "")
		cleanMsg = pattern.ReplaceAllString(cleanMsg, "")
	}
	cleanCode, cleanMsg = strings.Join(strings.Fields(cleanCode), " "), strings.Join(strings.Fields(cleanMsg), " ")
	if isCanvasRateLimitError(rawCode, rawMsg) || isCanvasRateLimitError(cleanCode, cleanMsg) {
		if cleanCode != "" {
			if runes := []rune(cleanCode); len(runes) > 64 {
				cleanCode = string(runes[:64])
			}
			return canvasRateLimitReasonHint + "（" + cleanCode + "），已自动退避重试仍受限，请稍等 1–2 分钟后重试或切换同系列其他模型"
		}
		return canvasRateLimitReasonHint + "，请稍等 1–2 分钟后重试或切换同系列其他模型"
	}
	text := cleanMsg
	if cleanCode != "" && !strings.Contains(text, cleanCode) {
		if text == "" {
			text = cleanCode
		} else {
			text = cleanCode + "：" + text
		}
	}
	lower := strings.ToLower(rawCode + " " + rawMsg)
	safety := strings.Contains(lower, "sensitive") || strings.Contains(lower, "audit") || strings.Contains(lower, "safety") || strings.Contains(lower, "policy")
	if safety && !strings.Contains(text, canvasSafetyReasonHint) {
		limit := 240 - len([]rune(canvasSafetyReasonHint)) - 1
		if runes := []rune(text); len(runes) > limit {
			text = string(runes[:limit])
		}
		if text == "" {
			text = canvasSafetyReasonHint
		} else {
			text = text + "（" + canvasSafetyReasonHint + "）"
		}
	}
	if runes := []rune(text); len(runes) > 240 {
		text = string(runes[:240])
	}
	return text
}
func canvasParseErrorValue(raw json.RawMessage) (string, string) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", ""
	}
	if trimmed[0] == '{' {
		var obj struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal(trimmed, &obj) == nil {
			return strings.TrimSpace(obj.Code), strings.TrimSpace(obj.Message)
		}
		return "", ""
	}
	var text string
	if json.Unmarshal(trimmed, &text) == nil {
		return "", strings.TrimSpace(text)
	}
	return "", ""
}
func canvasParseErrorBody(raw []byte) (string, string) {
	var payload struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return "", ""
	}
	code, message := canvasParseErrorValue(payload.Error)
	if message == "" {
		message = strings.TrimSpace(payload.Message)
	}
	return code, message
}
func canvasUpstreamErrorReason(raw []byte) string {
	code, message := canvasParseErrorBody(raw)
	return sanitizeCanvasUpstreamReason(code, message)
}

type canvasUpstreamHTTPError struct {
	StatusCode int
	Code       string
	Message    string
	Reason     string
}

func (e *canvasUpstreamHTTPError) Error() string {
	if e == nil {
		return ""
	}
	if e.Reason != "" {
		return fmt.Sprintf("模型服务请求失败（HTTP %d）：%s", e.StatusCode, e.Reason)
	}
	return fmt.Sprintf("模型服务请求失败（HTTP %d）", e.StatusCode)
}

type canvasVideoFailure struct {
	Code, Message, Reason string
}

func (e *canvasVideoFailure) Error() string {
	if e == nil || e.Reason == "" {
		return "视频生成失败"
	}
	return "视频生成失败：" + e.Reason
}
func (s *Server) canvasRequestJSON(ctx context.Context, method, target, secret, contentType string, body io.Reader, limit int64, out any) error {
	loopback, err := s.validateCanvasUpstream(ctx, target)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return errors.New("模型服务请求无效")
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.canvasHTTPClient(loopback, false).Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("模型服务连接失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		code, message := canvasParseErrorBody(raw)
		reason := canvasUpstreamErrorReason(raw)
		if reason == "" && resp.StatusCode == http.StatusTooManyRequests {
			reason = sanitizeCanvasUpstreamReason("", "429")
		}
		return &canvasUpstreamHTTPError{StatusCode: resp.StatusCode, Code: code, Message: message, Reason: reason}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(raw)) > limit {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("模型服务响应无效")
	}
	if out != nil && json.Unmarshal(raw, out) != nil {
		return errors.New("模型服务响应无效")
	}
	return nil
}
func (s *Server) canvasOpenDownload(ctx context.Context, raw string, limit int64) (*http.Response, error) {
	loopback, err := s.validateCanvasUpstream(ctx, raw)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, errors.New("模型结果下载地址无效")
	}
	client := *s.canvasHTTPClient(loopback, true)
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) > 3 {
			return http.ErrUseLastResponse
		}
		if _, err := s.validateCanvasUpstream(next.Context(), next.URL.String()); err != nil {
			return http.ErrUseLastResponse
		}
		for _, header := range []string{"Authorization", "Proxy-Authorization", "Cookie", "Referer"} {
			next.Header.Del(header)
		}
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("模型结果下载失败")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("模型结果下载失败（HTTP %d）", resp.StatusCode)
	}
	if resp.ContentLength > limit {
		resp.Body.Close()
		return nil, errors.New("模型结果超过大小限制")
	}
	return resp, nil
}
func (s *Server) canvasDownloadBytes(ctx context.Context, raw string, limit int64) ([]byte, error) {
	resp, err := s.canvasOpenDownload(ctx, raw, limit)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("模型结果下载失败")
	}
	return data, nil
}
