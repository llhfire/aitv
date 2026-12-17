package oneclick

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestSeedanceDownloadRedirectsAreValidatedAndNeverForwardCredentials(t *testing.T) {
	for _, tc := range []struct {
		name, target string
		ok           bool
	}{
		{"public", "https://public.example.test/video", true},
		{"private", "https://127.0.0.1/video", false},
		{"insecure", "http://public.example.test/video", false},
		{"loop", "https://origin.example.test/video", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			assets := &seedAssets{}
			client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" || r.Header.Get("Proxy-Authorization") != "" {
					t.Fatal("sensitive header forwarded")
				}
				if r.URL.Hostname() == "origin.example.test" {
					resp := seedanceResponse(r, 302, "")
					resp.Header.Set("Location", tc.target)
					return resp, nil
				}
				if r.URL.Hostname() != "public.example.test" {
					t.Fatal("unsafe target requested")
				}
				return seedanceResponse(r, 200, "video-bytes"), nil
			})}
			s := &Seedance{assets: assets, mediaHTTP: client, validate: func(_ context.Context, raw string) error {
				u, err := url.Parse(raw)
				if err != nil || u.Scheme != "https" || (u.Hostname() != "origin.example.test" && u.Hostname() != "public.example.test") {
					return errors.New("blocked")
				}
				return nil
			}}
			_, err := s.save(context.Background(), StageRequest{Owner: "user-a", IdempotencyKey: "job:video"}, "https://origin.example.test/video")
			if tc.ok && (err != nil || calls != 2) {
				t.Fatalf("valid redirect failed: %v, calls=%d", err, calls)
			}
			if !tc.ok && (!errors.Is(err, ErrSubmissionUncertain) || (tc.name != "loop" && calls != 1) || (tc.name == "loop" && calls != 4)) {
				t.Fatalf("unsafe redirect was followed: %v, calls=%d", err, calls)
			}
		})
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type seedAssets struct {
	owner string
	saved []byte
}

func (a *seedAssets) ReferenceURL(_ context.Context, owner, id string) (string, error) {
	if owner != "user-a" || id != "product" {
		return "", errors.New("unauthorized")
	}
	return "https://tos.example.test/signed", nil
}
func (a *seedAssets) SaveVideo(_ context.Context, owner, key string, n int64, r io.Reader) (string, error) {
	if owner != "user-a" || key != "job:video" {
		return "", errors.New("unauthorized")
	}
	a.owner = owner
	a.saved, _ = io.ReadAll(r)
	if int64(len(a.saved)) != n {
		return "", errors.New("size")
	}
	return "result-resource", nil
}
func seedanceResponse(r *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Header: make(http.Header), Request: r}
}
func TestSeedanceMockSubmitPollAndOwnerScopedSave(t *testing.T) {
	assets := &seedAssets{}
	calls := 0
	model := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Fatal("missing server credential")
		}
		if r.Method == "POST" {
			var data map[string]any
			if json.NewDecoder(r.Body).Decode(&data) != nil {
				t.Fatal("invalid payload")
			}
			content := data["content"].([]any)
			role := content[1].(map[string]any)["role"]
			if role != "reference_image" {
				t.Fatal("wrong image role")
			}
			return seedanceResponse(r, 200, `{"id":"task-123"}`), nil
		}
		return seedanceResponse(r, 200, `{"status":"succeeded","content":{"video_url":"https://media.example.test/video"}}`), nil
	})}
	media := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) { return seedanceResponse(r, 200, "video-bytes"), nil })}
	s := &Seedance{assets: assets, modelHTTP: model, mediaHTTP: media, poll: time.Millisecond, validate: func(_ context.Context, raw string) error {
		if !strings.HasPrefix(raw, "https://") || strings.Contains(raw, "internal") {
			return errors.New("blocked")
		}
		return nil
	}}
	req := StageRequest{Owner: "user-a", Kind: "ad-skit", Step: "video", IdempotencyKey: "job:video", Prompt: "make video", Duration: 8, References: []string{"product"}, BeforeSend: func(context.Context) error { return nil }, Model: ResolvedModel{Stage: "video_generate", Model: "seedance-model", Version: 1, Endpoint: "https://provider.example.test/v1", Secret: "fixture-key"}}
	id, err := s.Submit(context.Background(), req)
	if err != nil || id != "task-123" {
		t.Fatalf("submit: %v", err)
	}
	saved, err := s.Await(context.Background(), req, id)
	if err != nil || saved != "result-resource" || assets.owner != "user-a" || !bytes.Equal(assets.saved, []byte("video-bytes")) || calls != 2 {
		t.Fatal("poll/save failed")
	}
}
func TestSeedanceRefusesUnsafeResultsAndDoesNotLeakCredentials(t *testing.T) {
	assets := &seedAssets{}
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		return seedanceResponse(r, 200, `{"status":"succeeded","content":{"video_url":"https://internal.test/secret"}}`), nil
	})}
	s := &Seedance{assets: assets, modelHTTP: client, mediaHTTP: client, poll: time.Millisecond, validate: func(_ context.Context, raw string) error {
		if strings.Contains(raw, "internal") {
			return errors.New("blocked")
		}
		return nil
	}}
	req := StageRequest{Owner: "user-a", Kind: "ad-skit", Step: "video", IdempotencyKey: "job:video", Prompt: "x", Duration: 8, Model: ResolvedModel{Stage: "video_generate", Model: "m", Version: 1, Endpoint: "https://provider.example.test/v1", Secret: "fixture-key"}}
	if _, err := s.Await(context.Background(), req, "task-123"); !errors.Is(err, ErrSubmissionUncertain) || len(assets.saved) != 0 {
		t.Fatal("unsafe URL accepted")
	}
	req.Model.Endpoint = "http://127.0.0.1"
	if _, err := s.Submit(context.Background(), req); !errors.Is(err, ErrDefiniteFailure) {
		t.Fatal("insecure provider accepted")
	}
}

