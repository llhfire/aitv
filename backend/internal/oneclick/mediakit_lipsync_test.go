package oneclick

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/model"
)

type lipTOS struct{ fakeTOS }

func (*lipTOS) LookupResource(_ context.Context, owner, id string) (*model.Resource, error) {
	if owner != "user-a" {
		return nil, errors.New("owner")
	}
	kind, mime := "video", "video/mp4"
	if id == "audio-a" {
		kind, mime = "audio", "audio/mpeg"
	} else if id != "video-a" {
		return nil, errors.New("missing")
	}
	return &model.Resource{ID: id, UserID: owner, Kind: kind, MimeType: mime, Size: 100, Status: model.ResourceStatusReady}, nil
}

func TestMediaKitUnverifiedOrMissingKeyCannotBeQuoted(t *testing.T) {
	ctx := context.Background()
	for _, mode := range []string{"unverified", "missing-key", "missing-stage"} {
		t.Run(mode, func(t *testing.T) {
			budget, q := budgetFixture(t, 100)
			update := q.db.Model(&creativestudio.StageModel{}).Where("stage = ?", "lip_sync")
			var err error
			switch mode {
			case "unverified":
				err = update.Update("verified", false).Error
			case "missing-key":
				err = update.Update("encrypted_key", "").Error
			case "missing-stage":
				err = update.Delete(&creativestudio.StageModel{}).Error
			}
			if err != nil {
				t.Fatal(err)
			}
			input := json.RawMessage(`{"referenceVideo":"video-a","newVoice":true,"voiceText":"你好，欢迎使用"}`)
			if _, _, err = budget.Quote(ctx, "user-a", "ad-reference", input); err == nil {
				t.Fatal("unsafe lip sync quoted")
			}
			var jobs int64
			if err = q.db.Model(&Job{}).Count(&jobs).Error; err != nil || jobs != 0 || balance(t, q) != 100 {
				t.Fatal("failed quote changed tasks or balance")
			}
		})
	}
}
func (f *lipTOS) PresignModelInputURL(ctx context.Context, owner, id string) (*model.Resource, string, error) {
	r, e := f.LookupResource(ctx, owner, id)
	return r, "https://tos.example.test/" + id, e
}
func (f *lipTOS) PresignDownloadURL(ctx context.Context, owner, id, mode string) (*model.Resource, string, error) {
	return f.PresignModelInputURL(ctx, owner, id)
}

func TestMediaKitOwnedInputsAndRecovery(t *testing.T) {
	store := &lipTOS{}
	calls := 0
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Fatal("missing authorization")
		}
		if r.Method == http.MethodPost {
			var data map[string]string
			if json.NewDecoder(r.Body).Decode(&data) != nil || !strings.HasPrefix(data["video_url"], "https://tos.example.test/") || !strings.HasPrefix(data["audio_url"], "https://tos.example.test/") {
				t.Fatal("not TOS URLs")
			}
			return seedanceResponse(r, 200, `{"success":true,"task_id":"task-a"}`), nil
		}
		return seedanceResponse(r, 200, `{"success":true,"status":"completed","result":{"video_url":"https://cdn.example.test/a.mp4"}}`), nil
	})}
	video := &Seedance{assets: TOSVideoAssets{Store: store}, validate: func(context.Context, string) error { return nil }, mediaHTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		return seedanceResponse(r, 200, string([]byte{0, 0, 0, 12, 'f', 't', 'y', 'p', 'm', 'p', '4', '2'})), nil
	})}}
	m := &MediaKitLipSync{assets: TOSVideoAssets{Store: store}, client: client, video: video, validate: func(_ context.Context, s string) error {
		if !strings.HasPrefix(s, "https://") {
			return errors.New("unsafe")
		}
		return nil
	}, poll: time.Millisecond}
	r := StageRequest{Owner: "user-a", IdempotencyKey: "job:lip", Model: ResolvedModel{Stage: "lip_sync", Model: "mediakit-lip-sync", Version: 1, Endpoint: mediaKitBase, Secret: "fixture-key"}, References: []string{"video-a", "audio-a"}, BeforeSend: func(context.Context) error { return nil }}
	id, err := m.Submit(context.Background(), r)
	if err != nil || id != "task-a" {
		t.Fatal(id, err)
	}
	if result, err := m.Await(context.Background(), r, id); err != nil || result != "output-a" || !bytes.Equal(store.stored, []byte{0, 0, 0, 12, 'f', 't', 'y', 'p', 'm', 'p', '4', '2'}) {
		t.Fatal(result, err)
	}
	r.Owner = "user-b"
	if _, err = m.Submit(context.Background(), r); !errors.Is(err, ErrDefiniteFailure) || calls != 2 {
		t.Fatal("foreign media submitted")
	}
	r.Owner = "user-a"
	r.BeforeSend = func(context.Context) error { return ErrConflict }
	if _, err = m.Submit(context.Background(), r); !errors.Is(err, ErrSubmissionUncertain) || calls != 2 {
		t.Fatal("lease fence bypassed")
	}
	r.BeforeSend = nil
	if _, err = m.Submit(context.Background(), r); !errors.Is(err, ErrDefiniteFailure) {
		t.Fatal("missing fence")
	}
}
