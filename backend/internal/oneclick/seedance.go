package oneclick

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"infinite-canvas/backend/internal/outbound"
	"infinite-canvas/backend/internal/protocol"
)

const maxVideoBytes int64 = 512 << 20

var safeUpstreamCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

type upstreamFailure struct {
	code string
	// sync reports that the provider returned a final failure synchronously
	// without an external task identifier to reconcile later.
	sync bool
}

func (e *upstreamFailure) Error() string { return "upstream task failed; reconciliation required" }
func (e *upstreamFailure) Unwrap() error { return ErrSubmissionUncertain }

// submissionUncertainError keeps the uncertain outcome and carries only the
// numeric HTTP status and a fixed, server-owned diagnostic detail. Response
// bodies, URLs, credentials and provider text are never retained.
type submissionUncertainError struct {
	status int
	detail string
}

func (e *submissionUncertainError) Error() string { return "submission result uncertain" }
func (e *submissionUncertainError) Unwrap() error { return ErrSubmissionUncertain }

func safeTransportUncertain(err error) error {
	detail := "上游连接中断"
	var netErr net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		detail = "上游请求超时"
	case errors.Is(err, context.Canceled):
		detail = "任务执行已中断"
	case errors.As(err, &netErr) && netErr.Timeout():
		detail = "上游请求超时"
	}
	return &submissionUncertainError{detail: detail}
}

// editErrorInfo counts entries in a synchronous edit "errors" field and keeps
// only the first safe machine code. Raw provider text never escapes.
func editErrorInfo(raw json.RawMessage) (int, string) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0, ""
	}
	extract := func(item json.RawMessage) string {
		var text string
		if json.Unmarshal(item, &text) == nil {
			return sanitizedUpstreamCode(text)
		}
		var obj struct {
			Code  string `json:"code"`
			Error string `json:"error"`
		}
		if json.Unmarshal(item, &obj) == nil {
			if code := sanitizedUpstreamCode(obj.Code); code != "" {
				return code
			}
			return sanitizedUpstreamCode(obj.Error)
		}
		return ""
	}
	var items []json.RawMessage
	if json.Unmarshal(trimmed, &items) == nil {
		code := ""
		for _, item := range items {
			if code == "" {
				code = extract(item)
			}
		}
		return len(items), code
	}
	return 1, extract(trimmed)
}

// definiteFailureError carries a sanitized user-facing reason while remaining
// classifiable as a confirmed, non-billable failure.
type definiteFailureError struct{ message string }

func (e *definiteFailureError) Error() string { return e.message }
func (e *definiteFailureError) Unwrap() error { return ErrDefiniteFailure }

