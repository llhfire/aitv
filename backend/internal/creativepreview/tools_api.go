package creativepreview

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"infinite-canvas/backend/internal/mediatools"
	"infinite-canvas/backend/internal/model"
)

const (
	creativeToolsPrefix             = "/api/creative-tools/"
	creativeToolMaxVideoBytes       = int64(256 << 20)
	creativeToolMaxAudioBytes       = int64(100 << 20)
	creativeToolMaxBodyBytes        = int64(1 << 20)
	creativeToolMaxConcurrentJobs   = 2
	creativeToolDefaultBreakdownMax = 6
	creativeToolMinBreakdownMax     = 2
	creativeToolMaxBreakdownMax     = 12
	creativeToolMaxModelResponse    = int64(2 << 20)
)

var (
	activeCreativeToolJobs = make(chan struct{}, creativeToolMaxConcurrentJobs)
	creativeReframeRatios  = map[string]bool{"9:16": true, "16:9": true, "1:1": true, "3:4": true, "4:3": true}
	creativeReframeFits    = map[string]bool{"pad_blur": true, "crop": true, "pad_black": true}
)

var (
	errCreativeToolResourceNotFound = errors.New("creative tool resource not found")
	errCreativeToolKindMismatch     = errors.New("creative tool resource kind mismatch")
)

