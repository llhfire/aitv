package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/protocol"
)

type replicaEditAssets struct {
	editAssets
	checked []string
}

func (a *replicaEditAssets) ValidateEditSegmentInput(_ context.Context, owner, source string, images, audio []string) error {
	if owner != "user-a" || source != "video" || len(audio) != 0 || slices.Contains(images, "foreign") {
		return ErrInvalid
	}
	a.checked = slices.Clone(images)
	return nil
}

func (a *replicaEditAssets) ReferenceURL(ctx context.Context, owner, id string) (string, error) {
	if owner == "user-a" && (id == "start" || id == "turn") {
		return "https://tos.example.test/" + id, nil
	}
	return a.editAssets.ReferenceURL(ctx, owner, id)
}

func TestReplicaEditProviderFrozenSceneImages(t *testing.T) {
	ctx := context.Background()
	for _, count := range []int{0, 1, 2} {
		shot := ReplicaShot{EditWindow: EditWindow{0, 77}, Kind: "video", Mode: "edit", Keyframes: count, Seconds: 4, Index: 1}
		var plan videoPlan
		if err := plan.useReplicaTimeline([]ReplicaShot{shot}, 77); err != nil || len(plan.Lines) != count+3 {
			t.Fatalf("frozen edit changed count %d: %v %+v", count, err, plan.Lines)
		}
		raw, err := json.Marshal(replicaInput{Enhanced: true, ReferenceMode: "replica", ReferenceVideo: "original", ProductRefs: []string{"image"}, Shots: plan.ReplicaShots})
		if err != nil {
			t.Fatal(err)
		}
		assets := &replicaEditAssets{}
		images := []string{"image", "start", "turn"}[:count+1]
		requests, commits := 0, 0
		client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			requests++
			var body struct {
				Mode              string `json:"omni_reference_task_type"`
				Duration          int
				Ratio, Resolution string
				Content           []struct {
					Type, Role string
					Image      struct{ URL string } `json:"image_url"`
					Video      struct{ URL string } `json:"video_url"`
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Mode != "edit" || body.Duration != -1 || body.Ratio != "adaptive" || body.Resolution != "720p" || len(body.Content) != len(images)+2 ||
				body.Content[0].Type != "text" || body.Content[1].Role != "reference_video" || !strings.HasSuffix(body.Content[1].Video.URL, "/video") || !slices.Equal(assets.checked, images) {
				t.Fatalf("invalid edit request: %+v %v", body, err)
			}
			for i, id := range images {
				item := body.Content[2+i]
				if item.Type != "image_url" || item.Role != "reference_image" || !strings.HasSuffix(item.Image.URL, "/"+id) {
					t.Fatalf("image %d: %+v", i, item)
				}
			}
			return seedanceResponse(r, 200, `{"id":"video-abc"}`), nil
		})}
		p := &Seedance{assets: assets, modelHTTP: client, validate: func(context.Context, string) error { return nil }}
		req := StageRequest{Owner: "user-a", Kind: "ad-reference", Step: "replica-video-01-quote", IdempotencyKey: "fixture", SourceVideo: "video", Prompt: "同场景换盒",
			References: append([]string{"video"}, images...), Duration: 4, Input: raw,
			BeforeSend: func(context.Context) error { commits++; return nil },
			Model:      ResolvedModel{Stage: "video_edit", Model: creativestudio.ManagedVideoStandard, VideoProtocol: protocol.Sub2APIVideoProtocol, Endpoint: "https://provider.example/api/v3", Secret: "fixture", Version: 1}}
		if err := prepareVideoStage(&req); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Submit(ctx, req); err != nil || requests != 1 || commits != 1 {
			t.Fatalf("edit count %d: %v", count, err)
		}
		for _, refs := range [][]string{
			req.References[:len(req.References)-1], append(slices.Clone(req.References), "start"),
			{"video", "image", "turn", "turn"}, {"video", "image", "foreign", "turn"},
			{"video", "turn", "image", "start"}, {"original", "image", "start", "turn"},
		} {
			bad := req
			bad.References = refs
			if _, err := p.Submit(ctx, bad); !errors.Is(err, ErrDefiniteFailure) || requests != 1 || commits != 1 {
				t.Fatalf("invalid refs forwarded for count %d: %v %v", count, refs, err)
			}
		}
	}
}

func TestReplicaEditQuoteUnsupportedProtocolNoCharge(t *testing.T) {
	s, offer := trialOfferFixture(t)
	ctx := context.Background()
	before := balance(t, s.queue)
	if err := s.queue.db.Model(&creativestudio.StageModel{}).Where("stage = ?", "video_edit").Update("video_protocol", "").Error; err != nil {
		t.Fatal(err)
	}
	input := quoteTrialRequest(t, map[string]any{"sourceQuoteId": offer.ID}, trialSelection{Index: 2, Mode: "edit"})
	if _, _, err := s.Quote(ctx, "user-a", "ad-reference", input); !errors.Is(err, ErrInvalid) || balance(t, s.queue) != before {
		t.Fatalf("unsupported protocol: %v", err)
	}
	var n int64
	if err := s.queue.db.Model(&BudgetQuote{}).Count(&n).Error; err != nil || n != 1 {
		t.Fatalf("unexpected quote created: %v %d", err, n)
	}
}

type rejectSecondFrame struct {
	trialMedia
	checks int
}

func (m *rejectSecondFrame) ReviewReplicaKeyframe(_ context.Context, _, _, _, _, _ string) (EditReviewResult, error) {
	m.checks++
	if m.checks == 2 {
		return EditReviewResult{Issues: []string{"旧包装残留"}}, nil
	}
	return EditReviewResult{Passed: true}, nil
}

func TestReplicaEditRejectedFrameStopsVideoAndReleasesBudget(t *testing.T) {
	ctx := context.Background()
	s, offer := trialOfferFixture(t)
	q := s.queue
	before := balance(t, q)
	if err := q.db.Model(&creativestudio.StageModel{}).Where("stage = ?", "image_edit").Update("model", "fixture-model").Error; err != nil {
		t.Fatal(err)
	}
	input := quoteTrialRequest(t, map[string]any{"sourceQuoteId": offer.ID}, trialSelection{Index: 2, Mode: "edit"})
	quote, _, err := s.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil {
		t.Fatal(err)
	}
	media := &rejectSecondFrame{trialMedia: trialMedia{&replicaTestMedia{hitTimelineFake: &hitTimelineFake{longComposeFake: &longComposeFake{}}}}}
	provider := &testProvider{responses: map[string]string{"general_text": "白色目标外壳"}}
	e := &Executor{Queue: q, Budget: s, Models: replicaTestModels{}, Assets: s.assets, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider, Composer: media, EditReviewer: media}
	if _, err := s.Confirm(ctx, "user-a", quote.ID); err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimQuoted(ctx, 30*time.Minute)
	if err != nil || claimed == nil {
		t.Fatal("claim", err)
	}
	err = e.RunClaimed(ctx, claimed)
	if !errors.Is(err, ErrDefiniteFailure) || media.checks != 2 || media.timelineCalls != 0 {
		t.Fatalf("expected second frame rejection, got %v with %d checks and %d compositions", err, media.checks, media.timelineCalls)
	}
	for _, r := range provider.calls {
		if strings.HasPrefix(r.Model.Stage, "video_") {
			t.Fatalf("unexpected video after rejected frame: %s", r.Step)
		}
	}
	if len(provider.calls) != 3 || balance(t, q) != before-20 {
		t.Fatalf("expected only text and two image costs, calls=%d debited=%d", len(provider.calls), before-balance(t, q))
	}
}
