package creativestudio

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/localcrypto"
	"infinite-canvas/backend/internal/outbound"
	"infinite-canvas/backend/internal/protocol"
)

type StageDefinition struct{ ID, Label, Kind, DefaultModel string }

var stageDefinitions = []StageDefinition{
	{"drama_draft", "短剧初稿", "text", ""}, {"drama_review", "短剧审稿", "text", ""}, {"drama_rewrite", "短剧修订", "text", ""},
	{"skit_draft", "小剧场创意", "text", ""}, {"skit_review", "小剧场复核", "text", ""}, {"general_text", "其他文字生成", "text", ""},
	{"vision", "图片识别", "vision", ""}, {"image_generate", "文生图", "image", ""}, {"image_edit", "参考图编辑", "image", ""},
	{"video_generate", "视频生成", "video", "doubao-seedance-2-5-flash"}, {"voice_generate", "语音生成", "audio", ""},
	{"voice_transcribe", "语音转写", "audio", ""},
	{"video_edit", "视频编辑", "video", ""}, {"lip_sync", "口型同步", "video", ""}, {"motion_transfer", "动作迁移", "video", ""},
}

func StageDefinitions() []StageDefinition { return append([]StageDefinition(nil), stageDefinitions...) }
func validStage(stage string) bool {
	for _, v := range stageDefinitions {
		if v.ID == stage {
			return true
		}
	}
	return false
}

var modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,159}$`)

type StageModel struct {
	Stage               string `gorm:"primaryKey;size:40"`
	Model               string `gorm:"not null;size:160"`
	Endpoint            string `gorm:"not null;size:512"`
	EncryptedKey        string `gorm:"not null;type:text" json:"-"`
	Version             int64  `gorm:"not null"`
	Verified            bool   `gorm:"not null"`
	TaskTypeConstraints bool   `gorm:"not null;default:false" json:"-"`
	VideoProtocol       string `gorm:"not null;size:40;default:''" json:"-"`
	UpdatedBy           string `gorm:"not null;size:64"`
	UpdatedAt           time.Time
}

func (StageModel) TableName() string { return "creative_stage_models" }

type StageSummary struct {
	Stage, Label, Kind, DefaultModel, Model, Endpoint string
	Version                                           int64
	Verified, HasKey, TaskTypeConstraints             bool
	VideoProtocol                                     string
}
type StageInput struct {
	Stage, Model, Endpoint, Key string
	TaskTypeConstraints         *bool
	VideoProtocol               *string
}
type RuntimeModel struct {
	Stage               string
	Model               string
	Endpoint            string `json:"-"`
	Secret              string `json:"-"`
	Version             int64
	TaskTypeConstraints bool   `json:"-"`
	VideoProtocol       string `json:"-"`
}

func validVideoProtocolForStage(stage, videoProtocol string) bool {
	if videoProtocol == "" {
		return true
	}
	if videoProtocol != protocol.Sub2APIVideoProtocol {
		return false
	}
	return stage == "video_generate" || stage == "video_edit"
}

var ErrModelUnverified = errors.New("model_unverified")

// VerifiedStageModel is the public, secret-free view of a stage configuration
// that is safe to synchronize to authenticated workspace UIs. It never carries
// Endpoint or EncryptedKey.
type VerifiedStageModel struct {
	Stage   string
	Label   string
	Kind    string
	Model   string
	Version int64
}

// ListVerifiedStageModels returns only verified, non-empty stage models in the
// canonical stage definition order.
func (s *Store) ListVerifiedStageModels(ctx context.Context) ([]VerifiedStageModel, error) {
	var rows []StageModel
	if err := s.db.WithContext(ctx).Where("verified = ?", true).Find(&rows).Error; err != nil {
		return nil, err
	}
	by := map[string]StageModel{}
	for _, r := range rows {
		if r.Verified && strings.TrimSpace(r.Model) != "" {
			by[r.Stage] = r
		}
	}
	result := make([]VerifiedStageModel, 0, len(stageDefinitions))
	for _, d := range stageDefinitions {
		r, ok := by[d.ID]
		if !ok || strings.TrimSpace(r.Model) == "" {
			continue
		}
		result = append(result, VerifiedStageModel{Stage: d.ID, Label: d.Label, Kind: d.Kind, Model: r.Model, Version: r.Version})
	}
	return result, nil
}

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

// normalizeModelEndpoint rejects local and malformed upstream addresses; DNS is
// checked again by the verifier at connection time before credentials are sent.
func normalizeModelEndpoint(raw string) (string, error) {
	if len(raw) > 512 || strings.TrimSpace(raw) != raw {
		return "", ErrInvalid
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.RawPath != "" {
		return "", ErrInvalid
	}
	if allowLoopbackModels() && isLoopbackModelEndpoint(u) {
		u.Path = strings.TrimRight(u.Path, "/")
		u.Host = strings.ToLower(u.Host)
		return u.String(), nil
	}
	if u.Scheme != "https" {
		return "", ErrInvalid
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if !strings.Contains(host, ".") || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return "", ErrInvalid
	}
	if ip := net.ParseIP(host); ip != nil && (!ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return "", ErrInvalid
	}
	if strings.Contains(u.Path, "//") || strings.Contains(u.Path, "..") || strings.ContainsAny(u.Path, "\\ ") {
		return "", ErrInvalid
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.Host = strings.ToLower(u.Host)
	return u.String(), nil
}

// promoteSub2APIEndpoint maps only an already-validated bare site root to the
// Sub2API generation prefix. Custom reverse-proxy paths stay untouched.
func promoteSub2APIEndpoint(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return endpoint
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/api/v3"
		return u.String()
	}
	return endpoint
}

func validSecret(secret string) bool {
	return len(secret) > 0 && len(secret) <= 4096 && strings.TrimSpace(secret) == secret && !strings.ContainsAny(secret, "\r\n\x00")
}

func (s *Store) ListStageModels(ctx context.Context, actor string) ([]StageSummary, error) {
	if err := requireAdmin(s.db.WithContext(ctx), actor); err != nil {
		return nil, err
	}
	var rows []StageModel
	if err := s.db.WithContext(ctx).Find(&rows).Error; err != nil {
		return nil, err
	}
	by := map[string]StageModel{}
	for _, r := range rows {
		by[r.Stage] = r
	}
	result := make([]StageSummary, 0, len(stageDefinitions))
	for _, d := range stageDefinitions {
		r := by[d.ID]
		result = append(result, StageSummary{Stage: d.ID, Label: d.Label, Kind: d.Kind, DefaultModel: d.DefaultModel, Model: r.Model, Endpoint: r.Endpoint, Version: r.Version, Verified: r.Verified, HasKey: r.EncryptedKey != "", TaskTypeConstraints: r.TaskTypeConstraints, VideoProtocol: r.VideoProtocol})
	}
	return result, nil
}

// SaveStageModel always invalidates the prior verification. An existing key is
// reused only for the exact same endpoint, avoiding credential forwarding to a
// newly entered host. Audit entries never contain the key or ciphertext.
func (s *Store) SaveStageModel(ctx context.Context, actor, keyDir string, in StageInput) error {
	baseEndpoint, err := normalizeModelEndpoint(in.Endpoint)
	if err != nil || !validStage(in.Stage) || !modelName.MatchString(in.Model) {
		return ErrInvalid
	}
	if in.Key != "" && !validSecret(in.Key) {
		return ErrInvalid
	}
	if in.VideoProtocol != nil && !validVideoProtocolForStage(in.Stage, *in.VideoProtocol) {
		return ErrInvalid
	}
	auditID, err := randomID(16)
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actor); err != nil {
			return err
		}
		var old StageModel
		lookup := tx.Where("stage = ?", in.Stage).Take(&old).Error
		if lookup != nil && !errors.Is(lookup, gorm.ErrRecordNotFound) {
			return lookup
		}
		exists := lookup == nil
		oldSub2API := exists && old.VideoProtocol == protocol.Sub2APIVideoProtocol && validVideoProtocolForStage(in.Stage, old.VideoProtocol)
		sameBinding := false
		if exists && old.Model == in.Model {
			if oldSub2API {
				sameBinding = promoteSub2APIEndpoint(baseEndpoint) == promoteSub2APIEndpoint(old.Endpoint)
			} else {
				sameBinding = baseEndpoint == old.Endpoint
			}
		}
		videoProtocol := ""
		if in.VideoProtocol != nil {
			videoProtocol = *in.VideoProtocol
		} else if sameBinding && validVideoProtocolForStage(in.Stage, old.VideoProtocol) {
			videoProtocol = old.VideoProtocol
		}
		endpoint := baseEndpoint
		if videoProtocol == protocol.Sub2APIVideoProtocol {
			endpoint = promoteSub2APIEndpoint(baseEndpoint)
		}
		ciphertext := old.EncryptedKey
		if in.Key != "" {
			ciphertext, err = localcrypto.Encrypt(keyDir, in.Key)
			if err != nil {
				return err
			}
		} else if ciphertext == "" || (old.Endpoint != endpoint && !sameBinding) {
			return ErrInvalid
		}
		constraints := false
		if in.TaskTypeConstraints != nil {
			constraints = *in.TaskTypeConstraints
		} else if sameBinding {
			constraints = old.TaskTypeConstraints
		}
		next := StageModel{Stage: in.Stage, Model: in.Model, Endpoint: endpoint, EncryptedKey: ciphertext, Version: old.Version + 1, Verified: false, TaskTypeConstraints: constraints, VideoProtocol: videoProtocol, UpdatedBy: actor, UpdatedAt: s.now()}
		if exists {
			result := tx.Model(&StageModel{}).Where("stage = ? AND version = ?", in.Stage, old.Version).Select("model", "endpoint", "encrypted_key", "version", "verified", "task_type_constraints", "video_protocol", "updated_by", "updated_at").Updates(&next)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrConflict
			}
		} else if err = tx.Create(&next).Error; err != nil {
			return err
		}
		return tx.Create(&Audit{ID: auditID, ActorID: actor, TargetID: in.Stage, Action: "model_stage_save", Detail: in.Model, CreatedAt: s.now()}).Error
	})
}

type StageVerifier interface {
	Verify(context.Context, string, string, string) error
}

// VerifyStageModel checks availability outside the transaction then marks only
// the exact configuration version verified. A concurrent edit invalidates it.
func (s *Store) VerifyStageModel(ctx context.Context, actor, keyDir, stage string, verifier StageVerifier) error {
	if !validStage(stage) || verifier == nil {
		return ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actor); err != nil {
		return err
	}
	var row StageModel
	if err := s.db.WithContext(ctx).Where("stage = ?", stage).Take(&row).Error; err != nil {
		return ErrInvalid
	}
	secret, err := localcrypto.Decrypt(keyDir, row.EncryptedKey)
	if err != nil {
		return err
	}
	if err = verifier.Verify(ctx, row.Endpoint, row.Model, secret); err != nil {
		return err
	}
	auditID, err := randomID(16)
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actor); err != nil {
			return err
		}
		result := tx.Model(&StageModel{}).Where("stage = ? AND version = ?", stage, row.Version).Update("verified", true)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrConflict
		}
		return tx.Create(&Audit{ID: auditID, ActorID: actor, TargetID: stage, Action: "model_stage_verify", Detail: row.Model, CreatedAt: s.now()}).Error
	})
}

// ResolveStageModel is for trusted server workers only; it never exposes keys to
// browser callers and refuses unverified stages.
func (s *Store) ResolveStageModel(ctx context.Context, keyDir, stage string) (RuntimeModel, error) {
	if !validStage(stage) {
		return RuntimeModel{}, ErrInvalid
	}
	var row StageModel
	if err := s.db.WithContext(ctx).Where("stage = ? AND verified = ?", stage, true).Take(&row).Error; err != nil {
		return RuntimeModel{}, ErrModelUnverified
	}
	secret, err := localcrypto.Decrypt(keyDir, row.EncryptedKey)
	if err != nil {
		return RuntimeModel{}, err
	}
	return RuntimeModel{Stage: row.Stage, Model: row.Model, Endpoint: row.Endpoint, Secret: secret, Version: row.Version, TaskTypeConstraints: row.TaskTypeConstraints, VideoProtocol: row.VideoProtocol}, nil
}

// HTTPModelVerifier uses the OpenAI-compatible model catalogue, never submits a
// generation task, refuses redirects, caps responses and filters error details.
type HTTPModelVerifier struct{}

func (HTTPModelVerifier) Verify(ctx context.Context, endpoint, model, secret string) error {
	if !modelName.MatchString(model) {
		return ErrInvalid
	}
	models, err := fetchModelCatalog(ctx, endpoint, secret)
	if err != nil {
		return err
	}
	for _, id := range models {
		if id == model {
			return nil
		}
	}
	return errors.New("模型目录中没有该模型")
}

// fetchModelCatalog reads an OpenAI-compatible /models catalogue under the
// same strict endpoint and SSRF rules used for model verification. It returns
// only model IDs and never propagates endpoints, credentials or upstream bodies.
func fetchModelCatalog(ctx context.Context, endpoint, secret string) ([]string, error) {
	normalized, err := normalizeModelEndpoint(endpoint)
	if err != nil || !validSecret(secret) {
		return nil, ErrInvalid
	}
	u, err := url.Parse(normalized)
	if err != nil {
		return nil, ErrInvalid
	}
	loopback := allowLoopbackModels() && isLoopbackModelEndpoint(u)
	basePath := u.Path
	var urls []string
	// Gateways exposing generation under /api/v3 keep their practical model
	// catalogue under /v1/models on the same origin. Existing generic bindings
	// that expose /api/v3/models remain supported as a 404 fallback.
	if basePath == "/api/v3" {
		u.Path = "/v1/models"
		urls = append(urls, u.String())
		u.Path = path.Join("/", basePath, "models")
		urls = append(urls, u.String())
	} else {
		u.Path = path.Join("/", basePath, "models")
		urls = append(urls, u.String())
	}
	var client *http.Client
	if loopback {
		client = &http.Client{Timeout: 20 * time.Second}
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	} else {
		client = outbound.StrictPublicHTTPSClient(20 * time.Second)
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	for index, address := range urls {
		if !loopback {
			if _, err = outbound.ValidateStrictPublicHTTPSURLContext(ctx, address); err != nil {
				return nil, errors.New("模型地址不是可验证的公网 HTTPS 地址")
			}
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return nil, ErrInvalid
		}
		request.Header.Set("Authorization", "Bearer "+secret)
		request.Header.Set("Accept", "application/json")
		response, err := client.Do(request)
		if err != nil {
			return nil, errors.New("模型服务连接失败")
		}
		if response.StatusCode == http.StatusNotFound && index+1 < len(urls) {
			response.Body.Close()
			continue
		}
		if response.StatusCode != http.StatusOK {
			response.Body.Close()
			return nil, errors.New("模型服务验证失败，请检查地址和凭证")
		}
		var catalogue struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		decodeErr := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&catalogue)
		response.Body.Close()
		if decodeErr != nil {
			return nil, errors.New("模型目录响应无效")
		}
		models := make([]string, 0, len(catalogue.Data))
		seen := map[string]bool{}
		for _, item := range catalogue.Data {
			id := strings.TrimSpace(item.ID)
			if id == "" || len(id) > 160 || seen[id] {
				continue
			}
			seen[id] = true
			models = append(models, id)
		}
		return models, nil
	}
	return nil, errors.New("模型服务验证失败，请检查地址和凭证")
}

// ProbeChannelModels lists the upstream /models catalogue for a saved channel.
// Credentials stay server-side and only model identifiers are returned.
func (s *Store) ProbeChannelModels(ctx context.Context, actorID, keyDir, channelID string) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, err
	}
	runtime, err := s.ResolveChannelSecret(ctx, keyDir, channelID)
	if err != nil {
		return nil, err
	}
	return fetchModelCatalog(ctx, runtime.BaseURL, runtime.Secret)
}