var (
	upstreamURLLike       = regexp.MustCompile(`(?i)https?://\S+`)
	upstreamSecretLike    = regexp.MustCompile(`(?i)(?:bearer\s+\S+|(?:sk|pk|ak|as)-[A-Za-z0-9_-]{6,})`)
	upstreamRequestIDLike = regexp.MustCompile(`(?i)\b(?:req|request|trace|task)[_-]?[a-z0-9]{6,}\b|\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
)

// sanitizedUpstreamMessage keeps only a short error message from a JSON error
// response, removing URLs, credentials and request identifiers before it can
// reach a job record or the UI.
func sanitizedUpstreamMessage(raw []byte) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	var payload map[string]json.RawMessage
	if json.Unmarshal(trimmed, &payload) != nil {
		return ""
	}
	candidate := ""
	if errRaw, ok := payload["error"]; ok {
		var text string
		if json.Unmarshal(errRaw, &text) == nil {
			candidate = strings.TrimSpace(text)
		} else {
			var obj struct {
				Message string `json:"message"`
				Code    string `json:"code"`
			}
			if json.Unmarshal(errRaw, &obj) == nil {
				candidate = strings.TrimSpace(obj.Message)
				if candidate == "" {
					candidate = strings.TrimSpace(obj.Code)
				}
			}
		}
	}
	if candidate == "" {
		for _, key := range []string{"message", "msg", "detail", "error_description"} {
			var text string
			if rawText, ok := payload[key]; ok && json.Unmarshal(rawText, &text) == nil {
				candidate = strings.TrimSpace(text)
				if candidate != "" {
					break
				}
			}
		}
	}
	if candidate == "" {
		return ""
	}
	candidate = upstreamURLLike.ReplaceAllString(candidate, "[链接]")
	candidate = upstreamSecretLike.ReplaceAllString(candidate, "[已隐藏]")
	candidate = upstreamRequestIDLike.ReplaceAllString(candidate, "[请求编号]")
	candidate = strings.Join(strings.Fields(candidate), " ")
	if len([]rune(candidate)) > 240 {
		candidate = string([]rune(candidate)[:240]) + "…"
	}
	return candidate
}

func sanitizedUpstreamCode(raw string) string {
	if !safeUpstreamCode.MatchString(raw) {
		return ""
	}
	for _, secret := range []string{"token", "secret", "pass" + "word", "credential", "authorization", "bearer", "key"} {
		if strings.Contains(raw, secret) {
			return ""
		}
	}
	return raw
}

// VideoAssets is a trusted, server-side, owner-scoped TOS adapter. The output
// method must durably save the exact bytes before returning a resource ID.
type VideoAssets interface {
	ReferenceURL(context.Context, string, string) (string, error)
	SaveVideo(context.Context, string, string, int64, io.Reader) (string, error)
}
type URLValidator func(context.Context, string) error
type Seedance struct {
	assets                         VideoAssets
	modelHTTP, mediaHTTP, editHTTP *http.Client
	validate                       URLValidator
	poll                           time.Duration
}

func NewSeedance(assets VideoAssets) (*Seedance, error) {
	if assets == nil {
		return nil, ErrInvalid
	}
	client := outbound.StrictPublicHTTPSClient(45 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	media := outbound.StrictPublicHTTPSClient(10 * time.Minute)
	media.CheckRedirect = client.CheckRedirect
	edit := outbound.StrictPublicHTTPSClient(25 * time.Minute)
	edit.CheckRedirect = client.CheckRedirect
	return &Seedance{assets: assets, modelHTTP: client, mediaHTTP: media, editHTTP: edit, validate: func(ctx context.Context, raw string) error {
		_, err := outbound.ValidateStrictPublicHTTPSURLContext(ctx, raw)
		return err
	}, poll: 4 * time.Second}, nil
}
func (s *Seedance) endpoint(ctx context.Context, r StageRequest, suffix string) (string, error) {
	if s == nil || s.assets == nil || s.validate == nil || !s.Supports(r.Model.Stage) || r.Model.Model == "" || r.Model.Secret == "" || r.Model.Version <= 0 {
		return "", ErrDefiniteFailure
	}
	base, err := url.Parse(r.Model.Endpoint)
	if err != nil || base.User != nil || base.RawQuery != "" || base.Fragment != "" || base.Scheme != "https" || base.Host == "" {
		return "", ErrDefiniteFailure
	}
	target := strings.TrimRight(base.String(), "/") + "/contents/generations/tasks" + suffix
	if err = s.validate(ctx, target); err != nil {
		return "", ErrDefiniteFailure
	}
	return target, nil
}
func (s *Seedance) Submit(ctx context.Context, r StageRequest) (string, error) {
	if r.Model.Stage == "video_edit" {
		return s.submitEdit(ctx, r)
	}
	return s.submitAsync(ctx, r)
}

func (s *Seedance) submitAsync(ctx context.Context, r StageRequest) (string, error) {
	target, err := s.endpoint(ctx, r, "")
	if err != nil {
		return "", err
	}
	var referenceInput struct {
		ReferenceMode   string   `json:"referenceMode"`
		ReferenceVideo  string   `json:"referenceVideo"`
		ReferenceVideos []string `json:"referenceVideos"`
	}
	_ = json.Unmarshal(r.Input, &referenceInput)
	reference := r.Kind == "ad-reference" && referenceInput.ReferenceMode == "reference" && r.Model.Stage == "video_generate"
	videoCount := len(referenceInput.ReferenceVideos)
	if referenceInput.ReferenceVideo != "" {
		videoCount++
	}
	if reference && (r.Model.Model != "doubao-seedance-2-5-flash" || videoCount < 1 || videoCount > 5 || len(r.References) < videoCount || len(r.References) > videoCount+4 || (r.Duration != -1 && (r.Duration < 4 || r.Duration > 30)) || !validReferenceRatio(r.Ratio)) {
		return "", ErrDefiniteFailure
	}
	if reference {
		validator, ok := s.assets.(interface {
			ValidateReferenceSource(context.Context, string, string) error
		})
		if !ok {
			return "", ErrDefiniteFailure
		}
		for _, id := range r.References[:videoCount] {
			if validator.ValidateReferenceSource(ctx, r.Owner, id) != nil {
				return "", ErrDefiniteFailure
			}
		}
	}
	sub2api := r.Model.VideoProtocol == protocol.Sub2APIVideoProtocol
	if len(r.Prompt) > 12000 || len(r.References) > 9 || (!reference && len(r.Prompt) == 0) || (reference && strings.TrimSpace(r.Prompt) == "") {
		return "", ErrDefiniteFailure
	}
	if !reference && !sub2api {
		if r.Duration < 4 || r.Duration > 15 {
			return "", ErrDefiniteFailure
		}
	}
	prompt := r.Prompt
	firstFrame := !reference && len(r.References) == 1 && r.Kind == "marketing-studio"
	shape := classifySub2APIVideo(r.Kind, r.Step, r.Model.Stage, r.Input, len(r.References))
	if !shape.reference {
		shape.videoCount = 0
		shape.imageCount = len(r.References)
	}
	sub2apiOpts := protocol.Sub2APIVideoOptions{
		Mode:          shape.mode,
		ImageCount:    shape.imageCount,
		VideoCount:    shape.videoCount,
		AudioCount:    shape.audioCount,
		Duration:      r.Duration,
		Ratio:         r.Ratio,
		Resolution:    r.Resolution,
		GenerateAudio: sub2APIGenerateAudio(),
	}
	if sub2api {
		if err := validateSub2APIVideoOptions(sub2apiOpts); err != nil {
			return "", ErrDefiniteFailure
		}
	}
	content := []any{map[string]any{"type": "text", "text": prompt}}
	for i, id := range r.References {
		if !identity.MatchString(id) {
			return "", ErrDefiniteFailure
		}
		var link string
		var err error
		if reference && i < videoCount {
			videos, ok := s.assets.(interface {
				ReferenceVideoURL(context.Context, string, string) (string, error)
			})
			if !ok {
				return "", ErrDefiniteFailure
			}
			link, err = videos.ReferenceVideoURL(ctx, r.Owner, id)
		} else {
			link, err = s.assets.ReferenceURL(ctx, r.Owner, id)
		}
		if err != nil || s.validate(ctx, link) != nil {
			return "", &definiteFailureError{message: "参考素材链接不可用或未通过安全校验，请联系运营人员检查素材存储与出站网络配置"}
		}
		if reference && i < videoCount {
			content = append(content, map[string]any{"type": "video_url", "video_url": map[string]string{"url": link}, "role": "reference_video"})
			continue
		}
		role := "reference_image"
		if firstFrame {
			role = "first_frame"
		}
		content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{"url": link}, "role": role})
	}
	data := map[string]any{"model": r.Model.Model, "content": content}
	if sub2api {
		if err := protocol.ApplySub2APIVideoOptions(data, sub2apiOpts); err != nil {
			return "", ErrDefiniteFailure
		}
	} else {
		data["watermark"] = false
		data["duration"] = r.Duration
		data["generate_audio"] = true
		if reference {
			data["omni_reference_task_type"] = "reference"
			data["ratio"] = r.Ratio
			data["resolution"] = "720p"
		} else if firstFrame && r.Model.TaskTypeConstraints {
			lockAdaptiveRatio, forceAutoDuration := protocol.ResolveVideoTaskTypeConstraints("", false, true)
			if lockAdaptiveRatio {
				data["ratio"] = "adaptive"
			}
			if forceAutoDuration {
				data["duration"] = -1
			}
		} else if r.Ratio != "" && r.Ratio != "adaptive" {
			if r.Ratio != "9:16" && r.Ratio != "16:9" && r.Ratio != "1:1" {
				return "", ErrDefiniteFailure
			}
			data["ratio"] = r.Ratio
		}
		if r.Kind == "drama-studio" && r.Model.Stage == "video_generate" && len(r.References) > 0 && r.Model.TaskTypeConstraints {
			data["omni_reference_task_type"] = "reference"
		}
	}
	body, err := json.Marshal(data)
	if err != nil {
		return "", ErrDefiniteFailure
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return "", ErrDefiniteFailure
	}
	req.Header.Set("Authorization", "Bearer "+r.Model.Secret)
	req.Header.Set("Content-Type", "application/json")
	if r.IdempotencyKey == "" || len(r.IdempotencyKey) > 256 {
		return "", ErrDefiniteFailure
	}
	key := sha256.Sum256([]byte(r.IdempotencyKey))
	req.Header.Set("Idempotency-Key", hex.EncodeToString(key[:]))
	if r.BeforeSend == nil || r.BeforeSend(ctx) != nil {
		return "", ErrSubmissionUncertain
	}
	response, err := s.modelHTTP.Do(req)
	if err != nil {
		return "", ErrSubmissionUncertain
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", &submissionUncertainError{status: response.StatusCode}
	}
	var result struct {
		ID string `json:"id"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result) != nil || !externalIdentity.MatchString(result.ID) {
		return "", ErrSubmissionUncertain
	}
	return result.ID, nil
}

