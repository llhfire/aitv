package creativepreview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/protocol"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func canvasVideoRatio(raw string) string {
	trimmed := strings.TrimSpace(raw)
	switch trimmed {
	case "16:9", "9:16", "1:1", "4:3", "3:4", "adaptive":
		return trimmed
	}
	return "16:9"
}
func canvasVideoDuration(value any) int {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(value)), 64)
	if err != nil {
		return 5
	}
	n := int(parsed)
	if n < 4 {
		return 4
	}
	if n > 15 {
		return 15
	}
	return n
}
func canvasGenerateAudio(value any) bool {
	if b, ok := value.(bool); ok {
		return b
	}
	s, ok := value.(string)
	return !ok || !strings.EqualFold(strings.TrimSpace(s), "false")
}
func canvasVideoResolution(value any) string {
	if value == nil {
		return ""
	}
	switch raw := strings.ToLower(strings.TrimSpace(fmt.Sprint(value))); raw {
	case "480", "480p":
		return "480p"
	case "720", "720p":
		return "720p"
	case "1080", "1080p":
		return "1080p"
	}
	return ""
}
func canvasVideoEditIntent(operation string) bool {
	switch operation {
	case "video_edit", "inpaint", "replace_element", "style_transfer":
		return true
	}
	return false
}
func canvasSub2APIInteger(value any) (int, error) {
	switch v := value.(type) {
	case nil:
		return 0, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v {
			return 0, errors.New("视频时长必须为整数秒")
		}
		return int(v), nil
	case float32:
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) || math.Trunc(float64(v)) != float64(v) {
			return 0, errors.New("视频时长必须为整数秒")
		}
		return int(v), nil
	case int:
		return v, nil
	case int64:
		return int(v), nil
	case json.Number:
		n, err := strconv.Atoi(strings.TrimSpace(string(v)))
		if err != nil {
			return 0, errors.New("视频时长必须为整数秒")
		}
		return n, nil
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return 0, nil
		}
		n, err := strconv.Atoi(trimmed)
		if err != nil {
			return 0, errors.New("视频时长必须为整数秒")
		}
		return n, nil
	default:
		return 0, errors.New("视频时长必须为整数秒")
	}
}
func canvasSub2APIResolution(value any) string {
	if value == nil {
		return ""
	}
	raw := strings.ToLower(strings.TrimSpace(fmt.Sprint(value)))
	switch raw {
	case "720", "720p":
		return "720p"
	case "1080", "1080p":
		return "1080p"
	case "480", "480p":
		return "480p"
	case "":
		return ""
	default:
		return raw
	}
}
func canvasSub2APIGenerateAudio(value any) *bool {
	if value == nil {
		return nil
	}
	if b, ok := value.(bool); ok {
		return &b
	}
	if s, ok := value.(string); ok {
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "false":
			v := false
			return &v
		case "true":
			v := true
			return &v
		}
	}
	return nil
}
func canvasSub2APIRatio(value any) string {
	if value == nil {
		return ""
	}
	raw := strings.ToLower(strings.TrimSpace(fmt.Sprint(value)))
	if raw == "<nil>" || raw == "" {
		return ""
	}
	return raw
}
func (s *Server) resolveCanvasVideoStage(ctx context.Context, operation string) (creativestudio.RuntimeModel, string, error) {
	resolved, err := s.resolveCanvasStage(ctx, "video_generate")
	if err != nil {
		return creativestudio.RuntimeModel{}, "", err
	}
	if canvasVideoEditIntent(operation) {
		editResolved, editErr := s.resolveCanvasStage(ctx, "video_edit")
		if editErr == nil && editResolved.VideoProtocol == protocol.Sub2APIVideoProtocol {
			return editResolved, "video_edit", nil
		}
	}
	return resolved, "video_generate", nil
}
func (s *Server) execCanvasVideo(ctx context.Context, userID string, row canvasTaskRow, input canvasTaskInput, prompt, requested string) (canvasTaskExecResult, error) {
	if err := requireCanvasObjects(s); err != nil {
		return canvasTaskExecResult{}, err
	}
	operation := strings.ToLower(strings.TrimSpace(input.Operation))
	if operation == "" {
		operation = strings.ToLower(strings.TrimSpace(row.Operation))
	}
	resolved, stage, err := s.resolveCanvasVideoStage(ctx, operation)
	if err != nil {
		return canvasTaskExecResult{}, err
	}
	upstreamStage := ""
	if stage == "video_edit" {
		upstreamStage = "video_edit"
	}
	modelName := resolved.Model
	if requested == managedVideoSeriesModel || requested == managedVideoFlashModel {
		modelName = requested
	} else if requested != "" && requested != modelName {
		return canvasTaskExecResult{}, errors.New("当前模型未配置")
	}
	imageIDs, err := extractCanvasRefIDs(input.ReferenceImages)
	if err != nil {
		return canvasTaskExecResult{}, err
	}
	videoIDs, err := extractCanvasRefIDs(input.ReferenceVideos)
	if err != nil {
		return canvasTaskExecResult{}, err
	}
	sub2api := resolved.VideoProtocol == protocol.Sub2APIVideoProtocol
	var audioIDs []string
	if sub2api {
		if operation == "extend" {
			return canvasTaskExecResult{}, errors.New("当前视频接口不支持 extend 参数")
		}
		if prompt == "" {
			return canvasTaskExecResult{}, errors.New("缺少提示词")
		}
		audioIDs, err = extractCanvasRefIDs(input.ReferenceAudios)
		if err != nil {
			return canvasTaskExecResult{}, err
		}
	}
	if prompt == "" && len(imageIDs) == 0 && len(videoIDs) == 0 && len(audioIDs) == 0 {
		return canvasTaskExecResult{}, errors.New("缺少提示词")
	}
	editIntent := operation == "video_edit"
	if sub2api {
		editIntent = canvasVideoEditIntent(operation)
	}
	omniType := ""
	if len(videoIDs) > 0 || len(audioIDs) > 0 || operation == "reference_to_video" || editIntent || len(imageIDs) > 2 || (len(imageIDs) == 2 && operation != "first_last_frame") {
		omniType = "reference"
		if editIntent {
			omniType = "edit"
		}
	}
	content := make([]any, 0, len(imageIDs)+len(videoIDs)+len(audioIDs)+1)
	if prompt != "" {
		content = append(content, map[string]any{"type": "text", "text": prompt})
	}
	for index, id := range imageIDs {
		link, linkErr := s.canvasPresignOwnedRef(ctx, userID, id, "image")
		if linkErr != nil {
			return canvasTaskExecResult{}, linkErr
		}
		role := "reference_image"
		if omniType == "" {
			if len(imageIDs) == 1 && len(videoIDs) == 0 {
				role = "first_frame"
			} else if len(imageIDs) == 2 && operation == "first_last_frame" {
				role = "first_frame"
				if index != 0 {
					role = "last_frame"
				}
			}
		}
		content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{"url": link}, "role": role})
	}
	for _, id := range videoIDs {
		link, linkErr := s.canvasPresignOwnedRef(ctx, userID, id, "video")
		if linkErr != nil {
			return canvasTaskExecResult{}, linkErr
		}
		content = append(content, map[string]any{"type": "video_url", "video_url": map[string]string{"url": link}, "role": "reference_video"})
	}
	if sub2api {
		for _, id := range audioIDs {
			link, linkErr := s.canvasPresignOwnedRef(ctx, userID, id, "audio")
			if linkErr != nil {
				return canvasTaskExecResult{}, linkErr
			}
			content = append(content, map[string]any{"type": "audio_url", "audio_url": map[string]string{"url": link}, "role": "reference_audio"})
		}
	}
	var payload map[string]any
	if sub2api {
		if canvasStringValue(input.Config["extend"]) != "" {
			return canvasTaskExecResult{}, errors.New("当前视频接口不支持 extend 参数")
		}
		duration, durationErr := canvasSub2APIInteger(input.Config["videoSeconds"])
		if durationErr != nil {
			return canvasTaskExecResult{}, durationErr
		}
		mode := "reference"
		if editIntent {
			mode = "edit"
		}
		payload = map[string]any{"model": modelName, "content": content, "ratio": canvasSub2APIRatio(input.Config["size"]), "watermark": false}
		if err := protocol.ApplySub2APIVideoOptions(payload, protocol.Sub2APIVideoOptions{
			Mode: mode, ImageCount: len(imageIDs), VideoCount: len(videoIDs), AudioCount: len(audioIDs),
			Duration: duration, Ratio: canvasSub2APIRatio(input.Config["size"]), Resolution: canvasSub2APIResolution(input.Config["vquality"]),
			GenerateAudio: canvasSub2APIGenerateAudio(input.Config["videoGenerateAudio"]),
		}); err != nil {
			return canvasTaskExecResult{}, errors.New(err.Error())
		}
	} else {
		payload = map[string]any{"model": modelName, "content": content, "ratio": canvasVideoRatio(canvasStringValue(input.Config["size"])),
			"duration": canvasVideoDuration(input.Config["videoSeconds"]), "generate_audio": canvasGenerateAudio(input.Config["videoGenerateAudio"]), "watermark": false}
		resolution := canvasVideoResolution(input.Config["vquality"])
		if resolution != "" {
			payload["resolution"] = resolution
		}
		if omniType != "" {
			payload["omni_reference_task_type"] = omniType
			if resolution == "" {
				payload["resolution"] = "720p"
			}
		}
	}
	endpoint := strings.TrimRight(resolved.Endpoint, "/") + "/contents/generations/tasks"
	encoded, _ := json.Marshal(payload)
	progress := 20
	var lastErr error
	maxAttempts := canvasVideoRateLimitRetries
	if sub2api {
		maxAttempts = 0
	}
	for attempt := 0; attempt <= maxAttempts; attempt++ {
		if attempt > 0 {
			s.updateCanvasTaskProgress(ctx, userID, row.ID, progress, "rate_limit_backoff")
			if err := waitCanvasRateLimitBackoff(ctx, s.canvasRetryBackoff()*time.Duration(attempt)); err != nil {
				return canvasTaskExecResult{}, err
			}
		}
		progress = 20
		s.updateCanvasTaskProgress(ctx, userID, row.ID, progress, "submitting")
		var submitted struct {
			ID string `json:"id"`
		}
		if err := s.canvasRequestJSON(ctx, http.MethodPost, endpoint, resolved.Secret, "application/json", bytes.NewReader(encoded), 1<<20, &submitted); err != nil {
			if ctx.Err() != nil {
				return canvasTaskExecResult{}, ctx.Err()
			}
			var httpErr *canvasUpstreamHTTPError
			if errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusTooManyRequests {
				metrics.canvasTasksRateLimited.Add(1)
				if attempt < maxAttempts {
					lastErr = err
					continue
				}
			}
			return canvasTaskExecResult{}, err
		}
		upstreamID := strings.TrimSpace(submitted.ID)
		if upstreamID == "" || len(upstreamID) > 256 || strings.ContainsAny(upstreamID, "/?#\\ \t\r\n") {
			return canvasTaskExecResult{}, errors.New("模型服务响应无效")
		}
		if s.tasks != nil && s.tasks.db != nil {
			if err := s.tasks.db.WithContext(context.WithoutCancel(ctx)).Model(&canvasTaskRow{}).Where("id = ? AND user_id = ?", row.ID, userID).
				Updates(map[string]any{"external_task_id": upstreamID, "upstream_stage": upstreamStage, "updated_at": time.Now().UTC()}).Error; err != nil {
				return canvasTaskExecResult{}, errors.New("任务状态保存失败")
			}
		}
		progress = 30
		result, err := s.pollCanvasVideoResult(ctx, userID, row, resolved, upstreamID)
		if err == nil {
			return result, nil
		}
		if ctx.Err() != nil {
			return canvasTaskExecResult{}, ctx.Err()
		}
		var failure *canvasVideoFailure
		if errors.As(err, &failure) && isCanvasRateLimitError(failure.Code, failure.Message) {
			metrics.canvasTasksRateLimited.Add(1)
			if attempt < maxAttempts {
				lastErr = err
				continue
			}
		}
		return canvasTaskExecResult{}, err
	}
	if lastErr == nil {
		lastErr = errors.New("视频生成失败")
	}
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
	if err := requireCanvasObjects(s); err != nil {
		return canvasTaskExecResult{}, err
	}
	stage := "video_generate"
	if strings.TrimSpace(row.UpstreamStage) == "video_edit" {
		stage = "video_edit"
	}
	resolved, err := s.resolveCanvasStage(ctx, stage)
	if err != nil {
		return canvasTaskExecResult{}, err
	}
	remoteTaskID := strings.TrimSpace(row.ExternalTaskID)
	if remoteTaskID == "" {
		return canvasTaskExecResult{}, errors.New("缺少上游任务编号")
	}
	return s.pollCanvasVideoResult(ctx, userID, row, resolved, remoteTaskID)
}
func (s *Server) awaitCanvasVideo(ctx context.Context, userID string, row canvasTaskRow, resolved creativestudio.RuntimeModel, pollURL string) (canvasTaskExecResult, error) {
	progress := 30
	for {
		var status struct {
			Status   string `json:"status"`
			VideoURL string `json:"video_url"`
			Content  struct {
				VideoURL string `json:"video_url"`
			} `json:"content"`
			Error   json.RawMessage `json:"error"`
			Message string          `json:"message"`
		}
		if err := s.canvasRequestJSON(ctx, http.MethodGet, pollURL, resolved.Secret, "", nil, 1<<20, &status); err != nil {
			return canvasTaskExecResult{}, err
		}
		switch strings.ToLower(strings.TrimSpace(status.Status)) {
		case "succeeded":
			link := strings.TrimSpace(status.Content.VideoURL)
			if link == "" {
				link = strings.TrimSpace(status.VideoURL)
			}
			if link == "" {
				return canvasTaskExecResult{}, errors.New("模型服务响应无效")
			}
			return s.saveCanvasVideoResult(ctx, userID, row, link)
		case "failed":
			code, message := canvasParseErrorValue(status.Error)
			if message == "" {
				message = strings.TrimSpace(status.Message)
			}
			return canvasTaskExecResult{}, &canvasVideoFailure{Code: code, Message: message, Reason: sanitizeCanvasUpstreamReason(code, message)}
		case "cancelled", "canceled":
			return canvasTaskExecResult{}, errors.New("视频生成已取消")
		}
		if progress < 90 {
			progress += 5
			if progress > 90 {
				progress = 90
			}
		}
		s.updateCanvasTaskProgress(ctx, userID, row.ID, progress, "generating")
		timer := time.NewTimer(s.canvasPollInterval())
		select {
		case <-ctx.Done():
			timer.Stop()
			return canvasTaskExecResult{}, ctx.Err()
		case <-timer.C:
		}
	}
}
func (s *Server) saveCanvasVideoResult(ctx context.Context, userID string, row canvasTaskRow, link string) (canvasTaskExecResult, error) {
	s.updateCanvasTaskProgress(ctx, userID, row.ID, 85, "storing")
	resp, err := s.canvasOpenDownload(ctx, link, canvasMaxVideoBytes)
	if err != nil {
		return canvasTaskExecResult{}, err
	}
	defer resp.Body.Close()
	objects, err := canvasTaskObjects(s)
	if err != nil {
		return canvasTaskExecResult{}, err
	}
	key := canvasUploadKey("video", row.ID, row.Attempts, 0)
	var size int64
	var body io.Reader
	if resp.ContentLength > 0 {
		size = resp.ContentLength
		body = io.LimitReader(resp.Body, size+1)
	} else {
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, canvasMaxVideoBytes+1))
		if readErr != nil || len(data) == 0 || int64(len(data)) > canvasMaxVideoBytes {
			return canvasTaskExecResult{}, errors.New("模型结果下载失败")
		}
		size = int64(len(data))
		body = bytes.NewReader(data)
	}
	res, _, err := objects.StoreStream(ctx, userID, "video", "canvas-video.mp4", "video/mp4", size, 0, 0, 0, body, key)
	if err != nil || res == nil || res.UserID != userID || res.ID == "" {
		if ctx.Err() != nil {
			return canvasTaskExecResult{}, ctx.Err()
		}
		return canvasTaskExecResult{}, errors.New("素材保存失败")
	}
	return canvasTaskExecResult{
		Outputs: []canvasTaskOutput{{OutputIndex: 0, MediaType: "video", ResourceID: res.ID, MaterializedAssetID: canvasTaskAssetID(res.ID)}},
		Result: map[string]any{"mode": "video", "video": map[string]any{"dataUrl": "", "url": "/api/resources/" + res.ID + "/file",
			"storageKey": "resource:" + res.ID, "resourceId": res.ID, "mimeType": "video/mp4", "bytes": res.Size}},
	}, nil
}
func canvasDetectAudio(data []byte) (string, string) {
	mime := http.DetectContentType(data)
	if mime == "audio/wave" || mime == "audio/wav" || (len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE") {
		return "audio/wav", ".wav"
	}
	if mime == "audio/mpeg" || (len(data) >= 3 && string(data[:3]) == "ID3") || (len(data) >= 2 && data[0] == 0xFF && data[1]&0xE0 == 0xE0) {
		return "audio/mpeg", ".mp3"
	}
	if mime == "audio/ogg" {
		return "audio/ogg", ".ogg"
	}
	if mime == "audio/mp4" || mime == "video/mp4" {
		return "audio/mp4", ".m4a"
	}
	return "", ""
}
func (s *Server) execCanvasAudio(ctx context.Context, userID string, row canvasTaskRow, input canvasTaskInput, prompt string) (canvasTaskExecResult, error) {
	if err := requireCanvasObjects(s); err != nil {
		return canvasTaskExecResult{}, err
	}
	if prompt == "" {
		return canvasTaskExecResult{}, errors.New("缺少提示词")
	}
	resolved, err := s.resolveCanvasStage(ctx, "voice_generate")
	if err != nil {
		return canvasTaskExecResult{}, err
	}
	voice := canvasStringValue(input.Config["audioVoice"])
	if voice == "" || len(voice) > 64 {
		voice = "Cherry"
	}
	base, err := url.Parse(resolved.Endpoint)
	if err != nil || base == nil || base.Host == "" {
		return canvasTaskExecResult{}, errors.New("模型服务地址无效")
	}
	base.Path, base.RawQuery, base.Fragment = "/api/v1/services/aigc/multimodal-generation/generation", "", ""
	payload, _ := json.Marshal(map[string]any{"model": resolved.Model, "input": map[string]string{"text": prompt, "voice": voice, "language_type": "Chinese"}})
	s.updateCanvasTaskProgress(ctx, userID, row.ID, 30, "requesting")
	var out struct {
		Output struct {
			Audio struct {
				URL string `json:"url"`
			} `json:"audio"`
		} `json:"output"`
	}
	if err := s.canvasRequestJSON(ctx, http.MethodPost, base.String(), resolved.Secret, "application/json", bytes.NewReader(payload), 1<<20, &out); err != nil {
		return canvasTaskExecResult{}, err
	}
	link := strings.TrimSpace(out.Output.Audio.URL)
	if link == "" {
		return canvasTaskExecResult{}, errors.New("模型服务响应无效")
	}
	audio, err := s.canvasDownloadBytes(ctx, link, canvasMaxAudioBytes)
	if err != nil {
		return canvasTaskExecResult{}, err
	}
	mime, ext := canvasDetectAudio(audio)
	if mime == "" {
		return canvasTaskExecResult{}, errors.New("模型返回的音频格式不支持")
	}
	s.updateCanvasTaskProgress(ctx, userID, row.ID, 80, "storing")
	res, err := s.canvasStoreMedia(ctx, userID, row.ID, "audio", "voice"+ext, mime, row.Attempts, 0, 0, bytes.NewReader(audio), int64(len(audio)))
	if err != nil {
		return canvasTaskExecResult{}, err
	}
	return canvasTaskExecResult{
		Outputs: []canvasTaskOutput{{OutputIndex: 0, MediaType: "audio", ResourceID: res.ID, MaterializedAssetID: canvasTaskAssetID(res.ID)}},
		Result: map[string]any{"mode": "audio", "audio": map[string]any{"dataUrl": "", "url": "/api/resources/" + res.ID + "/file",
			"storageKey": "resource:" + res.ID, "resourceId": res.ID, "mimeType": mime, "bytes": len(audio)}},
	}, nil
}
