package oneclick

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
)

type targetTestMedia struct {
	trialMedia
	observations []int
}

func (m *targetTestMedia) ReplicaRiskFrames(_ context.Context, _, _, _ string, frames, limit int) ([]int, error) {
	return []int{0, 3, 20, 50, 80, frames - 1}[:limit], nil
}
func (m *targetTestMedia) ReplicaPartCrop(_ context.Context, _, _, _ string, part ReplicaPart) (string, error) {
	if part.Name != "织带" {
		return "", ErrInvalid
	}
	return "detail", nil
}
func (m *targetTestMedia) TrackReplicaProducts(ctx context.Context, o string, b []string, p, n string) (ReplicaTracking, error) {
	t, err := m.trialMedia.TrackReplicaProducts(ctx, o, b, p, n)
	if err != nil || len(b) != 6 {
		return ReplicaTracking{}, ErrInvalid
	}
	t.Parts = []ReplicaPart{
		{ID: 1, Name: "底座", Color: "未知", Material: "未知", Print: "未知", Seen: []int{1, 2}},
		{ID: 1, Name: "织带", Color: "白色", Material: "织物", Print: "竖排品牌字", Box: []int{130, 200, 190, 500}, Seen: []int{4}},
	}
	return t, nil
}
func (m *targetTestMedia) ReviewReplicaDetail(ctx context.Context, r ReplicaDetailRequest) (EditReviewResult, error) {
	if len(r.Parts) != 2 || !strings.Contains(r.Prompt, "织带") || r.Video && len(r.Tracks) != 6 {
		return EditReviewResult{}, ErrInvalid
	}
	if !r.Video {
		m.observations = append(m.observations, r.Tracks[0].Frame)
	}
	return m.trialMedia.ReviewReplicaDetail(ctx, r)
}
func TestReplicaEditTargetsBoundToSelectedObservation(t *testing.T) {
	ctx := context.Background()
	s, offer := trialOfferFixture(t)
	q := s.queue
	if err := q.db.Model(&creativestudio.StageModel{}).Where("stage = ?", "image_edit").Update("model", "fixture-model").Error; err != nil {
		t.Fatal(err)
	}
	input := quoteTrialRequest(t, map[string]any{"sourceQuoteId": offer.ID}, trialSelection{Index: 2, Mode: "edit"})
	quote, _, err := s.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil {
		t.Fatal(err)
	}
	m := &targetTestMedia{trialMedia: trialMedia{&replicaTestMedia{hitTimelineFake: &hitTimelineFake{longComposeFake: &longComposeFake{}}}}}
	provider := &testProvider{responses: map[string]string{"general_text": "白色目标外壳"}}
	e := &Executor{Queue: q, Budget: s, Models: replicaTestModels{}, Assets: s.assets, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider, Composer: m, EditReviewer: m}
	job, err := s.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimQuoted(ctx, 30*time.Minute)
	if err != nil || claimed == nil {
		t.Fatal("claim", err)
	}
	if err = e.RunClaimed(ctx, claimed); err != nil {
		j, _ := q.Get(ctx, "user-a", job.ID)
		t.Fatal(err, j.Error, j.Stage, m.observations)
	}
	if !slices.Equal(m.observations, []int{1, 4}) || len(provider.calls) != 4 {
		t.Fatal(m.observations, len(provider.calls))
	}
	calls := provider.calls
	for _, r := range calls {
		if !strings.Contains(r.Prompt, "竖排品牌字") {
			t.Fatal("missing part rules", r.Step)
		}
	}
	if len(calls[1].References) != 2 || len(calls[2].References) != 3 || calls[2].References[2] != "detail" || !strings.Contains(calls[2].Prompt, "1.667秒") || len(calls[3].References) != 4 || !strings.Contains(calls[3].Prompt, "图片3对应1.667秒") {
		t.Fatal("wrong selected images", calls[2].References, calls[3].References)
	}
	var row HistoryRecord
	var rec replicaTrackRecord
	if q.db.Where("job_id=? AND status=?", job.ID, replicaEvidence).First(&row).Error != nil || json.Unmarshal([]byte(row.Message), &rec) != nil || !slices.Equal(rec.Targets, []int{0, 3}) {
		t.Fatal("not saved")
	}
}

func TestReplicaTargetsPreferInteractionAndReplayOriginalTargets(t *testing.T) {
	var tr ReplicaTracking
	for i, y := range []int{720, 730, 440, 360, 560, 680} {
		item := ReplicaTrackItem{ID: 1, Box: [4]int{340, y, 500, y + 100}}
		if i == 5 {
			item.Reappeared = true
		}
		tr.Frames = append(tr.Frames, ReplicaTrackFrame{Frame: i + 1, Items: []ReplicaTrackItem{item}})
	}
	indices := []int{0, 16, 35, 56, 70, 90}
	if got := tr.targetPositions(indices, 2); !slices.Equal(got, []int{0, 3}) {
		t.Fatalf("missed interaction %v", got)
	}
	tr.frozenTargets = []int{0, 5}
	if got := tr.targetPositions(indices, 2); !slices.Equal(got, tr.frozenTargets) {
		t.Fatal("reselected a paid pose", got)
	}
	for _, bad := range [][]int{{0, 0}, {1, 0}, {0, 6}, {-1, 2}, {0}} {
		tr.frozenTargets = bad
		if tr.targetPositions(indices, 2) != nil {
			t.Fatal("invalid pose", bad)
		}
	}
}
