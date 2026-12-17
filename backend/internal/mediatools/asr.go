package mediatools

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"infinite-canvas/backend/internal/outbound"
)

const (
	defaultASRModel          = "whisper-1"
	defaultASRResponseFormat = "verbose_json"
	defaultASRTimeout        = 2 * time.Minute
	maxASRAudioBytes         = 256 << 20
	maxQwenInlineAudioBytes  = 10 << 20
	maxASRResponseBytes      = 8 << 20
)

// ASRConfig configures an OpenAI-compatible /v1/audio/transcriptions request.
type ASRConfig struct {
	Endpoint       string `json:"endpoint"`
	APIKey         string `json:"apiKey"`
	Model          string `json:"model"`
	ResponseFormat string `json:"responseFormat"`
	Language       string `json:"language"`
	Prompt         string `json:"prompt"`
}

// ASRSegment is a timestamped transcript segment.
type ASRSegment struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

// ASRResult is the normalized transcription result including generated SRT.
type ASRResult struct {
	Text            string       `json:"text"`
	Language        string       `json:"language"`
	DurationSeconds float64      `json:"durationSeconds"`
	SRT             string       `json:"srt"`
	Segments        []ASRSegment `json:"segments"`
}

func loopbackModelsAllowed() bool {
	return strings.TrimSpace(os.Getenv("CREATIVE_ALLOW_LOOPBACK_MODELS")) == "1"
}

func exactLoopbackHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "localhost", "127.0.0.1", "::1":
		return true
	default:
		return false
	}
}

func validateASREndpoint(ctx context.Context, raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("%w：未配置语音转写服务地址", ErrInvalidMedia)
	}
	if loopbackModelsAllowed() {
		if parsed, err := url.Parse(trimmed); err == nil &&
			parsed.Hostname() != "" &&
			parsed.User == nil &&
			parsed.Fragment == "" &&
			(parsed.Scheme == "http" || parsed.Scheme == "https") &&
			exactLoopbackHost(parsed.Hostname()) {
			return parsed, nil
		}
	}
	parsed, err := outbound.ValidateStrictPublicHTTPSURLContext(ctx, trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w：语音转写服务地址不符合外网 HTTPS 安全策略", ErrInvalidMedia)
	}
	return parsed, nil
}

func resolveASRTranscriptionURL(base *url.URL) string {
	cloned := *base
	path := strings.TrimRight(cloned.Path, "/")
	switch {
	case path == "":
		path = "/v1/audio/transcriptions"
	case strings.HasSuffix(path, "/v1"):
		path += "/audio/transcriptions"
	case strings.HasSuffix(path, "/audio/transcriptions"):
		// Already a concrete transcription endpoint.
	}
	cloned.Path = path
	cloned.RawPath = ""
	return cloned.String()
}

func resolveQwenASRChatURL(base *url.URL) string {
	cloned := *base
	path := strings.TrimRight(cloned.Path, "/")
	switch {
	case path == "":
		path = "/v1/chat/completions"
	case strings.HasSuffix(path, "/chat/completions"):
		// Already a concrete chat completion endpoint.
	case strings.HasSuffix(path, "/compatible-mode/v1"), strings.HasSuffix(path, "/v1"):
		path += "/chat/completions"
	case strings.HasSuffix(path, "/compatible-mode"):
		path += "/v1/chat/completions"
	default:
		path += "/chat/completions"
	}
	cloned.Path = path
	cloned.RawPath = ""
	return cloned.String()
}

func isQwenASRModel(model string) bool {
	lower := strings.ToLower(strings.TrimSpace(model))
	return strings.Contains(lower, "qwen") && strings.Contains(lower, "asr")
}

func qwenASRAudioMIME(fileName string) string {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(fileName))) {
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".ogg":
		return "audio/ogg"
	default:
		return "audio/wav"
	}
}

func normalizeASRResponseFormat(raw string) (string, error) {
	format := strings.ToLower(strings.TrimSpace(raw))
	if format == "" {
		format = defaultASRResponseFormat
	}
	switch format {
	case "verbose_json", "json", "srt", "vtt", "text":
		return format, nil
	default:
		return "", fmt.Errorf("%w：不支持的语音转写响应格式", ErrInvalidMedia)
	}
}

func safeASRFileName(raw string) string {
	name := strings.TrimSpace(filepath.Base(raw))
	if name == "" || name == "." || name == string(filepath.Separator) {
		return "audio.wav"
	}
	cleaned := strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == '"' || r == '\r' || r == '\n' || r == 0 || unicode.IsControl(r) {
			return '_'
		}
		return r
	}, name)
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "audio.wav"
	}
	if len(cleaned) > 128 {
		cleaned = cleaned[:128]
	}
	return cleaned
}

