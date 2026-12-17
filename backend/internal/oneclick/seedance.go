package oneclick

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"infinite-canvas/backend/internal/outbound"
)

const maxVideoBytes int64 = 512 << 20

var safeUpstreamCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

type upstreamFailure struct{ code string }

func (e *upstreamFailure) Error() string { return "upstream task failed; reconciliation required" }
func (e *upstreamFailure) Unwrap() error { return ErrSubmissionUncertain }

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
	assets               VideoAssets
	modelHTTP, mediaHTTP *http.Client
	validate             URLValidator
	poll                 time.Duration
}

func NewSeedance(assets VideoAssets) (*Seedance, error) {
	if assets == nil {
		return nil, ErrInvalid
	}
	client := outbound.StrictPublicHTTPSClient(45 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	media := outbound.StrictPublicHTTPSClient(10 * time.Minute)
	media.CheckRedirect = client.CheckRedirect
	return &Seedance{assets: assets, modelHTTP: client, mediaHTTP: media, validate: func(ctx context.Context, raw string) error {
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
	target, err := s.endpoint(ctx, r, "")
	if err != nil {
		return "", err
	}
	edit := r.Model.Stage == "video_edit"
	var referenceInput struct {
		ReferenceMode   string   `json:"referenceMode"`
		ReferenceVideo  string   `json:"referenceVideo"`
		ReferenceVideos []string `json:"referenceVideos"`
		AvatarRef       string   `json:"avatarRef"`
		ProductRefs     []string `json:"productRefs"`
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
	// Only the documented Seedance 2.5 models accept the edit-specific
	// arguments. An arbitrary operator-selected model must not silently receive
	// a payload intended for a different upstream protocol.
	if edit && (r.Kind != "ad-reference" || (r.Model.Model != "doubao-seedance-2-5" && r.Model.Model != "doubao-seedance-2-5-flash") || len(r.References) < 2 || len(r.References) > 5) {
		return "", ErrDefiniteFailure
	}
	if edit {
		validator, ok := s.assets.(interface {
			ValidateEditSource(context.Context, string, string) error
		})
		if !ok || validator.ValidateEditSource(ctx, r.Owner, r.References[0]) != nil {
			return "", ErrDefiniteFailure
		}
	}
	if len(r.Prompt) > 12000 || len(r.References) > 9 || (!edit && !reference && (len(r.Prompt) == 0 || r.Duration < 4 || r.Duration > 15)) || (reference && strings.TrimSpace(r.Prompt) == "") {
		return "", ErrDefiniteFailure
	}
	prompt := r.Prompt
	if edit {
		var input struct {
			AvatarRef   string   `json:"avatarRef"`
			ProductRefs []string `json:"productRefs"`
		}
		if json.Unmarshal(r.Input, &input) != nil {
			return "", ErrDefiniteFailure
		}
		var instructions []string
		for i, ref := range r.References[1:] {
			if ref == input.AvatarRef && ref != "" {
				instructions = append(instructions, fmt.Sprintf("将视频中的出镜人替换为参考图片%d的人物，保留原动作和表情。", i+1))
				continue
			}
			found := false
			for _, product := range input.ProductRefs {
				if ref == product && ref != "" {
					found = true
					break
				}
			}
			if !found {
				return "", ErrDefiniteFailure
			}
			instructions = append(instructions, fmt.Sprintf("将视频中的产品替换为参考图片%d中的产品，忠实保留其外观与包装文字。", i+1))
		}
		prompt = "编辑参考视频。保留原视频场景、构图、镜头运动、节奏和自然声音。" + strings.Join(instructions, "") + "\n" + prompt
	}
	content := []any{map[string]any{"type": "text", "text": prompt}}
	for i, id := range r.References {
		if !identity.MatchString(id) {
			return "", ErrDefiniteFailure
		}
		var link string
		var err error
		if (edit && i == 0) || (reference && i < videoCount) {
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
			return "", ErrDefiniteFailure
		}
		if (edit && i == 0) || (reference && i < videoCount) {
			content = append(content, map[string]any{"type": "video_url", "video_url": map[string]string{"url": link}, "role": "reference_video"})
			continue
		}
		role := "reference_image"
		if len(r.References) == 1 && r.Kind == "marketing-studio" {
			role = "first_frame"
		}
		content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{"url": link}, "role": role})
	}
	data := map[string]any{"model": r.Model.Model, "content": content, "watermark": false, "duration": r.Duration, "generate_audio": true}
	if reference {
		data["omni_reference_task_type"] = "reference"
		data["ratio"] = r.Ratio
		data["resolution"] = "720p"
	} else if edit {
		data["duration"] = -1
		data["ratio"] = "adaptive"
		data["resolution"] = "720p"
		data["omni_reference_task_type"] = "edit"
	} else if r.Ratio != "" && r.Ratio != "adaptive" {
		if r.Ratio != "9:16" && r.Ratio != "16:9" && r.Ratio != "1:1" {
			return "", ErrDefiniteFailure
		}
		data["ratio"] = r.Ratio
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
		return "", ErrSubmissionUncertain
	}
	var result struct {
		ID string `json:"id"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result) != nil || !externalIdentity.MatchString(result.ID) {
		return "", ErrSubmissionUncertain
	}
	return result.ID, nil
}
func (s *Seedance) Await(ctx context.Context, r StageRequest, externalID string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Minute)
	defer cancel()
	if !externalIdentity.MatchString(externalID) {
		return "", ErrSubmissionUncertain
	}
	target, err := s.endpoint(ctx, r, "/"+url.PathEscape(externalID))
	if err != nil {
		return "", ErrSubmissionUncertain
	}
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return "", ErrSubmissionUncertain
		}
		req.Header.Set("Authorization", "Bearer "+r.Model.Secret)
		response, err := s.modelHTTP.Do(req)
		if err != nil {
			return "", ErrSubmissionUncertain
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
		response.Body.Close()
		if response.StatusCode != 200 || decodeErr != nil {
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
		timer := time.NewTimer(s.poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", ErrSubmissionUncertain
		case <-timer.C:
		}
	}
}
func (s *Seedance) save(ctx context.Context, r StageRequest, raw string) (string, error) {
	if err := s.validate(ctx, raw); err != nil {
		return "", ErrSubmissionUncertain
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil {
		return "", ErrSubmissionUncertain
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return "", ErrSubmissionUncertain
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
		return "", ErrSubmissionUncertain
	}
	defer response.Body.Close()
	if response.StatusCode != 200 || response.ContentLength <= 0 || response.ContentLength > maxVideoBytes {
		return "", ErrSubmissionUncertain
	}
	id, err := s.assets.SaveVideo(ctx, r.Owner, r.IdempotencyKey, response.ContentLength, io.LimitReader(response.Body, response.ContentLength+1))
	if err != nil || !identity.MatchString(id) {
		return "", ErrSubmissionUncertain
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
