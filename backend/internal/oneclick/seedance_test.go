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

	"infinite-canvas/backend/internal/protocol"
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
	if owner != "user-a" || id != "image" {
		return "", errors.New("unauthorized")
	}
	return "https://tos.example.test/" + id, nil
}
func (a *editAssets) ReferenceVideoURL(_ context.Context, owner, id string) (string, error) {
	if owner != "user-a" || id != "video" {
		return "", errors.New("unauthorized")
	}
	return "https://tos.example.test/" + id, nil
}
func (a *editAssets) ReferenceAudioURL(_ context.Context, owner, id string) (string, error) {
	if owner != "user-a" || id != "audio" {
		return "", errors.New("unauthorized")
	}
	return "https://tos.example.test/" + id, nil
}
func (a *editAssets) ValidateEditInput(_ context.Context, owner, sourceID string, imageIDs, audioIDs []string) error {
	if owner != "user-a" || sourceID != "video" {
		return errors.New("unauthorized")
	}
	for _, id := range imageIDs {
		if id != "image" {
			return errors.New("unauthorized")
		}
	}
	for _, id := range audioIDs {
		if id != "audio" {
			return errors.New("unauthorized")
		}
	}
	return nil
}
func (a *editAssets) ValidateReferenceSource(_ context.Context, owner, id string) error {
	if owner != "user-a" || id != "video" {
		return errors.New("unauthorized")
	}
	return nil
}

func TestSeedanceEditCreatesAsyncTaskAndPollsSucceeded(t *testing.T) {
	modelCalls, mediaCalls, pollCalls := 0, 0, 0
	var payload map[string]any
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		modelCalls++
		if r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Fatalf("unexpected auth header")
		}
		if r.Method == http.MethodPost {
			if r.URL.Path != "/api/v3/contents/generations/tasks" || r.Header.Get("Content-Type") != "application/json" {
				t.Fatalf("unexpected create request %s %s", r.URL.Path, r.Header.Get("Content-Type"))
			}
			if len(r.Header.Get("Idempotency-Key")) != 64 {
				t.Fatalf("missing hashed idempotency key: %q", r.Header.Get("Idempotency-Key"))
			}
			if json.NewDecoder(r.Body).Decode(&payload) != nil {
				t.Fatal("invalid payload")
			}
			return seedanceResponse(r, 200, `{"id":"cgt-dbw-1234567890abcdef"}`), nil
		}
		if r.Method != http.MethodGet || r.URL.Path != "/api/v3/contents/generations/tasks/cgt-dbw-1234567890abcdef" {
			t.Fatalf("unexpected poll request %s %s", r.Method, r.URL.Path)
		}
		pollCalls++
		if pollCalls == 1 {
			return seedanceResponse(r, 200, `{"status":"running","content":{}}`), nil
		}
		return seedanceResponse(r, 200, `{"status":"succeeded","error":null,"content":{"video_url":"https://media.example.test/output.mp4"}}`), nil
	})}
	media := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		mediaCalls++
		if r.Method != http.MethodGet {
			t.Fatal("unexpected media request")
		}
		return seedanceResponse(r, 200, "video-bytes"), nil
	})}
	assets := &editAssets{}
	s := &Seedance{assets: assets, modelHTTP: client, mediaHTTP: media, poll: time.Millisecond, validate: func(context.Context, string) error { return nil }}
	req := StageRequest{
		Owner: "user-a", Kind: "ad-reference", IdempotencyKey: "job:video", Prompt: "只删除桌上的红色杯子，保留其余画面和原声。",
		References: []string{"video", "image", "audio"},
		Input:      json.RawMessage(`{"referenceVideo":"video","productRefs":["image"],"audioRefs":["audio"]}`),
		BeforeSend: func(context.Context) error { return nil },
		Model:      ResolvedModel{Stage: "video_edit", Model: "doubao-seedance-2-5-flash", Version: 1, Endpoint: "https://provider.example.test/api/v3", Secret: "fixture-key", VideoProtocol: protocol.Sub2APIVideoProtocol},
	}
	id, err := s.Submit(context.Background(), req)
	if err != nil || id != "cgt-dbw-1234567890abcdef" || payload == nil || mediaCalls != 0 {
		t.Fatalf("edit submit: id=%q err=%v mediaCalls=%d", id, err, mediaCalls)
	}
	if payload["model"] != "doubao-seedance-2-5-flash" || payload["omni_reference_task_type"] != "edit" ||
		payload["duration"] != float64(-1) || payload["ratio"] != "adaptive" || payload["resolution"] != "720p" {
		t.Fatalf("invalid edit parameters: %#v", payload)
	}
	for _, forbidden := range []string{"prompt", "reference_media", "reference_images", "image", "images", "sub2api_account_id", "watermark", "generate_audio", "output_format", "frames"} {
		if _, ok := payload[forbidden]; ok {
			t.Fatalf("sync-only field %q must not be sent: %#v", forbidden, payload)
		}
	}
	content, ok := payload["content"].([]any)
	if !ok || len(content) != 4 {
		t.Fatalf("content = %#v", payload["content"])
	}
	text, ok := content[0].(map[string]any)
	if !ok || text["type"] != "text" || text["text"] != req.Prompt {
		t.Fatalf("content[0] = %#v", content[0])
	}
	want := []struct{ mediaType, role, url string }{
		{"video_url", "reference_video", "https://tos.example.test/video"},
		{"image_url", "reference_image", "https://tos.example.test/image"},
		{"audio_url", "reference_audio", "https://tos.example.test/audio"},
	}
	for i, entry := range want {
		got := content[i+1].(map[string]any)
		mediaURL, ok := got[entry.mediaType].(map[string]any)
		if got["type"] != entry.mediaType || got["role"] != entry.role || !ok || mediaURL["url"] != entry.url {
			t.Fatalf("content[%d] = %#v, want %#v", i+1, got, entry)
		}
	}
	awaited, err := s.Await(context.Background(), req, id)
	if err != nil || awaited != "result-resource" || string(assets.saved) != "video-bytes" || pollCalls != 2 || mediaCalls != 1 || modelCalls != 3 {
		t.Fatalf("edit await: id=%q err=%v pollCalls=%d mediaCalls=%d modelCalls=%d", awaited, err, pollCalls, mediaCalls, modelCalls)
	}
	req.Owner = "user-b"
	if _, err := s.Submit(context.Background(), req); !errors.Is(err, ErrDefiniteFailure) || modelCalls != 3 {
		t.Fatal("cross-owner reference accepted")
	}
	req.Owner = "user-a"
	req.Model.Model = ""
	if _, err := s.Submit(context.Background(), req); !errors.Is(err, ErrDefiniteFailure) || modelCalls != 3 {
		t.Fatal("empty edit model accepted")
	}
	req.Model.Model = "doubao-seedance-2-5-flash"
	req.BeforeSend = func(context.Context) error { return ErrConflict }
	if _, err := s.Submit(context.Background(), req); !errors.Is(err, ErrSubmissionUncertain) || modelCalls != 3 {
		t.Fatal("failed fence sent HTTP request")
	}
}