// serveCreativeTools handles the tenant-isolated creative toolbox endpoints.
// Every route binds the browser-tab identity gate, and POST routes require the
// configured same-origin Origin header before touching local media tools.
func (s *Server) serveCreativeTools(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	if !strings.HasPrefix(path, creativeToolsPrefix) {
		return false
	}
	account, ok := s.authorizePreviewAccount(w, r)
	if !ok {
		return true
	}
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method == http.MethodPost && (s.origin == "" || r.Header.Get("Origin") != s.origin) {
		previewError(w, http.StatusForbidden, "origin_forbidden", "请求来源无效")
		return true
	}
	switch strings.TrimPrefix(path, creativeToolsPrefix) {
	case "capabilities":
		if r.Method != http.MethodGet {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		s.creativeToolsCapabilities(w, r)
	case "keyframes":
		if r.Method != http.MethodPost {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		s.creativeToolsKeyframes(w, r, account.ID)
	case "reframe":
		if r.Method != http.MethodPost {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		s.creativeToolsReframe(w, r, account.ID)
	case "transcribe":
		if r.Method != http.MethodPost {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		s.creativeToolsTranscribe(w, r, account.ID)
	case "script-breakdown":
		if r.Method != http.MethodPost {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		s.creativeToolsScriptBreakdown(w, r, account.ID)
	default:
		previewError(w, http.StatusNotFound, "not_found", "接口不存在")
	}
	return true
}

func (s *Server) creativeToolsCapabilities(w http.ResponseWriter, r *http.Request) {
	ffmpeg := false
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		if _, err := exec.LookPath("ffprobe"); err == nil {
			ffmpeg = true
		}
	}
	visionConfigured := false
	if _, err := s.resolveCanvasStage(r.Context(), "vision"); err == nil {
		visionConfigured = true
	} else if _, err := s.resolveCanvasStage(r.Context(), "general_text"); err == nil {
		visionConfigured = true
	}
	asrCfg, asrSource, asrOK := s.resolveCreativeASRConfig(r.Context(), "")
	asrModel := ""
	if asrOK {
		asrModel = strings.TrimSpace(asrCfg.Model)
	}
	mediaOK(w, map[string]any{
		"ffmpeg":           ffmpeg,
		"asrConfigured":    asrOK,
		"asrModel":         asrModel,
		"asrSource":        asrSource,
		"visionConfigured": visionConfigured,
	})
}

func decodeCreativeToolBody(w http.ResponseWriter, r *http.Request, out any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, creativeToolMaxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(out); err != nil {
		previewError(w, http.StatusBadRequest, "invalid_request", "请求参数无效")
		return false
	}
	return true
}

func (s *Server) creativeToolObjects(w http.ResponseWriter) (taskObjectStore, bool) {
	objects, err := canvasTaskObjects(s)
	if err != nil {
		previewError(w, http.StatusServiceUnavailable, "media_unavailable", "素材服务不可用")
		return nil, false
	}
	return objects, true
}

func acquireCreativeToolJob(w http.ResponseWriter) (func(), bool) {
	select {
	case activeCreativeToolJobs <- struct{}{}:
		return func() { <-activeCreativeToolJobs }, true
	default:
		previewError(w, http.StatusTooManyRequests, "tool_busy", "同时运行的媒体处理任务过多，请稍后重试")
		return nil, false
	}
}

func createCreativeToolTempDir(w http.ResponseWriter) (string, bool) {
	dir, err := os.MkdirTemp("", "beeftv-creative-tool-")
	if err != nil {
		previewError(w, http.StatusInternalServerError, "temp_dir_failed", "无法创建临时目录")
		return "", false
	}
	return dir, true
}

// downloadCreativeToolMedia copies an owner-scoped resource into a local file
// so ffmpeg/ffprobe never read remote URLs or another tenant's object.
func (s *Server) downloadCreativeToolMedia(ctx context.Context, objects taskObjectStore, owner, resourceID string, allowedKinds []string, maxBytes int64, destPath string) (*model.Resource, error) {
	res, stream, _, err := objects.OpenStream(ctx, owner, resourceID, maxBytes)
	if err != nil || res == nil || stream == nil || res.UserID != owner || res.ID != resourceID {
		if stream != nil {
			_ = stream.Close()
		}
		return nil, errCreativeToolResourceNotFound
	}
	defer stream.Close()
	allowed := false
	for _, kind := range allowedKinds {
		if res.Kind == kind {
			allowed = true
			break
		}
	}
	if !allowed {
		return res, errCreativeToolKindMismatch
	}
	file, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return res, err
	}
	written, copyErr := io.Copy(file, io.LimitReader(stream, maxBytes+1))
	closeErr := file.Close()
	if copyErr != nil {
		return res, copyErr
	}
	if closeErr != nil {
		return res, closeErr
	}
	if written <= 0 || written > maxBytes {
		return res, errors.New("素材读取失败或超过大小限制")
	}
	return res, nil
}

func writeCreativeToolDownloadError(w http.ResponseWriter, err error, kindMessage string) {
	switch {
	case errors.Is(err, errCreativeToolResourceNotFound):
		previewError(w, http.StatusNotFound, "resource_not_found", "素材不存在或无权访问")
	case errors.Is(err, errCreativeToolKindMismatch):
		previewError(w, http.StatusBadRequest, "invalid_media", kindMessage)
	case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
		previewError(w, http.StatusRequestTimeout, "request_cancelled", "请求已取消")
	default:
		previewError(w, http.StatusInternalServerError, "resource_read_failed", "素材读取失败")
	}
}

func creativeToolErrorMessage(err error, fallback string) string {
	if err == nil {
		return fallback
	}
	msg := strings.TrimSpace(err.Error())
	for _, sentinel := range []error{
		mediatools.ErrInvalidMedia,
		mediatools.ErrNoVideoTrack,
		mediatools.ErrNoAudioTrack,
		mediatools.ErrMediaProcessFailed,
		mediatools.ErrToolUnavailable,
	} {
		if prefix := sentinel.Error(); strings.HasPrefix(msg, prefix) {
			msg = strings.TrimSpace(strings.TrimLeft(strings.TrimPrefix(msg, prefix), "：: "))
			break
		}
	}
	if msg == "" {
		return fallback
	}
	return msg
}

func writeCreativeToolProcessError(w http.ResponseWriter, err error, fallbackReason, fallbackMessage string) {
	switch {
	case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
		previewError(w, http.StatusRequestTimeout, "request_cancelled", "请求已取消")
	case errors.Is(err, mediatools.ErrToolUnavailable):
		previewError(w, http.StatusServiceUnavailable, "tool_unavailable", "视频处理工具不可用，请重新安装应用")
	case errors.Is(err, mediatools.ErrInvalidMedia), errors.Is(err, mediatools.ErrNoVideoTrack), errors.Is(err, mediatools.ErrNoAudioTrack):
		previewError(w, http.StatusBadRequest, "invalid_media", creativeToolErrorMessage(err, fallbackMessage))
	default:
		previewError(w, http.StatusInternalServerError, fallbackReason, creativeToolErrorMessage(err, fallbackMessage))
	}
}

func storeCreativeToolFile(ctx context.Context, objects taskObjectStore, owner, kind, fileName, mime string, width, height int, durationMs int64, path string) (*model.Resource, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return nil, errors.New("输出文件无效")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	res, _, err := objects.StoreStream(ctx, owner, kind, fileName, mime, info.Size(), width, height, durationMs, file, nil)
	if err != nil || res == nil || res.UserID != owner || res.ID == "" {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("素材保存失败")
	}
	return res, nil
}

func creativeToolEnvOrDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func creativeResourceURL(resourceID string) string {
	return "/api/resources/" + resourceID + "/file"
}

func creativeResourceStorageKey(resourceID string) string {
	return "resource:" + resourceID
}

type creativeKeyframeRequest struct {
	ResourceID      string  `json:"resourceId"`
	Mode            string  `json:"mode"`
	MaxFrames       int     `json:"maxFrames"`
	Threshold       float64 `json:"threshold"`
	IntervalSeconds float64 `json:"intervalSeconds"`
}

func (s *Server) creativeToolsKeyframes(w http.ResponseWriter, r *http.Request, owner string) {
	var req creativeKeyframeRequest
	if !decodeCreativeToolBody(w, r, &req) {
		return
	}
	resourceID := strings.TrimSpace(req.ResourceID)
	if !canvasID.MatchString(resourceID) {
		previewError(w, http.StatusBadRequest, "invalid_params", "素材 ID 无效")
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "scene"
	}
	if mode != "scene" && mode != "interval" {
		previewError(w, http.StatusBadRequest, "invalid_params", "抽帧方式无效")
		return
	}
	maxFrames := req.MaxFrames
	if maxFrames == 0 {
		maxFrames = mediatools.DefaultKeyframeMaxFrames
	}
	if maxFrames < mediatools.MinKeyframeFrames {
		maxFrames = mediatools.MinKeyframeFrames
	}
	if maxFrames > mediatools.MaxKeyframeFrames {
		maxFrames = mediatools.MaxKeyframeFrames
	}
	release, ok := acquireCreativeToolJob(w)
	if !ok {
		return
	}
	defer release()
	objects, ok := s.creativeToolObjects(w)
	if !ok {
		return
	}
	tmpDir, ok := createCreativeToolTempDir(w)
	if !ok {
		return
	}
	defer os.RemoveAll(tmpDir)
	ctx := r.Context()
	inPath := filepath.Join(tmpDir, "source")
	if _, err := s.downloadCreativeToolMedia(ctx, objects, owner, resourceID, []string{"video"}, creativeToolMaxVideoBytes, inPath); err != nil {
		writeCreativeToolDownloadError(w, err, "请选择视频素材")
		return
	}
	meta, err := mediatools.ProbeVideo(ctx, inPath)
	if err != nil {
		writeCreativeToolProcessError(w, err, "probe_failed", "无法读取视频信息")
		return
	}
	frames, err := mediatools.ExtractKeyframes(ctx, inPath, filepath.Join(tmpDir, "frames"), mediatools.KeyframeOptions{
		Mode:            mode,
		MaxFrames:       maxFrames,
		SceneThreshold:  req.Threshold,
		IntervalSeconds: req.IntervalSeconds,
	})
	if err != nil {
		writeCreativeToolProcessError(w, err, "keyframe_failed", "视频抽帧失败")
		return
	}
	out := make([]map[string]any, 0, len(frames))
	for index, frame := range frames {
		stored, storeErr := storeCreativeToolFile(ctx, objects, owner, "image", fmt.Sprintf("keyframe-%d.jpg", index+1), "image/jpeg", frame.Width, frame.Height, 0, frame.Path)
		if storeErr != nil {
			previewError(w, http.StatusInternalServerError, "store_failed", "关键帧保存失败")
			return
		}
		out = append(out, map[string]any{
			"index":      index + 1,
			"resourceId": stored.ID,
			"url":        creativeResourceURL(stored.ID),
			"storageKey": creativeResourceStorageKey(stored.ID),
			"width":      frame.Width,
			"height":     frame.Height,
			"bytes":      frame.Size,
		})
	}
	mediaOK(w, map[string]any{
		"source": map[string]any{"width": meta.Width, "height": meta.Height, "durationMs": meta.DurationMs},
		"frames": out,
	})
}

type creativeReframeRequest struct {
	ResourceID string `json:"resourceId"`
	Ratio      string `json:"ratio"`
	Fit        string `json:"fit"`
}

func (s *Server) creativeToolsReframe(w http.ResponseWriter, r *http.Request, owner string) {
	var req creativeReframeRequest
	if !decodeCreativeToolBody(w, r, &req) {
		return
	}
	resourceID := strings.TrimSpace(req.ResourceID)
	if !canvasID.MatchString(resourceID) {
		previewError(w, http.StatusBadRequest, "invalid_params", "素材 ID 无效")
		return
	}
	ratio := strings.TrimSpace(req.Ratio)
	if !creativeReframeRatios[ratio] {
		previewError(w, http.StatusBadRequest, "invalid_params", "目标画面比例无效")
		return
	}
	fit := strings.ToLower(strings.TrimSpace(req.Fit))
	if fit == "" {
		fit = "crop"
	}
	if !creativeReframeFits[fit] {
		previewError(w, http.StatusBadRequest, "invalid_params", "画面填充方式无效")
		return
	}
	release, ok := acquireCreativeToolJob(w)
	if !ok {
		return
	}
	defer release()
	objects, ok := s.creativeToolObjects(w)
	if !ok {
		return
	}
	tmpDir, ok := createCreativeToolTempDir(w)
	if !ok {
		return
	}
	defer os.RemoveAll(tmpDir)
	ctx := r.Context()
	inPath := filepath.Join(tmpDir, "source")
	if _, err := s.downloadCreativeToolMedia(ctx, objects, owner, resourceID, []string{"video"}, creativeToolMaxVideoBytes, inPath); err != nil {
		writeCreativeToolDownloadError(w, err, "请选择视频素材")
		return
	}
	outPath := filepath.Join(tmpDir, "reframed.mp4")
	outMeta, err := mediatools.ReframeVideo(ctx, inPath, outPath, mediatools.ReframeOptions{Ratio: ratio, Fit: fit})
	if err != nil {
		writeCreativeToolProcessError(w, err, "reframe_failed", "视频改比例失败")
		return
	}
	stored, err := storeCreativeToolFile(ctx, objects, owner, "video", "reframed.mp4", "video/mp4", outMeta.Width, outMeta.Height, outMeta.DurationMs, outPath)
	if err != nil {
		previewError(w, http.StatusInternalServerError, "store_failed", "视频保存失败")
		return
	}
	mediaOK(w, map[string]any{
		"resourceId": stored.ID,
		"url":        creativeResourceURL(stored.ID),
		"storageKey": creativeResourceStorageKey(stored.ID),
		"width":      outMeta.Width,
		"height":     outMeta.Height,
		"durationMs": outMeta.DurationMs,
		"bytes":      stored.Size,
	})
}

type creativeTranscribeRequest struct {
	ResourceID string `json:"resourceId"`
	Language   string `json:"language"`
}

func creativeAudioFileName(res *model.Resource) string {
	mime := strings.ToLower(strings.TrimSpace(strings.Split(res.MimeType, ";")[0]))
	switch mime {
	case "audio/mpeg":
		return "audio.mp3"
	case "audio/wav", "audio/wave":
		return "audio.wav"
	case "audio/mp4":
		return "audio.m4a"
	case "audio/ogg":
		return "audio.ogg"
	case "video/mp4":
		return "video.mp4"
	case "video/webm":
		return "video.webm"
	case "video/quicktime":
		return "video.mov"
	default:
		return "audio.wav"
	}
}

// extractCreativeAudioTrack converts a video into a compact 16 kHz mono WAV
// track so the ASR endpoint receives a small, widely supported payload.
func extractCreativeAudioTrack(ctx context.Context, inPath, outPath string) (string, error) {
	ffmpegBin, err := mediatools.ResolveFFmpeg()
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, ffmpegBin,
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-i", inPath,
		"-vn", "-ac", "1", "-ar", "16000",
		"-c:a", "pcm_s16le",
		outPath,
	)
	mediatools.HideConsole(cmd)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", err
	}
	info, err := os.Stat(outPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return "", errors.New("音频轨提取为空")
	}
	return outPath, nil
}

func creativeASRConfig(endpoint, language string) mediatools.ASRConfig {
	return mediatools.ASRConfig{
		Endpoint: endpoint,
		APIKey:   strings.TrimSpace(os.Getenv("CREATIVE_ASR_API_KEY")),
		Model:    creativeToolEnvOrDefault("CREATIVE_ASR_MODEL", "whisper-1"),
		Language: strings.TrimSpace(language),
	}
}

// resolveCreativeASRConfig prefers the verified voice_transcribe stage model
// from the model interface list and falls back to the legacy environment
// variables when none is configured.
func (s *Server) resolveCreativeASRConfig(ctx context.Context, language string) (mediatools.ASRConfig, string, bool) {
	language = strings.TrimSpace(language)
	if resolved, err := s.resolveCanvasStage(ctx, "voice_transcribe"); err == nil {
		return mediatools.ASRConfig{
			Endpoint: resolved.Endpoint,
			APIKey:   resolved.Secret,
			Model:    resolved.Model,
			Language: language,
		}, "stage_model", true
	}
	if endpoint := strings.TrimSpace(os.Getenv("CREATIVE_ASR_ENDPOINT")); endpoint != "" {
		return creativeASRConfig(endpoint, language), "env", true
	}
	return mediatools.ASRConfig{}, "", false
}

func (s *Server) creativeToolsTranscribe(w http.ResponseWriter, r *http.Request, owner string) {
	var req creativeTranscribeRequest
	if !decodeCreativeToolBody(w, r, &req) {
		return
	}
	resourceID := strings.TrimSpace(req.ResourceID)
	if !canvasID.MatchString(resourceID) {
		previewError(w, http.StatusBadRequest, "invalid_params", "素材 ID 无效")
		return
	}
	asrCfg, _, asrOK := s.resolveCreativeASRConfig(r.Context(), req.Language)
	if !asrOK {
		previewError(w, http.StatusServiceUnavailable, "asr_not_configured", "语音转写模型尚未配置，请在「模型配置」中配置并验证「语音转写」模型")
		return
	}
	release, ok := acquireCreativeToolJob(w)
	if !ok {
		return
	}
	defer release()
	objects, ok := s.creativeToolObjects(w)
	if !ok {
		return
	}
	tmpDir, ok := createCreativeToolTempDir(w)
	if !ok {
		return
	}
	defer os.RemoveAll(tmpDir)
	ctx := r.Context()
	inPath := filepath.Join(tmpDir, "source")
	res, err := s.downloadCreativeToolMedia(ctx, objects, owner, resourceID, []string{"audio", "video"}, creativeToolMaxAudioBytes, inPath)
	if err != nil {
		writeCreativeToolDownloadError(w, err, "请选择音频或视频素材")
		return
	}
	audioPath, fileName := inPath, creativeAudioFileName(res)
	if res.Kind == "video" {
		if extracted, extractErr := extractCreativeAudioTrack(ctx, inPath, filepath.Join(tmpDir, "audio.wav")); extractErr == nil {
			audioPath, fileName = extracted, "audio.wav"
		}
	}
	audioFile, err := os.Open(audioPath)
	if err != nil {
		previewError(w, http.StatusInternalServerError, "resource_read_failed", "音频读取失败")
		return
	}
	result, err := mediatools.TranscribeAudio(ctx, nil, asrCfg, fileName, audioFile)
	_ = audioFile.Close()
	if err != nil {
		switch {
		case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
			previewError(w, http.StatusRequestTimeout, "request_cancelled", "请求已取消")
		case errors.Is(err, mediatools.ErrInvalidMedia), errors.Is(err, mediatools.ErrMediaProcessFailed):
			previewError(w, http.StatusBadRequest, "invalid_media", creativeToolErrorMessage(err, "音频转写失败"))
		default:
			previewError(w, http.StatusBadGateway, "asr_failed", creativeToolErrorMessage(err, "语音转写失败"))
		}
		return
	}
	segments := result.Segments
	if segments == nil {
		segments = []mediatools.ASRSegment{}
	}
	mediaOK(w, map[string]any{
		"text":            result.Text,
		"language":        result.Language,
		"durationSeconds": result.DurationSeconds,
		"srt":             result.SRT,
		"segments":        segments,
	})
}

type creativeScriptBreakdownRequest struct {
	ResourceID string `json:"resourceId"`
	Style      string `json:"style"`
	MaxFrames  int    `json:"maxFrames"`
}

type creativeBreakdownPayload struct {
	Title      string `json:"title"`
	Summary    string `json:"summary"`
	Hook       string `json:"hook"`
	Characters []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"characters"`
	Scenes []struct {
		Index     float64 `json:"index"`
		TimeRange string  `json:"timeRange"`
		Visual    string  `json:"visual"`
		Dialogue  string  `json:"dialogue"`
		Camera    string  `json:"camera"`
	} `json:"scenes"`
}

func extractCreativeBreakdownJSON(raw string) (string, bool) {
	text := strings.TrimSpace(raw)
	if strings.HasPrefix(text, "```") {
		if newline := strings.IndexByte(text, '\n'); newline >= 0 {
			text = text[newline+1:]
		} else {
			text = strings.TrimPrefix(text, "```")
		}
		if end := strings.LastIndex(text, "```"); end >= 0 {
			text = text[:end]
		}
		text = strings.TrimSpace(text)
	}
	if strings.HasPrefix(text, "{") && json.Valid([]byte(text)) {
		return text, true
	}
	start := strings.IndexByte(text, '{')
	end := strings.LastIndexByte(text, '}')
	if start >= 0 && end > start {
		candidate := strings.TrimSpace(text[start : end+1])
		if json.Valid([]byte(candidate)) {
			return candidate, true
		}
	}
	return "", false
}

