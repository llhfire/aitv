package oneclick

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/mediakit"
	"infinite-canvas/backend/internal/model"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type mediaModels struct{}

func (mediaModels) Resolve(_ context.Context, stage string) (ResolvedModel, error) {
	return ResolvedModel{Stage: stage, Model: stage, Version: 1, Endpoint: mediakit.Base, Secret: "mock-credential"}, nil
}

type mediaStore struct{ lipTOS }

func (m *mediaStore) StoreStream(ctx context.Context, owner, kind, name, mime string, size int64, w, h int, d int64, body io.Reader, key *string) (*model.Resource, bool, error) {
	if kind == "image" && mime == "image/png" && size > 12 && key != nil {
		return &model.Resource{ID: "frame", UserID: owner, Status: model.ResourceStatusReady}, false, nil
	}
	return m.fakeTOS.StoreStream(ctx, owner, kind, name, mime, size, w, h, d, body, key)
}

func mockMedia(t *testing.T, submit func(string, map[string]any), result func(string) string) *MediaTools {
	t.Helper()
	m := NewMediaTools(TOSVideoAssets{Store: &mediaStore{}})
	m.poll = time.Millisecond
	m.validate = func(_ context.Context, link string) error {
		if strings.HasPrefix(link, mediakit.Base+"/") || strings.HasPrefix(link, "https://tos.example.test/") || strings.HasPrefix(link, "https://media.example.test/") {
			return nil
		}
		return ErrInvalid
	}
	m.api.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer mock-credential" {
			t.Fatal("missing auth")
		}
		if r.Method == "POST" {
			var p map[string]any
			if json.NewDecoder(r.Body).Decode(&p) != nil || len(fmt.Sprint(p["client_token"])) != 64 {
				t.Fatal("invalid request")
			}
			name := strings.TrimPrefix(r.URL.Path, "/api/v1/tools/")
			submit(name, p)
			return seedanceResponse(r, 200, fmt.Sprintf(`{"success":true,"task_id":"remote-%s"}`, name)), nil
		}
		name := strings.TrimPrefix(r.URL.Path, "/api/v1/tasks/remote-")
		return seedanceResponse(r, 200, fmt.Sprintf(`{"success":true,"status":"completed","result":%s}`, result(name))), nil
	})
	m.download.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" {
			t.Fatal("leaked authorization")
		}
		switch r.URL.Path {
		case "/document":
			var buf bytes.Buffer
			z := gzip.NewWriter(&buf)
			z.Write([]byte(`{"source":"https://private.invalid","segments":[{"start_ms":5,"end_ms":52}]}`))
			z.Close()
			return seedanceResponse(r, 200, buf.String()), nil
		case "/frame":
			return seedanceResponse(r, 200, "\x89PNG\r\n\x1a\n00000000000"), nil
		default:
			return seedanceResponse(r, 200, "\x00\x00\x00\x0cftypmp42"), nil
		}
	})
	return m
}