func TestSeedanceEditReportsUnsafeReferenceLink(t *testing.T) {
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		t.Fatal("unsafe reference link must not reach upstream")
		return nil, nil
	})}
	s := &Seedance{assets: &editAssets{}, modelHTTP: client, mediaHTTP: client, validate: func(context.Context, string) error {
		return errors.New("not allowed")
	}}
	req := StageRequest{
		Owner: "user-a", Kind: "ad-reference", IdempotencyKey: "job:video", Prompt: "删除杯子",
		References: []string{"video"},
		Input:      json.RawMessage(`{"referenceVideo":"video"}`),
		BeforeSend: func(context.Context) error { return nil },
		Model:      ResolvedModel{Stage: "video_edit", Model: "doubao-seedance-2-5-flash", Version: 1, Endpoint: "https://provider.example.test/api/v3", Secret: "fixture-key", VideoProtocol: protocol.Sub2APIVideoProtocol},
	}
	_, err := s.Submit(context.Background(), req)
	if !errors.Is(err, ErrDefiniteFailure) || !strings.Contains(err.Error(), "安全校验") || strings.Contains(err.Error(), "tos.example.test") {
		t.Fatalf("unsafe reference link error = %v", err)
	}
}

func TestSeedanceEditCreateReportsSanitizedDefiniteRejection(t *testing.T) {
	secretToken := "sk" + "-test-fixture-123456"
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		return seedanceResponse(r, 400, `{"error":{"code":"InvalidParameter","message":"bad source https://tos.example.test/video?signature=secret-value `+secretToken+` req_abcdef123456"}}`), nil
	})}
	s := &Seedance{assets: &editAssets{}, modelHTTP: client, mediaHTTP: client, validate: func(context.Context, string) error { return nil }}
	req := StageRequest{
		Owner: "user-a", Kind: "ad-reference", IdempotencyKey: "job:video", Prompt: "删除杯子",
		References: []string{"video"},
		Input:      json.RawMessage(`{"referenceVideo":"video"}`),
		BeforeSend: func(context.Context) error { return nil },
		Model:      ResolvedModel{Stage: "video_edit", Model: "doubao-seedance-2-5-flash", Version: 1, Endpoint: "https://provider.example.test/api/v3", Secret: "fixture-key", VideoProtocol: protocol.Sub2APIVideoProtocol},
	}
	_, err := s.Submit(context.Background(), req)
	if !errors.Is(err, ErrDefiniteFailure) {
		t.Fatalf("upstream 400 must be a definite failure, got %v", err)
	}
	message := err.Error()
	if !strings.Contains(message, "HTTP 400") || !strings.Contains(message, "bad source") {
		t.Fatalf("missing safe upstream reason: %q", message)
	}
	for _, unsafe := range []string{"https://", "signature", "secret-value", secretToken, "req_abcdef123456"} {
		if strings.Contains(message, unsafe) {
			t.Fatalf("upstream reason leaked %q: %q", unsafe, message)
		}
	}
}