func parseCreativeBreakdownContent(content string) map[string]any {
	raw := strings.TrimSpace(content)
	if extracted, ok := extractCreativeBreakdownJSON(raw); ok {
		var parsed creativeBreakdownPayload
		if json.Unmarshal([]byte(extracted), &parsed) == nil {
			characters := make([]map[string]any, 0, len(parsed.Characters))
			for _, character := range parsed.Characters {
				name := strings.TrimSpace(character.Name)
				description := strings.TrimSpace(character.Description)
				if name == "" && description == "" {
					continue
				}
				characters = append(characters, map[string]any{"name": name, "description": description})
			}
			scenes := make([]map[string]any, 0, len(parsed.Scenes))
			for index, scene := range parsed.Scenes {
				sceneIndex := int(scene.Index)
				if sceneIndex <= 0 {
					sceneIndex = index + 1
				}
				timeRange := strings.TrimSpace(scene.TimeRange)
				visual := strings.TrimSpace(scene.Visual)
				dialogue := strings.TrimSpace(scene.Dialogue)
				camera := strings.TrimSpace(scene.Camera)
				if timeRange == "" && visual == "" && dialogue == "" && camera == "" {
					continue
				}
				scenes = append(scenes, map[string]any{
					"index":     sceneIndex,
					"timeRange": timeRange,
					"visual":    visual,
					"dialogue":  dialogue,
					"camera":    camera,
				})
			}
			return map[string]any{
				"title":      strings.TrimSpace(parsed.Title),
				"summary":    strings.TrimSpace(parsed.Summary),
				"hook":       strings.TrimSpace(parsed.Hook),
				"characters": characters,
				"scenes":     scenes,
			}
		}
	}
	scenes := make([]map[string]any, 0, 1)
	if raw != "" {
		scenes = append(scenes, map[string]any{
			"index":     1,
			"timeRange": "",
			"visual":    raw,
			"dialogue":  "",
			"camera":    "",
		})
	}
	return map[string]any{
		"title":      "AI 剧本拆解",
		"summary":    raw,
		"hook":       "",
		"characters": []map[string]any{},
		"scenes":     scenes,
	}
}

