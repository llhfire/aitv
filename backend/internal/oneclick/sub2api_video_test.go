package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/protocol"
)

type sub2apiVideoAssets struct{ editAssets }

func (a *sub2apiVideoAssets) ReferenceURL(_ context.Context, owner, id string) (string, error) {
	if owner != "user-a" {
		return "", errors.New("unauthorized")
	}
	switch id {
	case "product", "image", "character-a", "scene":
		return "https://tos.example.test/" + id, nil
	}
	return "", errors.New("unauthorized")
}

func sub2apiTestSeedance(client *http.Client, assets VideoAssets) *Seedance {
	return &Seedance{
		assets: assets, modelHTTP: client, mediaHTTP: client, poll: time.Millisecond,
		validate: func(context.Context, string) error { return nil },
	}
}

func TestSeedanceSub2APIRejectsPureImageFourBeforeSendAndSendsFive(t *testing.T) {
	for _, tc := range []struct {
		name       string
		kind       string
		step       string
		references []string
		ratio      string
		role       string
	}{
		{name: "marketing first frame", kind: "marketing-studio", step: "video", references: []string{"product"}, ratio: "9:16", role: "first_frame"},
		{name: "drama images", kind: "drama-studio", step: "shot-0", references: []string{"character-a", "scene"}, ratio: "9:16", role: "reference_image"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				t.Fatal("HTTP must not be called for rejected duration")
				return nil, errors.New("unexpected request")
			})}
			s := sub2apiTestSeedance(client, &sub2apiVideoAssets{})
			beforeSend := 0
			req := StageRequest{
				Owner: "user-a", Kind: tc.kind, Step: tc.step, IdempotencyKey: "job:reject4",
				Prompt: "make video", References: tc.references, Duration: 4, Ratio: tc.ratio, Resolution: "1080p",
				Input: json.RawMessage(`{}`), BeforeSend: func(context.Context) error { beforeSend++; return nil },
				Model: ResolvedModel{
					Stage: "video_generate", Model: "doubao-seedance-2-5", Version: 1,
					Endpoint: "https://provider.example.test/api/v3", Secret: "fixture-key",
					VideoProtocol: protocol.Sub2APIVideoProtocol, TaskTypeConstraints: true,
				},
			}
			if _, err := s.Submit(context.Background(), req); !errors.Is(err, ErrDefiniteFailure) {
				t.Fatalf("duration 4 error = %v, want definite rejection", err)
			}
			if beforeSend != 0 {
				t.Fatalf("BeforeSend called %d times for rejected duration", beforeSend)
			}

			var payload map[string]any
			client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodPost {
					t.Fatal("unexpected method")
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Fatal("invalid payload", err)
				}
				return seedanceResponse(r, 200, `{"id":"task-123"}`), nil
			})}
			s = sub2apiTestSeedance(client, &sub2apiVideoAssets{})
			req.BeforeSend = func(context.Context) error { beforeSend++; return nil }
			req.Duration = 5
			if _, err := s.Submit(context.Background(), req); err != nil {
				t.Fatalf("duration 5 submit: %v", err)
			}
			if beforeSend != 1 {
				t.Fatalf("BeforeSend called %d times for accepted request", beforeSend)
			}
			if payload["duration"] != float64(5) || payload["ratio"] != tc.ratio || payload["resolution"] != "1080p" || payload["watermark"] != false || payload["generate_audio"] != true {
				t.Fatalf("unexpected payload: %#v", payload)
			}
			if _, exists := payload["omni_reference_task_type"]; exists {
				t.Fatalf("pure image payload must not set omni: %#v", payload)
			}
			content := payload["content"].([]any)
			if len(content) != 1+len(tc.references) {
				t.Fatalf("content = %#v", content)
			}
			for i := range tc.references {
				entry := content[i+1].(map[string]any)
				if entry["role"] != tc.role {
					t.Fatalf("content[%d] role = %v, want %s", i+1, entry["role"], tc.role)
				}
			}
			if tc.kind == "marketing-studio" && payload["ratio"] == "adaptive" {
				t.Fatalf("marketing must keep selected fixed ratio: %#v", payload)
			}
		})
	}
}

