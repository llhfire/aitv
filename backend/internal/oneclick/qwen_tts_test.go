package oneclick

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/model"
)

type ttsStore struct {
	fakeTOS
	data []byte
}

func (s *ttsStore) LookupResource(_ context.Context, owner, id string) (*model.Resource, error) {
	if owner != "user-a" || id != "audio-a" {
		return nil, errors.New("not found")
	}
	return &model.Resource{ID: id, UserID: owner, Kind: "audio", Status: model.ResourceStatusReady}, nil
}
func (s *ttsStore) StoreStream(_ context.Context, owner, kind, name, mime string, size int64, _, _ int, _ int64, body io.Reader, key *string) (*model.Resource, bool, error) {
	if owner != "user-a" || kind != "audio" || mime != "audio/wav" || key == nil {
		return nil, false, errors.New("owner")
	}
	s.data, _ = io.ReadAll(body)
	if int64(len(s.data)) != size {
		return nil, false, errors.New("size")
	}
	return &model.Resource{ID: "audio-a", UserID: owner, Kind: "audio", Status: model.ResourceStatusReady}, true, nil
}

func TestQwenTTSJournalOwnedOutputAndFence(t *testing.T) {
	q := fixture(t)
	if err := q.db.AutoMigrate(&openAIResult{}); err != nil {
		t.Fatal(err)
	}
	store := &ttsStore{}
	calls := 0
	wav := append([]byte("RIFFxxxxWAVE"), bytes.Repeat([]byte{1}, 40)...)
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method == http.MethodPost {
			if r.Header.Get("Authorization") != "Bearer fixture-key" || r.URL.Path != "/api/v1/services/aigc/multimodal-generation/generation" {
				t.Fatal("wrong origin")
			}
			var body struct {
				Model string            `json:"model"`
				Input map[string]string `json:"input"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != qwenTTSModel || body.Input["voice"] != "Cherry" {
				t.Fatal("wrong voice request")
			}
			return seedanceResponse(r, 200, `{"output":{"audio":{"url":"http://test.oss-cn-beijing.aliyuncs.com/a.wav?secret=fixture"}}}`), nil
		}
		if r.URL.Scheme != "https" || r.Header.Get("Authorization") != "" || r.Header.Get("Referer") != "" || r.Header.Get("Cookie") != "" {
			t.Fatal("credential leak")
		}
		return seedanceResponse(r, 200, string(wav)), nil
	})}
	s := &QwenTTS{db: q.db, assets: store, client: client, voice: "Cherry", validate: func(_ context.Context, raw string) error {
		if !strings.HasPrefix(raw, "https://") {
			return errors.New("unsafe")
		}
		return nil
	}}
	r := StageRequest{Owner: "user-a", JobID: "job-a", Step: "voice", IdempotencyKey: "job-a:voice", Prompt: "你好，欢迎使用", Model: ResolvedModel{Stage: "voice_generate", Model: qwenTTSModel, Version: 1, Endpoint: "https://ws-test.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", Secret: "fixture-key"}, BeforeSend: func(context.Context) error { return nil }}
	id, err := s.Submit(context.Background(), r)
	if err != nil || calls != 2 || !bytes.Equal(store.data, wav) {
		t.Fatal("submit", err)
	}
	if got, err := s.Await(context.Background(), r, id); err != nil || got != "audio-a" {
		t.Fatal("await", err)
	}
	foreign := r
	foreign.Owner = "user-b"
	if _, err := s.Await(context.Background(), foreign, id); !errors.Is(err, ErrSubmissionUncertain) {
		t.Fatal("foreign result")
	}
	if _, err = s.Submit(context.Background(), r); !errors.Is(err, ErrSubmissionUncertain) || calls != 2 {
		t.Fatal("duplicate submitted")
	}
	r.JobID = "job-b"
	r.IdempotencyKey = "job-b:voice"
	r.BeforeSend = func(context.Context) error { return ErrConflict }
	if _, err = s.Submit(context.Background(), r); !errors.Is(err, ErrSubmissionUncertain) || calls != 2 {
		t.Fatal("lease fence")
	}
	r.JobID = "job-c"
	r.IdempotencyKey = "job-c:voice"
	r.Model.Endpoint = "https://attacker.example/compatible-mode/v1"
	r.BeforeSend = func(context.Context) error { return nil }
	if _, err = s.Submit(context.Background(), r); !errors.Is(err, ErrDefiniteFailure) || calls != 2 {
		t.Fatal("credential forwarded")
	}
}
