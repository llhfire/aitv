package oneclick

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/outbound"
)

const qwenTTSModel = "qwen3-tts-flash"
const maxTTSAudio = 20 << 20

// QwenTTS journals synchronous submissions before sending. Unknown outcomes
// stay in sending state and are never automatically resubmitted.
type QwenTTS struct {
	db       *gorm.DB
	assets   ScopedTOS
	client   *http.Client
	validate URLValidator
	voice    string
}

func NewQwenTTS(db *gorm.DB, assets ScopedTOS, voice string) (*QwenTTS, error) {
	if db == nil || assets == nil || !identity.MatchString(voice) || len(voice) > 64 {
		return nil, ErrInvalid
	}
	if err := db.AutoMigrate(&openAIResult{}); err != nil {
		return nil, err
	}
	client := outbound.StrictPublicHTTPSClient(120 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &QwenTTS{db: db, assets: assets, client: client, voice: voice, validate: func(ctx context.Context, s string) error {
		_, e := outbound.ValidateStrictPublicHTTPSURLContext(ctx, s)
		return e
	}}, nil
}
func (s *QwenTTS) Supports(stage string) bool { return s != nil && stage == "voice_generate" }
func (s *QwenTTS) SupportsModel(stage, name string) bool {
	return s.Supports(stage) && name == qwenTTSModel
}
func (s *QwenTTS) Submit(ctx context.Context, r StageRequest) (string, error) {
	if s == nil || s.db == nil || s.assets == nil || s.client == nil || s.validate == nil || !s.SupportsModel(r.Model.Stage, r.Model.Model) || r.Model.Secret == "" || r.Model.Version < 1 || !identity.MatchString(r.Owner) || !identity.MatchString(r.JobID) || !identity.MatchString(r.Step) || r.IdempotencyKey != r.JobID+":"+r.Step || r.BeforeSend == nil || strings.TrimSpace(r.Prompt) == "" || len(r.Prompt) > 1024 || len(r.References) != 0 {
		return "", ErrDefiniteFailure
	}
	u, err := url.Parse(r.Model.Endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasSuffix(u.Hostname(), ".cn-beijing.maas.aliyuncs.com") || u.Port() != "" || strings.TrimRight(u.Path, "/") != "/compatible-mode/v1" {
		return "", ErrDefiniteFailure
	}
	u.Path = "/api/v1/services/aigc/multimodal-generation/generation"
	if s.validate(ctx, u.String()) != nil {
		return "", ErrDefiniteFailure
	}
	body, _ := json.Marshal(map[string]any{"model": qwenTTSModel, "input": map[string]string{"text": r.Prompt, "voice": s.voice, "language_type": "Chinese"}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return "", ErrDefiniteFailure
	}
	req.Header.Set("Authorization", "Bearer "+r.Model.Secret)
	req.Header.Set("Content-Type", "application/json")
	id := uuid.NewString()
	record := openAIResult{ID: id, JobID: r.JobID, Step: r.Step, Owner: r.Owner, Stage: r.Model.Stage, State: "sending", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if s.db.WithContext(ctx).Create(&record).Error != nil {
		return "", ErrSubmissionUncertain
	}
	if r.BeforeSend(ctx) != nil {
		return "", ErrSubmissionUncertain
	}
	res, err := s.client.Do(req)
	if err != nil {
		return "", ErrSubmissionUncertain
	}
	var data struct {
		Output struct {
			Audio struct {
				URL string `json:"url"`
			} `json:"audio"`
		} `json:"output"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&data)
	res.Body.Close()
	if res.StatusCode != 200 || err != nil || data.Output.Audio.URL == "" {
		return "", ErrSubmissionUncertain
	}
	audio, err := url.Parse(data.Output.Audio.URL)
	if err != nil || audio.User != nil || audio.Fragment != "" || (audio.Scheme != "https" && audio.Scheme != "http") || !strings.HasSuffix(audio.Hostname(), ".oss-cn-beijing.aliyuncs.com") || audio.Port() != "" {
		return "", ErrSubmissionUncertain
	}
	audio.Scheme = "https"
	if s.validate(ctx, audio.String()) != nil {
		return "", ErrSubmissionUncertain
	}
	get, err := http.NewRequestWithContext(ctx, http.MethodGet, audio.String(), nil)
	if err != nil {
		return "", ErrSubmissionUncertain
	}
	read, err := s.client.Do(get)
	if err != nil {
		return "", ErrSubmissionUncertain
	}
	wav, err := io.ReadAll(io.LimitReader(read.Body, maxTTSAudio+1))
	read.Body.Close()
	if read.StatusCode != 200 || err != nil || len(wav) < 44 || len(wav) > maxTTSAudio || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return "", ErrSubmissionUncertain
	}
	hash := sha256.Sum256([]byte("qwen-tts:" + r.IdempotencyKey))
	key := hex.EncodeToString(hash[:])
	resource, _, err := s.assets.StoreStream(ctx, r.Owner, "audio", "voice.wav", "audio/wav", int64(len(wav)), 0, 0, 0, bytes.NewReader(wav), &key)
	if err != nil || resource == nil || resource.UserID != r.Owner || resource.Status != model.ResourceStatusReady {
		return "", ErrSubmissionUncertain
	}
	result := s.db.WithContext(context.WithoutCancel(ctx)).Model(&openAIResult{}).Where("id=? AND owner=? AND state=?", id, r.Owner, "sending").Updates(map[string]any{"state": "ready", "resource_id": resource.ID, "updated_at": time.Now().UTC()})
	if result.Error != nil || result.RowsAffected != 1 {
		return "", ErrSubmissionUncertain
	}
	return id, nil
}
func (s *QwenTTS) Await(ctx context.Context, r StageRequest, id string) (string, error) {
	if s == nil || s.db == nil || !identity.MatchString(r.Owner) || !externalIdentity.MatchString(id) {
		return "", ErrSubmissionUncertain
	}
	var record openAIResult
	if s.db.WithContext(ctx).Where("id=? AND owner=? AND job_id=? AND step=? AND stage=? AND state=?", id, r.Owner, r.JobID, r.Step, "voice_generate", "ready").Take(&record).Error != nil || !identity.MatchString(record.ResourceID) {
		return "", ErrSubmissionUncertain
	}
	res, err := s.assets.LookupResource(ctx, r.Owner, record.ResourceID)
	if err != nil || res == nil || res.UserID != r.Owner || res.Kind != "audio" || res.Status != model.ResourceStatusReady {
		return "", ErrSubmissionUncertain
	}
	return record.ResourceID, nil
}

var _ StageProvider = (*QwenTTS)(nil)