func (s *Server) creativeToolsScriptBreakdown(w http.ResponseWriter, r *http.Request, owner string) {
	var req creativeScriptBreakdownRequest
	if !decodeCreativeToolBody(w, r, &req) {
		return
	}
	resourceID := strings.TrimSpace(req.ResourceID)
	if !canvasID.MatchString(resourceID) {
		previewError(w, http.StatusBadRequest, "invalid_params", "素材 ID 无效")
		return
	}
	maxFrames := req.MaxFrames
	if maxFrames == 0 {
		maxFrames = creativeToolDefaultBreakdownMax
	}
	if maxFrames < creativeToolMinBreakdownMax {
		maxFrames = creativeToolMinBreakdownMax
	}
	if maxFrames > creativeToolMaxBreakdownMax {
		maxFrames = creativeToolMaxBreakdownMax
	}
	ctx := r.Context()
	resolved, err := s.resolveCanvasStage(ctx, "vision")
	if err != nil {
		resolved, err = s.resolveCanvasStage(ctx, "general_text")
	}
	if err != nil {
		previewError(w, http.StatusServiceUnavailable, "vision_not_configured", "视觉理解模型尚未配置或未验证")
		return
	}
	release, ok := acquireCreativeToolJob(w)
	if !ok {
		return
	}
	defer release()
	objects, ok := s.creativeToolObjects(w)
	if !ok {
		return
	}
	tmpDir, ok := createCreativeToolTempDir(w)
	if !ok {
		return
	}
	defer os.RemoveAll(tmpDir)
	inPath := filepath.Join(tmpDir, "source")
	res, err := s.downloadCreativeToolMedia(ctx, objects, owner, resourceID, []string{"video"}, creativeToolMaxVideoBytes, inPath)
	if err != nil {
		writeCreativeToolDownloadError(w, err, "请选择视频素材")
		return
	}
	frames, err := mediatools.ExtractKeyframes(ctx, inPath, filepath.Join(tmpDir, "frames"), mediatools.KeyframeOptions{
		Mode:      "scene",
		MaxFrames: maxFrames,
	})
	if err != nil {
		writeCreativeToolProcessError(w, err, "keyframe_failed", "视频抽帧失败")
		return
	}
	framesOut := make([]map[string]any, 0, len(frames))
	imageDataURLs := make([]string, 0, len(frames))
	for index, frame := range frames {
		data, readErr := os.ReadFile(frame.Path)
		if readErr != nil || len(data) == 0 {
			previewError(w, http.StatusInternalServerError, "keyframe_read_failed", "关键帧读取失败")
			return
		}
		stored, storeErr := storeCreativeToolFile(ctx, objects, owner, "image", fmt.Sprintf("keyframe-%d.jpg", index+1), "image/jpeg", frame.Width, frame.Height, 0, frame.Path)
		if storeErr != nil {
			previewError(w, http.StatusInternalServerError, "store_failed", "关键帧保存失败")
			return
		}
		framesOut = append(framesOut, map[string]any{
			"resourceId": stored.ID,
			"url":        creativeResourceURL(stored.ID),
		})
		imageDataURLs = append(imageDataURLs, "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(data))
	}
	transcript := ""
	if asrCfg, _, asrOK := s.resolveCreativeASRConfig(ctx, ""); asrOK {
		audioPath, fileName := inPath, creativeAudioFileName(res)
		if res.Kind == "video" {
			if extracted, extractErr := extractCreativeAudioTrack(ctx, inPath, filepath.Join(tmpDir, "audio.wav")); extractErr == nil {
				audioPath, fileName = extracted, "audio.wav"
			}
		}
		if audioFile, openErr := os.Open(audioPath); openErr == nil {
			asrResult, asrErr := mediatools.TranscribeAudio(ctx, nil, asrCfg, fileName, audioFile)
			_ = audioFile.Close()
			if asrErr == nil {
				transcript = strings.TrimSpace(asrResult.Text)
			}
		}
	}
	style := strings.TrimSpace(req.Style)
	var instruction strings.Builder
	instruction.WriteString("你是短视频与短剧剧本拆解助手。请结合按时间顺序提供的")
	instruction.WriteString(fmt.Sprintf(" %d 张关键帧画面", len(imageDataURLs)))
	if transcript != "" {
		instruction.WriteString("和语音转写原文")
	}
	instruction.WriteString("，拆解剧情结构并仅返回严格合法的 JSON，不要附加解释或 Markdown 代码块。\n")
	instruction.WriteString(`JSON 结构：{"title":"","summary":"","hook":"","characters":[{"name":"","description":""}],"scenes":[{"index":1,"timeRange":"","visual":"","dialogue":"","camera":""}]}`)
	if style != "" {
		instruction.WriteString("\n拆解风格：" + style)
	}
	if transcript != "" {
		instruction.WriteString("\n语音转写原文：\n" + transcript)
	}
	parts := make([]any, 0, 1+2*len(imageDataURLs))
	parts = append(parts, map[string]any{"type": "text", "text": instruction.String()})
	for index, dataURL := range imageDataURLs {
		parts = append(parts, map[string]any{"type": "text", "text": fmt.Sprintf("第 %d 帧", index+1)})
		parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": dataURL}})
	}
	messages := []any{
		map[string]any{"role": "system", "content": "你是专业的短视频剧本拆解助手，只返回严格合法的 JSON。"},
		map[string]any{"role": "user", "content": parts},
	}
	payload, err := json.Marshal(map[string]any{"model": resolved.Model, "messages": messages, "stream": false})
	if err != nil {
		previewError(w, http.StatusInternalServerError, "invalid_request", "拆解请求组装失败")
		return
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	target := strings.TrimRight(resolved.Endpoint, "/") + "/chat/completions"
	if err := s.canvasRequestJSON(ctx, http.MethodPost, target, resolved.Secret, "application/json", bytes.NewReader(payload), creativeToolMaxModelResponse, &out); err != nil {
		if ctx.Err() != nil {
			previewError(w, http.StatusRequestTimeout, "request_cancelled", "请求已取消")
			return
		}
		previewError(w, http.StatusBadGateway, "model_request_failed", err.Error())
		return
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		previewError(w, http.StatusBadGateway, "model_response_invalid", "模型返回内容为空")
		return
	}
	breakdown := parseCreativeBreakdownContent(out.Choices[0].Message.Content)
	scenes, _ := breakdown["scenes"].([]map[string]any)
	for index, scene := range scenes {
		sceneIndex, _ := scene["index"].(int)
		if sceneIndex <= 0 {
			sceneIndex = index + 1
		}
		if sceneIndex <= len(framesOut) {
			scene["frameResourceId"] = framesOut[sceneIndex-1]["resourceId"]
		}
	}
	mediaOK(w, map[string]any{
		"title":      breakdown["title"],
		"summary":    breakdown["summary"],
		"hook":       breakdown["hook"],
		"characters": breakdown["characters"],
		"scenes":     breakdown["scenes"],
		"transcript": transcript,
		"frames":     framesOut,
	})
}