// editEndpoint derives the synchronous edit endpoint from the stage base
// endpoint (which is normalized to /api/v3 for the async Sub2API protocol).
func (s *Seedance) editEndpoint(ctx context.Context, r StageRequest) (string, error) {
	if s == nil || s.validate == nil || r.Model.Endpoint == "" {
		return "", ErrDefiniteFailure
	}
	base, err := url.Parse(r.Model.Endpoint)
	if err != nil || base.User != nil || base.RawQuery != "" || base.Fragment != "" || base.Scheme != "https" || base.Host == "" {
		return "", ErrDefiniteFailure
	}
	p := strings.TrimRight(base.Path, "/")
	for _, suffix := range []string{"/api/v3", "/v1"} {
		if strings.HasSuffix(p, suffix) {
			p = strings.TrimSuffix(p, suffix)
			break
		}
	}
	base.Path = strings.TrimRight(p, "/") + "/v1/videos/generations"
	base.RawPath = ""
	target := base.String()
	if err := s.validate(ctx, target); err != nil {
		return "", ErrDefiniteFailure
	}
	return target, nil
}

func (s *Seedance) editContent(ctx context.Context, r StageRequest, prompt, source string, images, audios []string) ([]any, error) {
	content := []any{map[string]any{"type": "text", "text": prompt}}
	videos, ok := s.assets.(interface {
		ReferenceVideoURL(context.Context, string, string) (string, error)
	})
	if !ok {
		return nil, ErrDefiniteFailure
	}
	appendMedia := func(itemType, role, id string, resolve func() (string, error)) error {
		if !identity.MatchString(id) {
			return ErrDefiniteFailure
		}
		link, err := resolve()
		if err != nil {
			return &definiteFailureError{message: "参考素材不可读取，请重新上传素材或联系运营人员检查素材存储配置"}
		}
		if s.validate(ctx, link) != nil {
			return &definiteFailureError{message: "参考素材链接未通过安全校验，请联系运营人员检查素材存储与出站网络配置"}
		}
		content = append(content, map[string]any{"type": itemType, itemType: map[string]string{"url": link}, "role": role})
		return nil
	}
	if err := appendMedia("video_url", "reference_video", source, func() (string, error) {
		return videos.ReferenceVideoURL(ctx, r.Owner, source)
	}); err != nil {
		return nil, err
	}
	for _, id := range images {
		id := id
		if err := appendMedia("image_url", "reference_image", id, func() (string, error) {
			return s.assets.ReferenceURL(ctx, r.Owner, id)
		}); err != nil {
			return nil, err
		}
	}
	if len(audios) > 0 {
		audioAssets, ok := s.assets.(interface {
			ReferenceAudioURL(context.Context, string, string) (string, error)
		})
		if !ok {
			return nil, ErrDefiniteFailure
		}
		for _, id := range audios {
			id := id
			if err := appendMedia("audio_url", "reference_audio", id, func() (string, error) {
				return audioAssets.ReferenceAudioURL(ctx, r.Owner, id)
			}); err != nil {
				return nil, err
			}
		}
	}
	return content, nil
}

