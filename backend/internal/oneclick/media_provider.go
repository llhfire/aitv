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

	"infinite-canvas/backend/internal/mediakit"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/outbound"
)

type MediaTools struct {
	assets        TOSVideoAssets
	api, download *http.Client
	validate      URLValidator
	poll          time.Duration
}

func NewMediaTools(assets TOSVideoAssets) *MediaTools {
	api := outbound.StrictPublicHTTPSClient(45 * time.Second)
	api.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &MediaTools{assets, api, outbound.StrictPublicHTTPSClient(8 * time.Minute), func(ctx context.Context, link string) error {
		_, err := outbound.ValidateStrictPublicHTTPSURLContext(ctx, link)
		return err
	}, 4 * time.Second}
}
func (m *MediaTools) Supports(stage string) bool {
	return m != nil && m.assets.Store != nil && stage == mediakit.Stage
}
func (m *MediaTools) SupportsModel(stage, name string) bool {
	return m.Supports(stage) && name == mediakit.Stage
}
func (m *MediaTools) request(ctx context.Context, r StageRequest, path string, body []byte) (*http.Response, error) {
	target := strings.TrimRight(r.Model.Endpoint, "/") + path
	if !m.SupportsModel(r.Model.Stage, r.Model.Model) || r.Model.Secret == "" || r.Model.Version < 1 || !identity.MatchString(r.Owner) || m.validate(ctx, target) != nil {
		return nil, ErrDefiniteFailure
	}
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, ErrDefiniteFailure
	}
	req.Header.Set("Authorization", "Bearer "+r.Model.Secret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		if r.BeforeSend == nil || r.BeforeSend(ctx) != nil {
			return nil, ErrSubmissionUncertain
		}
	}
	res, err := m.api.Do(req)
	if err != nil {
		return nil, ErrSubmissionUncertain
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		if body != nil && (res.StatusCode == 400 || res.StatusCode == 401 || res.StatusCode == 403 || res.StatusCode == 422) {
			return nil, ErrDefiniteFailure
		}
		return nil, ErrSubmissionUncertain
	}
	return res, nil
}

func (m *MediaTools) Submit(ctx context.Context, r StageRequest) (string, error) {
	in, t, err := mediakit.Parse(r.Input)
	if err != nil || r.Kind != mediakit.Stage || r.IdempotencyKey == "" {
		return "", ErrDefiniteFailure
	}
	params, err := in.Params(t, r.Step)
	if err != nil {
		return "", ErrDefiniteFailure
	}
	sum := sha256.Sum256([]byte(r.IdempotencyKey))
	params["client_token"] = hex.EncodeToString(sum[:])
	if t.Max == 0 {
		if !externalIdentity.MatchString(r.Prompt) {
			return "", ErrDefiniteFailure
		}
		params["drama_script_task_id"] = r.Prompt
	} else {
		signer, ok := m.assets.Store.(scopedModelTOS)
		if !ok {
			return "", ErrDefiniteFailure
		}
		links := []string{}
		for _, id := range in.Resources {
			res, link, err := signer.PresignModelInputURL(ctx, r.Owner, id)
			if err != nil || res == nil || res.UserID != r.Owner || res.ID != id || res.Status != model.ResourceStatusReady || res.Size <= 0 || m.validate(ctx, link) != nil {
				return "", ErrDefiniteFailure
			}
			if t.ID == "asr-subtitles" && res.Kind == "audio" {
				params["audio_url"] = link
				continue
			}
			if res.Kind != "video" {
				return "", ErrDefiniteFailure
			}
			links = append(links, link)
		}
		if t.Multi {
			params["video_urls"] = links
		} else if len(links) > 0 {
			params["video_url"] = links[0]
		}
	}
	body, err := json.Marshal(params)
	if err != nil {
		return "", ErrDefiniteFailure
	}
	res, err := m.request(ctx, r, "/tools/"+r.Step, body)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var out struct {
		Success bool   `json:"success"`
		ID      string `json:"task_id"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out) != nil || !out.Success || !externalIdentity.MatchString(out.ID) || out.ID == "." || out.ID == ".." {
		return "", ErrSubmissionUncertain
	}
	return out.ID, nil
}
func (m *MediaTools) Await(ctx context.Context, r StageRequest, id string) (string, error) {
	if !externalIdentity.MatchString(id) || id == "." || id == ".." {
		return "", ErrSubmissionUncertain
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	for {
		res, err := m.request(ctx, r, "/tasks/"+url.PathEscape(id), nil)
		if err != nil {
			return "", ErrSubmissionUncertain
		}
		var out struct {
			Success bool
			Status  string
			ID      string `json:"task_id"`
			Result  map[string]any
		}
		dec := json.NewDecoder(io.LimitReader(res.Body, 16<<20))
		dec.UseNumber()
		err = dec.Decode(&out)
		res.Body.Close()
		if err != nil || !out.Success || out.ID != "" && out.ID != id {
			return "", ErrSubmissionUncertain
		}
		switch out.Status {
		case "completed":
			if r.Step == "asr-subtitles" && out.Result != nil {
				in, _, err := mediakit.Parse(r.Input)
				if err != nil {
					return "", ErrSubmissionUncertain
				}
				res, err := m.assets.Store.LookupResource(ctx, r.Owner, in.Resources[0])
				if err != nil || res == nil || res.UserID != r.Owner {
					return "", ErrSubmissionUncertain
				}
				out.Result["audio_only"] = res.Kind == "audio"
			}
			return m.collect(ctx, r, out.Result)
		case "queued", "running", "pending", "processing":
		default:
			return "", ErrSubmissionUncertain
		}
		select {
		case <-ctx.Done():
			return "", ErrSubmissionUncertain
		case <-time.After(m.poll):
		}
	}
}
