package creativepreview

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	stdimage "image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/outbound"
)

const (
	canvasMaxImageBytes = int64(16 << 20); canvasMaxAudioBytes = int64(20 << 20); canvasMaxVideoBytes = int64(512 << 20); canvasDefaultPoll = 3 * time.Second
	canvasDefaultRetryBackoff = 15 * time.Second; canvasVideoRateLimitRetries = 2
)
var (
	canvasSizePattern    = regexp.MustCompile(`^[1-9][0-9]{1,4}x[1-9][0-9]{1,4}$`)
	canvasResourcePath   = regexp.MustCompile(`^/api/resources/([A-Za-z0-9_-]{1,128})/file$`)
	canvasTextStageOrder = []string{"general_text", "drama_draft", "drama_rewrite", "skit_draft", "drama_review", "skit_review", "vision"}
	canvasTextFallback   = []string{"general_text", "drama_draft", "drama_rewrite", "skit_draft"}
	canvasTaskModes      = map[string]string{"canvas_text": "text", "canvas_image": "image", "canvas_video": "video", "canvas_audio": "audio"}
)
type taskObjectStore interface {
	StoreStream(context.Context, string, string, string, string, int64, int, int, int64, io.Reader, *string) (*model.Resource, bool, error)
	OpenStream(context.Context, string, string, int64) (*model.Resource, io.ReadCloser, int64, error)
	PresignDownloadURL(context.Context, string, string, string) (*model.Resource, string, error)
}
type canvasTaskInput struct {
	Mode string `json:"mode"`; Prompt string `json:"prompt"`; SystemPrompt string `json:"systemPrompt"`; Operation string `json:"operation"`
	Config map[string]any `json:"config"`; TextHistory []any `json:"textHistory"`; ReferenceImages []any `json:"referenceImages"`; ReferenceVideos []any `json:"referenceVideos"`
	Mask any `json:"mask"`
}
func canvasStringValue(value any) string { raw, _ := value.(string); return strings.TrimSpace(raw) }
func canvasTaskMode(taskType string) string {
	m := strings.TrimSpace(taskType)
	if mode, ok := canvasTaskModes[m]; ok { return mode }
	return strings.ToLower(m)
}
func (s *Server) executeCanvasTask(ctx context.Context, userID string, row canvasTaskRow) (canvasTaskExecResult, error) {
	if s == nil || s.store == nil { return canvasTaskExecResult{}, errors.New("模型服务尚未就绪") }
	var input canvasTaskInput
	if raw := strings.TrimSpace(row.InputJSON); raw != "" {
		if err := json.Unmarshal([]byte(raw), &input); err != nil { return canvasTaskExecResult{}, errors.New("任务输入格式无效") }
	}
	if input.Config == nil { input.Config = map[string]any{} }
	requested := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(row.Model), managedChannelID+"::"))
	if requested == "" { requested = strings.TrimSpace(strings.TrimPrefix(canvasStringValue(input.Config["model"]), managedChannelID+"::")) }
	prompt := strings.TrimSpace(input.Prompt); if prompt == "" { prompt = strings.TrimSpace(row.Prompt) }
	mode := strings.ToLower(strings.TrimSpace(input.Mode)); if mode == "" { mode = canvasTaskMode(row.Type) }
	if mode == "text" { return s.execCanvasText(ctx, userID, row, input, prompt, requested) }
	if mode == "image" { return s.execCanvasImage(ctx, userID, row, input, prompt) }
	if mode == "video" { return s.execCanvasVideo(ctx, userID, row, input, prompt, requested) }
	if mode == "audio" { return s.execCanvasAudio(ctx, userID, row, input, prompt) }
	return canvasTaskExecResult{}, errors.New("不支持的任务类型")
}
func parseCanvasResourceRef(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if rest, ok := strings.CutPrefix(raw, "resource:"); ok { id := strings.TrimSpace(rest); return id, canvasID.MatchString(id) }
	u, err := url.Parse(raw); if err != nil { return "", false }
	match := canvasResourcePath.FindStringSubmatch(u.Path); if match == nil { return "", false }
	return match[1], true
}
func extractCanvasRefIDs(items []any) ([]string, error) {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		if item == nil { continue }
		if entry, ok := item.(map[string]any); ok {
			if len(entry) == 0 { continue }
			matched, hasValue := false, false
			for _, key := range []string{"storageKey", "url"} {
				raw := canvasStringValue(entry[key]); if raw == "" { continue }
				hasValue = true
				if id, ok := parseCanvasResourceRef(raw); ok { ids = append(ids, id); matched = true; break }
			}
			if !matched {
				if hasValue { return nil, errors.New("参考素材地址无效") }
				return nil, errors.New("参考素材尚未保存为资源")
			}
			continue
		}
		raw, ok := item.(string); if !ok { return nil, errors.New("参考素材格式无效") }
		if strings.TrimSpace(raw) == "" { continue }
		id, ok := parseCanvasResourceRef(raw); if !ok { return nil, errors.New("参考素材地址无效") }
		ids = append(ids, id)
	}
	return ids, nil
}
func canvasTaskObjects(s *Server) (taskObjectStore, error) { if s == nil || s.legacy == nil || s.legacy.objects == nil { return nil, errors.New("素材存储尚未就绪") }; return s.legacy.objects, nil }
func requireCanvasObjects(s *Server) error { _, err := canvasTaskObjects(s); return err }
func canvasLoopbackAllowed() bool { return strings.TrimSpace(os.Getenv("CREATIVE_ALLOW_LOOPBACK_MODELS")) == "1" }
func isCanvasLoopbackEndpoint(u *url.URL) bool {
	if u == nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.RawPath != "" { return false }
	host := strings.ToLower(u.Hostname()); if host != "127.0.0.1" && host != "localhost" && host != "::1" { return false }
	if u.Port() == "" && (u.Path == "" || u.Path == "/") { return false }
	return !strings.Contains(u.Path, "//") && !strings.Contains(u.Path, "..") && !strings.ContainsAny(u.Path, "\\ ")
}
func canvasNoRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
func (s *Server) validateCanvasUpstream(ctx context.Context, raw string) (bool, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || u.Host == "" || u.User != nil { return false, errors.New("模型服务地址无效") }
	if canvasLoopbackAllowed() && isCanvasLoopbackEndpoint(u) { return true, nil }
	if _, err := outbound.ValidateStrictPublicHTTPSURLContext(ctx, raw); err != nil { return false, errors.New("模型服务地址不符合安全策略") }
	return false, nil
}
func (s *Server) canvasHTTPClient(loopback, media bool) *http.Client {
	if s != nil && s.tasks != nil { if c := s.tasks.testHTTPClient(); c != nil { return c } }
	if loopback { return &http.Client{Timeout: 180 * time.Second, CheckRedirect: canvasNoRedirect} }
	if s != nil { if media && s.taskMediaClient != nil { return s.taskMediaClient }; if !media && s.taskUpstreamClient != nil { return s.taskUpstreamClient } }
	timeout := 180 * time.Second; if media { timeout = 10 * time.Minute }
	client := outbound.StrictPublicHTTPSClient(timeout); client.CheckRedirect = canvasNoRedirect; return client
}
func (s *Server) canvasPollInterval() time.Duration {
	if s != nil && s.tasks != nil { if d := s.tasks.testPollDuration(); d > 0 { return d } }
	return canvasDefaultPoll
}
func (s *Server) canvasRetryBackoff() time.Duration {
	if s != nil && s.tasks != nil { if d := s.tasks.testRetryBackoff(); d > 0 { return d } }
	return canvasDefaultRetryBackoff
}
func waitCanvasRateLimitBackoff(ctx context.Context, delay time.Duration) error {
	if ctx.Err() != nil { return ctx.Err() }
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done(): return ctx.Err()
	case <-timer.C: return nil
	}
}
const canvasSafetyReasonHint = "内容或参考素材触发平台安全审核，请调整提示词或移除品牌商标后重试"
const canvasRateLimitReasonHint = "上游算力当前触发限流"
var canvasRateLimitMarkers = []string{"710022004", "429", "rate limit", "rate_limit", "too many requests", "throttl"}
func isCanvasRateLimitError(code, msg string) bool {
	haystack := strings.ToLower(strings.TrimSpace(code) + " " + strings.TrimSpace(msg))
	for _, marker := range canvasRateLimitMarkers {
		if strings.Contains(haystack, marker) { return true }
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
			if runes := []rune(cleanCode); len(runes) > 64 { cleanCode = string(runes[:64]) }
			return canvasRateLimitReasonHint + "（" + cleanCode + "），已自动退避重试仍受限，请稍等 1–2 分钟后重试或切换同系列其他模型"
		}
		return canvasRateLimitReasonHint + "，请稍等 1–2 分钟后重试或切换同系列其他模型"
	}
	text := cleanMsg
	if cleanCode != "" && !strings.Contains(text, cleanCode) {
		if text == "" { text = cleanCode } else { text = cleanCode + "：" + text }
	}
	lower := strings.ToLower(rawCode + " " + rawMsg)
	safety := strings.Contains(lower, "sensitive") || strings.Contains(lower, "audit") || strings.Contains(lower, "safety") || strings.Contains(lower, "policy")
	if safety && !strings.Contains(text, canvasSafetyReasonHint) {
		limit := 240 - len([]rune(canvasSafetyReasonHint)) - 1
		if runes := []rune(text); len(runes) > limit { text = string(runes[:limit]) }
		if text == "" { text = canvasSafetyReasonHint } else { text = text + "（" + canvasSafetyReasonHint + "）" }
	}
	if runes := []rune(text); len(runes) > 240 { text = string(runes[:240]) }
	return text
}
func canvasParseErrorValue(raw json.RawMessage) (string, string) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) { return "", "" }
	if trimmed[0] == '{' { var obj struct { Code string `json:"code"`; Message string `json:"message"` }; if json.Unmarshal(trimmed, &obj) == nil { return strings.TrimSpace(obj.Code), strings.TrimSpace(obj.Message) }; return "", "" }
	var text string; if json.Unmarshal(trimmed, &text) == nil { return "", strings.TrimSpace(text) }
	return "", ""
}
func canvasParseErrorBody(raw []byte) (string, string) {
	var payload struct { Error json.RawMessage `json:"error"`; Message string `json:"message"` }
	if json.Unmarshal(raw, &payload) != nil { return "", "" }
	code, message := canvasParseErrorValue(payload.Error)
	if message == "" { message = strings.TrimSpace(payload.Message) }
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
	if e == nil { return "" }
	if e.Reason != "" { return fmt.Sprintf("模型服务请求失败（HTTP %d）：%s", e.StatusCode, e.Reason) }
	return fmt.Sprintf("模型服务请求失败（HTTP %d）", e.StatusCode)
}
type canvasVideoFailure struct {
	Code, Message, Reason string
}
func (e *canvasVideoFailure) Error() string {
	if e == nil || e.Reason == "" { return "视频生成失败" }
	return "视频生成失败：" + e.Reason
}
func (s *Server) canvasRequestJSON(ctx context.Context, method, target, secret, contentType string, body io.Reader, limit int64, out any) error {
	loopback, err := s.validateCanvasUpstream(ctx, target); if err != nil { return err }
	req, err := http.NewRequestWithContext(ctx, method, target, body); if err != nil { return errors.New("模型服务请求无效") }
	if secret != "" { req.Header.Set("Authorization", "Bearer "+secret) }
	if contentType != "" { req.Header.Set("Content-Type", contentType) }
	req.Header.Set("Accept", "application/json")
	resp, err := s.canvasHTTPClient(loopback, false).Do(req)
	if err != nil { if ctx.Err() != nil { return ctx.Err() }; return errors.New("模型服务连接失败") }
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		code, message := canvasParseErrorBody(raw)
		reason := canvasUpstreamErrorReason(raw)
		if reason == "" && resp.StatusCode == http.StatusTooManyRequests { reason = sanitizeCanvasUpstreamReason("", "429") }
		return &canvasUpstreamHTTPError{StatusCode: resp.StatusCode, Code: code, Message: message, Reason: reason}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(raw)) > limit { if ctx.Err() != nil { return ctx.Err() }; return errors.New("模型服务响应无效") }
	if out != nil && json.Unmarshal(raw, out) != nil { return errors.New("模型服务响应无效") }
	return nil
}
func (s *Server) canvasOpenDownload(ctx context.Context, raw string, limit int64) (*http.Response, error) {
	loopback, err := s.validateCanvasUpstream(ctx, raw); if err != nil { return nil, err }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil); if err != nil { return nil, errors.New("模型结果下载地址无效") }
	resp, err := s.canvasHTTPClient(loopback, true).Do(req)
	if err != nil { if ctx.Err() != nil { return nil, ctx.Err() }; return nil, errors.New("模型结果下载失败") }
	if resp.StatusCode != http.StatusOK { resp.Body.Close(); return nil, fmt.Errorf("模型结果下载失败（HTTP %d）", resp.StatusCode) }
	if resp.ContentLength > limit { resp.Body.Close(); return nil, errors.New("模型结果超过大小限制") }
	return resp, nil
}
func (s *Server) canvasDownloadBytes(ctx context.Context, raw string, limit int64) ([]byte, error) {
	resp, err := s.canvasOpenDownload(ctx, raw, limit); if err != nil { return nil, err }
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit { if ctx.Err() != nil { return nil, ctx.Err() }; return nil, errors.New("模型结果下载失败") }
	return data, nil
}
func (s *Server) resolveCanvasStage(ctx context.Context, stage string) (creativestudio.RuntimeModel, error) {
	if s == nil || s.store == nil { return creativestudio.RuntimeModel{}, errors.New("模型尚未配置或未验证") }
	resolved, err := s.store.ResolveStageModel(ctx, s.modelKeyDir, stage)
	if err != nil || strings.TrimSpace(resolved.Model) == "" || strings.TrimSpace(resolved.Endpoint) == "" || resolved.Secret == "" { return creativestudio.RuntimeModel{}, errors.New("模型尚未配置或未验证") }
	return resolved, nil
}
func (s *Server) resolveCanvasTextModel(ctx context.Context, requested string) (creativestudio.RuntimeModel, error) {
	try := func(stages []string, matchModel bool) (creativestudio.RuntimeModel, bool) {
		for _, stage := range stages {
			if resolved, err := s.resolveCanvasStage(ctx, stage); err == nil && (!matchModel || resolved.Model == requested) { return resolved, true }
		}
		return creativestudio.RuntimeModel{}, false
	}
	if requested != "" { if resolved, ok := try(canvasTextStageOrder, true); ok { return resolved, nil } }
	if resolved, ok := try(canvasTextFallback, false); ok { return resolved, nil }
	return creativestudio.RuntimeModel{}, errors.New("模型尚未配置或未验证")
}
func canvasUploadKey(prefix, taskID string, attempts, index int) *string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%s:%d:%d", prefix, taskID, attempts, index)))
	key := hex.EncodeToString(sum[:]); return &key
}
func canvasDetectImageMIME(data []byte) string {
	mime := http.DetectContentType(data)
	if mime == "image/png" || mime == "image/jpeg" || mime == "image/webp" { return mime }
	return ""
}
func (s *Server) canvasReadOwnedImage(ctx context.Context, userID, id string) ([]byte, string, error) {
	objects, err := canvasTaskObjects(s); if err != nil { return nil, "", err }
	res, stream, _, err := objects.OpenStream(ctx, userID, id, 0)
	if err != nil || res == nil || stream == nil || res.UserID != userID || res.Kind != "image" {
		if stream != nil { stream.Close() }; return nil, "", errors.New("参考图片不可用")
	}
	data, readErr := io.ReadAll(io.LimitReader(stream, canvasMaxImageBytes+1)); closeErr := stream.Close()
	if readErr != nil || closeErr != nil || len(data) == 0 || int64(len(data)) > canvasMaxImageBytes { return nil, "", errors.New("参考图片读取失败") }
	mime := strings.ToLower(strings.TrimSpace(strings.Split(res.MimeType, ";")[0]))
	if mime != "image/png" && mime != "image/jpeg" && mime != "image/webp" { mime = canvasDetectImageMIME(data) }
	if mime == "" { return nil, "", errors.New("参考图片格式不支持") }
	return data, mime, nil
}
func (s *Server) canvasPresignOwnedRef(ctx context.Context, userID, id, kind string) (string, error) {
	objects, err := canvasTaskObjects(s); if err != nil { return "", err }
	res, link, err := objects.PresignDownloadURL(ctx, userID, id, "inline")
	if err != nil || res == nil || res.UserID != userID || link == "" || (res.Kind != "" && res.Kind != kind) { return "", errors.New("参考素材不可用") }
	return link, nil
}
func (s *Server) canvasStoreMedia(ctx context.Context, userID, taskID, kind, fileName, mime string, attempts, width, height int, body io.Reader, size int64) (*model.Resource, error) {
	objects, err := canvasTaskObjects(s); if err != nil { return nil, err }
	key := canvasUploadKey(kind, taskID, attempts, 0)
	res, _, err := objects.StoreStream(ctx, userID, kind, fileName, mime, size, width, height, 0, body, key)
	if err != nil || res == nil || res.UserID != userID || res.ID == "" { if ctx.Err() != nil { return nil, ctx.Err() }; return nil, errors.New("素材保存失败") }
	return res, nil
}
func (s *Server) updateCanvasTaskProgress(ctx context.Context, userID, taskID string, progress int, stage string) {
	if s == nil || s.tasks == nil || s.tasks.db == nil || taskID == "" { return }
	_ = s.tasks.db.WithContext(context.WithoutCancel(ctx)).Model(&canvasTaskRow{}).
		Where("id = ? AND user_id = ? AND status = ?", taskID, userID, "running").
		Updates(map[string]any{"progress": progress, "stage": stage, "updated_at": time.Now().UTC()}).Error
}
func (s *Server) execCanvasText(ctx context.Context, userID string, row canvasTaskRow, input canvasTaskInput, prompt, requested string) (canvasTaskExecResult, error) {
	resolved, err := s.resolveCanvasTextModel(ctx, requested); if err != nil { return canvasTaskExecResult{}, err }
	refIDs, err := extractCanvasRefIDs(input.ReferenceImages); if err != nil { return canvasTaskExecResult{}, err }
	messages := make([]any, 0, len(input.TextHistory)+3)
	system := strings.TrimSpace(input.SystemPrompt); if system == "" { system = canvasStringValue(input.Config["systemPrompt"]) }
	if system != "" { messages = append(messages, map[string]any{"role": "system", "content": system}) }
	for _, raw := range input.TextHistory {
		entry, ok := raw.(map[string]any); if !ok { continue }
		role := strings.ToLower(strings.TrimSpace(canvasStringValue(entry["role"])))
		if role != "user" && role != "assistant" && role != "system" { continue }
		content := entry["content"]
		if text, ok := content.(string); ok { text = strings.TrimSpace(text); if text == "" { continue }; content = text } else if content == nil { continue }
		messages = append(messages, map[string]any{"role": role, "content": content})
	}
	if len(refIDs) > 0 {
		parts := make([]any, 0, len(refIDs)+1)
		if prompt != "" { parts = append(parts, map[string]any{"type": "text", "text": prompt}) }
		for _, id := range refIDs {
			data, mime, readErr := s.canvasReadOwnedImage(ctx, userID, id); if readErr != nil { return canvasTaskExecResult{}, readErr }
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)}})
		}
		messages = append(messages, map[string]any{"role": "user", "content": parts})
	} else if prompt != "" { messages = append(messages, map[string]any{"role": "user", "content": prompt}) }
	if len(messages) == 0 { return canvasTaskExecResult{}, errors.New("缺少提示词") }
	s.updateCanvasTaskProgress(ctx, userID, row.ID, 30, "requesting")
	payload, err := json.Marshal(map[string]any{"model": resolved.Model, "messages": messages, "stream": false})
	if err != nil { return canvasTaskExecResult{}, errors.New("任务输入格式无效") }
	var out struct { Choices []struct { Message struct { Content string `json:"content"` } `json:"message"` } `json:"choices"` }
	if err := s.canvasRequestJSON(ctx, http.MethodPost, strings.TrimRight(resolved.Endpoint, "/")+"/chat/completions", resolved.Secret, "application/json", bytes.NewReader(payload), 1<<20, &out); err != nil { return canvasTaskExecResult{}, err }
	if len(out.Choices) == 0 { return canvasTaskExecResult{}, errors.New("模型服务响应无效") }
	content := strings.TrimSpace(out.Choices[0].Message.Content); if content == "" { return canvasTaskExecResult{}, errors.New("模型返回内容为空") }
	s.updateCanvasTaskProgress(ctx, userID, row.ID, 90, "finalizing")
	return canvasTaskExecResult{Text: content, Result: map[string]any{"mode": "text", "text": content}}, nil
}
func canvasImageSize(config map[string]any) string {
	raw := canvasStringValue(config["size"])
	switch raw {
	case "16:9", "4:3": return "1536x1024"
	case "9:16", "3:4": return "1024x1536"
	case "1:1": return "1024x1024"
	}
	if canvasSizePattern.MatchString(raw) { return raw }
	return "1024x1024"
}
func isCanvasGPTImageModel(name string) bool { return strings.HasPrefix(name, "gptfree-pool/gpt-image-") || strings.HasPrefix(name, "gpt-image-") }
func (s *Server) canvasMultipartEdit(ctx context.Context, userID, modelName, prompt, size string, refIDs []string, maskID string) (*bytes.Buffer, string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, field := range [][2]string{{"model", modelName}, {"prompt", prompt}, {"size", size}} {
		if err := writer.WriteField(field[0], field[1]); err != nil { return nil, "", errors.New("参考图请求构造失败") }
	}
	for index, id := range refIDs {
		data, mime, err := s.canvasReadOwnedImage(ctx, userID, id); if err != nil { return nil, "", err }
		ext := ".png"; if mime == "image/jpeg" { ext = ".jpg" } else if mime == "image/webp" { ext = ".webp" }
		part, err := writer.CreateFormFile("image", fmt.Sprintf("ref-%d%s", index+1, ext)); if err != nil { return nil, "", errors.New("参考图请求构造失败") }
		if _, err := part.Write(data); err != nil { return nil, "", errors.New("参考图请求构造失败") }
	}
	if strings.TrimSpace(maskID) != "" {
		data, mime, err := s.canvasReadOwnedImage(ctx, userID, maskID); if err != nil { return nil, "", err }
		ext := ".png"; if mime == "image/jpeg" { ext = ".jpg" } else if mime == "image/webp" { ext = ".webp" }
		part, err := writer.CreateFormFile("mask", "mask"+ext); if err != nil { return nil, "", errors.New("遮罩图请求构造失败") }
		if _, err := part.Write(data); err != nil { return nil, "", errors.New("遮罩图请求构造失败") }
	}
	if err := writer.Close(); err != nil { return nil, "", errors.New("参考图请求构造失败") }
	return &body, writer.FormDataContentType(), nil
}
func (s *Server) execCanvasImage(ctx context.Context, userID string, row canvasTaskRow, input canvasTaskInput, prompt string) (canvasTaskExecResult, error) {
	if err := requireCanvasObjects(s); err != nil { return canvasTaskExecResult{}, err }
	if prompt == "" { return canvasTaskExecResult{}, errors.New("缺少提示词") }
	refIDs, err := extractCanvasRefIDs(input.ReferenceImages); if err != nil { return canvasTaskExecResult{}, err }
	maskID := ""
	if input.Mask != nil {
		maskIDs, maskErr := extractCanvasRefIDs([]any{input.Mask}); if maskErr != nil { return canvasTaskExecResult{}, maskErr }
		if len(maskIDs) == 1 { maskID = maskIDs[0] }
	}
	stage := "image_generate"; if len(refIDs) > 0 { stage = "image_edit" }
	resolved, err := s.resolveCanvasStage(ctx, stage); if err != nil { return canvasTaskExecResult{}, err }
	size, target := canvasImageSize(input.Config), strings.TrimRight(resolved.Endpoint, "/")
	var body io.Reader; contentType := "application/json"
	if len(refIDs) == 0 {
		target += "/images/generations"
		payload := map[string]any{"model": resolved.Model, "prompt": prompt, "size": size}
		if !isCanvasGPTImageModel(resolved.Model) { payload["response_format"] = "b64_json" }; encoded, _ := json.Marshal(payload); body = bytes.NewReader(encoded)
	} else if isCanvasGPTImageModel(resolved.Model) {
		target += "/images/edits"
		form, formType, formErr := s.canvasMultipartEdit(ctx, userID, resolved.Model, prompt, size, refIDs, maskID)
		if formErr != nil { return canvasTaskExecResult{}, formErr }
		body, contentType = form, formType
	} else if resolved.Model == "doubao-seedream-5-0-pro" {
		target += "/images/generations"
		links := make([]string, 0, len(refIDs))
		for _, id := range refIDs {
			link, linkErr := s.canvasPresignOwnedRef(ctx, userID, id, "image"); if linkErr != nil { return canvasTaskExecResult{}, linkErr }
			links = append(links, link)
		}
		var image any = links; if len(links) == 1 { image = links[0] }
		encoded, _ := json.Marshal(map[string]any{"model": resolved.Model, "prompt": prompt, "size": size, "response_format": "b64_json", "image": image}); body = bytes.NewReader(encoded)
	} else { return canvasTaskExecResult{}, errors.New("当前模型不支持参考图编辑") }
	s.updateCanvasTaskProgress(ctx, userID, row.ID, 30, "requesting")
	var out struct { Data []struct { Base64 string `json:"b64_json"`; URL string `json:"url"` } `json:"data"` }
	if err := s.canvasRequestJSON(ctx, http.MethodPost, target, resolved.Secret, contentType, body, 24<<20, &out); err != nil { return canvasTaskExecResult{}, err }
	if len(out.Data) == 0 { return canvasTaskExecResult{}, errors.New("模型服务响应无效") }
	var image []byte
	if out.Data[0].Base64 != "" {
		decoded, decodeErr := base64.StdEncoding.DecodeString(out.Data[0].Base64); if decodeErr != nil { return canvasTaskExecResult{}, errors.New("模型服务响应无效") }; image = decoded
	} else if out.Data[0].URL != "" {
		image, err = s.canvasDownloadBytes(ctx, out.Data[0].URL, canvasMaxImageBytes); if err != nil { return canvasTaskExecResult{}, err }
	} else { return canvasTaskExecResult{}, errors.New("模型服务响应无效") }
	if len(image) == 0 || int64(len(image)) > canvasMaxImageBytes { return canvasTaskExecResult{}, errors.New("模型返回的图片无效") }
	mime := canvasDetectImageMIME(image); if mime == "" { return canvasTaskExecResult{}, errors.New("模型返回的图片格式不支持") }
	width, height := 0, 0
	if cfg, _, decodeErr := stdimage.DecodeConfig(bytes.NewReader(image)); decodeErr == nil { width, height = cfg.Width, cfg.Height }
	s.updateCanvasTaskProgress(ctx, userID, row.ID, 80, "storing")
	res, err := s.canvasStoreMedia(ctx, userID, row.ID, "image", "canvas-image", mime, row.Attempts, width, height, bytes.NewReader(image), int64(len(image)))
	if err != nil { return canvasTaskExecResult{}, err }
	imageResult := map[string]any{"dataUrl": "", "url": "/api/resources/" + res.ID + "/file", "storageKey": "resource:" + res.ID, "mimeType": mime, "bytes": len(image)}
	if width > 0 { imageResult["width"] = width }
	if height > 0 { imageResult["height"] = height }
	return canvasTaskExecResult{
		Outputs: []canvasTaskOutput{{OutputIndex: 0, MediaType: "image", ResourceID: res.ID, MaterializedAssetID: canvasTaskAssetID(res.ID)}},
		Result: map[string]any{"mode": "image", "images": []any{imageResult}},
	}, nil
}
func canvasVideoRatio(raw string) string {
	trimmed := strings.TrimSpace(raw)
	switch trimmed { case "16:9", "9:16", "1:1", "4:3", "3:4", "adaptive": return trimmed }
	return "16:9"
}
func canvasVideoDuration(value any) int {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(value)), 64); if err != nil { return 5 }
	n := int(parsed); if n < 4 { return 4 }; if n > 15 { return 15 }; return n
}
func canvasGenerateAudio(value any) bool {
	if b, ok := value.(bool); ok { return b }
	s, ok := value.(string); return !ok || !strings.EqualFold(strings.TrimSpace(s), "false")
}
func canvasVideoResolution(value any) string {
	if value == nil { return "" }
	switch raw := strings.ToLower(strings.TrimSpace(fmt.Sprint(value))); raw { case "480", "480p": return "480p"; case "720", "720p": return "720p"; case "1080", "1080p": return "1080p" }
	return ""
}
func (s *Server) execCanvasVideo(ctx context.Context, userID string, row canvasTaskRow, input canvasTaskInput, prompt, requested string) (canvasTaskExecResult, error) {
	if err := requireCanvasObjects(s); err != nil { return canvasTaskExecResult{}, err }
	resolved, err := s.resolveCanvasStage(ctx, "video_generate"); if err != nil { return canvasTaskExecResult{}, err }
	modelName := resolved.Model
	if requested == managedVideoSeriesModel || requested == managedVideoFlashModel { modelName = requested } else if requested != "" && requested != modelName { return canvasTaskExecResult{}, errors.New("当前模型未配置") }
	imageIDs, err := extractCanvasRefIDs(input.ReferenceImages); if err != nil { return canvasTaskExecResult{}, err }
	videoIDs, err := extractCanvasRefIDs(input.ReferenceVideos); if err != nil { return canvasTaskExecResult{}, err }
	if prompt == "" && len(imageIDs) == 0 && len(videoIDs) == 0 { return canvasTaskExecResult{}, errors.New("缺少提示词") }
	operation := strings.ToLower(strings.TrimSpace(input.Operation)); if operation == "" { operation = strings.ToLower(strings.TrimSpace(row.Operation)) }
	content := make([]any, 0, len(imageIDs)+len(videoIDs)+1)
	if prompt != "" { content = append(content, map[string]any{"type": "text", "text": prompt}) }
	for index, id := range imageIDs {
		link, linkErr := s.canvasPresignOwnedRef(ctx, userID, id, "image"); if linkErr != nil { return canvasTaskExecResult{}, linkErr }
		role := "reference_image"
		if len(imageIDs) == 1 && len(videoIDs) == 0 { role = "first_frame" } else if len(imageIDs) == 2 && operation == "first_last_frame" {
			role = "first_frame"; if index != 0 { role = "last_frame" }
		}
		content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{"url": link}, "role": role})
	}
	for _, id := range videoIDs {
		link, linkErr := s.canvasPresignOwnedRef(ctx, userID, id, "video"); if linkErr != nil { return canvasTaskExecResult{}, linkErr }
		content = append(content, map[string]any{"type": "video_url", "video_url": map[string]string{"url": link}, "role": "reference_video"})
	}
	payload := map[string]any{"model": modelName, "content": content, "ratio": canvasVideoRatio(canvasStringValue(input.Config["size"])),
		"duration": canvasVideoDuration(input.Config["videoSeconds"]), "generate_audio": canvasGenerateAudio(input.Config["videoGenerateAudio"]), "watermark": false}
	resolution := canvasVideoResolution(input.Config["vquality"])
	if resolution != "" { payload["resolution"] = resolution }
	if len(videoIDs) > 0 || operation == "reference_to_video" || operation == "video_edit" || len(imageIDs) > 2 || (len(imageIDs) == 2 && operation != "first_last_frame") {
		omniType := "reference"; if operation == "video_edit" { omniType = "edit" }
		payload["omni_reference_task_type"] = omniType
		if resolution == "" { payload["resolution"] = "720p" }
	}
	endpoint := strings.TrimRight(resolved.Endpoint, "/") + "/contents/generations/tasks"
	encoded, _ := json.Marshal(payload)
	progress := 20
	var lastErr error
	for attempt := 0; attempt <= canvasVideoRateLimitRetries; attempt++ {
		if attempt > 0 {
			s.updateCanvasTaskProgress(ctx, userID, row.ID, progress, "rate_limit_backoff")
			if err := waitCanvasRateLimitBackoff(ctx, s.canvasRetryBackoff()*time.Duration(attempt)); err != nil { return canvasTaskExecResult{}, err }
		}
		progress = 20
		s.updateCanvasTaskProgress(ctx, userID, row.ID, progress, "submitting")
		var submitted struct { ID string `json:"id"` }
		if err := s.canvasRequestJSON(ctx, http.MethodPost, endpoint, resolved.Secret, "application/json", bytes.NewReader(encoded), 1<<20, &submitted); err != nil {
			if ctx.Err() != nil { return canvasTaskExecResult{}, ctx.Err() }
			var httpErr *canvasUpstreamHTTPError
			if errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusTooManyRequests {
				metrics.canvasTasksRateLimited.Add(1)
				if attempt < canvasVideoRateLimitRetries {
					lastErr = err
					continue
				}
			}
			return canvasTaskExecResult{}, err
		}
		upstreamID := strings.TrimSpace(submitted.ID)
		if upstreamID == "" || len(upstreamID) > 256 || strings.ContainsAny(upstreamID, "/?#\\ \t\r\n") { return canvasTaskExecResult{}, errors.New("模型服务响应无效") }
		if s.tasks != nil && s.tasks.db != nil {
			if err := s.tasks.db.WithContext(context.WithoutCancel(ctx)).Model(&canvasTaskRow{}).Where("id = ? AND user_id = ?", row.ID, userID).
				Updates(map[string]any{"external_task_id": upstreamID, "updated_at": time.Now().UTC()}).Error; err != nil {
				return canvasTaskExecResult{}, errors.New("任务状态保存失败")
			}
		}
		progress = 30
		result, err := s.pollCanvasVideoResult(ctx, userID, row, resolved, upstreamID)
		if err == nil { return result, nil }
		if ctx.Err() != nil { return canvasTaskExecResult{}, ctx.Err() }
		var failure *canvasVideoFailure
		if errors.As(err, &failure) && isCanvasRateLimitError(failure.Code, failure.Message) {
			metrics.canvasTasksRateLimited.Add(1)
			if attempt < canvasVideoRateLimitRetries {
				lastErr = err
				continue
			}
		}
		return canvasTaskExecResult{}, err
	}
	if lastErr == nil { lastErr = errors.New("视频生成失败") }
	return canvasTaskExecResult{}, lastErr
}
func canvasVideoTaskPollURL(resolved creativestudio.RuntimeModel, remoteTaskID string) string {
	return strings.TrimRight(resolved.Endpoint, "/") + "/contents/generations/tasks/" + url.PathEscape(remoteTaskID)
}
func (s *Server) pollCanvasVideoResult(ctx context.Context, userID string, row canvasTaskRow, resolved creativestudio.RuntimeModel, remoteTaskID string) (canvasTaskExecResult, error) {
	s.updateCanvasTaskProgress(ctx, userID, row.ID, 30, "generating")
	return s.awaitCanvasVideo(ctx, userID, row, resolved, canvasVideoTaskPollURL(resolved, remoteTaskID))
}
func (s *Server) resumeCanvasVideo(ctx context.Context, userID string, row canvasTaskRow) (canvasTaskExecResult, error) {
	if err := requireCanvasObjects(s); err != nil { return canvasTaskExecResult{}, err }
	resolved, err := s.resolveCanvasStage(ctx, "video_generate"); if err != nil { return canvasTaskExecResult{}, err }
	remoteTaskID := strings.TrimSpace(row.ExternalTaskID)
	if remoteTaskID == "" { return canvasTaskExecResult{}, errors.New("缺少上游任务编号") }
	return s.pollCanvasVideoResult(ctx, userID, row, resolved, remoteTaskID)
}
func (s *Server) awaitCanvasVideo(ctx context.Context, userID string, row canvasTaskRow, resolved creativestudio.RuntimeModel, pollURL string) (canvasTaskExecResult, error) {
	progress := 30
	for {
		var status struct {
			Status string `json:"status"`; VideoURL string `json:"video_url"`; Content struct { VideoURL string `json:"video_url"` } `json:"content"`
			Error json.RawMessage `json:"error"`; Message string `json:"message"`
		}
		if err := s.canvasRequestJSON(ctx, http.MethodGet, pollURL, resolved.Secret, "", nil, 1<<20, &status); err != nil { return canvasTaskExecResult{}, err }
		switch strings.ToLower(strings.TrimSpace(status.Status)) {
		case "succeeded":
			link := strings.TrimSpace(status.Content.VideoURL); if link == "" { link = strings.TrimSpace(status.VideoURL) }
			if link == "" { return canvasTaskExecResult{}, errors.New("模型服务响应无效") }
			return s.saveCanvasVideoResult(ctx, userID, row, link)
		case "failed":
			code, message := canvasParseErrorValue(status.Error)
			if message == "" { message = strings.TrimSpace(status.Message) }
			return canvasTaskExecResult{}, &canvasVideoFailure{Code: code, Message: message, Reason: sanitizeCanvasUpstreamReason(code, message)}
		case "cancelled", "canceled": return canvasTaskExecResult{}, errors.New("视频生成已取消")
		}
		if progress < 90 { progress += 5; if progress > 90 { progress = 90 } }
		s.updateCanvasTaskProgress(ctx, userID, row.ID, progress, "generating")
		timer := time.NewTimer(s.canvasPollInterval())
		select {
		case <-ctx.Done(): timer.Stop(); return canvasTaskExecResult{}, ctx.Err()
		case <-timer.C:
		}
	}
}
func (s *Server) saveCanvasVideoResult(ctx context.Context, userID string, row canvasTaskRow, link string) (canvasTaskExecResult, error) {
	s.updateCanvasTaskProgress(ctx, userID, row.ID, 85, "storing")
	resp, err := s.canvasOpenDownload(ctx, link, canvasMaxVideoBytes); if err != nil { return canvasTaskExecResult{}, err }
	defer resp.Body.Close()
	objects, err := canvasTaskObjects(s); if err != nil { return canvasTaskExecResult{}, err }
	key := canvasUploadKey("video", row.ID, row.Attempts, 0)
	var size int64; var body io.Reader
	if resp.ContentLength > 0 {
		size = resp.ContentLength; body = io.LimitReader(resp.Body, size+1)
	} else {
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, canvasMaxVideoBytes+1))
		if readErr != nil || len(data) == 0 || int64(len(data)) > canvasMaxVideoBytes { return canvasTaskExecResult{}, errors.New("模型结果下载失败") }
		size = int64(len(data)); body = bytes.NewReader(data)
	}
	res, _, err := objects.StoreStream(ctx, userID, "video", "canvas-video.mp4", "video/mp4", size, 0, 0, 0, body, key)
	if err != nil || res == nil || res.UserID != userID || res.ID == "" { if ctx.Err() != nil { return canvasTaskExecResult{}, ctx.Err() }; return canvasTaskExecResult{}, errors.New("素材保存失败") }
	return canvasTaskExecResult{
		Outputs: []canvasTaskOutput{{OutputIndex: 0, MediaType: "video", ResourceID: res.ID, MaterializedAssetID: canvasTaskAssetID(res.ID)}},
		Result: map[string]any{"mode": "video", "video": map[string]any{"dataUrl": "", "url": "/api/resources/" + res.ID + "/file",
			"storageKey": "resource:" + res.ID, "resourceId": res.ID, "mimeType": "video/mp4", "bytes": res.Size}},
	}, nil
}
func canvasDetectAudio(data []byte) (string, string) {
	mime := http.DetectContentType(data)
	if mime == "audio/wave" || mime == "audio/wav" || (len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE") { return "audio/wav", ".wav" }
	if mime == "audio/mpeg" || (len(data) >= 3 && string(data[:3]) == "ID3") || (len(data) >= 2 && data[0] == 0xFF && data[1]&0xE0 == 0xE0) { return "audio/mpeg", ".mp3" }
	if mime == "audio/ogg" { return "audio/ogg", ".ogg" }
	if mime == "audio/mp4" || mime == "video/mp4" { return "audio/mp4", ".m4a" }
	return "", ""
}
func (s *Server) execCanvasAudio(ctx context.Context, userID string, row canvasTaskRow, input canvasTaskInput, prompt string) (canvasTaskExecResult, error) {
	if err := requireCanvasObjects(s); err != nil { return canvasTaskExecResult{}, err }
	if prompt == "" { return canvasTaskExecResult{}, errors.New("缺少提示词") }
	resolved, err := s.resolveCanvasStage(ctx, "voice_generate"); if err != nil { return canvasTaskExecResult{}, err }
	voice := canvasStringValue(input.Config["audioVoice"]); if voice == "" || len(voice) > 64 { voice = "Cherry" }
	base, err := url.Parse(resolved.Endpoint); if err != nil || base == nil || base.Host == "" { return canvasTaskExecResult{}, errors.New("模型服务地址无效") }
	base.Path, base.RawQuery, base.Fragment = "/api/v1/services/aigc/multimodal-generation/generation", "", ""
	payload, _ := json.Marshal(map[string]any{"model": resolved.Model, "input": map[string]string{"text": prompt, "voice": voice, "language_type": "Chinese"}})
	s.updateCanvasTaskProgress(ctx, userID, row.ID, 30, "requesting")
	var out struct { Output struct { Audio struct { URL string `json:"url"` } `json:"audio"` } `json:"output"` }
	if err := s.canvasRequestJSON(ctx, http.MethodPost, base.String(), resolved.Secret, "application/json", bytes.NewReader(payload), 1<<20, &out); err != nil { return canvasTaskExecResult{}, err }
	link := strings.TrimSpace(out.Output.Audio.URL); if link == "" { return canvasTaskExecResult{}, errors.New("模型服务响应无效") }
	audio, err := s.canvasDownloadBytes(ctx, link, canvasMaxAudioBytes); if err != nil { return canvasTaskExecResult{}, err }
	mime, ext := canvasDetectAudio(audio); if mime == "" { return canvasTaskExecResult{}, errors.New("模型返回的音频格式不支持") }
	s.updateCanvasTaskProgress(ctx, userID, row.ID, 80, "storing")
	res, err := s.canvasStoreMedia(ctx, userID, row.ID, "audio", "voice"+ext, mime, row.Attempts, 0, 0, bytes.NewReader(audio), int64(len(audio)))
	if err != nil { return canvasTaskExecResult{}, err }
	return canvasTaskExecResult{
		Outputs: []canvasTaskOutput{{OutputIndex: 0, MediaType: "audio", ResourceID: res.ID, MaterializedAssetID: canvasTaskAssetID(res.ID)}},
		Result: map[string]any{"mode": "audio", "audio": map[string]any{"dataUrl": "", "url": "/api/resources/" + res.ID + "/file",
			"storageKey": "resource:" + res.ID, "resourceId": res.ID, "mimeType": mime, "bytes": len(audio)}},
	}, nil
}