func TestSeedanceEditCreatePreservesSafeUncertainReasons(t *testing.T) {
	secretToken := "sk" + "-test-fixture-654321"
	editRequest := func() StageRequest {
		return StageRequest{
			Owner: "user-a", Kind: "ad-reference", IdempotencyKey: "job:video", Prompt: "删除杯子",
			References: []string{"video"},
			Input:      json.RawMessage(`{"referenceVideo":"video"}`),
			BeforeSend: func(context.Context) error { return nil },
			Model:      ResolvedModel{Stage: "video_edit", Model: "doubao-seedance-2-5-flash", Version: 1, Endpoint: "https://provider.example.test/api/v3", Secret: "fixture-key", VideoProtocol: protocol.Sub2APIVideoProtocol},
		}
	}
	for _, tc := range []struct {
		name       string
		response   *http.Response
		clientErr  error
		wantStatus int
		wantDetail string
	}{
		{name: "transport error", clientErr: errors.New("dial https://private.example/?token=" + secretToken), wantDetail: "上游连接中断"},
		{name: "timeout", clientErr: context.DeadlineExceeded, wantDetail: "上游请求超时"},
		{name: "server error", response: seedanceResponse(nil, 502, `<html>`+secretToken+`</html>`), wantStatus: 502},
		{name: "invalid json", response: seedanceResponse(nil, 200, `<html>`+secretToken+`</html>`), wantDetail: "上游返回无法解析的响应"},
		{name: "missing task id", response: seedanceResponse(nil, 200, `{"status":"queued"}`), wantDetail: "上游未返回有效任务编号"},
		{name: "unsafe task id", response: seedanceResponse(nil, 200, `{"id":"https://private.example/x"}`), wantDetail: "上游未返回有效任务编号"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodGet {
					t.Fatal("media must not be downloaded for an uncertain response")
				}
				if tc.clientErr != nil {
					return nil, tc.clientErr
				}
				resp := tc.response
				resp.Request = r
				return resp, nil
			})}
			s := &Seedance{assets: &editAssets{}, modelHTTP: client, mediaHTTP: client, validate: func(context.Context, string) error { return nil }}
			_, err := s.Submit(context.Background(), editRequest())
			if !errors.Is(err, ErrSubmissionUncertain) || errors.Is(err, ErrDefiniteFailure) {
				t.Fatalf("classification = %v", err)
			}
			var uncertain *submissionUncertainError
			if !errors.As(err, &uncertain) || uncertain.status != tc.wantStatus || uncertain.detail != tc.wantDetail {
				t.Fatalf("uncertain = %+v, want status=%d detail=%q", uncertain, tc.wantStatus, tc.wantDetail)
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), secretToken) {
				t.Fatalf("unsafe error text: %q", err.Error())
			}
		})
	}
}