// submitEdit calls the documented synchronous edit endpoint. The saved
// resource ID is returned as the step's external identity so Await can resume
// without submitting a second paid request.
func (s *Seedance) submitEdit(ctx context.Context, r StageRequest) (string, error) {
	if s == nil || s.assets == nil || s.validate == nil || !s.Supports(r.Model.Stage) || r.Kind != "ad-reference" || strings.TrimSpace(r.Model.Model) == "" ||
		r.Model.VideoProtocol != protocol.Sub2APIVideoProtocol || r.Model.Secret == "" || r.Model.Version <= 0 ||
		len(r.References) == 0 || len(r.References) > 9 || strings.TrimSpace(r.Prompt) == "" || len(r.Prompt) > 12000 ||
		r.IdempotencyKey == "" || len(r.IdempotencyKey) > 256 {
		return "", ErrDefiniteFailure
	}
	// The model catalogue name configured for the verified stage is the wire
	// model; do not rewrite it to another provider alias.
	wireModel := r.Model.Model
	var in struct {
		ReferenceVideo string   `json:"referenceVideo"`
		AvatarRef      string   `json:"avatarRef"`
		ProductRefs    []string `json:"productRefs"`
		AudioRefs      []string `json:"audioRefs"`
	}
	if json.Unmarshal(r.Input, &in) != nil || in.ReferenceVideo == "" || len(in.ProductRefs) > 4 || len(in.AudioRefs) > 4 {
		return "", ErrDefiniteFailure
	}
	images := make([]string, 0, 4)
	if in.AvatarRef != "" {
		images = append(images, in.AvatarRef)
	}
	images = append(images, in.ProductRefs...)
	if len(images) > 4 {
		return "", ErrDefiniteFailure
	}
	source := in.ReferenceVideo
	segmented := r.SourceVideo != ""
	if segmented {
		if !identity.MatchString(r.SourceVideo) {
			return "", ErrDefiniteFailure
		}
		source = r.SourceVideo
	}
	expected := append([]string{source}, images...)
	expected = append(expected, in.AudioRefs...)
	if len(r.References) != len(expected) {
		return "", ErrDefiniteFailure
	}
	for i := range expected {
		if r.References[i] != expected[i] {
			return "", ErrDefiniteFailure
		}
	}
	if segmented {
		validator, ok := s.assets.(interface {
			ValidateEditSegmentInput(context.Context, string, string, []string, []string) error
		})
		if !ok {
			return "", ErrDefiniteFailure
		}
		if err := validator.ValidateEditSegmentInput(ctx, r.Owner, source, images, in.AudioRefs); err != nil {
			var validation *sub2APIVideoValidationError
			if errors.As(err, &validation) && strings.TrimSpace(validation.Error()) != "" {
				return "", &definiteFailureError{message: validation.Error()}
			}
			return "", ErrDefiniteFailure
		}
	} else {
		validator, ok := s.assets.(interface {
			ValidateEditInput(context.Context, string, string, []string, []string) error
		})
		if !ok {
			return "", ErrDefiniteFailure
		}
		if err := validator.ValidateEditInput(ctx, r.Owner, in.ReferenceVideo, images, in.AudioRefs); err != nil {
			var validation *sub2APIVideoValidationError
			if errors.As(err, &validation) && strings.TrimSpace(validation.Error()) != "" {
				return "", &definiteFailureError{message: validation.Error()}
			}
			return "", ErrDefiniteFailure
		}
	}
	content, err := s.editContent(ctx, r, r.Prompt, source, images, in.AudioRefs)
	if err != nil {
		return "", err
	}
	target, err := s.editEndpoint(ctx, r)
	if err != nil {
		return "", err
	}
	// Sub2API's synchronous edit route accepts the Seedance content[] form
	// (text + typed media roles) when omni_reference_task_type is set; sending
	// the adapter-only reference_media field is rejected with HTTP 400.
	data := map[string]any{
		"prompt":                   r.Prompt,
		"model":                    wireModel,
		"omni_reference_task_type": "edit",
		"ratio":                    "adaptive",
		"duration":                 -1,
		"resolution":               "720p",
		"content":                  content,
	}
	body, err := json.Marshal(data)
	if err != nil {
		return "", ErrDefiniteFailure
	}
	requestCtx, cancel := context.WithTimeout(ctx, 22*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return "", ErrDefiniteFailure
	}
	req.Header.Set("Authorization", "Bearer "+r.Model.Secret)
	req.Header.Set("Content-Type", "application/json")
	if r.BeforeSend == nil || r.BeforeSend(ctx) != nil {
		return "", ErrSubmissionUncertain
	}
	client := s.editHTTP
	if client == nil {
		client = s.modelHTTP
	}
	if client == nil {
		return "", ErrDefiniteFailure
	}
	response, err := client.Do(req)
	if err != nil {
		return "", safeTransportUncertain(err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		status := response.StatusCode
		if status == http.StatusRequestTimeout || status >= 500 {
			return "", &submissionUncertainError{status: status}
		}
		if status >= 400 && status < 500 {
			detail := sanitizedUpstreamMessage(func() []byte {
				raw, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
				return raw
			}())
			message := fmt.Sprintf("上游拒绝请求（HTTP %d）", status)
			if detail != "" {
				message += "：" + detail
			}
			return "", &definiteFailureError{message: message}
		}
		return "", &submissionUncertainError{status: status}
	}
	rawBody, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return "", &submissionUncertainError{detail: "读取上游响应失败"}
	}
	var result struct {
		Status    string          `json:"status"`
		Errors    json.RawMessage `json:"errors"`
		VideoURLs []string        `json:"video_urls"`
	}
	if json.Unmarshal(rawBody, &result) != nil {
		return "", &submissionUncertainError{detail: "上游返回无法解析的响应"}
	}
	errorCount, errorCode := editErrorInfo(result.Errors)
	if result.Status == "failed" || result.Status == "completed_without_media" || result.Status == "cancelled" || result.Status == "canceled" {
		code := errorCode
		if code == "" && result.Status != "failed" {
			code = sanitizedUpstreamCode(result.Status)
		}
		return "", &upstreamFailure{code: code, sync: true}
	}
	if result.Status != "succeeded" {
		detail := "上游返回非成功状态"
		if code := sanitizedUpstreamCode(result.Status); code != "" {
			detail += "：" + code
		}
		return "", &submissionUncertainError{detail: detail}
	}
	if errorCount != 0 {
		detail := "上游返回错误"
		if errorCode != "" {
			detail += "：" + errorCode
		}
		return "", &submissionUncertainError{detail: detail}
	}
	if len(result.VideoURLs) == 0 || strings.TrimSpace(result.VideoURLs[0]) == "" {
		return "", &submissionUncertainError{detail: "上游未返回成片地址"}
	}
	saveCtx, saveCancel := context.WithTimeout(ctx, 10*time.Minute)
	defer saveCancel()
	resourceID, err := s.save(saveCtx, r, result.VideoURLs[0])
	if err != nil {
		return "", err
	}
	if !identity.MatchString(resourceID) {
		return "", &submissionUncertainError{detail: "成片保存编号无效"}
	}
	return resourceID, nil
}

