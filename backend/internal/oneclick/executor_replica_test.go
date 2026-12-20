package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/protocol"
)

type replicaTestModels struct{}

func (replicaTestModels) Resolve(ctx context.Context, stage string) (ResolvedModel, error) {
	m, err := (frozenFixtureModels{}).Resolve(ctx, stage)
	if stage == "video_generate" || stage == "video_edit" {
		m.Model = creativestudio.ManagedVideoStandard
		m.VideoProtocol = protocol.Sub2APIVideoProtocol
	}
	return m, err
}

type replicaTestMedia struct {
	*hitTimelineFake
	failImage, failVideo bool
	reviews              []EditReviewRequest
}

func (m *replicaTestMedia) ReplicaSize(context.Context, string, string) (int, int, error) {
	return 720, 1280, nil
}
func (m *replicaTestMedia) SplitReplicaWindows(_ context.Context, _, _, _ string, seconds []int, windows [][]EditWindow) ([]string, error) {
	if fmt.Sprint(seconds) != "[0 4 4]" || len(windows) != 3 {
		return nil, ErrInvalid
	}
	return []string{"", "source-a", "source-b"}, nil
}
func (m *replicaTestMedia) DescribeReplicaScene(_ context.Context, owner, base, product, brief string) (string, error) {
	return "遮挡关系 " + base, nil
}
func (m *replicaTestMedia) ReplicaSceneFrame(ctx context.Context, owner, job, src string, n int) (string, error) {
	return m.ReplicaFrame(ctx, owner, job, src, n/2)
}
func (m *replicaTestMedia) ReplicaFrame(_ context.Context, _, _, src string, index int) (string, error) {
	return fmt.Sprintf("base-%s-%d", src, index), nil
}
func (m *replicaTestMedia) ReplicaStill(_ context.Context, _, _, _ string, n, w, h int) (string, error) {
	if n != 3 || w != 720 || h != 1280 {
		return "", ErrInvalid
	}
	return "frozen", nil
}
func (m *replicaTestMedia) ReviewReplicaImage(_ context.Context, _, base, product, image, prompt string) (EditReviewResult, error) {
	if product != "gift" || !strings.HasPrefix(image, "resource-replica-image-") || prompt == "" {
		return EditReviewResult{}, ErrInvalid
	}
	if m.failImage && strings.Contains(base, "source-a") {
		return EditReviewResult{Issues: []string{"旧印刷残留"}}, nil
	}
	return EditReviewResult{Passed: true}, nil
}
func (m *replicaTestMedia) ReviewEdit(_ context.Context, req EditReviewRequest) (EditReviewResult, error) {
	m.reviews = append(m.reviews, req)
	if m.failVideo && req.SourceVideo == "source-a" {
		return EditReviewResult{Issues: []string{"字幕位移"}}, nil
	}
	return EditReviewResult{Passed: true}, nil
}