func TestSeedanceSub2APIPureImageDurationUsesDocumentedRangeAndDefault(t *testing.T) {
	for _, tc := range []struct {
		name     string
		request  int
		expected float64
	}{
		{name: "default", request: 0, expected: 5},
		{name: "16", request: 16, expected: 16},
		{name: "30", request: 30, expected: 30},
		{name: "auto", request: -1, expected: -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var payload map[string]any
			client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Fatal("invalid payload", err)
				}
				return seedanceResponse(r, 200, `{"id":"task-duration"}`), nil
			})}
			s := sub2apiTestSeedance(client, &sub2apiVideoAssets{})
			req := StageRequest{
				Owner: "user-a", Kind: "marketing-studio", Step: "video", IdempotencyKey: "job:duration:" + tc.name,
				Prompt: "make video", References: []string{"product"}, Duration: tc.request, Ratio: "9:16", Resolution: "1080p",
				Input: json.RawMessage(`{}`), BeforeSend: func(context.Context) error { return nil },
				Model: ResolvedModel{
					Stage: "video_generate", Model: "doubao-seedance-2-5", Version: 1,
					Endpoint: "https://provider.example.test/api/v3", Secret: "fixture-key",
					VideoProtocol: protocol.Sub2APIVideoProtocol,
				},
			}
			if _, err := s.Submit(context.Background(), req); err != nil {
				t.Fatalf("duration %d submit: %v", tc.request, err)
			}
			if payload["duration"] != tc.expected {
				t.Fatalf("payload duration = %#v, want %v", payload["duration"], tc.expected)
			}
		})
	}
}

func TestSeedanceSub2APIRejects480pBeforeHTTP(t *testing.T) {
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		t.Fatal("HTTP must not be called for 480p")
		return nil, errors.New("unexpected request")
	})}
	s := sub2apiTestSeedance(client, &sub2apiVideoAssets{})
	beforeSend := 0
	_, err := s.Submit(context.Background(), StageRequest{
		Owner: "user-a", Kind: "marketing-studio", Step: "video", IdempotencyKey: "job:480p",
		Prompt: "make video", References: []string{"product"}, Duration: 5, Ratio: "9:16", Resolution: "480p",
		BeforeSend: func(context.Context) error { beforeSend++; return nil },
		Model: ResolvedModel{
			Stage: "video_generate", Model: "doubao-seedance-2-5", Version: 1,
			Endpoint: "https://provider.example.test/api/v3", Secret: "fixture-key",
			VideoProtocol: protocol.Sub2APIVideoProtocol,
		},
	})
	if !errors.Is(err, ErrDefiniteFailure) || beforeSend != 0 {
		t.Fatalf("480p error=%v beforeSend=%d", err, beforeSend)
	}
}