func TestSeedanceEditPollTerminalFailures(t *testing.T) {
	for _, tc := range []struct {
		name     string
		response string
		code     string
	}{
		{name: "failed", response: `{"status":"failed","error":{"code":"media_refusal","message":"https://private.example/?token=secret"}}`, code: "media_refusal"},
		{name: "expired", response: `{"status":"expired","error":{"code":"TIMEOUT_ERROR"}}`, code: "TIMEOUT_ERROR"},
		{name: "cancelled", response: `{"status":"cancelled","error":null}`, code: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodGet && r.URL.Path == "/api/v3/contents/generations/tasks/cgt-dbw-1234567890abcdef" {
					return seedanceResponse(r, 200, tc.response), nil
				}
				t.Fatal("unexpected request", r.Method, r.URL.Path)
				return nil, nil
			})}
			assets := &editAssets{}
			s := &Seedance{assets: assets, modelHTTP: client, mediaHTTP: client, poll: time.Millisecond, validate: func(context.Context, string) error { return nil }}
			req := StageRequest{
				Owner: "user-a", Kind: "ad-reference", IdempotencyKey: "job:video", Prompt: "删除杯子",
				References: []string{"video"}, Input: json.RawMessage(`{"referenceVideo":"video"}`),
				Model: ResolvedModel{Stage: "video_edit", Model: "doubao-seedance-2-5-flash", Version: 1, Endpoint: "https://provider.example.test/api/v3", Secret: "fixture-key", VideoProtocol: protocol.Sub2APIVideoProtocol},
			}
			_, err := s.Await(context.Background(), req, "cgt-dbw-1234567890abcdef")
			var failure *upstreamFailure
			if !errors.As(err, &failure) || failure.sync || failure.code != tc.code || len(assets.saved) != 0 {
				t.Fatalf("failure = %+v code=%q err=%v saved=%d", failure, failureCode(failure), err, len(assets.saved))
			}
		})
	}
}

func failureCode(f *upstreamFailure) string {
	if f == nil {
		return ""
	}
	return f.code
}

func TestSeedanceEditSucceededWithErrorsIsUncertain(t *testing.T) {
	for _, tc := range []struct {
		name, response, detail string
	}{
		{name: "errors non-empty", response: `{"status":"succeeded","errors":[{"code":"media_not_delivered"}],"content":{"video_url":"https://media.example.test/output.mp4"}}`, detail: "上游返回错误：media_not_delivered"},
		{name: "missing video url", response: `{"status":"succeeded","errors":[],"content":{}}`, detail: "上游未返回成片地址"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mediaCalls := 0
			client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodGet {
					mediaCalls++
					return seedanceResponse(r, 200, "video-bytes"), nil
				}
				return nil, nil
			})}
			pollClient := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				return seedanceResponse(r, 200, tc.response), nil
			})}
			s := &Seedance{assets: &editAssets{}, modelHTTP: pollClient, mediaHTTP: client, poll: time.Millisecond, validate: func(context.Context, string) error { return nil }}
			req := StageRequest{
				Owner: "user-a", Kind: "ad-reference", IdempotencyKey: "job:video", Prompt: "删除杯子",
				References: []string{"video"}, Input: json.RawMessage(`{"referenceVideo":"video"}`),
				Model: ResolvedModel{Stage: "video_edit", Model: "doubao-seedance-2-5-flash", Version: 1, Endpoint: "https://provider.example.test/api/v3", Secret: "fixture-key", VideoProtocol: protocol.Sub2APIVideoProtocol},
			}
			_, err := s.Await(context.Background(), req, "cgt-dbw-1234567890abcdef")
			var uncertain *submissionUncertainError
			if !errors.Is(err, ErrSubmissionUncertain) || !errors.As(err, &uncertain) || uncertain.detail != tc.detail || mediaCalls != 0 {
				t.Fatalf("await err=%v uncertain=%+v mediaCalls=%d", err, uncertain, mediaCalls)
			}
		})
	}
}

func TestSeedanceEditSavesChunkedVideoResponse(t *testing.T) {
	video := "\x00\x00\x00\x0cftypmp42chunked-video"
	modelClient := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost {
			return seedanceResponse(r, 200, `{"id":"cgt-dbw-1234567890abcdef"}`), nil
		}
		return seedanceResponse(r, 200, `{"status":"succeeded","error":null,"content":{"video_url":"https://media.example.test/output.mp4"}}`), nil
	})}
	mediaClient := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		resp := seedanceResponse(r, 200, video)
		resp.ContentLength = -1
		return resp, nil
	})}
	assets := &editAssets{}
	s := &Seedance{assets: assets, modelHTTP: modelClient, mediaHTTP: mediaClient, poll: time.Millisecond, validate: func(context.Context, string) error { return nil }}
	req := StageRequest{
		Owner: "user-a", Kind: "ad-reference", IdempotencyKey: "job:video", Prompt: "删除杯子",
		References: []string{"video"}, Input: json.RawMessage(`{"referenceVideo":"video"}`),
		BeforeSend: func(context.Context) error { return nil },
		Model:      ResolvedModel{Stage: "video_edit", Model: "doubao-seedance-2-5-flash", Version: 1, Endpoint: "https://provider.example.test/api/v3", Secret: "fixture-key", VideoProtocol: protocol.Sub2APIVideoProtocol},
	}
	id, err := s.Submit(context.Background(), req)
	if err != nil || id != "cgt-dbw-1234567890abcdef" {
		t.Fatalf("submit: id=%q err=%v", id, err)
	}
	saved, err := s.Await(context.Background(), req, id)
	if err != nil || saved != "result-resource" || string(assets.saved) != video {
		t.Fatalf("chunked edit download: saved id=%q err=%v bytes=%q", saved, err, string(assets.saved))
	}
}

