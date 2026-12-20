package oneclick

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"infinite-canvas/backend/internal/protocol"
	"io"
	"net/http"
	"strings"
)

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

// submitEdit creates an asynchronous Seedance edit task through the
// documented contents/generations/tasks endpoint. The returned upstream task ID
// is persisted as the step's external identity so polling can resume without
// submitting a second paid request.
func (s *Seedance) submitEdit(ctx context.Context, r StageRequest) (string, error) {
	if s == nil || s.assets == nil || s.validate == nil || !s.Supports(r.Model.Stage) || r.Kind != "ad-reference" || strings.TrimSpace(r.Model.Model) == "" ||
		r.Model.VideoProtocol != protocol.Sub2APIVideoProtocol || r.Model.Secret == "" || r.Model.Version <= 0 ||
		len(r.References) == 0 || len(r.References) > 9 || strings.TrimSpace(r.Prompt) == "" || len(r.Prompt) > 12000 ||
		r.IdempotencyKey == "" || len(r.IdempotencyKey) > 256 {
		return "", ErrDefiniteFailure
	}
	wireModel := r.Model.Model
	var in struct {
		ReferenceMode  string   `json:"referenceMode"`
		ReferenceVideo string   `json:"referenceVideo"`
		AvatarRef      string   `json:"avatarRef"`
		ProductRefs    []string `json:"productRefs"`
		AudioRefs      []string `json:"audioRefs"`
	}
	if json.Unmarshal(r.Input, &in) != nil || in.ReferenceVideo == "" || len(in.ProductRefs) > maxEditImageRefs || len(in.AudioRefs) > 4 {
		return "", ErrDefiniteFailure
	}
	images := make([]string, 0, maxEditImageRefs)
	if in.AvatarRef != "" {
		images = append(images, in.AvatarRef)
	}
	images = append(images, in.ProductRefs...)
	if in.ReferenceMode == "replica" {
		// Keyframes come only from the executor's reviewed stage outputs.
		// Never expand the user's product list or accept an arbitrary extra image
		// on the general edit path. Validate every image against the owner below.
		if in.AvatarRef != "" || len(in.AudioRefs) != 0 || !s.SupportsInput(r.Model.Stage, r.Model.Model, r.Input) || !validReplicaRefs(r) {
			return "", ErrDefiniteFailure
		}
		images = r.References[1:]
	}
	if len(images) > maxEditImageRefs {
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
	target, err := s.endpoint(ctx, r, "")
	if err != nil {
		return "", err
	}
	data := map[string]any{
		"model":                    wireModel,
		"omni_reference_task_type": "edit",
		"content":                  content,
		"duration":                 -1,
		"ratio":                    "adaptive",
		"resolution":               "720p",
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
	key := sha256.Sum256([]byte(r.IdempotencyKey))
	req.Header.Set("Idempotency-Key", hex.EncodeToString(key[:]))
	if r.BeforeSend == nil || r.BeforeSend(ctx) != nil {
		return "", ErrSubmissionUncertain
	}
	response, err := s.modelHTTP.Do(req)
	if err != nil {
		return "", safeTransportUncertain(err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		status := response.StatusCode
		if status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500 {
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
	var result struct {
		ID string `json:"id"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result) != nil {
		return "", &submissionUncertainError{detail: "上游返回无法解析的响应"}
	}
	if !externalIdentity.MatchString(result.ID) {
		return "", &submissionUncertainError{detail: "上游未返回有效任务编号"}
	}
	return result.ID, nil
}

const maxSub2APIGetRetries = 3