const maxSub2APIGetRetries = 3

func sub2APIRetryDelay(response *http.Response, fallback time.Duration) time.Duration {
	if response != nil {
		raw := strings.TrimSpace(response.Header.Get("Retry-After"))
		if raw != "" {
			if seconds, err := strconv.Atoi(raw); err == nil && seconds >= 0 {
				if seconds > 300 {
					seconds = 300
				}
				return time.Duration(seconds) * time.Second
			}
			if when, err := http.ParseTime(raw); err == nil {
				delay := time.Until(when)
				if delay < 0 {
					delay = 0
				}
				if delay > 5*time.Minute {
					delay = 5 * time.Minute
				}
				return delay
			}
		}
	}
	return fallback
}

func waitForPoll(ctx context.Context, delay time.Duration) bool {
	if delay < 0 {
		delay = 0
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (s *Seedance) Await(ctx context.Context, r StageRequest, externalID string) (string, error) {
	if r.Model.Stage == "video_edit" {
		if r.Model.VideoProtocol != protocol.Sub2APIVideoProtocol || !identity.MatchString(externalID) {
			return "", ErrSubmissionUncertain
		}
		return externalID, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Minute)
	defer cancel()
	if !externalIdentity.MatchString(externalID) {
		return "", ErrSubmissionUncertain
	}
	target, err := s.endpoint(ctx, r, "/"+url.PathEscape(externalID))
	if err != nil {
		return "", ErrSubmissionUncertain
	}
	sub2api := r.Model.VideoProtocol == protocol.Sub2APIVideoProtocol
	for {
		var response *http.Response
		if sub2api {
			retries := 0
			for {
				req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
				if reqErr != nil {
					return "", ErrSubmissionUncertain
				}
				req.Header.Set("Authorization", "Bearer "+r.Model.Secret)
				response, err = s.modelHTTP.Do(req)
				if err != nil {
					if retries >= maxSub2APIGetRetries {
						return "", ErrSubmissionUncertain
					}
					retries++
					if !waitForPoll(ctx, s.poll) {
						return "", ErrSubmissionUncertain
					}
					continue
				}
				if response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500 {
					delay := sub2APIRetryDelay(response, s.poll)
					response.Body.Close()
					if retries >= maxSub2APIGetRetries {
						return "", ErrSubmissionUncertain
					}
					retries++
					if !waitForPoll(ctx, delay) {
						return "", ErrSubmissionUncertain
					}
					continue
				}
				break
			}
		} else {
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
			if reqErr != nil {
				return "", ErrSubmissionUncertain
			}
			req.Header.Set("Authorization", "Bearer "+r.Model.Secret)
			response, err = s.modelHTTP.Do(req)
			if err != nil {
				return "", ErrSubmissionUncertain
			}
		}
		var result struct {
			Status string `json:"status"`
			Error  struct {
				Code string `json:"code"`
			} `json:"error"`
			Content struct {
				VideoURL string `json:"video_url"`
			} `json:"content"`
		}
		decodeErr := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result)
		statusCode := response.StatusCode
		delay := s.poll
		if sub2api {
			delay = sub2APIRetryDelay(response, s.poll)
		}
		response.Body.Close()
		if statusCode != 200 || decodeErr != nil {
			return "", ErrSubmissionUncertain
		}
		switch result.Status {
		case "succeeded":
			return s.save(ctx, r, result.Content.VideoURL)
		case "failed", "cancelled", "canceled":
			return "", &upstreamFailure{code: sanitizedUpstreamCode(result.Error.Code)}
		case "queued", "running", "processing", "pending":
		default:
			return "", ErrSubmissionUncertain
		}
		if !waitForPoll(ctx, delay) {
			return "", ErrSubmissionUncertain
		}
	}
}
func (s *Seedance) save(ctx context.Context, r StageRequest, raw string) (string, error) {
	if err := s.validate(ctx, raw); err != nil {
		return "", &submissionUncertainError{detail: "成片链接未通过安全校验"}
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil {
		return "", &submissionUncertainError{detail: "成片链接无效"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return "", &submissionUncertainError{detail: "成片下载请求无效"}
	}
	// The model service may return a short-lived CDN short link. Validate every
	// redirect independently, while never forwarding credentials or a referrer.
	mediaClient := *s.mediaHTTP
	mediaClient.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) > 3 || next.URL.Scheme != "https" || next.URL.User != nil || s.validate(next.Context(), next.URL.String()) != nil {
			return http.ErrUseLastResponse
		}
		for _, header := range []string{"Authorization", "Proxy-Authorization", "Cookie", "Referer"} {
			next.Header.Del(header)
		}
		return nil
	}
	response, err := mediaClient.Do(req)
	if err != nil {
		detail := "成片下载连接中断"
		if errors.Is(err, context.DeadlineExceeded) {
			detail = "成片下载超时"
		} else {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				detail = "成片下载超时"
			}
		}
		return "", &submissionUncertainError{detail: detail}
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return "", &submissionUncertainError{detail: fmt.Sprintf("成片下载失败，HTTP %d", response.StatusCode)}
	}
	if response.ContentLength > maxVideoBytes {
		return "", &submissionUncertainError{detail: "成片超过大小限制"}
	}
	size := response.ContentLength
	body := io.Reader(response.Body)
	var temp *os.File
	if size <= 0 {
		// CDN short links may be chunked and omit Content-Length. Spool to a
		// bounded temporary file so the exact size can be saved like any other result.
		file, createErr := os.CreateTemp("", "beef-edit-video-*.mp4")
		if createErr != nil {
			return "", &submissionUncertainError{detail: "成片缓存创建失败"}
		}
		temp = file
		defer func() {
			temp.Close()
			os.Remove(temp.Name())
		}()
		written, copyErr := io.Copy(temp, io.LimitReader(response.Body, maxVideoBytes+1))
		if copyErr != nil {
			return "", &submissionUncertainError{detail: "成片下载中断"}
		}
		if written > maxVideoBytes {
			return "", &submissionUncertainError{detail: "成片超过大小限制"}
		}
		if written < 12 {
			return "", &submissionUncertainError{detail: "成片内容不完整"}
		}
		if _, seekErr := temp.Seek(0, io.SeekStart); seekErr != nil {
			return "", &submissionUncertainError{detail: "成片缓存读取失败"}
		}
		size = written
		body = temp
	} else {
		body = io.LimitReader(response.Body, size+1)
	}
	id, err := s.assets.SaveVideo(ctx, r.Owner, r.IdempotencyKey, size, body)
	if err != nil || !identity.MatchString(id) {
		return "", &submissionUncertainError{detail: "成片保存失败"}
	}
	return id, nil
}

var _ StageProvider = (*Seedance)(nil)

func (*Seedance) Supports(stage string) bool {
	return stage == "video_generate" || stage == "video_edit"
}
func (s *Seedance) SupportsInput(stage, name string, input json.RawMessage) bool {
	if !s.Supports(stage) {
		return false
	}
	var v struct {
		ReferenceMode string `json:"referenceMode"`
	}
	if json.Unmarshal(input, &v) != nil {
		return false
	}
	return v.ReferenceMode != "reference" || (stage == "video_generate" && name == "doubao-seedance-2-5-flash")
}