func TestSeedanceSub2APIReferenceFourAndEditRemainSupported(t *testing.T) {
	var payload map[string]any
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet {
			if r.URL.Path == "/api/v3/contents/generations/tasks/cgt-dbw-1234567890abcdef" {
				return seedanceResponse(r, 200, `{"status":"succeeded","error":null,"content":{"video_url":"https://media.example.test/edited.mp4"}}`), nil
			}
			return seedanceResponse(r, 200, "\x00\x00\x00\x0cftypmp42video"), nil
		}
		payload = nil
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal("invalid payload", err)
		}
		if payload["omni_reference_task_type"] == "edit" {
			return seedanceResponse(r, 200, `{"id":"cgt-dbw-1234567890abcdef"}`), nil
		}
		return seedanceResponse(r, 200, `{"id":"task-123"}`), nil
	})}
	s := sub2apiTestSeedance(client, &sub2apiVideoAssets{})
	baseModel := ResolvedModel{
		Stage: "video_generate", Model: "doubao-seedance-2-5-flash", Version: 1,
		Endpoint: "https://provider.example.test/api/v3", Secret: "test-key",
		VideoProtocol: protocol.Sub2APIVideoProtocol,
	}
	reference := StageRequest{
		Owner: "user-a", Kind: "ad-reference", Step: "reference-new", IdempotencyKey: "job:ref4",
		Prompt: "借用运镜拍新片", References: []string{"video", "image"}, Duration: 4, Ratio: "9:16",
		Input:      json.RawMessage(`{"referenceMode":"reference","referenceVideos":["video"],"productRefs":["image"]}`),
		BeforeSend: func(context.Context) error { return nil }, Model: baseModel,
	}
	if _, err := s.Submit(context.Background(), reference); err != nil {
		t.Fatalf("reference duration 4 submit: %v", err)
	}
	if payload["duration"] != float64(4) || payload["ratio"] != "9:16" || payload["resolution"] != "720p" || payload["omni_reference_task_type"] != "reference" {
		t.Fatalf("unexpected reference payload: %#v", payload)
	}
	if payload["generate_audio"] != true {
		t.Fatalf("reference generate_audio = %#v", payload["generate_audio"])
	}

	editModel := baseModel
	editModel.Stage = "video_edit"
	edit := StageRequest{
		Owner: "user-a", Kind: "ad-reference", Step: "reference-edit", IdempotencyKey: "job:video",
		Prompt: "替换产品", References: []string{"video", "image"}, Duration: 4, Resolution: "480p", Ratio: "9:16",
		Input:      json.RawMessage(`{"referenceVideo":"video","productRefs":["image"]}`),
		BeforeSend: func(context.Context) error { return nil }, Model: editModel,
	}
	id, err := s.Submit(context.Background(), edit)
	if err != nil || id != "cgt-dbw-1234567890abcdef" {
		t.Fatalf("edit submit: id=%q err=%v", id, err)
	}
	if payload["duration"] != float64(-1) || payload["ratio"] != "adaptive" || payload["resolution"] != "720p" || payload["omni_reference_task_type"] != "edit" {
		t.Fatalf("unexpected edit payload: %#v", payload)
	}
	if _, ok := payload["prompt"]; ok {
		t.Fatalf("async edit must not send top-level prompt: %#v", payload)
	}
	if _, ok := payload["reference_media"]; ok {
		t.Fatalf("unexpected edit reference_media: %#v", payload)
	}
	content, ok := payload["content"].([]any)
	if !ok || len(content) != 3 || content[0].(map[string]any)["type"] != "text" || content[0].(map[string]any)["text"] != "替换产品" || content[1].(map[string]any)["role"] != "reference_video" || content[2].(map[string]any)["role"] != "reference_image" {
		t.Fatalf("unexpected edit content: %#v", payload["content"])
	}
	if awaited, err := s.Await(context.Background(), edit, id); err != nil || awaited != "result-resource" {
		t.Fatalf("edit await: %q %v", awaited, err)
	}
}