func TestSeedanceEditRequiresSub2APIAndRetriesPoll(t *testing.T) {
	polls := 0
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		polls++
		if polls == 1 {
			resp := seedanceResponse(r, 429, `{"error":"busy"}`)
			resp.Header.Set("Retry-After", "0")
			return resp, nil
		}
		if polls == 2 {
			return seedanceResponse(r, 200, `{"status":"queued"}`), nil
		}
		return seedanceResponse(r, 200, `{"status":"succeeded","content":{"video_url":"https://media.example.test/out.mp4"}}`), nil
	})}
	media := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		return seedanceResponse(r, 200, "video-bytes"), nil
	})}
	s := &Seedance{assets: &editAssets{}, modelHTTP: client, mediaHTTP: media, poll: time.Millisecond, validate: func(context.Context, string) error { return nil }}
	req := StageRequest{
		Owner: "user-a", Kind: "ad-reference", IdempotencyKey: "job:video", Prompt: "删除杯子",
		References: []string{"video"}, Input: json.RawMessage(`{"referenceVideo":"video"}`),
		BeforeSend: func(context.Context) error { return nil },
		Model:      ResolvedModel{Stage: "video_edit", Model: "doubao-seedance-2-5-flash", Version: 1, Endpoint: "https://provider.example.test/api/v3", Secret: "fixture-key", VideoProtocol: protocol.Sub2APIVideoProtocol},
	}
	if id, err := s.Await(context.Background(), req, "cgt-dbw-1234567890abcdef"); err != nil || id != "result-resource" || polls != 3 {
		t.Fatalf("retry poll: id=%q err=%v polls=%d", id, err, polls)
	}
	req.Model.VideoProtocol = ""
	if _, err := s.Submit(context.Background(), req); !errors.Is(err, ErrDefiniteFailure) {
		t.Fatalf("non-sub2api edit must be rejected, got %v", err)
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

func TestSeedanceFirstFrameExplicitTaskTypeConstraintsOnlyAffectFirstFrameVideo(t *testing.T) {
	for _, tc := range []struct {
		name        string
		kind        string
		ratio       string
		constrained bool
		wantRatio   string
		wantRole    string
		wantRatioOK bool
	}{
		{name: "declared first frame locks adaptive", kind: "marketing-studio", ratio: "9:16", constrained: true, wantRatio: "adaptive", wantRole: "first_frame", wantRatioOK: true},
		{name: "declared first frame sends adaptive when input omits ratio", kind: "marketing-studio", ratio: "", constrained: true, wantRatio: "adaptive", wantRole: "first_frame", wantRatioOK: true},
		{name: "undeclared first frame keeps existing fixed ratio", kind: "marketing-studio", ratio: "9:16", constrained: false, wantRatio: "9:16", wantRole: "first_frame", wantRatioOK: true},
		{name: "undeclared first frame with adaptive omitted keeps existing payload", kind: "marketing-studio", ratio: "adaptive", constrained: false, wantRole: "first_frame", wantRatioOK: false},
		{name: "declared does not rewrite other workflows", kind: "ad-skit", ratio: "9:16", constrained: true, wantRatio: "9:16", wantRole: "reference_image", wantRatioOK: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var data map[string]any
			client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				if json.NewDecoder(r.Body).Decode(&data) != nil {
					t.Fatal("invalid payload")
				}
				return seedanceResponse(r, 200, `{"id":"task-123"}`), nil
			})}
			s := &Seedance{assets: &seedAssets{}, modelHTTP: client, validate: func(context.Context, string) error { return nil }}
			req := StageRequest{
				Owner: "user-a", Kind: tc.kind, Step: "video", IdempotencyKey: "job:" + tc.name,
				Prompt: "make video", References: []string{"product"}, Duration: 8, Ratio: tc.ratio,
				BeforeSend: func(context.Context) error { return nil },
				Model: ResolvedModel{
					Stage: "video_generate", Model: "opaque-video-model", Version: 1,
					Endpoint: "https://provider.example.test/v1", Secret: "fixture-key",
					TaskTypeConstraints: tc.constrained,
				},
			}
			if id, err := s.Submit(context.Background(), req); err != nil || id != "task-123" {
				t.Fatalf("submit: %v", err)
			}
			gotRatio, hasRatio := data["ratio"]
			if hasRatio != tc.wantRatioOK || (tc.wantRatioOK && gotRatio != tc.wantRatio) {
				t.Fatalf("ratio = %#v (present=%v), want %q (present=%v); payload=%#v", gotRatio, hasRatio, tc.wantRatio, tc.wantRatioOK, data)
			}
			if data["omni_reference_task_type"] != nil {
				t.Fatalf("first-frame request set task type: %#v", data)
			}
			if data["duration"] != float64(8) {
				t.Fatalf("duration changed: %#v", data)
			}
			content := data["content"].([]any)
			if len(content) != 2 || content[1].(map[string]any)["role"] != tc.wantRole {
				t.Fatalf("content role = %#v, want %q", content, tc.wantRole)
			}
		})
	}
}