type editAssets struct{ seedAssets }

func (a *editAssets) ReferenceURL(_ context.Context, owner, id string) (string, error) {
	if owner != "user-a" || (id != "video" && id != "image") {
		return "", errors.New("unauthorized")
	}
	return "https://tos.example.test/" + id, nil
}
func (a *editAssets) ReferenceVideoURL(ctx context.Context, owner, id string) (string, error) {
	return a.ReferenceURL(ctx, owner, id)
}
func (a *editAssets) ValidateEditSource(_ context.Context, owner, id string) error {
	if owner != "user-a" || id != "video" {
		return errors.New("unauthorized")
	}
	return nil
}
func (a *editAssets) ValidateReferenceSource(ctx context.Context, owner, id string) error {
	return a.ValidateEditSource(ctx, owner, id)
}

func TestSeedanceEditUsesDocumentedVideoRoleAndOwnerScopedReferences(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		var data map[string]any
		if json.NewDecoder(r.Body).Decode(&data) != nil {
			t.Fatal("invalid payload")
		}
		content := data["content"].([]any)
		video, image := content[1].(map[string]any), content[2].(map[string]any)
		if data["omni_reference_task_type"] != "edit" || data["duration"] != float64(-1) || data["ratio"] != "adaptive" || data["resolution"] != "720p" || len(r.Header.Get("Idempotency-Key")) != 64 || video["role"] != "reference_video" || video["type"] != "video_url" || image["role"] != "reference_image" || image["type"] != "image_url" {
			t.Fatalf("invalid edit parameters: %#v", data)
		}
		return seedanceResponse(r, 200, `{"id":"task-123"}`), nil
	})}
	s := &Seedance{assets: &editAssets{}, modelHTTP: client, mediaHTTP: client, validate: func(context.Context, string) error { return nil }}
	req := StageRequest{Owner: "user-a", Kind: "ad-reference", IdempotencyKey: "job:edit", References: []string{"video", "image"}, Input: json.RawMessage(`{"productRefs":["image"]}`), BeforeSend: func(context.Context) error { return nil }, Model: ResolvedModel{Stage: "video_edit", Model: "doubao-seedance-2-5-flash", Version: 1, Endpoint: "https://provider.example.test/v1", Secret: "fixture-key"}}
	if id, err := s.Submit(context.Background(), req); err != nil || id != "task-123" {
		t.Fatalf("edit submit: %v", err)
	}
	req.Owner = "user-b"
	if _, err := s.Submit(context.Background(), req); !errors.Is(err, ErrDefiniteFailure) || calls != 1 {
		t.Fatal("cross-owner reference accepted")
	}
	req.Owner = "user-a"
	req.Model.Model = "some-other-provider-model"
	if _, err := s.Submit(context.Background(), req); !errors.Is(err, ErrDefiniteFailure) || calls != 1 {
		t.Fatal("unsupported edit model accepted")
	}
	req.Model.Model = "doubao-seedance-2-5-flash"
	req.BeforeSend = func(context.Context) error { return ErrConflict }
	if _, err := s.Submit(context.Background(), req); !errors.Is(err, ErrSubmissionUncertain) || calls != 1 {
		t.Fatal("failed fence sent HTTP request")
	}
}

func TestSeedanceReferenceModeUsesOwnedVideoAndDocumentedPayload(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		var data struct {
			Mode       string `json:"omni_reference_task_type"`
			Duration   int    `json:"duration"`
			Ratio      string `json:"ratio"`
			Resolution string `json:"resolution"`
			Content    []struct {
				Type string `json:"type"`
				Role string `json:"role"`
			} `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil || data.Mode != "reference" || data.Duration != 6 || data.Ratio != "9:16" || data.Resolution != "720p" || len(data.Content) != 3 || data.Content[1].Role != "reference_video" || data.Content[2].Role != "reference_image" {
			t.Fatal("incorrect reference payload", data, err)
		}
		return seedanceResponse(r, 200, `{"id":"task-123"}`), nil
	})}
	s := &Seedance{assets: &editAssets{}, modelHTTP: client, validate: func(context.Context, string) error { return nil }}
	req := StageRequest{Owner: "user-a", Kind: "ad-reference", Step: "reference-new", IdempotencyKey: "job:reference-new", Prompt: "借用运镜拍新片", References: []string{"video", "image"}, Duration: 6, Ratio: "9:16", Input: json.RawMessage(`{"referenceMode":"reference","referenceVideos":["video"],"productRefs":["image"]}`), BeforeSend: func(context.Context) error { return nil }, Model: ResolvedModel{Stage: "video_generate", Model: "doubao-seedance-2-5-flash", Version: 1, Endpoint: "https://provider.example/api/v3", Secret: "test-key"}}
	if _, err := s.Submit(context.Background(), req); err != nil || calls != 1 {
		t.Fatal("reference submit failed", err)
	}
	req.Owner = "user-b"
	if _, err := s.Submit(context.Background(), req); !errors.Is(err, ErrDefiniteFailure) || calls != 1 {
		t.Fatal("cross-owner reference accepted", err)
	}
	req.Owner = "user-a"
	req.Duration = 31
	if _, err := s.Submit(context.Background(), req); !errors.Is(err, ErrDefiniteFailure) || calls != 1 {
		t.Fatal("invalid duration accepted", err)
	}
}