// TranscribeAudio uploads audio to an OpenAI-compatible transcription
// endpoint. Public endpoints must be strict public HTTPS; explicit loopback
// HTTP is permitted only when CREATIVE_ALLOW_LOOPBACK_MODELS=1. Errors never
// include API keys or upstream URLs.
func TranscribeAudio(ctx context.Context, client *http.Client, cfg ASRConfig, fileName string, audio io.Reader) (ASRResult, error) {
	var result ASRResult
	if audio == nil {
		return result, fmt.Errorf("%w：缺少待转写音频", ErrInvalidMedia)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	endpoint, err := validateASREndpoint(ctx, cfg.Endpoint)
	if err != nil {
		return result, err
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = defaultASRModel
	}
	if isQwenASRModel(model) {
		return transcribeQwenASR(ctx, client, endpoint, cfg, model, fileName, audio)
	}
	format, err := normalizeASRResponseFormat(cfg.ResponseFormat)
	if err != nil {
		return result, err
	}
	requestURL := resolveASRTranscriptionURL(endpoint)

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", safeASRFileName(fileName))
	if err != nil {
		return result, fmt.Errorf("%w：无法组装语音转写请求", ErrMediaProcessFailed)
	}
	written, err := io.Copy(part, io.LimitReader(audio, maxASRAudioBytes+1))
	if err != nil {
		return result, fmt.Errorf("%w：读取音频失败", ErrInvalidMedia)
	}
	if written <= 0 {
		return result, fmt.Errorf("%w：音频内容为空", ErrInvalidMedia)
	}
	if written > maxASRAudioBytes {
		return result, fmt.Errorf("%w：音频文件超过转写大小限制", ErrInvalidMedia)
	}
	fields := [][2]string{
		{"model", model},
		{"response_format", format},
	}
	if language := strings.TrimSpace(cfg.Language); language != "" {
		fields = append(fields, [2]string{"language", language})
	}
	if prompt := strings.TrimSpace(cfg.Prompt); prompt != "" {
		fields = append(fields, [2]string{"prompt", prompt})
	}
	for _, field := range fields {
		if err := writer.WriteField(field[0], field[1]); err != nil {
			return result, fmt.Errorf("%w：无法组装语音转写请求", ErrMediaProcessFailed)
		}
	}
	if err := writer.Close(); err != nil {
		return result, fmt.Errorf("%w：无法组装语音转写请求", ErrMediaProcessFailed)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, requestURL, &body)
	if err != nil {
		return result, fmt.Errorf("%w：语音转写请求无效", ErrInvalidMedia)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if apiKey := strings.TrimSpace(cfg.APIKey); apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	payload, err := doASRRequest(ctx, client, endpoint, req)
	if err != nil {
		return result, err
	}
	return parseASRResponse(format, payload)
}

func doASRRequest(ctx context.Context, client *http.Client, endpoint *url.URL, req *http.Request) ([]byte, error) {
	httpClient := client
	if httpClient == nil {
		if exactLoopbackHost(endpoint.Hostname()) {
			httpClient = &http.Client{Timeout: defaultASRTimeout}
		} else {
			httpClient = outbound.StrictPublicHTTPSClient(defaultASRTimeout)
		}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("语音转写服务请求失败")
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxASRResponseBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("语音转写服务响应读取失败")
	}
	if len(payload) > maxASRResponseBytes {
		return nil, errors.New("语音转写服务响应过大")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("语音转写服务返回异常状态（HTTP %d）", resp.StatusCode)
	}
	return payload, nil
}

func transcribeQwenASR(ctx context.Context, client *http.Client, endpoint *url.URL, cfg ASRConfig, model, fileName string, audio io.Reader) (ASRResult, error) {
	var result ASRResult
	raw, err := io.ReadAll(io.LimitReader(audio, maxQwenInlineAudioBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		return result, fmt.Errorf("%w：读取音频失败", ErrInvalidMedia)
	}
	if len(raw) == 0 {
		return result, fmt.Errorf("%w：音频内容为空", ErrInvalidMedia)
	}
	if len(raw) > maxQwenInlineAudioBytes {
		return result, fmt.Errorf("%w：音频文件超过内联转写大小限制", ErrInvalidMedia)
	}
	asrOptions := map[string]any{"enable_itn": false}
	language := strings.TrimSpace(cfg.Language)
	if language != "" {
		asrOptions["language"] = language
	}
	payload := map[string]any{
		"model": model,
		"messages": []any{
			map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{
						"type": "input_audio",
						"input_audio": map[string]any{
							"data": "data:" + qwenASRAudioMIME(fileName) + ";base64," + base64.StdEncoding.EncodeToString(raw),
						},
					},
				},
			},
		},
		"stream":     false,
		"extra_body": map[string]any{"asr_options": asrOptions},
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return result, fmt.Errorf("%w：无法组装语音转写请求", ErrMediaProcessFailed)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, resolveQwenASRChatURL(endpoint), bytes.NewReader(encoded))
	if err != nil {
		return result, fmt.Errorf("%w：语音转写请求无效", ErrInvalidMedia)
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey := strings.TrimSpace(cfg.APIKey); apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	body, err := doASRRequest(ctx, client, endpoint, req)
	if err != nil {
		return result, err
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return result, errors.New("语音转写服务返回了无法解析的结果")
	}
	text := ""
	if len(parsed.Choices) > 0 {
		text = strings.TrimSpace(parsed.Choices[0].Message.Content)
	}
	result = ASRResult{Text: text, Language: language, Segments: []ASRSegment{}}
	if text != "" {
		result.Segments = append(result.Segments, ASRSegment{Start: 0, End: 1, Text: text})
		result.SRT = buildSRT(result.Segments)
	}
	return result, nil
}

type asrVerboseResponse struct {
	Text     string  `json:"text"`
	Language string  `json:"language"`
	Duration float64 `json:"duration"`
	Segments []struct {
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Text  string  `json:"text"`
	} `json:"segments"`
}

func parseASRResponse(format string, payload []byte) (ASRResult, error) {
	result := ASRResult{Segments: []ASRSegment{}}
	switch format {
	case "text":
		result.Text = strings.TrimSpace(string(payload))
		return result, nil
	case "srt":
		result.SRT = strings.TrimSpace(string(payload))
		result.Text = extractSubtitleText(result.SRT)
		return result, nil
	case "vtt":
		result.Text = extractSubtitleText(string(payload))
		return result, nil
	default:
		var parsed asrVerboseResponse
		if err := json.Unmarshal(payload, &parsed); err != nil {
			return ASRResult{}, errors.New("语音转写服务返回了无法解析的结果")
		}
		result.Text = strings.TrimSpace(parsed.Text)
		result.Language = strings.TrimSpace(parsed.Language)
		result.DurationSeconds = parsed.Duration
		for _, segment := range parsed.Segments {
			text := strings.TrimSpace(segment.Text)
			if text == "" {
				continue
			}
			start := segment.Start
			end := segment.End
			if math.IsNaN(start) || math.IsInf(start, 0) || start < 0 {
				start = 0
			}
			if math.IsNaN(end) || math.IsInf(end, 0) || end < start {
				end = start
			}
			result.Segments = append(result.Segments, ASRSegment{Start: start, End: end, Text: text})
		}
		if len(result.Segments) == 0 && result.Text != "" {
			duration := result.DurationSeconds
			if math.IsNaN(duration) || math.IsInf(duration, 0) || duration <= 0 {
				duration = 1
			}
			result.Segments = append(result.Segments, ASRSegment{Start: 0, End: duration, Text: result.Text})
		}
		if result.DurationSeconds <= 0 && len(result.Segments) > 0 {
			last := result.Segments[len(result.Segments)-1].End
			if last > 0 {
				result.DurationSeconds = last
			}
		}
		result.SRT = buildSRT(result.Segments)
		return result, nil
	}
}

func extractSubtitleText(subtitles string) string {
	lines := strings.Split(strings.ReplaceAll(subtitles, "\r\n", "\n"), "\n")
	parts := make([]string, 0, len(lines))
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || line == "WEBVTT" || strings.HasPrefix(line, "WEBVTT ") {
			continue
		}
		if strings.Contains(line, "-->") {
			continue
		}
		if _, err := strconv.Atoi(line); err == nil {
			continue
		}
		parts = append(parts, line)
	}
	return strings.Join(parts, " ")
}

func buildSRT(segments []ASRSegment) string {
	var builder strings.Builder
	index := 0
	for _, segment := range segments {
		text := strings.TrimSpace(segment.Text)
		if text == "" {
			continue
		}
		start := segment.Start
		end := segment.End
		if math.IsNaN(start) || math.IsInf(start, 0) || start < 0 {
			start = 0
		}
		if math.IsNaN(end) || math.IsInf(end, 0) || end < start {
			end = start
		}
		index++
		fmt.Fprintf(&builder, "%d\n%s --> %s\n%s\n\n", index, formatSRTTimestamp(start), formatSRTTimestamp(end), text)
	}
	return strings.TrimRight(builder.String(), "\n")
}

func formatSRTTimestamp(seconds float64) string {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		seconds = 0
	}
	totalMs := int64(math.Round(seconds * 1000))
	hours := totalMs / 3_600_000
	totalMs %= 3_600_000
	minutes := totalMs / 60_000
	totalMs %= 60_000
	secs := totalMs / 1000
	millis := totalMs % 1000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", hours, minutes, secs, millis)
}
