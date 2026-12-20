package oneclick

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/outbound"
)

const maxImageBytes int64 = 16 << 20
const maxTextPromptBytes = 256 << 10
const maxTextOutputBytes = 128 << 10

// ImageStore is owner-scoped; references may only be opened for their owner.
type ImageStore interface {
	ScopedTOS
	OpenStream(context.Context, string, string, int64) (*model.Resource, io.ReadCloser, int64, error)
}
type openAIResult struct {
	ID         string `gorm:"primaryKey;size:64"`
	JobID      string `gorm:"not null;uniqueIndex:idx_openai_job_step,priority:1;size:128"`
	Step       string `gorm:"not null;uniqueIndex:idx_openai_job_step,priority:2;size:64"`
	Owner      string `gorm:"not null;index;size:128"`
	Stage      string `gorm:"not null;size:32"`
	State      string `gorm:"not null;size:20"`
	Text       string `gorm:"type:text"`
	ResourceID string `gorm:"size:128"`
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (openAIResult) TableName() string { return "creative_oneclick_openai_results" }

type OpenAIStages struct {
	db             *gorm.DB
	assets         ImageStore
	client         *http.Client
	loopbackClient *http.Client
	mediaClient    *http.Client
	validate       URLValidator
}

var _ StageProvider = (*OpenAIStages)(nil)

func allowLoopbackModels() bool {
	return os.Getenv("CREATIVE_ALLOW_LOOPBACK_MODELS") == "1"
}

// isLoopbackModelEndpoint accepts only explicit local HTTP gateways. Every
// other scheme, host spelling, authority component or path traversal stays
// rejected by the default strict public-HTTPS policy.
func isLoopbackModelEndpoint(u *url.URL) bool {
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

func newLoopbackHTTPClient() *http.Client {
	return &http.Client{
		Timeout:       180 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (s *OpenAIStages) loopbackHTTP() *http.Client {
	if s.loopbackClient != nil {
		return s.loopbackClient
	}
	return newLoopbackHTTPClient()
}

func isOpenAIMultipartImageEditModel(name string) bool {
	return strings.HasPrefix(name, "gptfree-pool/gpt-image-") || strings.HasPrefix(name, "gpt-image-")
}

func (s *OpenAIStages) Supports(stage string) bool {
	return s != nil && (isTextStage(stage) || stage == "image_generate" || stage == "image_edit")
}
func (s *OpenAIStages) SupportsModel(stage, name string) bool {
	if !s.Supports(stage) {
		return false
	}
	return stage != "image_edit" || name == "doubao-seedream-5-0-pro" || isOpenAIMultipartImageEditModel(name)
}

func NewOpenAIStages(db *gorm.DB, assets ImageStore) (*OpenAIStages, error) {
	if db == nil || assets == nil {
		return nil, ErrInvalid
	}
	if err := db.AutoMigrate(&openAIResult{}); err != nil {
		return nil, err
	}
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client := outbound.StrictPublicHTTPSClient(180 * time.Second)
	client.CheckRedirect = noRedirect
	media := outbound.StrictPublicHTTPSClient(60 * time.Second)
	media.CheckRedirect = noRedirect
	return &OpenAIStages{db: db, assets: assets, client: client, loopbackClient: newLoopbackHTTPClient(), mediaClient: media, validate: func(ctx context.Context, raw string) error {
		_, err := outbound.ValidateStrictPublicHTTPSURLContext(ctx, raw)
		return err
	}}, nil
}
func (s *OpenAIStages) endpoint(ctx context.Context, r StageRequest, suffix string) (string, error) {
	maxPrompt := 12000
	if isTextStage(r.Model.Stage) {
		maxPrompt = maxTextPromptBytes
	}
	if s == nil || s.assets == nil || s.db == nil || s.validate == nil || r.Model.Secret == "" || r.Model.Model == "" || r.Model.Version <= 0 || r.Owner == "" || !identity.MatchString(r.JobID) || !identity.MatchString(r.Step) || r.IdempotencyKey != r.JobID+":"+r.Step || len(r.Prompt) == 0 || len(r.Prompt) > maxPrompt || len(r.References) > 4 {
		return "", ErrDefiniteFailure
	}
	for _, id := range r.References {
		if !identity.MatchString(id) {
			return "", ErrDefiniteFailure
		}
	}
	base, err := url.Parse(r.Model.Endpoint)
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return "", ErrDefiniteFailure
	}
	loopback := allowLoopbackModels() && isLoopbackModelEndpoint(base)
	if base.Scheme != "https" && !loopback {
		return "", ErrDefiniteFailure
	}
	target := strings.TrimRight(base.String(), "/") + suffix
	if !loopback {
		if err = s.validate(ctx, target); err != nil {
			return "", ErrDefiniteFailure
		}
	}
	return target, nil
}

func referenceImageExtension(mimeType string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/png":
		return ".png", true
	case "image/jpeg":
		return ".jpg", true
	case "image/webp":
		return ".webp", true
	}
	return "", false
}

func (s *OpenAIStages) multipartImageEdit(ctx context.Context, r StageRequest) (*bytes.Buffer, string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, field := range [][2]string{{"model", r.Model.Model}, {"prompt", r.Prompt}, {"size", stageImageSize(r)}} {
		if err := writer.WriteField(field[0], field[1]); err != nil {
			return nil, "", ErrDefiniteFailure
		}
	}
	for index, id := range r.References {
		res, stream, _, err := s.assets.OpenStream(ctx, r.Owner, id, 0)
		if err != nil || stream == nil || res == nil || res.UserID != r.Owner || res.Status != model.ResourceStatusReady || res.Kind != "image" || res.Size <= 0 || res.Size > maxImageBytes {
			if stream != nil {
				stream.Close()
			}
			return nil, "", ErrDefiniteFailure
		}
		ext, ok := referenceImageExtension(res.MimeType)
		if !ok {
			stream.Close()
			return nil, "", ErrDefiniteFailure
		}
		data, readErr := io.ReadAll(io.LimitReader(stream, maxImageBytes+1))
		closeErr := stream.Close()
		if readErr != nil || closeErr != nil || len(data) == 0 || int64(len(data)) > maxImageBytes {
			return nil, "", ErrDefiniteFailure
		}
		part, partErr := writer.CreateFormFile("image", fmt.Sprintf("ref-%d%s", index+1, ext))
		if partErr != nil {
			return nil, "", ErrDefiniteFailure
		}
		if _, err = part.Write(data); err != nil {
			return nil, "", ErrDefiniteFailure
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", ErrDefiniteFailure
	}
	return &body, writer.FormDataContentType(), nil
}

func (s *OpenAIStages) Submit(ctx context.Context, r StageRequest) (string, error) {
	stage := r.Model.Stage
	textStage := isTextStage(stage)
	if !textStage && stage != "image_generate" && stage != "image_edit" {
		return "", ErrDefiniteFailure
	}
	if stage == "image_generate" && len(r.References) != 0 || stage == "image_edit" && len(r.References) == 0 {
		return "", ErrDefiniteFailure
	}
	suffix := "/chat/completions"
	if !textStage {
		suffix = "/images/generations"
		if stage == "image_edit" {
			if isOpenAIMultipartImageEditModel(r.Model.Model) {
				suffix = "/images/edits"
			} else if r.Model.Model != "doubao-seedream-5-0-pro" {
				// Unknown edit protocols cannot safely receive a multipart upload:
				// the SaaS contract requires account-owned TOS links.
				return "", ErrDefiniteFailure
			}
		}
	}
	endpoint, err := s.endpoint(ctx, r, suffix)
	if err != nil {
		return "", err
	}
	var requestBody io.Reader
	contentType := "application/json"
	if textStage {
		var content any = r.Prompt
		if len(r.References) > 0 {
			parts := []any{map[string]any{"type": "text", "text": r.Prompt}}
			for _, id := range r.References {
				res, link, e := s.assets.PresignDownloadURL(ctx, r.Owner, id, "inline")
				if e != nil || res == nil || res.UserID != r.Owner || res.Kind != "image" || res.Status != model.ResourceStatusReady || s.validate(ctx, link) != nil {
					return "", ErrDefiniteFailure
				}
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": link}})
			}
			content = parts
		}
		messages := []any{}
		if r.SystemPrompt != "" {
			messages = append(messages, map[string]any{"role": "system", "content": r.SystemPrompt})
		}
		messages = append(messages, map[string]any{"role": "user", "content": content})
		encoded, e := json.Marshal(map[string]any{"model": r.Model.Model, "messages": messages, "temperature": 0.7, "max_tokens": 16000, "stream": false})
		if e != nil {
			return "", ErrDefiniteFailure
		}
		requestBody = bytes.NewReader(encoded)
	} else if stage == "image_generate" {
		size := stageImageSize(r)
		payload := map[string]any{"model": r.Model.Model, "prompt": r.Prompt, "size": size}
		if !isOpenAIMultipartImageEditModel(r.Model.Model) {
			payload["response_format"] = "b64_json"
		}
		encoded, e := json.Marshal(payload)
		if e != nil {
			return "", ErrDefiniteFailure
		}
		requestBody = bytes.NewReader(encoded)
	} else if isOpenAIMultipartImageEditModel(r.Model.Model) {
		body, formContentType, e := s.multipartImageEdit(ctx, r)
		if e != nil {
			return "", e
		}
		requestBody = body
		contentType = formContentType
	} else {
		signer, ok := s.assets.(scopedModelTOS)
		if !ok {
			return "", ErrDefiniteFailure
		}
		links := make([]string, 0, len(r.References))
		for _, id := range r.References {
			res, link, e := signer.PresignModelInputURL(ctx, r.Owner, id)
			if e != nil || res == nil || res.UserID != r.Owner || res.Status != model.ResourceStatusReady || res.Kind != "image" || res.Size <= 0 || res.Size > maxImageBytes || (res.MimeType != "image/png" && res.MimeType != "image/jpeg" && res.MimeType != "image/webp") || s.validate(ctx, link) != nil {
				return "", ErrDefiniteFailure
			}
			links = append(links, link)
		}
		var image any = links
		if len(links) == 1 {
			image = links[0]
		}
		encoded, e := json.Marshal(map[string]any{"model": r.Model.Model, "prompt": r.Prompt, "size": stageImageSize(r), "response_format": "b64_json", "image": image})
		if e != nil {
			return "", ErrDefiniteFailure
		}
		requestBody = bytes.NewReader(encoded)

	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, requestBody)
	if err != nil {
		return "", ErrDefiniteFailure
	}
	req.Header.Set("Authorization", "Bearer "+r.Model.Secret)
	req.Header.Set("Content-Type", contentType)
	id := kernel.NewID()
	record := openAIResult{ID: id, JobID: r.JobID, Step: r.Step, Owner: r.Owner, Stage: stage, State: "sending", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if err = s.db.WithContext(ctx).Create(&record).Error; err != nil {
		return "", ErrSubmissionUncertain
	}
	// Preparing multipart bodies and persisting the journal can take time.
	// Recheck the durable lease and frozen budget immediately before network IO.
	if r.BeforeSend == nil || r.BeforeSend(ctx) != nil {
		return "", ErrSubmissionUncertain
	}
	client := s.client
	if u, parseErr := url.Parse(endpoint); parseErr == nil && allowLoopbackModels() && isLoopbackModelEndpoint(u) {
		client = s.loopbackHTTP()
	}
	response, err := client.Do(req)
	if err != nil {
		return "", ErrSubmissionUncertain
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", ErrSubmissionUncertain
	}
	responseLimit := int64(24 << 20)
	if textStage {
		responseLimit = 1 << 20
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, responseLimit+1))
	if err != nil || int64(len(raw)) > responseLimit {
		return "", ErrSubmissionUncertain
	}
	values := map[string]any{"state": "ready", "updated_at": time.Now().UTC()}
	if textStage {
		var data struct {
			Choices []struct {
				FinishReason string `json:"finish_reason"`
				Message      struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if json.Unmarshal(raw, &data) != nil || len(data.Choices) == 0 || data.Choices[0].FinishReason == "length" || strings.TrimSpace(data.Choices[0].Message.Content) == "" || len(data.Choices[0].Message.Content) > maxTextOutputBytes {
			return "", ErrSubmissionUncertain
		}
		values["text"] = strings.TrimSpace(data.Choices[0].Message.Content)
	} else {
		var data struct {
			Data []struct {
				Base64 string `json:"b64_json"`
				URL    string `json:"url"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &data) != nil || len(data.Data) == 0 {
			return "", ErrSubmissionUncertain
		}
		var image []byte
		if data.Data[0].Base64 != "" {
			image, err = base64.StdEncoding.DecodeString(data.Data[0].Base64)
		} else if data.Data[0].URL != "" {
			image, err = s.download(ctx, data.Data[0].URL)
		} else {
			return "", ErrSubmissionUncertain
		}
		if err != nil || int64(len(image)) > maxImageBytes || imageMIME(image) == "" {
			return "", ErrSubmissionUncertain
		}
		sum := sha256.Sum256([]byte("openai-image:" + r.IdempotencyKey))
		key := hex.EncodeToString(sum[:])
		res, _, e := s.assets.StoreStream(ctx, r.Owner, "image", "generated-image", imageMIME(image), int64(len(image)), 0, 0, 0, bytes.NewReader(image), &key)
		if e != nil || res == nil || res.UserID != r.Owner || res.Kind != "image" || res.Status != model.ResourceStatusReady {
			return "", ErrSubmissionUncertain
		}
		values["resource_id"] = res.ID
	}
	result := s.db.WithContext(context.WithoutCancel(ctx)).Model(&openAIResult{}).Where("id=? AND owner=? AND state=?", id, r.Owner, "sending").Updates(values)
	if result.Error != nil || result.RowsAffected != 1 {
		return "", ErrSubmissionUncertain
	}
	return id, nil
}
func stageImageSize(r StageRequest) string {
	if strings.HasPrefix(r.Step, "replica-image-") {
		switch r.Ratio {
		case "9:16":
			return "864x1536"
		case "16:9":
			return "1536x864"
		case "4:3":
			return "1536x1152"
		case "3:4":
			return "1152x1536"
		case "21:9":
			return "1792x768"
		}
	}
	return imageSize(r.Ratio)
}
func imageSize(ratio string) string {
	switch ratio {
	case "9:16", "3:4":
		return "1024x1536"
	case "16:9", "4:3":
		return "1536x1024"
	default:
		return "1024x1024"
	}
}
func imageMIME(data []byte) string {
	if len(data) < 12 {
		return ""
	}
	switch http.DetectContentType(data) {
	case "image/png":
		return "image/png"
	case "image/jpeg":
		return "image/jpeg"
	case "image/webp":
		return "image/webp"
	}
	return ""
}
func (s *OpenAIStages) download(ctx context.Context, raw string) ([]byte, error) {
	u, err := url.Parse(raw)
	loopback := err == nil && allowLoopbackModels() && isLoopbackModelEndpoint(u)
	if !loopback {
		if s.validate(ctx, raw) != nil {
			return nil, ErrSubmissionUncertain
		}
		if err != nil || u.Scheme != "https" || u.User != nil {
			return nil, ErrSubmissionUncertain
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, ErrSubmissionUncertain
	}
	client := s.mediaClient
	if loopback {
		client = s.loopbackHTTP()
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, ErrSubmissionUncertain
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength > maxImageBytes {
		return nil, ErrSubmissionUncertain
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxImageBytes+1))
	if err != nil || int64(len(data)) > maxImageBytes {
		return nil, ErrSubmissionUncertain
	}
	return data, nil
}
func (s *OpenAIStages) Await(ctx context.Context, r StageRequest, id string) (string, error) {
	if s == nil || !externalIdentity.MatchString(id) || r.Owner == "" {
		return "", ErrSubmissionUncertain
	}
	var row openAIResult
	if err := s.db.WithContext(ctx).Where("id=? AND owner=? AND job_id=? AND step=? AND stage=? AND state=?", id, r.Owner, r.JobID, r.Step, r.Model.Stage, "ready").Take(&row).Error; err != nil {
		return "", ErrSubmissionUncertain
	}
	if isTextStage(row.Stage) {
		if row.Text == "" {
			return "", ErrSubmissionUncertain
		}
		return row.Text, nil
	}
	resource, err := s.assets.LookupResource(ctx, r.Owner, row.ResourceID)
	if err != nil || resource == nil || resource.UserID != r.Owner || resource.Status != model.ResourceStatusReady || resource.Kind != "image" {
		return "", ErrSubmissionUncertain
	}
	return row.ResourceID, nil
}
