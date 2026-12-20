package oneclick

import (
	"context"
	"encoding/json"
	"fmt"
	"infinite-canvas/backend/internal/creativestudio"
	"strings"
	"testing"
	"time"
)

type trialMedia struct{ *replicaTestMedia }

func (m trialMedia) SplitReplicaWindows(_ context.Context, _, _, _ string, seconds []int, _ [][]EditWindow) ([]string, error) {
	out := make([]string, len(seconds))
	for i := range out {
		out[i] = fmt.Sprintf("src-%d", i)
	}
	return out, nil
}
func (m trialMedia) ReplicaKeyframes(_ context.Context, _, _, _ string, frames, count int) ([]int, error) {
	return []int{0, frames / 2, frames - 1}[:count], nil
}
func (m trialMedia) ReplicaCaptionWindows(context.Context, string, string, int) ([]EditWindow, error) {
	return []EditWindow{{0, 10}}, nil
}
func (m trialMedia) PrepareReplicaInput(_ context.Context, _, _ string, take replicaTake, _ int) (string, error) {
	return take.source, nil
}

type conditionedTrial struct{ trialMedia }

func (m conditionedTrial) PrepareReplicaInput(_ context.Context, owner, job string, take replicaTake, frames int) (string, error) {
	if owner != "user-a" || job == "" || take.source != "clean-src-0" || frames != 57 || len(take.keys) != 2 {
		return "", ErrInvalid
	}
	return "conditioned", nil
}
func (m trialMedia) CleanReplicaCaptions(_ context.Context, _, _, id string, _ int) (string, bool, error) {
	if id == "src-1" {
		return id, true, nil // matte only, with no source captions
	}
	return "clean-" + id, false, nil
}
func (m trialMedia) RestoreReplicaCaptions(_ context.Context, _, _, _, id string, _ int) (string, error) {
	return "out-" + id, nil
}
func (m trialMedia) TrackReplicaProducts(_ context.Context, _ string, bases []string, _, brief string) (ReplicaTracking, error) {
	if strings.Contains(brief, "无关背景") {
		return ReplicaTracking{}, ErrInvalid
	}
	t := ReplicaTracking{Product: "新包装"}
	for k := range bases {
		t.Frames = append(t.Frames, ReplicaTrackFrame{Frame: k + 1, Pose: "持盒", Items: []ReplicaTrackItem{{ID: 1, Box: [4]int{23, 42, 420, 720}, Face: "正面", Anchor: "所提礼盒", Occlusion: "无"}}})
	}
	return t, nil
}
func (m trialMedia) ReviewReplicaDetail(_ context.Context, r ReplicaDetailRequest) (EditReviewResult, error) {
	if !strings.Contains(r.Prompt, "白色目标外壳") || strings.Contains(r.Prompt, "无关背景") {
		return EditReviewResult{}, ErrInvalid
	}
	if err := r.validate(); err != nil {
		return EditReviewResult{}, err
	}
	return EditReviewResult{Passed: true}, nil
}
func (m trialMedia) ReadReplicaCaptions(context.Context, string, []string) ([]string, error) {
	return []string{"旧字幕"}, nil
}
func (m trialMedia) ReviewReplicaVideo(ctx context.Context, r EditReviewRequest) (EditReviewResult, error) {
	return m.ReviewEdit(ctx, r)
}
func (m trialMedia) ReviewReplicaKeyframe(ctx context.Context, o, b, p, img, brief string) (EditReviewResult, error) {
	return m.ReviewReplicaImage(ctx, o, b, p, img, brief)
}

