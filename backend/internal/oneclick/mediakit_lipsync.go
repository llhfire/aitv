package oneclick

// MediaKitLipSync is an opt-in provider. It is not mounted until an operator
// supplies and verifies the separate MediaKit API key.
import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/outbound"
)

const mediaKitBase = "https://mediakit.cn-beijing.volces.com/api/v1"

type MediaKitLipSync struct {
	assets   TOSVideoAssets
	client   *http.Client
	video    *Seedance
	validate URLValidator
	poll     time.Duration
}

func NewMediaKitLipSync(assets TOSVideoAssets) (*MediaKitLipSync, error) {
	if assets.Store == nil {
		return nil, ErrInvalid
	}
	video, err := NewSeedance(assets)
	if err != nil {
		return nil, err
	}
	client := outbound.StrictPublicHTTPSClient(45 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &MediaKitLipSync{assets: assets, client: client, video: video, validate: func(ctx context.Context, raw string) error {
		_, err := outbound.ValidateStrictPublicHTTPSURLContext(ctx, raw)
		return err
	}, poll: 4 * time.Second}, nil
}
func (m *MediaKitLipSync) Supports(stage string) bool { return m != nil && stage == "lip_sync" }
func (m *MediaKitLipSync) SupportsModel(stage, name string) bool {
	return m.Supports(stage) && name == "mediakit-lip-sync"
}
func (m *MediaKitLipSync) target(ctx context.Context, r StageRequest, suffix string) (string, error) {
	if m == nil || m.client == nil || m.validate == nil || !m.SupportsModel(r.Model.Stage, r.Model.Model) || r.Model.Secret == "" || r.Model.Version < 1 || r.Owner == "" || strings.TrimRight(r.Model.Endpoint, "/") != mediaKitBase {
		return "", ErrDefiniteFailure
	}
	target := mediaKitBase + suffix
	if m.validate(ctx, target) != nil {
		return "", ErrDefiniteFailure
	}
	return target, nil
}
func (m *MediaKitLipSync) Submit(ctx context.Context, r StageRequest) (string, error) {
	target, err := m.target(ctx, r, "/tools/lip-sync")
	if err != nil {
		return "", err
	}
	if len(r.References) != 2 || r.BeforeSend == nil {
		return "", ErrDefiniteFailure
	}
	signer, ok := m.assets.Store.(scopedModelTOS)
	if !ok {
		return "", ErrDefiniteFailure
	}
	links := make([]string, 0, 2)
	for i, id := range r.References {
		if !identity.MatchString(id) {
			return "", ErrDefiniteFailure
		}
		res, link, e := signer.PresignModelInputURL(ctx, r.Owner, id)
		if e != nil || res == nil || res.UserID != r.Owner || res.Status != model.ResourceStatusReady || res.Size <= 0 || res.Size > 200<<20 || (i == 0 && (res.Kind != "video" || res.MimeType != "video/mp4")) || (i == 1 && (res.Kind != "audio" || !strings.HasPrefix(res.MimeType, "audio/"))) || m.validate(ctx, link) != nil {
			return "", ErrDefiniteFailure
		}
		links = append(links, link)
	}
	body, _ := json.Marshal(map[string]string{"video_url": links[0], "audio_url": links[1]})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return "", ErrDefiniteFailure
	}
	req.Header.Set("Authorization", "Bearer "+r.Model.Secret)
	req.Header.Set("Content-Type", "application/json")
	if r.BeforeSend(ctx) != nil {
		return "", ErrSubmissionUncertain
	}
	res, err := m.client.Do(req)
	if err != nil {
		return "", ErrSubmissionUncertain
	}
	defer res.Body.Close()
	var out struct {
		Success bool   `json:"success"`
		TaskID  string `json:"task_id"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out) != nil || !out.Success || !externalIdentity.MatchString(out.TaskID) {
		return "", ErrSubmissionUncertain
	}
	return out.TaskID, nil
}
func (m *MediaKitLipSync) Await(ctx context.Context, r StageRequest, id string) (string, error) {
	if !externalIdentity.MatchString(id) {
		return "", ErrSubmissionUncertain
	}
	target, err := m.target(ctx, r, "/tasks/"+url.PathEscape(id))
	if err != nil {
		return "", ErrSubmissionUncertain
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Minute)
	defer cancel()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return "", ErrSubmissionUncertain
		}
		req.Header.Set("Authorization", "Bearer "+r.Model.Secret)
		res, err := m.client.Do(req)
		if err != nil {
			return "", ErrSubmissionUncertain
		}
		var out struct {
			Success bool   `json:"success"`
			Status  string `json:"status"`
			Result  struct {
				VideoURL string `json:"video_url"`
			} `json:"result"`
		}
		err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out)
		res.Body.Close()
		if res.StatusCode != 200 || err != nil || !out.Success {
			return "", ErrSubmissionUncertain
		}
		switch out.Status {
		case "completed":
			return m.video.save(ctx, r, out.Result.VideoURL)
		case "queued", "running", "pending", "processing":
		default:
			return "", ErrSubmissionUncertain
		}
		t := time.NewTimer(m.poll)
		select {
		case <-ctx.Done():
			t.Stop()
			return "", ErrSubmissionUncertain
		case <-t.C:
		}
	}
}

var _ StageProvider = (*MediaKitLipSync)(nil)