func TestReplicaProductionAndSelectiveRetake(t *testing.T) {
	for _, tc := range []struct{ image, approve bool }{{false, false}, {true, false}, {true, true}} {
		image := tc.image
		t.Run(fmt.Sprintf("imageRejected-%v-approved-%v", image, tc.approve), func(t *testing.T) {
			ctx := context.Background()
			budget, q := newLongBudgetFixture(t, 500, 10)
			planner := &staticEditHitPlanner{spans: []EditHitSpan{{0, 2}, {8, 10}}, shotCuts: []int{3, 60, 240}}
			budget.EditPlanner = planner
			db := q.db
			if err := db.Create(&creativestudio.StagePrice{Stage: "image_edit", Amount: 8, Version: 1, UpdatedBy: "system"}).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&creativestudio.StageModel{Stage: "image_edit", Model: "fixture-model", Endpoint: "https://provider.example", EncryptedKey: "fixture", Version: 1, Verified: true, UpdatedBy: "system"}).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&creativestudio.StageModel{}).Where("stage=?", "video_generate").Update("model", creativestudio.ManagedVideoStandard).Error; err != nil {
				t.Fatal(err)
			}
			quote, _, err := budget.Quote(ctx, "user-a", "ad-reference", json.RawMessage(replicaQuoteExample))
			if err != nil {
				t.Fatal(err)
			}
			media := &replicaTestMedia{hitTimelineFake: &hitTimelineFake{longComposeFake: &longComposeFake{}}, failImage: image, failVideo: !image}
			provider := &testProvider{responses: map[string]string{"general_text": "按商品图更换印刷"}}
			e := &Executor{Queue: q, Budget: budget, Models: replicaTestModels{}, Assets: budget.assets, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider, Composer: media, EditPlanner: planner, EditReviewer: media}
			worker := &Worker{Executor: e}
			if err = worker.CheckQuote(ctx, "user-a", quote.ID); err != nil {
				t.Fatal(err)
			}
			job, err := budget.Confirm(ctx, "user-a", quote.ID)
			if err != nil || job.Mode != "replica" {
				t.Fatal(err, job)
			}
			run := func(want string) {
				t.Helper()
				claimed, err := q.ClaimQuoted(ctx, 30*time.Minute)
				if err != nil || claimed == nil {
					t.Fatalf("claim %v", err)
				}
				if err = worker.checkJobQuote(ctx, claimed); err != nil {
					t.Fatal(err)
				}
				err = e.RunClaimed(ctx, claimed)
				job, _ = q.Get(ctx, "user-a", job.ID)
				if job.Status != want || want == "completed" && err != nil || want == "failed" && !errors.Is(err, ErrDefiniteFailure) {
					t.Fatalf("status %s, stage %s, reason %s, err %v", job.Status, job.Stage, job.Error, err)
				}
			}
			run("failed")
			if media.timelineCalls != 0 || !strings.Contains(job.Error, "02") {
				t.Fatal(job.Error)
			}
			expected := 8
			if image {
				expected--
			}
			if len(provider.calls) != expected {
				t.Fatalf("calls=%d want %d", len(provider.calls), expected)
			}
			for _, r := range provider.calls {
				switch r.Model.Stage {
				case "general_text":
					if r.SystemPrompt == "" || !strings.Contains(r.Prompt, "遮挡关系 base-") {
						t.Fatal("missing rules")
					}
				case "image_edit":
					if len(r.References) != 2 || !strings.HasPrefix(r.References[0], "base-") || r.References[1] != "gift" || stageImageSize(r) != "864x1536" {
						t.Fatal(r.References)
					}
				case "video_generate":
					if len(r.References) != 3 || r.References[0] != r.SourceVideo || r.References[1] != "gift" || !strings.HasPrefix(r.References[2], "resource-replica-image-") || r.Duration != 4 || r.Ratio != "9:16" || image && r.SourceVideo == "source-a" || !strings.Contains(r.Prompt, "保持尾帧静止") {
						t.Fatalf("wrong video request %v", r.References)
					}
				default:
					t.Fatal(r.Model.Stage)
				}
			}
			for _, r := range media.reviews {
				if !r.LockSubtitles || r.Windows[0].StartFrame != 0 || r.Windows[0].EndFrame > 60 {
					t.Fatal("review included padding")
				}
			}
			if tc.approve {
				assets, err := budget.replicaAssets(ctx, job, replicaShotsFromInput(job.Input))
				if err != nil {
					t.Fatal(err)
				}
				cost := int64(20)
				request := replicaRevision{MaxCredits: &cost}
				for _, a := range assets {
					if strings.HasPrefix(a.Step, "replica-image-") {
						request.ApprovedImages = append(request.ApprovedImages, a.Resource)
					}
				}
				good := request.ApprovedImages[1]
				request.ApprovedImages[1] = request.ApprovedImages[0]
				if _, err = budget.resume(ctx, "user-a", job.ID, nil, &request); !errors.Is(err, ErrConflict) {
					t.Fatal("wrong take accepted", err)
				}
				var count int64
				if db.Model(&HistoryRecord{}).Where("status=?", imageApproved).Count(&count).Error != nil || count != 0 {
					t.Fatal("partial approval persisted")
				}
				request.ApprovedImages[1] = good
				body, _ := json.Marshal(request)
				take, err := readReplicaRevision(strings.NewReader(string(body)))
				if err != nil {
					t.Fatal(err)
				}
				if _, err = budget.resume(ctx, "user-a", job.ID, nil, take); err != nil {
					t.Fatal(err)
				}
				media.failVideo = true
				run("failed")
				if len(provider.calls) != 8 || !strings.Contains(job.Error, "02 视频") || media.timelineCalls != 0 {
					t.Fatal("video screening lost", job.Error)
				}
				cost = 10
				media.failVideo = false
				if _, err = budget.resume(ctx, "user-a", job.ID, nil, &replicaRevision{MaxCredits: &cost}); err != nil {
					t.Fatal(err)
				}
				run("completed")
				if len(provider.calls) != 8 || media.timelineCalls != 1 {
					t.Fatal("unexpected re-bill")
				}
				return
			}
			step := "replica-video-02"
			cost := int64(20)
			if image {
				step = "replica-image-02"
				cost += 8
			}
			find := func() replicaAsset {
				t.Helper()
				assets, err := budget.replicaAssets(ctx, job, replicaShotsFromInput(job.Input))
				if err != nil {
					t.Fatal(err)
				}
				for _, a := range assets {
					if a.Step == step {
						return a
					}
				}
				t.Fatalf("missing versions %v", assets)
				return replicaAsset{}
			}
			asset := find()
			if asset.RedoTotal == nil || *asset.RedoTotal != cost {
				t.Fatalf("unexpected total %+v", asset)
			}
			action := replicaRevision{Step: step, Expected: asset.Resource, MaxCredits: &cost}
			cost--
			if _, err = budget.resume(ctx, "user-a", job.ID, nil, &action); !errors.Is(err, ErrConflict) {
				t.Fatalf("accepted stale price %v", err)
			}
			cost++
			action.Version = "another-job"
			if _, err = budget.resume(ctx, "user-a", job.ID, nil, &action); !errors.Is(err, ErrConflict) {
				t.Fatal(err)
			}
			action.Version = ""
			if _, err = budget.resume(ctx, "user-a", job.ID, nil, &action); err != nil {
				t.Fatal(err)
			}
			if _, err = budget.resume(ctx, "user-a", job.ID, nil, &action); !errors.Is(err, ErrConflict) {
				t.Fatal("double retry")
			}
			run("failed")
			newer := find()
			if len(provider.calls) != expected+1 || newer.Resource == asset.Resource || len(newer.Versions) != 1 || newer.Versions[0] != asset.Resource {
				t.Fatalf("stale or duplicate take %+v, calls=%d", newer, len(provider.calls))
			}
			action.Version = asset.Resource
			action.Expected = newer.Resource
			action.MaxCredits = newer.RestoreTotal
			media.failVideo, media.failImage = false, false
			if _, err = budget.resume(ctx, "user-a", job.ID, nil, &action); err != nil {
				t.Fatal(err)
			}
			run("completed")
			if planner.calls != 1 || media.timelineCalls != 1 || len(media.timelineClips) != 3 || media.timelineClips[0].ResourceID != "frozen" || !media.timelineClips[1].Replica || len(provider.calls) != 9 {
				t.Fatalf("calls=%d plans=%d merges=%d", len(provider.calls), planner.calls, media.timelineCalls)
			}
			if !image && media.timelineClips[1].ResourceID != asset.Resource {
				t.Fatal("incorrect version merged")
			}
			var account creativestudio.Account
			if err = db.Where("id=?", "user-a").Take(&account).Error; err != nil {
				t.Fatal(err)
			}
			want := int64(500 - 3*18 - 2*10 - 10 - 10)
			if image {
				want += 2
			}
			if account.Credits != want {
				t.Fatalf("balance %d want %d", account.Credits, want)
			}
		})
	}
}