func TestReplicaTrialRun(t *testing.T) {
	ctx := context.Background()
	budget, q := newLongBudgetFixture(t, 500, 946.0/30)
	db := q.db
	for _, err := range []error{
		db.Create(&creativestudio.StagePrice{Stage: "image_edit", Amount: 5, Version: 1, UpdatedBy: "system"}).Error,
		db.Create(&creativestudio.StageModel{Stage: "image_edit", Model: "fixture-model", Endpoint: "https://provider.example", EncryptedKey: "fixture", Version: 1, Verified: true, UpdatedBy: "system"}).Error,
		db.Model(&creativestudio.StageModel{}).Where("stage in ?", []string{"video_generate", "video_edit"}).Updates(map[string]any{"model": creativestudio.ManagedVideoStandard}).Error,
		db.Model(&creativestudio.StagePrice{}).Where("stage in ?", []string{"video_generate", "video_edit"}).Update("amount", 20).Error,
		db.Model(&creativestudio.StagePrice{}).Where("stage=?", "local_compose").Update("amount", 0).Error,
		db.Model(&creativestudio.StagePrice{}).Where("stage=?", "general_text").Update("amount", 1).Error,
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	var in replicaInput
	if err := json.Unmarshal([]byte(replicaQuoteExample), &in); err != nil {
		t.Fatal(err)
	}
	in.ProductNote = "无关背景"
	in.Shots = replicaTimeline([]EditWindow{{0, 3}, {3, 221}, {221, 289}, {289, 437}, {500, 600}, {800, 889}, {889, 946}}, 946, nil)
	data, _ := json.Marshal(in)
	if err := db.Create(&Job{ID: "parent", Kind: "ad-reference", Owner: "user-a", Input: string(data), Mode: "replica", Status: "failed"}).Error; err != nil {
		t.Fatal(err)
	}
	ref := []trialSelection{{2, 3, "reference", "双盒", true}, {4, 2, "reference", "桌面", true}, {7, 2, "reference", "口播", true}}
	payload := func(parent string, shots []trialSelection) []byte {
		b, _ := json.Marshal(map[string]any{"referenceMode": "replica", "replicaTrial": map[string]any{"sourceJobId": parent, "shots": shots}})
		return b
	}
	for _, bad := range [][]trialSelection{{ref[0], ref[0]}, {{1, 2, "reference", "", true}}, {{4, 1, "reference", "", true}}, {{7, 2, "edit", "", true}}} {
		if _, err := budget.trialInput(ctx, "user-a", payload("parent", bad)); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	if _, err := budget.trialInput(ctx, "foreign", payload("parent", ref)); err == nil {
		t.Fatal("foreign")
	}
	for _, tc := range []struct {
		shots []trialSelection
		total int64
	}{{ref, 98}, {[]trialSelection{{7, 0, "edit", "口播", true}}, 31}} {
		quote, lines, err := budget.Quote(ctx, "user-a", "ad-reference", payload("parent", tc.shots))
		if err != nil {
			t.Fatal(err)
		}
		if quote.Total != tc.total {
			t.Fatalf("quote %d want %d", quote.Total, tc.total)
		}
		media := conditionedTrial{trialMedia{&replicaTestMedia{hitTimelineFake: &hitTimelineFake{longComposeFake: &longComposeFake{}}}}}
		provider := &testProvider{responses: map[string]string{"general_text": "白色目标外壳"}}
		e := &Executor{Queue: q, Budget: budget, Models: replicaTestModels{}, Assets: budget.assets, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider, Composer: media, EditReviewer: media}
		worker := &Worker{Executor: e}
		if err := worker.CheckQuote(ctx, "user-a", quote.ID); err != nil {
			t.Fatal("check", err)
		}
		job, err := budget.Confirm(ctx, "user-a", quote.ID)
		if err != nil {
			t.Fatal("confirm", err)
		}
		if _, err := budget.trialInput(ctx, "user-a", payload(job.ID, ref)); err == nil {
			t.Fatal("recursive")
		}
		claimed, err := q.ClaimQuoted(ctx, 30*time.Minute)
		if err != nil || claimed == nil {
			t.Fatal("claim", err)
		}
		if err := worker.checkJobQuote(ctx, claimed); err != nil {
			t.Fatal(err)
		}
		if err := e.RunClaimed(ctx, claimed); err != nil {
			j, _ := q.Get(ctx, "user-a", job.ID)
			t.Fatal("run", err, j.Error, j.Stage)
		}
		if len(media.timelineClips) != len(tc.shots) || len(provider.calls) != len(lines)-1 {
			t.Fatal("unexpected calls", len(media.timelineClips), len(provider.calls), len(lines))
		}
		events, err := q.History(ctx, job.Owner, job.ID)
		if err != nil {
			t.Fatal(err)
		}
		recorded := 0
		barsRestored := false
		conditioned := 0
		for _, ev := range events {
			if ev.Status == "replica_input" {
				conditioned++
			}
			if ev.Status == captionRestored && strings.Contains(ev.Message, "上下黑边") {
				barsRestored = true
			}
			if ev.Status == replicaEvidence {
				recorded++
				if !strings.Contains(ev.Message, "所提礼盒") || strings.Contains(ev.Message, "base-") {
					t.Fatal("unexpected track projection", ev.Message)
				}
			}
		}
		if barsRestored != (len(tc.shots) > 1) {
			t.Fatal("unexpected source matte history", barsRestored)
		}
		edits := 0
		for _, shot := range tc.shots {
			if shot.Mode == "edit" {
				edits++
			}
		}
		if conditioned != edits {
			t.Fatal("unexpected edit preprocessing count", conditioned)
		}
		if recorded != len(tc.shots) {
			t.Fatal("tracked shots", recorded)
		}
		for _, r := range provider.calls {
			if (r.Model.Stage == "image_edit" || strings.HasPrefix(r.Model.Stage, "video_")) && (!strings.Contains(r.Prompt, "禁止左右镜像") || !strings.Contains(r.Prompt, "原片决定使用状态")) {
				t.Fatal("missing orientation or use constraint for foreground item", r.Model.Stage)
			}
			if strings.HasPrefix(r.Model.Stage, "video_") && !strings.Contains(r.Prompt, "#1 所提礼盒") {
				t.Fatal("missing product tracking instructions")
			}
			if strings.Contains(r.Prompt, "无关背景") || strings.Contains(r.Prompt, "旧字幕") {
				t.Fatal("leak")
			}
			if r.Model.Stage == "video_generate" && !validReplicaRefs(r) {
				t.Fatal("video refs", r.References)
			}
			if r.Model.Stage == "video_edit" && (len(r.References) != 4 || !validReplicaRefs(r) ||
				r.SourceVideo != "conditioned" || r.References[0] != "conditioned" || media.reviews[0].SourceVideo != "src-0") {
				t.Fatal("edit refs")
			}
		}
		for i, clip := range media.timelineClips {
			if !strings.HasPrefix(clip.ResourceID, "out-") || clip.Windows[0] != (videoPlan{ReplicaShots: in.Shots}).generatedShot(tc.shots[i].Index-1).EditWindow || media.reviews[i].EditedVideo != clip.ResourceID {
				t.Fatal("incorrect timeline", clip)
			}
		}
	}
}

func TestReplicaEditInputSkipsRecoveryAndNonTrial(t *testing.T) {
	_, q := newLongBudgetFixture(t, 500, 4)
	if err := q.db.AutoMigrate(&Step{}); err != nil {
		t.Fatal(err)
	}
	e := Executor{Queue: q} // no preprocessor available on this recovery worker
	job := &Job{ID: "trial", Owner: "user-a"}
	name := "replica-video-01"
	shot := ReplicaShot{Index: 1, Kind: "video", Mode: "edit", EditWindow: EditWindow{49, 126}}
	take := replicaTake{source: "clean", keys: []replicaKey{{image: "first"}, {image: "second"}}}
	skipped := func() {
		t.Helper()
		if src, err := e.replicaEditInput(t.Context(), job, shot, name, take); err != nil || src != take.source {
			t.Fatalf("unexpected derivative %q, err %v", src, err)
		}
	}
	skipped()
	shot.SourceIndex = 2
	if _, err := e.replicaEditInput(t.Context(), job, shot, name, take); err == nil {
		t.Fatal("new edit ignored missing processor")
	}
	step := Step{JobID: job.ID, Owner: job.Owner, Name: name, Status: "submitted", ExternalID: "receipt"}
	if err := q.db.Create(&step).Error; err != nil {
		t.Fatal(err)
	}
	skipped()
}

func TestReplicaRejectSiblingKeyframeRestore(t *testing.T) {
	_, q := newLongBudgetFixture(t, 500, 4)
	if err := q.db.AutoMigrate(&Step{}); err != nil {
		t.Fatal(err)
	}
	job := &Job{ID: "job-a", Owner: "user-a", Mode: "replica"}
	name := replicaImageName(0, 0)
	rows := []Step{
		{JobID: job.ID, Owner: job.Owner, Name: name, ResourceID: "first", Status: "ready"},
		{JobID: job.ID, Owner: job.Owner, Name: priorPrefix + replicaImageName(0, 1) + "-04bf1925-5720-44cd-a105-fe39972ad3cb", ResourceID: "second", Status: "ready"},
	}
	if err := q.db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	var p videoPlan
	if err := p.useReplicaTimeline([]ReplicaShot{{EditWindow: EditWindow{0, 120}, Index: 1, Kind: "video", Seconds: 4, Mode: "reference", Keyframes: 2}}, 120); err != nil {
		t.Fatal(err)
	}
	if err := changeReplicaTake(q.db, job, p, &replicaRevision{Expected: "first", Version: "second", Step: name}); err != ErrConflict {
		t.Fatal("sibling accepted", err)
	}
}

type interruptedMerge struct {
	*replicaTestMedia
	cancel context.CancelFunc
}

func (m interruptedMerge) ComposeEditedTimeline(context.Context, string, string, string, int, []EditedTimelineClip) (string, error) {
	m.cancel()
	return "", context.Canceled
}

type retiredCopyModel struct{ replicaTestModels }

func (m retiredCopyModel) Resolve(ctx context.Context, stage string) (ResolvedModel, error) {
	if stage == "general_text" {
		return ResolvedModel{}, ErrInvalid
	}
	return m.replicaTestModels.Resolve(ctx, stage)
}
func TestReplicaRecoverLocalMergeAfterCopyModelRetired(t *testing.T) {
	ctx := context.Background()
	provider := &testProvider{responses: map[string]string{"general_text": "只换包装"}}
	w, j, _, media := replicaRecoveryFixture(t, provider)
	q := w.Executor.Queue
	interrupted, cancel := context.WithCancel(ctx)
	defer cancel()
	w.Executor.Composer = interruptedMerge{media, cancel}
	if err := w.RunOnce(interrupted); err != context.Canceled {
		t.Fatal(err)
	}
	n := len(provider.calls)
	if n == 0 {
		t.Fatal("missing generation")
	}
	if err := q.RetryKnownResults(ctx, j.Owner, j.ID); err != nil {
		t.Fatal(err)
	}
	w.Executor.Composer = media
	w.Executor.Models = retiredCopyModel{}
	if err := w.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	done, err := q.Get(ctx, j.Owner, j.ID)
	if err != nil || done.Status != "completed" || media.timelineCalls != 1 || len(provider.calls) != n {
		t.Fatal(err, done.Status, done.Error, len(provider.calls))
	}
}

type rejectingDetail struct{ trialMedia }

func (rejectingDetail) ReviewReplicaDetail(context.Context, ReplicaDetailRequest) (EditReviewResult, error) {
	return EditReviewResult{Issues: []string{"远端商品残留旧字"}}, nil
}
func TestDetailVetoDespiteSceneApproval(t *testing.T) {
	e := Executor{EditReviewer: rejectingDetail{}}
	v, err := e.checkTrackedCandidate(context.Background(), ReplicaDetailRequest{}, func() (EditReviewResult, error) {
		return EditReviewResult{Passed: true}, nil
	})
	if err != nil || v.Passed || len(v.Issues) != 1 || !strings.Contains(v.Issues[0], "远端商品残留旧字") {
		t.Fatal(v, err)
	}
}

func TestMotionPoseStaysOnItsOwnKeyframe(t *testing.T) {
	track := ReplicaTracking{Frames: []ReplicaTrackFrame{{Frame: 1, Pose: "手托盒侧身"}, {Frame: 2, Pose: "正面靠近镜头"}}}
	indices := []int{10, 68}
	both := trackedPrompt("视频", track, indices, -1)
	if !strings.Contains(both, "0.333秒，手托盒侧身") || !strings.Contains(both, "2.267秒，正面靠近镜头") {
		t.Fatal(both)
	}
	still := trackedPrompt("定帧", track, indices, 0)
	if strings.Contains(still, "正面靠近镜头") || !strings.Contains(still, "手托盒侧身") {
		t.Fatal(still)
	}
}