func TestSub2APIQuoteRejectsPureImageFourAndAllowsFive(t *testing.T) {
	for _, tc := range []struct {
		name, kind, input string
		valid             bool
	}{
		{name: "marketing four", kind: "marketing-studio", input: `{"existingImage":"reference","videoPrompt":"视频","plan":{"ratio":"9:16"},"resolution":"720p","duration":4}`, valid: false},
		{name: "marketing default", kind: "marketing-studio", input: `{"existingImage":"reference","videoPrompt":"视频","plan":{"ratio":"9:16"},"resolution":"720p"}`, valid: true},
		{name: "marketing five", kind: "marketing-studio", input: `{"existingImage":"reference","videoPrompt":"视频","plan":{"ratio":"9:16"},"resolution":"720p","duration":5}`, valid: true},
		{name: "marketing sixteen", kind: "marketing-studio", input: `{"existingImage":"reference","videoPrompt":"视频","plan":{"ratio":"9:16"},"resolution":"720p","duration":16}`, valid: true},
		{name: "marketing thirty", kind: "marketing-studio", input: `{"existingImage":"reference","videoPrompt":"视频","plan":{"ratio":"9:16"},"resolution":"720p","duration":30}`, valid: true},
		{name: "marketing auto", kind: "marketing-studio", input: `{"existingImage":"reference","videoPrompt":"视频","plan":{"ratio":"9:16"},"resolution":"720p","duration":-1}`, valid: true},
		{name: "marketing 480p", kind: "marketing-studio", input: `{"existingImage":"reference","videoPrompt":"视频","plan":{"ratio":"9:16"},"resolution":"480p","duration":5}`, valid: false},
		{name: "drama four", kind: "drama-studio", input: `{"script":{"characters":[{"key":"hero","name":"主角"}],"segments":[{"scene":"室内","action":"动作","cast":["hero"],"durationSec":4}]},"existing":{"characters":{"hero":"reference"},"scene":"reference"},"ratio":"9:16","resolution":"720p","operation":"shot","target":"0"}`, valid: false},
		{name: "drama five", kind: "drama-studio", input: `{"script":{"characters":[{"key":"hero","name":"主角"}],"segments":[{"scene":"室内","action":"动作","cast":["hero"],"durationSec":5}]},"existing":{"characters":{"hero":"reference"},"scene":"reference"},"ratio":"9:16","resolution":"720p","operation":"shot","target":"0"}`, valid: true},
		{name: "drama default", kind: "drama-studio", input: `{"script":{"characters":[{"key":"hero","name":"主角"}],"segments":[{"scene":"室内","action":"动作","cast":["hero"]}]},"existing":{"characters":{"hero":"reference"},"scene":"reference"},"ratio":"9:16","resolution":"720p","operation":"shot","target":"0"}`, valid: true},
		{name: "drama thirty", kind: "drama-studio", input: `{"script":{"characters":[{"key":"hero","name":"主角"}],"segments":[{"scene":"室内","action":"动作","cast":["hero"],"durationSec":30}]},"existing":{"characters":{"hero":"reference"},"scene":"reference"},"ratio":"9:16","resolution":"720p","operation":"shot","target":"0"}`, valid: true},
		{name: "drama auto", kind: "drama-studio", input: `{"script":{"characters":[{"key":"hero","name":"主角"}],"segments":[{"scene":"室内","action":"动作","cast":["hero"],"durationSec":-1}]},"existing":{"characters":{"hero":"reference"},"scene":"reference"},"ratio":"9:16","resolution":"720p","operation":"shot","target":"0"}`, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			budget, q := budgetFixture(t, 100)
			ctx := context.Background()
			if err := q.db.Model(&creativestudio.StageModel{}).Where("stage = ?", "video_generate").Updates(map[string]any{
				"model": "opaque-video-model", "version": 1, "verified": true, "endpoint": "https://provider.example.test/api/v3",
				"video_protocol": protocol.Sub2APIVideoProtocol,
			}).Error; err != nil {
				t.Fatal(err)
			}
			_, _, err := budget.Quote(ctx, "user-a", tc.kind, json.RawMessage(tc.input))
			if tc.valid && err != nil {
				t.Fatalf("valid quote rejected: %v", err)
			}
			if !tc.valid && !errors.Is(err, ErrInvalid) {
				t.Fatalf("invalid quote error = %v, want ErrInvalid", err)
			}
			if balance(t, q) != 100 {
				t.Fatalf("quote changed balance: %d", balance(t, q))
			}
			var jobs int64
			if err := q.db.Model(&Job{}).Count(&jobs).Error; err != nil || jobs != 0 {
				t.Fatalf("quote created job: %d err=%v", jobs, err)
			}
		})
	}
}

func TestSeedanceSub2APIGetRetryHonorsRetryAfterAndIsBounded(t *testing.T) {
	assets := &seedAssets{}
	attempts := 0
	var savedReq *http.Request
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost {
			savedReq = r.Clone(context.Background())
			return seedanceResponse(r, 200, `{"id":"task-123"}`), nil
		}
		attempts++
		if attempts == 1 {
			resp := seedanceResponse(r, 503, "")
			resp.Header.Set("Retry-After", "0")
			return resp, nil
		}
		if attempts == 2 {
			resp := seedanceResponse(r, 200, `{"status":"running"}`)
			resp.Header.Set("Retry-After", "0")
			return resp, nil
		}
		return seedanceResponse(r, 200, `{"status":"succeeded","content":{"video_url":"https://media.example.test/video"}}`), nil
	})}
	media := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		return seedanceResponse(r, 200, "video-bytes"), nil
	})}
	s := &Seedance{
		assets: assets, modelHTTP: client, mediaHTTP: media, poll: time.Hour,
		validate: func(context.Context, string) error { return nil },
	}
	req := StageRequest{
		Owner: "user-a", Kind: "marketing-studio", Step: "video", IdempotencyKey: "job:video",
		Prompt: "make video", Duration: 5, References: []string{"product"},
		BeforeSend: func(context.Context) error { return nil },
		Model: ResolvedModel{
			Stage: "video_generate", Model: "doubao-seedance-2-5", Version: 1,
			Endpoint: "https://provider.example.test/api/v3", Secret: "fixture-key",
			VideoProtocol: protocol.Sub2APIVideoProtocol,
		},
	}
	id, err := s.Submit(context.Background(), req)
	if err != nil || id != "task-123" || savedReq == nil {
		t.Fatalf("submit: id=%q err=%v", id, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := s.Await(ctx, req, id); err != nil {
		t.Fatalf("await retry: %v", err)
	}
	if attempts != 3 {
		t.Fatalf("GET attempts = %d, want 3", attempts)
	}

	for _, status := range []int{429, 500, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				resp := seedanceResponse(r, status, "")
				resp.Header.Set("Retry-After", "0")
				return resp, nil
			})}
			s := &Seedance{assets: assets, modelHTTP: client, mediaHTTP: client, poll: time.Millisecond, validate: func(context.Context, string) error { return nil }}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if _, err := s.Await(ctx, req, "task-123"); !errors.Is(err, ErrSubmissionUncertain) {
				t.Fatalf("bounded retry error = %v", err)
			}
			if calls != 1+maxSub2APIGetRetries {
				t.Fatalf("GET calls = %d, want %d", calls, 1+maxSub2APIGetRetries)
			}
		})
	}
}