func TestMediaToolContracts(t *testing.T) {
	ctx := context.Background()
	model, _ := mediaModels{}.Resolve(ctx, "mediakit")
	tools := strings.Fields("enhance-video enhance-video-fast enhance-video-generative martencode-video transcode-video remux-video erase-video-subtitle erase-video-subtitle-pro face-blur-video matte-greenscreen-video matte-portrait-video add-video-invisible-watermark generate-highlights-microdrama generate-highlights-minigame generate-highlights-movie drama-recap drama-recap-vertical extract-frames segment-scenes semantic-segment analyze-video-highlights analyze-video-storyline drama-script asr-subtitles video-ocr video-understand-router assess-video-quality probe-video-metadata extract-video-invisible-watermark")
	for _, id := range tools {
		t.Run(id, func(t *testing.T) {
			in := mediakit.Input{Action: id, Resources: []string{"video-a"}, Values: map[string]string{}}
			switch id {
			case "drama-recap":
				in.Resources = nil
				in.ScriptJob = "previous"
			case "add-video-invisible-watermark":
				in.Values["watermark_content"] = "9223372036854775807"
			case "video-understand-router":
				in.Values["prompt"] = "拆解镜头"
			case "asr-subtitles":
				in.Resources = []string{"audio-a"}
			}
			raw, _ := json.Marshal(in)
			req := StageRequest{Owner: "user-a", Model: model, Kind: "mediakit", IdempotencyKey: "idempotent", Input: raw, Step: id, Prompt: "script-id", BeforeSend: func(context.Context) error { return nil }}
			m := mockMedia(t, func(name string, p map[string]any) {
				if name != id {
					t.Fatal(name)
				}
				switch id {
				case "drama-recap":
					if p["drama_script_task_id"] != "script-id" {
						t.Fatal(p)
					}
				case "generate-highlights-microdrama", "generate-highlights-minigame", "drama-recap-vertical", "drama-script", "analyze-video-storyline", "analyze-video-highlights", "video-understand-router":
					if a, ok := p["video_urls"].([]any); !ok || len(a) != 1 {
						t.Fatal(p)
					}
				case "asr-subtitles":
					if p["audio_url"] == nil || p["video_url"] != nil {
						t.Fatal(p)
					}
				default:
					if p["video_url"] == nil {
						t.Fatal(p)
					}
				}
				if id == "transcode-video" || id == "martencode-video" {
					if p["video"].(map[string]any)["bitrate_kbps"] != float64(2000) {
						t.Fatal(p)
					}
				}
				if id == "analyze-video-highlights" && p["mode"] != "StorylineCuts" {
					t.Fatal(p)
				}
			}, func(name string) string {
				if name != id {
					t.Fatal(name)
				}
				switch id {
				case "drama-script", "semantic-segment":
					return `{"drama_script_task_id":"script-id","result_url":"https://media.example.test/document"}`
				case "extract-frames":
					return `{"snapshots":[{"image_url":"https://media.example.test/frame"}]}`
				case "asr-subtitles", "video-ocr":
					return `{"subtitles":[{"subtitle_text":"你好","start_time":1,"end_time":3}]}`
				case "video-understand-router":
					return `{"contents":["镜头"]}`
				case "assess-video-quality":
					return `{"vq_score":0}`
				case "probe-video-metadata":
					return `{"format_meta":{"duration":5}}`
				case "extract-video-invisible-watermark":
					return `{"watermark_contents":[{"watermark_content":9223372036854775807}]}`
				case "analyze-video-highlights":
					return `{"highlight_info":[]}`
				case "analyze-video-storyline":
					return `{"storyline_clips":[]}`
				case "segment-scenes":
					return `{"segments":[{"start_time":1,"end_time":2}]}`
				case "generate-highlights-microdrama", "generate-highlights-minigame", "generate-highlights-movie":
					return `{"mixvideo_info":[],"result_cuts_info":[],"video_urls":[]}`
				case "drama-recap-vertical", "drama-recap":
					return `{"video_urls":["https://media.example.test/a","https://media.example.test/b"],"failed_count":1}`
				default:
					return `{"video_url":"https://media.example.test/video?signature=private","other":"https://media.example.test/secret"}`
				}
			})
			task, err := m.Submit(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			out, err := m.Await(ctx, req, task)
			if err != nil || !json.Valid([]byte(out)) || strings.Contains(out, "://") {
				t.Fatal(err, out)
			}
			if id == "extract-video-invisible-watermark" && !strings.Contains(out, `"9223372036854775807"`) {
				t.Fatal(out)
			}
			if id == "asr-subtitles" && !strings.Contains(out, `"audio_only":true`) {
				t.Fatal(out)
			}
			if id == "semantic-segment" && !strings.Contains(out, "start_ms") {
				t.Fatal(out)
			}
			if id == "drama-recap" && strings.Count(out, `"kind":"video"`) != 2 {
				t.Fatal(out)
			}
			req.Owner = "user-b"
			if id != "drama-recap" {
				if _, err = m.Submit(ctx, req); !errors.Is(err, ErrDefiniteFailure) {
					t.Fatal("foreign source")
				}
			}
		})
	}
}
func TestMediaReviewQuoteRecovery(t *testing.T) {
	ctx := context.Background()
	budget, q := budgetFixture(t, 100)
	raw := json.RawMessage(`{"action":"review","resources":["video-a"],"values":{"price":"89"}}`)
	cfg := creativestudio.ExternalConfig{Provider: "mediakit", Version: 1, EncryptedKey: "mock"}
	if err := q.db.Create(&cfg).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := budget.Quote(ctx, "user-a", "mediakit", raw); err == nil {
		t.Fatal("unpriced")
	}
	for _, name := range []string{"video-ocr", "asr-subtitles"} {
		if err := q.db.Create(&creativestudio.ScenarioPrice{ScenarioKey: mediakit.PriceKey(name), Credits: 4, Version: 1, Enabled: true, BillingUnit: "per_call"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	submitted := 0
	interrupted := true
	m := mockMedia(t, func(name string, p map[string]any) {
		submitted++
		if name == "video-ocr" && p["mode"] != "Detailed" {
			t.Fatal(p)
		}
	}, func(name string) string {
		if name == "asr-subtitles" && interrupted {
			return "null"
		}
		return `{"subtitles":[{"subtitle_text":"到手89元","start_time":2,"end_time":4}]}`
	})
	worker := &Worker{Executor: &Executor{Queue: q, Budget: budget, Models: mediaModels{}, Assets: testAssets{}, Prices: testPrices{}, Credits: &testCredits{}, Provider: m}}
	handler, err := HTTPHandler(q, func(*http.Request) (string, error) { return "user-a", nil }, testAssets{}, "http://localhost:8181", budget, func(context.Context, string) error { return nil }, worker.CheckQuote)
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) string {
		r := httptest.NewRequest("GET", "http://localhost:8181/api/oneclick/jobs/"+path, nil)
		r.Header.Set("X-Creative-Workspace-Id", "user-a")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		if rec.Code != 200 {
			t.Fatal(rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	if got := get("media-tools"); !strings.Contains(got, `"review":8`) || strings.Contains(got, "mock") {
		t.Fatal("catalog")
	}
	stale, _, err := budget.Quote(ctx, "user-a", "mediakit", raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.db.Model(&creativestudio.ScenarioPrice{}).Where("scenario_key=?", mediakit.PriceKey("video-ocr")).UpdateColumn("version", 2).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := budget.Confirm(ctx, "user-a", stale.ID); !errors.Is(err, ErrConflict) || balance(t, q) != 100 {
		t.Fatal("price changed", err)
	}
	quote, _, err := budget.Quote(ctx, "user-a", "mediakit", raw)
	if err != nil || quote.Total != 8 {
		t.Fatal(err)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = worker.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if got := get(job.ID); !strings.Contains(got, "needs_attention") || !strings.Contains(got, "到手89元") {
		t.Fatal(got)
	}
	interrupted = false
	if err = q.RetryKnownResults(ctx, "user-a", job.ID); err != nil {
		t.Fatal(err)
	}
	if err = worker.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if got := get(job.ID); !strings.Contains(got, "带货成片核对") || !strings.Contains(got, "completed") || strings.Count(got, "到手89元") != 2 || submitted != 2 || balance(t, q) != 92 {
		t.Fatal(got, submitted)
	}
	post := func(origin string, body string) int {
		r := httptest.NewRequest("POST", "http://localhost:8181/api/oneclick/jobs/"+job.ID+"/review", strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Creative-Workspace-Id", "user-a")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		return rec.Code
	}
	note := `{"revision":0,"values":{"price":"90"},"notes":{"0":"已核实"}}`
	if post("https://example.invalid", note) != 403 || post("http://localhost:8181", note) != 200 || post("http://localhost:8181", note) != 409 || !strings.Contains(get(job.ID), "已核实") {
		t.Fatal("review save or stale write")
	}
	asr, _, err := budget.Quote(ctx, "user-a", "mediakit", []byte(`{"action":"asr-subtitles","resources":["video-a"]}`))
	if err != nil {
		t.Fatal(err)
	}
	prev, err := budget.Confirm(ctx, "user-a", asr.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	reused := mediakit.Input{Action: "review", Resources: []string{"video-a"}, TranscriptJob: prev.ID}
	if _, err := mediaTranscript(q.db, "foreign", reused); err == nil {
		t.Fatal("foreign transcript")
	}
	rawReuse, _ := json.Marshal(reused)
	offer, lines, err := budget.Quote(ctx, "user-a", "mediakit", rawReuse)
	if err != nil || offer.Total != 4 || len(lines) != 1 || lines[0].Name != "video-ocr" {
		t.Fatal(err, lines)
	}
	second, err := budget.Confirm(ctx, "user-a", offer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if got := get(second.ID); strings.Count(got, "到手89元") != 2 || submitted != 4 || balance(t, q) != 84 {
		t.Fatal(got)
	}
	reused.Resources = []string{"another"}
	if _, err := mediaTranscript(q.db, "user-a", reused); err == nil {
		t.Fatal("wrong resource")
	}
	if _, _, err = budget.Quote(ctx, "user-a", "mediakit", []byte(`{"action":"drama-recap","scriptJob":"missing"}`)); err == nil {
		t.Fatal("unknown script")
	}
}