type dramaReferenceAssets struct{ seedAssets }

func (a *dramaReferenceAssets) ReferenceURL(_ context.Context, owner, id string) (string, error) {
	if owner != "user-a" || (id != "character-a" && id != "scene" && id != "character-b") {
		return "", errors.New("unauthorized")
	}
	return "https://tos.example.test/" + id, nil
}

func TestSeedanceDramaReferenceTaskTypeOnlyWhenExplicitlyConstrained(t *testing.T) {
	for _, tc := range []struct {
		name        string
		constrained bool
	}{
		{name: "explicit constraints declare reference task", constrained: true},
		{name: "unconstrained keeps auto task", constrained: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var data struct {
				Mode     string `json:"omni_reference_task_type"`
				Duration int    `json:"duration"`
				Ratio    string `json:"ratio"`
				Content  []struct {
					Type     string `json:"type"`
					Role     string `json:"role"`
					ImageURL struct {
						URL string `json:"url"`
					} `json:"image_url"`
				} `json:"content"`
			}
			client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
					t.Fatal("invalid payload", err)
				}
				return seedanceResponse(r, 200, `{"id":"task-123"}`), nil
			})}
			s := &Seedance{assets: &dramaReferenceAssets{}, modelHTTP: client, validate: func(context.Context, string) error { return nil }}
			req := StageRequest{
				Owner: "user-a", Kind: "drama-studio", Step: "video", IdempotencyKey: "job:drama-" + tc.name,
				Prompt: "make video", References: []string{"character-a", "scene", "character-b"},
				Duration: 8, Ratio: "9:16",
				BeforeSend: func(context.Context) error { return nil },
				Model: ResolvedModel{
					Stage: "video_generate", Model: "opaque-video-model", Version: 1,
					Endpoint: "https://provider.example.test/v1", Secret: "fixture-key",
					TaskTypeConstraints: tc.constrained,
				},
			}
			if id, err := s.Submit(context.Background(), req); err != nil || id != "task-123" {
				t.Fatalf("submit: %v", err)
			}
			if tc.constrained && data.Mode != "reference" {
				t.Fatalf("task type = %q, want reference", data.Mode)
			}
			if !tc.constrained && data.Mode != "" {
				t.Fatalf("task type = %q, want omitted", data.Mode)
			}
			if data.Ratio != "9:16" || data.Duration != 8 {
				t.Fatalf("ratio/duration changed: %#v", data)
			}
			if len(data.Content) != 4 || data.Content[0].Type != "text" {
				t.Fatalf("content = %#v", data.Content)
			}
			wantURLs := []string{"https://tos.example.test/character-a", "https://tos.example.test/scene", "https://tos.example.test/character-b"}
			for i, wantURL := range wantURLs {
				entry := data.Content[i+1]
				if entry.Type != "image_url" || entry.Role != "reference_image" || entry.ImageURL.URL != wantURL {
					t.Fatalf("content[%d] = %#v, want image role reference_image url %q", i+1, entry, wantURL)
				}
			}
		})
	}
}