func TestSeedanceSub2APIGetRetriesNetworkErrors(t *testing.T) {
	assets := &seedAssets{}
	calls := 0
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("temporary network error")
		}
		return seedanceResponse(r, 200, `{"status":"succeeded","content":{"video_url":"https://media.example.test/video"}}`), nil
	})}
	media := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		return seedanceResponse(r, 200, "video-bytes"), nil
	})}
	s := &Seedance{assets: assets, modelHTTP: client, mediaHTTP: media, poll: time.Millisecond, validate: func(context.Context, string) error { return nil }}
	req := StageRequest{
		Owner: "user-a", Kind: "marketing-studio", Step: "video", IdempotencyKey: "job:video",
		Prompt: "make video", Duration: 5, References: []string{"product"},
		BeforeSend: func(context.Context) error { return nil },
		Model: ResolvedModel{
			Stage: "video_generate", Model: "doubao-seedance-2-5", Version: 1,
			Endpoint: "https://provider.example.test/api/v3", Secret: "fixture-key",
			VideoProtocol: protocol.Sub2APIVideoProtocol,
		},
	}
	if _, err := s.Await(context.Background(), req, "task-123"); err != nil {
		t.Fatalf("await network retry: %v", err)
	}
	if calls != 2 || !strings.HasPrefix(assets.owner, "user-a") {
		t.Fatalf("calls=%d owner=%q", calls, assets.owner)
	}
}

type sub2apiModels struct{}

func (sub2apiModels) Resolve(_ context.Context, stage string) (ResolvedModel, error) {
	return ResolvedModel{Stage: stage, Model: "test-model", Version: 1, Secret: "fixture", VideoProtocol: protocol.Sub2APIVideoProtocol}, nil
}