func TestReplicaRestoreWhenReplacementFailed(t *testing.T) {
	ctx := context.Background()
	budget, q := newLongBudgetFixture(t, 500, 4)
	if err := q.db.AutoMigrate(&Step{}); err != nil {
		t.Fatal(err)
	}
	job := &Job{ID: "job-a", Owner: "user-a", Status: "failed", Kind: "ad-reference", Input: replicaQuoteExample}
	const name = "replica-video-01"
	rows := []Step{
		{JobID: job.ID, Owner: job.Owner, Name: name, Status: "failed"},
		{JobID: job.ID, Owner: job.Owner, Name: priorPrefix + name + "-04bf1925-5720-44cd-a105-fe39972ad3cb", ResourceID: "video-old", Status: "ready", ExternalID: "original-receipt"},
		{JobID: "job-b", Owner: job.Owner, Name: priorPrefix + name + "-other", ResourceID: "other", Status: "ready"},
	}
	if err := q.db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	shots := []ReplicaShot{{EditWindow: EditWindow{0, 120}, Kind: "video", Seconds: 4, Index: 1}}
	assets, err := budget.replicaAssets(ctx, job, shots)
	if err != nil || len(assets) != 1 || assets[0].Resource != "" || len(assets[0].Versions) != 1 || assets[0].Versions[0] != "video-old" {
		t.Fatalf("missing or foreign asset %+v %v", assets, err)
	}
	var p videoPlan
	if err := p.useReplicaTimeline(shots, 120); err != nil {
		t.Fatal(err)
	}
	if err := changeReplicaTake(q.db, job, p, &replicaRevision{Step: name, Version: "video-old"}); err != nil {
		t.Fatal(err)
	}
	var step Step
	if err := q.db.Where("job_id=? AND name=?", job.ID, name).Take(&step).Error; err != nil || step.Status != "ready" || step.ExternalID != "original-receipt" || step.ResourceID != "video-old" {
		t.Fatalf("original receipt not restored %+v %v", step, err)
	}
}
