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
	"strings"
	"time"

	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/outbound"
)

const (
	canvasMaxImageBytes         = int64(16 << 20)
	canvasMaxAudioBytes         = int64(20 << 20)
	canvasMaxVideoBytes         = int64(512 << 20)
	canvasDefaultPoll           = 3 * time.Second
	canvasDefaultRetryBackoff   = 15 * time.Second
	canvasVideoRateLimitRetries = 2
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
	Mode            string         `json:"mode"`
	Prompt          string         `json:"prompt"`
	SystemPrompt    string         `json:"systemPrompt"`
	Operation       string         `json:"operation"`
	Config          map[string]any `json:"config"`
	TextHistory     []any          `json:"textHistory"`
	ReferenceImages []any          `json:"referenceImages"`
	ReferenceVideos []any          `json:"referenceVideos"`
	ReferenceAudios []any          `json:"referenceAudios"`
	Mask            any            `json:"mask"`
}

func canvasStringValue(value any) string { raw, _ := value.(string); return strings.TrimSpace(raw) }
func canvasTaskMode(taskType string) string {
	m := strings.TrimSpace(taskType)
	if mode, ok := canvasTaskModes[m]; ok {
		return mode
	}
	return strings.ToLower(m)
}
func (s *Server) executeCanvasTask(ctx context.Context, userID string, row canvasTaskRow) (canvasTaskExecResult, error) {
	if s == nil || s.store == nil {
		return canvasTaskExecResult{}, errors.New("模型服务尚未就绪")
	}
	var input canvasTaskInput
	if raw := strings.TrimSpace(row.InputJSON); raw != "" {
		if err := json.Unmarshal([]byte(raw), &input); err != nil {
			return canvasTaskExecResult{}, errors.New("任务输入格式无效")
		}
	}
	if input.Config == nil {
		input.Config = map[string]any{}
	}
	requested := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(row.Model), managedChannelID+"::"))
	if requested == "" {
		requested = strings.TrimSpace(strings.TrimPrefix(canvasStringValue(input.Config["model"]), managedChannelID+"::"))
	}
	prompt := strings.TrimSpace(input.Prompt)
	if prompt == "" {
		prompt = strings.TrimSpace(row.Prompt)
	}
	mode := strings.ToLower(strings.TrimSpace(input.Mode))
	if mode == "" {
		mode = canvasTaskMode(row.Type)
	}
	if mode == "text" {
		return s.execCanvasText(ctx, userID, row, input, prompt, requested)
	}
	if mode == "image" {
		return s.execCanvasImage(ctx, userID, row, input, prompt)
	}
	if mode == "video" {
		return s.execCanvasVideo(ctx, userID, row, input, prompt, requested)
	}
	if mode == "audio" {
		return s.execCanvasAudio(ctx, userID, row, input, prompt)
	}
	return canvasTaskExecResult{}, errors.New("不支持的任务类型")
}
func parseCanvasResourceRef(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if rest, ok := strings.CutPrefix(raw, "resource:"); ok {
		id := strings.TrimSpace(rest)
		return id, canvasID.MatchString(id)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	match := canvasResourcePath.FindStringSubmatch(u.Path)
	if match == nil {
		return "", false
	}
	return match[1], true
}
func extractCanvasRefIDs(items []any) ([]string, error) {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		if entry, ok := item.(map[string]any); ok {
			if len(entry) == 0 {
				continue
			}
			matched, hasValue := false, false
			for _, key := range []string{"storageKey", "url"} {
				raw := canvasStringValue(entry[key])
				if raw == "" {
					continue
				}
				hasValue = true
				if id, ok := parseCanvasResourceRef(raw); ok {
					ids = append(ids, id)
					matched = true
					break
				}
			}
			if !matched {
				if hasValue {
					return nil, errors.New("参考素材地址无效")
				}
				return nil, errors.New("参考素材尚未保存为资源")
			}
			continue
		}
		raw, ok := item.(string)
		if !ok {
			return nil, errors.New("参考素材格式无效")
		}
		if strings.TrimSpace(raw) == "" {
			continue
		}
		id, ok := parseCanvasResourceRef(raw)
		if !ok {
			return nil, errors.New("参考素材地址无效")
		}
		ids = append(ids, id)
	}
	return ids, nil
}
func canvasTaskObjects(s *Server) (taskObjectStore, error) {
	if s == nil || s.legacy == nil || s.legacy.objects == nil {
		return nil, errors.New("素材存储尚未就绪")
	}
	return s.legacy.objects, nil
}
func requireCanvasObjects(s *Server) error { _, err := canvasTaskObjects(s); return err }
func canvasLoopbackAllowed() bool {
	return strings.TrimSpace(os.Getenv("CREATIVE_ALLOW_LOOPBACK_MODELS")) == "1"
}
func isCanvasLoopbackEndpoint(u *url.URL) bool {
	if u == nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.RawPath != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return false
	}
	if u.Port() == "" && (u.Path == "" || u.Path == "/") {
		return false
	}
	return !strings.Contains(u.Path, "//") && !strings.Contains(u.Path, "..") && !strings.ContainsAny(u.Path, "\\ ")
}
func canvasNoRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
func (s *Server) validateCanvasUpstream(ctx context.Context, raw string) (bool, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || u.Host == "" || u.User != nil {
		return false, errors.New("模型服务地址无效")
	}
	if canvasLoopbackAllowed() && isCanvasLoopbackEndpoint(u) {
		return true, nil
	}
	if _, err := outbound.ValidateStrictPublicHTTPSURLContext(ctx, raw); err != nil {
		return false, errors.New("模型服务地址不符合安全策略")
	}
	return false, nil
}
func (s *Server) canvasHTTPClient(loopback, media bool) *http.Client {
	if s != nil && s.tasks != nil {
		if c := s.tasks.testHTTPClient(); c != nil {
			return c
		}
	}
	if loopback {
		return &http.Client{Timeout: 180 * time.Second, CheckRedirect: canvasNoRedirect}
	}
	if s != nil {
		if media && s.taskMediaClient != nil {
			return s.taskMediaClient
		}
		if !media && s.taskUpstreamClient != nil {
			return s.taskUpstreamClient
		}
	}
	timeout := 180 * time.Second
	if media {
		timeout = 10 * time.Minute
	}
	client := outbound.StrictPublicHTTPSClient(timeout)
	client.CheckRedirect = canvasNoRedirect
	return client
}
func (s *Server) canvasPollInterval() time.Duration {
	if s != nil && s.tasks != nil {
		if d := s.tasks.testPollDuration(); d > 0 {
			return d
		}
	}
	return canvasDefaultPoll
}
func (s *Server) canvasRetryBackoff() time.Duration {
	if s != nil && s.tasks != nil {
		if d := s.tasks.testRetryBackoff(); d > 0 {
			return d
		}
	}
	return canvasDefaultRetryBackoff
}
func waitCanvasRateLimitBackoff(ctx context.Context, delay time.Duration) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func canvasUploadKey(prefix, taskID string, attempts, index int) *string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%s:%d:%d", prefix, taskID, attempts, index)))
	key := hex.EncodeToString(sum[:])
	return &key
}
func canvasDetectImageMIME(data []byte) string {
	mime := http.DetectContentType(data)
	if mime == "image/png" || mime == "image/jpeg" || mime == "image/webp" {
		return mime
	}
	return ""
}
func (s *Server) canvasReadOwnedImage(ctx context.Context, userID, id string) ([]byte, string, error) {
	objects, err := canvasTaskObjects(s)
	if err != nil {
		return nil, "", err
	}
	res, stream, _, err := objects.OpenStream(ctx, userID, id, 0)
	if err != nil || res == nil || stream == nil || res.UserID != userID || res.Kind != "image" {
		if stream != nil {
			stream.Close()
		}
		return nil, "", errors.New("参考图片不可用")
	}
	data, readErr := io.ReadAll(io.LimitReader(stream, canvasMaxImageBytes+1))
	closeErr := stream.Close()
	if readErr != nil || closeErr != nil || len(data) == 0 || int64(len(data)) > canvasMaxImageBytes {
		return nil, "", errors.New("参考图片读取失败")
	}
	mime := strings.ToLower(strings.TrimSpace(strings.Split(res.MimeType, ";")[0]))
	if mime != "image/png" && mime != "image/jpeg" && mime != "image/webp" {
		mime = canvasDetectImageMIME(data)
	}
	if mime == "" {
		return nil, "", errors.New("参考图片格式不支持")
	}
	return data, mime, nil
}
func (s *Server) canvasPresignOwnedRef(ctx context.Context, userID, id, kind string) (string, error) {
	objects, err := canvasTaskObjects(s)
	if err != nil {
		return "", err
	}
	res, link, err := objects.PresignDownloadURL(ctx, userID, id, "inline")
	if err != nil || res == nil || res.UserID != userID || link == "" || (res.Kind != "" && res.Kind != kind) {
		return "", errors.New("参考素材不可用")
	}
	return link, nil
}
func (s *Server) canvasStoreMedia(ctx context.Context, userID, taskID, kind, fileName, mime string, attempts, width, height int, body io.Reader, size int64) (*model.Resource, error) {
	objects, err := canvasTaskObjects(s)
	if err != nil {
		return nil, err
	}
	key := canvasUploadKey(kind, taskID, attempts, 0)
	res, _, err := objects.StoreStream(ctx, userID, kind, fileName, mime, size, width, height, 0, body, key)
	if err != nil || res == nil || res.UserID != userID || res.ID == "" {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("素材保存失败")
	}
	return res, nil
}
func (s *Server) updateCanvasTaskProgress(ctx context.Context, userID, taskID string, progress int, stage string) {
	if s == nil || s.tasks == nil || s.tasks.db == nil || taskID == "" {
		return
	}
	_ = s.tasks.db.WithContext(context.WithoutCancel(ctx)).Model(&canvasTaskRow{}).
		Where("id = ? AND user_id = ? AND status = ?", taskID, userID, "running").
		Updates(map[string]any{"progress": progress, "stage": stage, "updated_at": time.Now().UTC()}).Error
}
func (s *Server) execCanvasText(ctx context.Context, userID string, row canvasTaskRow, input canvasTaskInput, prompt, requested string) (canvasTaskExecResult, error) {
	resolved, err := s.resolveCanvasTextModel(ctx, requested)
	if err != nil {
		return canvasTaskExecResult{}, err
	}
	refIDs, err := extractCanvasRefIDs(input.ReferenceImages)
	if err != nil {
		return canvasTaskExecResult{}, err
	}
	messages := make([]any, 0, len(input.TextHistory)+3)
	system := strings.TrimSpace(input.SystemPrompt)
	if system == "" {
		system = canvasStringValue(input.Config["systemPrompt"])
	}
	if system != "" {
		messages = append(messages, map[string]any{"role": "system", "content": system})
	}
	for _, raw := range input.TextHistory {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(canvasStringValue(entry["role"])))
		if role != "user" && role != "assistant" && role != "system" {
			continue
		}
		content := entry["content"]
		if text, ok := content.(string); ok {
			text = strings.TrimSpace(text)
			if text == "" {
				continue
			}
			content = text
		} else if content == nil {
			continue
		}
		messages = append(messages, map[string]any{"role": role, "content": content})
	}
	if len(refIDs) > 0 {
		parts := make([]any, 0, len(refIDs)+1)
		if prompt != "" {
			parts = append(parts, map[string]any{"type": "text", "text": prompt})
		}
		for _, id := range refIDs {
			data, mime, readErr := s.canvasReadOwnedImage(ctx, userID, id)
			if readErr != nil {
				return canvasTaskExecResult{}, readErr
			}
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)}})
		}
		messages = append(messages, map[string]any{"role": "user", "content": parts})
	} else if prompt != "" {
		messages = append(messages, map[string]any{"role": "user", "content": prompt})
	}
	if len(messages) == 0 {
		return canvasTaskExecResult{}, errors.New("缺少提示词")
	}
	s.updateCanvasTaskProgress(ctx, userID, row.ID, 30, "requesting")
	payload, err := json.Marshal(map[string]any{"model": resolved.Model, "messages": messages, "stream": false})
	if err != nil {
		return canvasTaskExecResult{}, errors.New("任务输入格式无效")
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := s.canvasRequestJSON(ctx, http.MethodPost, strings.TrimRight(resolved.Endpoint, "/")+"/chat/completions", resolved.Secret, "application/json", bytes.NewReader(payload), 1<<20, &out); err != nil {
		return canvasTaskExecResult{}, err
	}
	if len(out.Choices) == 0 {
		return canvasTaskExecResult{}, errors.New("模型服务响应无效")
	}
	content := strings.TrimSpace(out.Choices[0].Message.Content)
	if content == "" {
		return canvasTaskExecResult{}, errors.New("模型返回内容为空")
	}
	s.updateCanvasTaskProgress(ctx, userID, row.ID, 90, "finalizing")
	return canvasTaskExecResult{Text: content, Result: map[string]any{"mode": "text", "text": content}}, nil
}
func canvasImageSize(config map[string]any) string {
	raw := canvasStringValue(config["size"])
	switch raw {
	case "16:9", "4:3":
		return "1536x1024"
	case "9:16", "3:4":
		return "1024x1536"
	case "1:1":
		return "1024x1024"
	}
	if canvasSizePattern.MatchString(raw) {
		return raw
	}
	return "1024x1024"
}
func isCanvasGPTImageModel(name string) bool {
	return strings.HasPrefix(name, "gptfree-pool/gpt-image-") || strings.HasPrefix(name, "gpt-image-")
}
func (s *Server) canvasMultipartEdit(ctx context.Context, userID, modelName, prompt, size string, refIDs []string, maskID string) (*bytes.Buffer, string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, field := range [][2]string{{"model", modelName}, {"prompt", prompt}, {"size", size}} {
		if err := writer.WriteField(field[0], field[1]); err != nil {
			return nil, "", errors.New("参考图请求构造失败")
		}
	}
	for index, id := range refIDs {
		data, mime, err := s.canvasReadOwnedImage(ctx, userID, id)
		if err != nil {
			return nil, "", err
		}
		ext := ".png"
		if mime == "image/jpeg" {
			ext = ".jpg"
		} else if mime == "image/webp" {
			ext = ".webp"
		}
		part, err := writer.CreateFormFile("image", fmt.Sprintf("ref-%d%s", index+1, ext))
		if err != nil {
			return nil, "", errors.New("参考图请求构造失败")
		}
		if _, err := part.Write(data); err != nil {
			return nil, "", errors.New("参考图请求构造失败")
		}
	}
	if strings.TrimSpace(maskID) != "" {
		data, mime, err := s.canvasReadOwnedImage(ctx, userID, maskID)
		if err != nil {
			return nil, "", err
		}
		ext := ".png"
		if mime == "image/jpeg" {
			ext = ".jpg"
		} else if mime == "image/webp" {
			ext = ".webp"
		}
		part, err := writer.CreateFormFile("mask", "mask"+ext)
		if err != nil {
			return nil, "", errors.New("遮罩图请求构造失败")
		}
		if _, err := part.Write(data); err != nil {
			return nil, "", errors.New("遮罩图请求构造失败")
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", errors.New("参考图请求构造失败")
	}
	return &body, writer.FormDataContentType(), nil
}
func (s *Server) execCanvasImage(ctx context.Context, userID string, row canvasTaskRow, input canvasTaskInput, prompt string) (canvasTaskExecResult, error) {
	if err := requireCanvasObjects(s); err != nil {
		return canvasTaskExecResult{}, err
	}
	if prompt == "" {
		return canvasTaskExecResult{}, errors.New("缺少提示词")
	}
	refIDs, err := extractCanvasRefIDs(input.ReferenceImages)
	if err != nil {
		return canvasTaskExecResult{}, err
	}
	maskID := ""
	if input.Mask != nil {
		maskIDs, maskErr := extractCanvasRefIDs([]any{input.Mask})
		if maskErr != nil {
			return canvasTaskExecResult{}, maskErr
		}
		if len(maskIDs) == 1 {
			maskID = maskIDs[0]
		}
	}
	var maskSource, maskImage stdimage.Image
	if maskID != "" {
		if len(refIDs) != 1 {
			return canvasTaskExecResult{}, errors.New("局部重绘需要一张原图和一张蒙版")
		}
		maskSource, maskImage, err = s.loadCanvasMaskInputs(ctx, userID, refIDs[0], maskID)
		if err != nil {
			return canvasTaskExecResult{}, err
		}
	}
	stage := "image_generate"
	if len(refIDs) > 0 {
		stage = "image_edit"
	}
	resolved, err := s.resolveCanvasStage(ctx, stage)
	if err != nil {
		return canvasTaskExecResult{}, err
	}
	size, target := canvasImageSize(input.Config), strings.TrimRight(resolved.Endpoint, "/")
	var body io.Reader
	contentType := "application/json"
	if len(refIDs) == 0 {
		target += "/images/generations"
		payload := map[string]any{"model": resolved.Model, "prompt": prompt, "size": size}
		if !isCanvasGPTImageModel(resolved.Model) {
			payload["response_format"] = "b64_json"
		}
		encoded, _ := json.Marshal(payload)
		body = bytes.NewReader(encoded)
	} else if isCanvasGPTImageModel(resolved.Model) {
		target += "/images/edits"
		form, formType, formErr := s.canvasMultipartEdit(ctx, userID, resolved.Model, prompt, size, refIDs, maskID)
		if formErr != nil {
			return canvasTaskExecResult{}, formErr
		}
		body, contentType = form, formType
	} else if resolved.Model == "doubao-seedream-5-0-pro" {
		target += "/images/generations"
		links := make([]string, 0, len(refIDs))
		for _, id := range refIDs {
			link, linkErr := s.canvasPresignOwnedRef(ctx, userID, id, "image")
			if linkErr != nil {
				return canvasTaskExecResult{}, linkErr
			}
			links = append(links, link)
		}
		var image any = links
		if len(links) == 1 {
			image = links[0]
		}
		encoded, _ := json.Marshal(map[string]any{"model": resolved.Model, "prompt": prompt, "size": size, "response_format": "b64_json", "image": image})
		body = bytes.NewReader(encoded)
	} else {
		return canvasTaskExecResult{}, errors.New("当前模型不支持参考图编辑")
	}
	s.updateCanvasTaskProgress(ctx, userID, row.ID, 30, "requesting")
	var out struct {
		Data []struct {
			Base64 string `json:"b64_json"`
			URL    string `json:"url"`
		} `json:"data"`
	}
	if err := s.canvasRequestJSON(ctx, http.MethodPost, target, resolved.Secret, contentType, body, 24<<20, &out); err != nil {
		return canvasTaskExecResult{}, err
	}
	if len(out.Data) == 0 {
		return canvasTaskExecResult{}, errors.New("模型服务响应无效")
	}
	var image []byte
	if out.Data[0].Base64 != "" {
		decoded, decodeErr := base64.StdEncoding.DecodeString(out.Data[0].Base64)
		if decodeErr != nil {
			return canvasTaskExecResult{}, errors.New("模型服务响应无效")
		}
		image = decoded
	} else if out.Data[0].URL != "" {
		image, err = s.canvasDownloadBytes(ctx, out.Data[0].URL, canvasMaxImageBytes)
		if err != nil {
			return canvasTaskExecResult{}, err
		}
	} else {
		return canvasTaskExecResult{}, errors.New("模型服务响应无效")
	}
	if len(image) == 0 || int64(len(image)) > canvasMaxImageBytes {
		return canvasTaskExecResult{}, errors.New("模型返回的图片无效")
	}
	if maskImage != nil {
		image, err = compositeCanvasMaskResult(ctx, maskSource, maskImage, image)
		if err != nil {
			return canvasTaskExecResult{}, err
		}
	}
	mime := canvasDetectImageMIME(image)
	if mime == "" {
		return canvasTaskExecResult{}, errors.New("模型返回的图片格式不支持")
	}
	width, height := 0, 0
	if cfg, _, decodeErr := stdimage.DecodeConfig(bytes.NewReader(image)); decodeErr == nil {
		width, height = cfg.Width, cfg.Height
	}
	s.updateCanvasTaskProgress(ctx, userID, row.ID, 80, "storing")
	res, err := s.canvasStoreMedia(ctx, userID, row.ID, "image", "canvas-image", mime, row.Attempts, width, height, bytes.NewReader(image), int64(len(image)))
	if err != nil {
		return canvasTaskExecResult{}, err
	}
	imageResult := map[string]any{"dataUrl": "", "url": "/api/resources/" + res.ID + "/file", "storageKey": "resource:" + res.ID, "mimeType": mime, "bytes": len(image)}
	if width > 0 {
		imageResult["width"] = width
	}
	if height > 0 {
		imageResult["height"] = height
	}
	return canvasTaskExecResult{
		Outputs: []canvasTaskOutput{{OutputIndex: 0, MediaType: "image", ResourceID: res.ID, MaterializedAssetID: canvasTaskAssetID(res.ID)}},
		Result:  map[string]any{"mode": "image", "images": []any{imageResult}},
	}, nil
}