func TestExecutorSub2APIRejectsPureImageFourBeforeProviderCall(t *testing.T) {
	for _, tc := range []struct{ name, kind, input string }{
		{name: "marketing", kind: "marketing-studio", input: `{"existingImage":"first","videoPrompt":"口播","plan":{"ratio":"9:16"},"resolution":"720p","duration":4}`},
		{name: "drama", kind: "drama-studio", input: `{"script":{"characters":[{"key":"hero","name":"主角"}],"segments":[{"scene":"室内","action":"动作","cast":["hero"],"durationSec":4}]},"existing":{"characters":{"hero":"heroimg"},"scene":"sceneimg"},"ratio":"9:16","resolution":"720p","operation":"shot","target":"0"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			q := fixture(t)
			if _, err := q.Enqueue(ctx, "user-a", tc.kind, "work-1", json.RawMessage(tc.input)); err != nil {
				t.Fatal(err)
			}
			job, err := q.Claim(ctx, time.Minute)
			if err != nil || job == nil {
				t.Fatal("claim", err)
			}
			provider := &testProvider{}
			credits := &testCredits{}
			e := &Executor{Queue: q, Models: sub2apiModels{}, Assets: testAssets{}, Credits: credits, Prices: testPrices{}, Provider: provider}
			if err := e.RunClaimed(ctx, job); !errors.Is(err, ErrDefiniteFailure) {
				t.Fatalf("duration 4 error = %v", err)
			}
			if len(provider.calls) != 0 || credits.reserved != 0 {
				t.Fatalf("provider calls=%d credits reserved=%d", len(provider.calls), credits.reserved)
			}
			saved, err := q.Get(ctx, "user-a", job.ID)
			if err != nil || saved.Status != "failed" {
				t.Fatalf("saved job = %+v err=%v", saved, err)
			}
		})
	}
}

func TestExecutorSub2APIPassesFiveSecondsToProvider(t *testing.T) {
	ctx := context.Background()
	q := fixture(t)
	input := `{"existingImage":"first","videoPrompt":"口播","plan":{"ratio":"9:16"},"resolution":"720p","duration":5}`
	if _, err := q.Enqueue(ctx, "user-a", "marketing-studio", "work-5", json.RawMessage(input)); err != nil {
		t.Fatal(err)
	}
	job, err := q.Claim(ctx, time.Minute)
	if err != nil || job == nil {
		t.Fatal("claim", err)
	}
	provider := &testProvider{}
	e := &Executor{Queue: q, Models: sub2apiModels{}, Assets: testAssets{}, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider}
	if err := e.RunClaimed(ctx, job); err != nil {
		t.Fatal(err)
	}
	if len(provider.calls) != 1 || provider.calls[0].Duration != 5 {
		t.Fatalf("calls = %#v", provider.calls)
	}
}

func TestHTTPQuoteSub2APIPureImageDurationAndSafeErrors(t *testing.T) {
	_, q := budgetFixture(t, 100)
	if err := q.db.Model(&creativestudio.StageModel{}).Where("stage = ?", "video_generate").Updates(map[string]any{
		"model": "opaque-video-model", "version": 1, "verified": true, "endpoint": "https://provider.example.test/api/v3",
		"video_protocol": protocol.Sub2APIVideoProtocol,
	}).Error; err != nil {
		t.Fatal(err)
	}
	origin := "https://studio.example.test"
	auth := func(r *http.Request) (string, error) {
		if owner := r.Header.Get("X-Test-Owner"); owner != "" {
			return owner, nil
		}
		return "", errors.New("missing")
	}
	handler, err := HTTPHandler(q, auth, testAssets{}, origin, nil,
		func(context.Context, string) error { return nil },
		func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	postQuote := func(input string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, origin+"/api/oneclick/jobs/quotes", strings.NewReader(`{"kind":"marketing-studio","input":`+input+`}`))
		r.Header.Set("X-Test-Owner", "user-a")
		r.Header.Set("X-Creative-Workspace-Id", "user-a")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	base := `{"existingImage":"reference","videoPrompt":"视频","plan":{"ratio":"9:16"},"resolution":"720p"`
	for _, tc := range []struct {
		name  string
		input string
		code  int
	}{
		{name: "reject four", input: base + `,"duration":4}`, code: http.StatusBadRequest},
		{name: "default", input: base + `}`, code: http.StatusOK},
		{name: "sixteen", input: base + `,"duration":16}`, code: http.StatusOK},
		{name: "thirty", input: base + `,"duration":30}`, code: http.StatusOK},
		{name: "auto", input: base + `,"duration":-1}`, code: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := postQuote(tc.input)
			if w.Code != tc.code {
				t.Fatalf("status = %d body=%s, want %d", w.Code, w.Body.String(), tc.code)
			}
			if tc.code == http.StatusBadRequest {
				body := w.Body.String()
				if !strings.Contains(body, "5-30") || !strings.Contains(body, "当前为 4 秒") {
					t.Fatalf("validation explanation missing: %q", body)
				}
			}
		})
	}
	w := postQuote(`{"existingImage":"reference","videoPrompt":"视频","plan":{"ratio":"<script>evil</script>"},"resolution":"720p","duration":5}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid ratio status = %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "视频比例仅支持") || strings.Contains(body, "script") {
		t.Fatalf("unsafe arbitrary option reflected: %q", body)
	}
	if balance(t, q) != 100 {
		t.Fatalf("quote changed balance: %d", balance(t, q))
	}
}
