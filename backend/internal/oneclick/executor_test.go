package oneclick

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"infinite-canvas/backend/internal/creativestudio"
	"strings"
	"sync"
	"testing"
	"time"
)

type testModels struct{}

func (testModels) Resolve(_ context.Context, stage string) (ResolvedModel, error) {
	return ResolvedModel{Stage: stage, Model: "test-model", Version: 1, Secret: "never-persist-this"}, nil
}

type testAssets struct{}

func (testAssets) VerifyOwned(_ context.Context, owner string, ids []string) error {
	for _, id := range ids {
		if owner != "user-a" || strings.HasPrefix(id, "foreign") {
			return errors.New("not owned")
		}
	}
	return nil
}

type testCredits struct {
	mu                            sync.Mutex
	reserved, committed, refunded int
}

func (c *testCredits) ReserveGeneration(_ context.Context, _, _ string, _ int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reserved++
	return nil
}
func (c *testCredits) FinishGeneration(_ context.Context, _, _ string, ok bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ok {
		c.committed++
	} else {
		c.refunded++
	}
	return nil
}

type testPrices struct{}

func (testPrices) Price(context.Context, string) (int64, error) { return 10, nil }

type testProvider struct {
	mu        sync.Mutex
	calls     []StageRequest
	fail      error
	awaitFail error
	failStep  string
	awaitText string
	responses map[string]string
}

func (*testProvider) Supports(string) bool { return true }

func (p *testProvider) Submit(_ context.Context, r StageRequest) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, r)
	if p.fail != nil && (p.failStep == "" || p.failStep == r.Step) {
		return "", p.fail
	}
	return "remote-" + r.Step, nil
}
func (p *testProvider) Await(_ context.Context, r StageRequest, _ string) (string, error) {
	if p.awaitFail != nil {
		return "", p.awaitFail
	}
	if p.awaitText != "" {
		return p.awaitText, nil
	}
	if v, ok := p.responses[r.Model.Stage]; ok {
		return v, nil
	}
	switch r.Model.Stage {
	case "drama_draft", "drama_rewrite":
		return dramaFixture("具体动作"), nil
	case "drama_review":
		return `{"issues":[]}`, nil
	case "skit_draft", "skit_review":
		return `{"idea":"创意","productImagePrompt":"product","videoPrompt":"two characters","caption":"字幕"}`, nil
	}
	return "resource-" + r.Step, nil
}

func dramaFixture(action string) string {
	segment := map[string]any{"i": 1, "durationSec": 6, "cast": []string{"hero"}, "product": false, "scene": "室内", "action": action, "dialogue": ""}
	b, _ := json.Marshal(map[string]any{"title": "短剧", "logline": "梗概", "sellingPoints": []string{}, "characters": []any{map[string]any{"key": "hero", "name": "主角", "persona": "人物", "appearance": "A person with a distinctive outfit"}}, "setting": "室内", "sceneImagePrompt": "a room", "productImagePrompt": "", "segments": []any{segment, segment, segment, segment}, "climax": "结局"})
	return string(b)
}
func setupExecutor(t *testing.T, kind string, input string) (*Executor, *Job, *testProvider, *testCredits) {
	t.Helper()
	q := fixture(t)
	ctx := context.Background()
	_, err := q.Enqueue(ctx, "user-a", kind, "work-1", json.RawMessage(input))
	if err != nil {
		t.Fatal(err)
	}
	job, err := q.Claim(ctx, time.Minute)
	if err != nil || job == nil {
		t.Fatal("claim failed")
	}
	p := &testProvider{}
	c := &testCredits{}
	return &Executor{Queue: q, Models: testModels{}, Assets: testAssets{}, Credits: c, Prices: testPrices{}, Provider: p}, job, p, c
}
func TestSkitExecutorRunsRealStepsWithOwnedResults(t *testing.T) {
	ctx := context.Background()
	e, job, p, c := setupExecutor(t, "ad-skit", `{"plan":{"idea":"x","productImagePrompt":"product","videoPrompt":"video"},"productRefs":[]}`)
	if err := e.RunClaimed(ctx, job); err != nil {
		t.Fatal(err)
	}
	if len(p.calls) != 2 || p.calls[0].Step != "product-image" || p.calls[1].Step != "video" || p.calls[1].References[0] != "resource-product-image" || c.reserved != 2 || c.committed != 2 {
		t.Fatal("incorrect workflow")
	}
	saved, err := e.Queue.Get(ctx, "user-a", job.ID)
	if err != nil || saved.Status != "completed" || strings.Contains(saved.Output, "never-persist-this") {
		t.Fatal("invalid completion")
	}
	var steps []Step
	if err = e.Queue.db.Find(&steps).Error; err != nil || len(steps) != 2 {
		t.Fatal("checkpoints missing")
	}
}
func TestMarketingRejectsForeignAssetBeforeCharge(t *testing.T) {
	e, job, p, c := setupExecutor(t, "marketing-studio", `{"productRefs":["foreign-image"],"videoPrompt":"x"}`)
	if err := e.RunClaimed(context.Background(), job); !errors.Is(err, ErrInvalid) {
		t.Fatal("foreign asset accepted")
	}
	if c.reserved != 0 || len(p.calls) != 0 {
		t.Fatal("unauthorized work started")
	}
}
func TestDefiniteFailureRefundsAndUncertainDoesNotRetry(t *testing.T) {
	for _, tc := range []struct {
		fail   error
		status string
		refund int
	}{{ErrDefiniteFailure, "failed", 1}, {errors.New("network outcome unknown"), "needs_attention", 0}} {
		e, job, p, c := setupExecutor(t, "ad-skit", `{"plan":{"productImagePrompt":"product","videoPrompt":"video"}}`)
		p.fail = tc.fail
		_ = e.RunClaimed(context.Background(), job)
		saved, err := e.Queue.Get(context.Background(), "user-a", job.ID)
		if err != nil || saved.Status != tc.status || c.refunded != tc.refund {
			t.Fatalf("unexpected result %s: %v", tc.status, err)
		}
		next, err := e.Queue.Claim(context.Background(), time.Minute)
		if err != nil || next != nil {
			t.Fatal("failed work resubmitted")
		}
	}
}

func TestSubmittedStageResumesPollingWithoutResubmitting(t *testing.T) {
	e, job, p, _ := setupExecutor(t, "ad-skit", `{"plan":{"productImagePrompt":"product","videoPrompt":"video"}}`)
	if err := e.Queue.db.AutoMigrate(&Step{}); err != nil {
		t.Fatal(err)
	}
	if err := e.Queue.db.Create(&Step{JobID: job.ID, Owner: job.Owner, Name: "product-image", Status: "submitted", Model: "test-model", ModelVersion: 1, ExternalID: "remote-product-image"}).Error; err != nil {
		t.Fatal(err)
	}
	id, err := e.stage(context.Background(), job, "product-image", "image_generate", "product", nil, 0, "", "")
	if err != nil || id != "resource-product-image" || len(p.calls) != 0 {
		t.Fatalf("stage resubmitted: %v", err)
	}
}

func TestForgedOwnerCannotRunClaimedJob(t *testing.T) {
	e, job, p, c := setupExecutor(t, "ad-skit", `{"plan":{"productImagePrompt":"product","videoPrompt":"video"}}`)
	job.Owner = "user-b"
	if err := e.RunClaimed(context.Background(), job); !errors.Is(err, ErrConflict) {
		t.Fatal("forged job owner accepted")
	}
	if c.reserved != 0 || len(p.calls) != 0 {
		t.Fatal("forged job incurred work")
	}
}

func TestReferenceEditVoiceScriptAndLipSync(t *testing.T) {
	ctx := context.Background()
	e, job, p, c := setupExecutor(t, "ad-reference", `{"referenceVideo":"reference-video","productRefs":["product-one"],"avatarRef":"avatar-one","newVoice":true,"productNote":"广告"}`)
	if err := e.RunClaimed(ctx, job); err != nil {
		t.Fatal(err)
	}
	expected := []string{"reference-edit", "reference-script", "reference-voice", "reference-lipsync"}
	if len(p.calls) != len(expected) {
		t.Fatalf("stages %d", len(p.calls))
	}
	for i, name := range expected {
		if p.calls[i].Step != name {
			t.Fatalf("unexpected stage %d", i)
		}
	}
	if c.reserved != 4 || c.committed != 4 || c.refunded != 0 {
		t.Fatal("wrong credit settlement")
	}
}
func TestReferenceUncertainEditDoesNotTriggerFallback(t *testing.T) {
	e, job, p, c := setupExecutor(t, "ad-reference", `{"referenceVideo":"reference-video","avatarRef":"avatar-one","productNote":"替换人物"}`)
	p.fail = errors.New("network outcome unknown")
	if err := e.RunClaimed(context.Background(), job); !errors.Is(err, ErrSubmissionUncertain) {
		t.Fatal("uncertain error not preserved")
	}
	if len(p.calls) != 1 || c.refunded != 0 {
		t.Fatal("unsafe fallback or refund")
	}
}

func TestDramaScriptRunsDraftReviewRewrite(t *testing.T) {
	e, job, p, c := setupExecutor(t, "drama-studio", `{"mode":"script","text":"产品介绍"}`)
	if err := e.RunClaimed(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	want := []string{"drama_draft", "drama_review", "drama_rewrite"}
	if len(p.calls) != len(want) {
		t.Fatal("wrong stage count")
	}
	for i, s := range want {
		if p.calls[i].Model.Stage != s {
			t.Fatal("wrong model stage")
		}
	}
	if c.committed != 3 {
		t.Fatal("not committed")
	}
}

type testComposer struct{ calls int }

func (c *testComposer) Compose(_ context.Context, owner, id string, shots []string, ratio string) (string, error) {
	if owner != "user-a" || len(shots) != 2 {
		return "", errors.New("bad composition")
	}
	c.calls++
	return "composed-video", nil
}
func TestDramaGeneratesCharactersSceneShotsAndComposes(t *testing.T) {
	input := `{"script":{"title":"剧情","setting":"室内","characters":[{"key":"hero","name":"主角"}],"segments":[{"scene":"室内","action":"拿产品","cast":["hero"],"product":true},{"scene":"室内","action":"讲解","cast":["hero"]}]},"productRefs":["product-one"],"ratio":"9:16"}`
	e, job, p, c := setupExecutor(t, "drama-studio", input)
	compositor := &testComposer{}
	e.Composer = compositor
	if err := e.RunClaimed(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if len(p.calls) != 4 {
		t.Fatal("wrong drama stages")
	}
	if p.calls[0].Step != "character-hero" || p.calls[1].Step != "scene" {
		t.Fatal("assets must precede shots")
	}
	byStep := map[string]StageRequest{}
	for _, call := range p.calls {
		byStep[call.Step] = call
	}
	if len(byStep) != 4 || len(byStep["shot-0"].References) != 3 || byStep["shot-0"].References[0] != "product-one" || compositor.calls != 1 || c.committed != 5 {
		t.Fatal("bad drama references or composition")
	}
	saved, err := e.Queue.Get(context.Background(), "user-a", job.ID)
	if err != nil || saved.Status != "completed" || !strings.Contains(saved.Output, "composed-video") {
		t.Fatal("missing final output")
	}
}
func TestDramaRejectsForeignExistingMedia(t *testing.T) {
	input := `{"script":{"characters":[{"key":"hero","name":"主角"}],"segments":[{"scene":"室内","cast":["hero"]}]},"existing":{"characters":{"hero":"foreign-image"}}}`
	e, job, p, c := setupExecutor(t, "drama-studio", input)
	e.Composer = &testComposer{}
	if err := e.RunClaimed(context.Background(), job); !errors.Is(err, ErrInvalid) {
		t.Fatal("foreign media accepted")
	}
	if c.reserved != 0 || len(p.calls) != 0 {
		t.Fatal("unsafe request started")
	}
}

func TestStageLedgerChargesOnlyCompletedSteps(t *testing.T) {
	e, job, p, _ := setupExecutor(t, "ad-skit", `{"plan":{"productImagePrompt":"product","videoPrompt":"video"}}`)
	store := creativestudio.NewStore(e.Queue.db)
	if err := store.Migrate(); err != nil {
		t.Fatal(err)
	}
	if err := e.Queue.db.Create(&creativestudio.Account{ID: "user-a", Username: "fixture", PasswordHash: "unused", Role: "user", Credits: 100}).Error; err != nil {
		t.Fatal(err)
	}
	e.Credits = store
	p.fail = ErrDefiniteFailure
	p.failStep = "video"
	if err := e.RunClaimed(context.Background(), job); !errors.Is(err, ErrDefiniteFailure) {
		t.Fatalf("unexpected error: %v", err)
	}
	var account creativestudio.Account
	if err := e.Queue.db.First(&account, "id = ?", "user-a").Error; err != nil || account.Credits != 90 {
		t.Fatalf("wrong balance %d: %v", account.Credits, err)
	}
	var reservations []creativestudio.GenerationReservation
	if err := e.Queue.db.Find(&reservations).Error; err != nil || len(reservations) != 2 {
		t.Fatal("missing per-step reservations")
	}
	counts := map[string]int{}
	for _, r := range reservations {
		counts[r.Status]++
	}
	if counts["committed"] != 1 || counts["refunded"] != 1 {
		t.Fatal("wrong stage settlement")
	}
}

func TestReferenceDefiniteFailureDoesNotFallbackAndRefunds(t *testing.T) {
	e, job, p, _ := setupExecutor(t, "ad-reference", `{"referenceVideo":"reference-video","productRefs":["product-one"],"avatarRef":"avatar-one","newVoice":true,"productNote":"广告"}`)
	store := creativestudio.NewStore(e.Queue.db)
	if err := store.Migrate(); err != nil {
		t.Fatal(err)
	}
	if err := e.Queue.db.Create(&creativestudio.Account{ID: "user-a", Username: "fixture", PasswordHash: "unused", Role: "user", Credits: 100}).Error; err != nil {
		t.Fatal(err)
	}
	e.Credits = store
	p.fail = ErrDefiniteFailure
	p.failStep = "reference-edit"
	if err := e.RunClaimed(context.Background(), job); !errors.Is(err, ErrDefiniteFailure) {
		t.Fatalf("expected definite failure, got %v", err)
	}
	var account creativestudio.Account
	if err := e.Queue.db.First(&account, "id = ?", "user-a").Error; err != nil || account.Credits != 100 {
		t.Fatalf("wrong balance %d: %v", account.Credits, err)
	}
	var reservations []creativestudio.GenerationReservation
	if err := e.Queue.db.Find(&reservations).Error; err != nil || len(reservations) != 1 || len(p.calls) != 1 {
		t.Fatal("missing per-attempt entries")
	}
	counts := map[string]int{}
	for _, r := range reservations {
		counts[r.Status]++
	}
	if counts["committed"] != 0 || counts["refunded"] != 1 {
		t.Fatal("wrong failed edit settlement")
	}
}
func TestResumingSubmittedStageDoesNotReserveOrSubmitAgain(t *testing.T) {
	e, job, p, _ := setupExecutor(t, "ad-skit", `{"plan":{"productImagePrompt":"product","videoPrompt":"video"}}`)
	store := creativestudio.NewStore(e.Queue.db)
	if err := store.Migrate(); err != nil {
		t.Fatal(err)
	}
	if err := e.Queue.db.Create(&creativestudio.Account{ID: "user-a", Username: "fixture", PasswordHash: "unused", Role: "user", Credits: 100}).Error; err != nil {
		t.Fatal(err)
	}
	e.Credits = store
	if err := e.Queue.db.AutoMigrate(&Step{}); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(job.ID + ":product-image"))
	reservation := hex.EncodeToString(sum[:])
	if err := store.ReserveGeneration(context.Background(), job.Owner, reservation, 10); err != nil {
		t.Fatal(err)
	}
	if err := e.Queue.db.Create(&Step{JobID: job.ID, Owner: job.Owner, Name: "product-image", Status: "submitted", Model: "test-model", ModelVersion: 1, ExternalID: "remote-product-image", Amount: 10, ReservationID: reservation}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := e.stage(context.Background(), job, "product-image", "image_generate", "product", nil, 0, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.stage(context.Background(), job, "product-image", "image_generate", "product", nil, 0, "", ""); err != nil {
		t.Fatal(err)
	}
	var account creativestudio.Account
	if err := e.Queue.db.First(&account, "id = ?", "user-a").Error; err != nil || account.Credits != 90 || len(p.calls) != 0 {
		t.Fatal("resumed stage double billed or resubmitted")
	}
}

func TestLongDramaScriptIsPreserved(t *testing.T) {
	e, job, p, _ := setupExecutor(t, "drama-studio", `{"mode":"script","text":"产品介绍"}`)
	long := strings.Repeat("剧情", 3000)
	script := dramaFixture(long)
	p.responses = map[string]string{"drama_draft": script, "drama_rewrite": script, "drama_review": `{"issues":[]}`}
	if err := e.RunClaimed(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	var step Step
	if err := e.Queue.db.Where("job_id = ? AND name = ?", job.ID, "script-rewrite").Take(&step).Error; err != nil || step.TextOutput != script {
		t.Fatal("long script lost")
	}
}

type uncertainReserve struct{ store *creativestudio.Store }

func (c uncertainReserve) ReserveGeneration(ctx context.Context, owner, id string, amount int64) error {
	if err := c.store.ReserveGeneration(ctx, owner, id, amount); err != nil {
		return err
	}
	return errors.New("response lost")
}
func (c uncertainReserve) FinishGeneration(ctx context.Context, owner, id string, success bool) error {
	return c.store.FinishGeneration(ctx, owner, id, success)
}
func TestLostReservationResponseRetainsReconciliationRecord(t *testing.T) {
	e, job, p, _ := setupExecutor(t, "ad-skit", `{"plan":{"productImagePrompt":"product","videoPrompt":"video"}}`)
	store := creativestudio.NewStore(e.Queue.db)
	if err := store.Migrate(); err != nil {
		t.Fatal(err)
	}
	if err := e.Queue.db.Create(&creativestudio.Account{ID: "user-a", Username: "fixture", PasswordHash: "unused", Role: "user", Credits: 100}).Error; err != nil {
		t.Fatal(err)
	}
	e.Credits = uncertainReserve{store: store}
	if err := e.RunClaimed(context.Background(), job); !errors.Is(err, ErrSubmissionUncertain) {
		t.Fatal("uncertain reservation was not preserved")
	}
	var step Step
	if err := e.Queue.db.Where("job_id = ? AND name = ?", job.ID, "product-image").Take(&step).Error; err != nil || step.ReservationID == "" || step.Amount != 10 {
		t.Fatal("reservation reconciliation record missing")
	}
	var reservation creativestudio.GenerationReservation
	if err := e.Queue.db.Where("id = ?", step.ReservationID).Take(&reservation).Error; err != nil || reservation.Status != "reserved" || len(p.calls) != 0 {
		t.Fatal("unsafe submission after uncertain reserve")
	}
}

func TestScriptOutputIsStructuredAndUsableByDrama(t *testing.T) {
	e, job, p, _ := setupExecutor(t, "drama-studio", `{"mode":"script","text":"场景里的故事","segments":4,"style":"喜剧"}`)
	if err := e.RunClaimed(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	saved, err := e.Queue.Get(context.Background(), "user-a", job.ID)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Script DramaScript `json:"script"`
	}
	if json.Unmarshal([]byte(saved.Output), &result) != nil || !validDrama(result.Script, "all", "") {
		t.Fatal("script incompatible with drama executor")
	}
	if len(p.calls) != 3 || !strings.Contains(p.calls[0].SystemPrompt, "人物各有具体目标") || !strings.Contains(p.calls[1].SystemPrompt, "issues") || !strings.Contains(p.calls[2].Prompt, "critique") {
		t.Fatal("missing story guidance or review chain")
	}
	for _, call := range p.calls {
		if !strings.Contains(call.Prompt, `"style":"喜剧"`) || !strings.Contains(call.Prompt, `"targetSegments":4`) {
			t.Fatal("style or segment target missing from script stage")
		}
	}
	if !strings.Contains(p.calls[0].SystemPrompt, "segments 数组必须恰好有 4 个分镜") || !strings.Contains(p.calls[2].SystemPrompt, "segments 数组必须恰好有 4 个分镜") {
		t.Fatal("draft and rewrite must receive the exact structured count")
	}
}
func TestInvalidScriptOutputFailsBeforeFurtherModelCalls(t *testing.T) {
	e, job, p, c := setupExecutor(t, "drama-studio", `{"mode":"script","text":"主题"}`)
	p.responses = map[string]string{"drama_draft": `{"title":"incomplete"}`}
	if err := e.RunClaimed(context.Background(), job); !errors.Is(err, ErrInvalidScriptOutput) {
		t.Fatal("invalid script accepted")
	}
	saved, err := e.Queue.Get(context.Background(), "user-a", job.ID)
	if err != nil || saved.Status != "failed" || len(p.calls) != 1 || c.committed != 1 || c.refunded != 0 {
		t.Fatal("invalid output not handled safely")
	}
}
func TestSkitOutputHasConsumerFields(t *testing.T) {
	e, job, p, _ := setupExecutor(t, "ad-skit", `{"mode":"script","text":"产品介绍"}`)
	if err := e.RunClaimed(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	saved, err := e.Queue.Get(context.Background(), "user-a", job.ID)
	if err != nil {
		t.Fatal(err)
	}
	var response struct {
		Script struct {
			Idea               string `json:"idea"`
			ProductImagePrompt string `json:"productImagePrompt"`
			VideoPrompt        string `json:"videoPrompt"`
			Caption            string `json:"caption"`
		} `json:"script"`
	}
	if json.Unmarshal([]byte(saved.Output), &response) != nil || response.Script.VideoPrompt == "" || len(p.calls) != 2 || !strings.Contains(p.calls[0].SystemPrompt, "15秒") {
		t.Fatal("invalid skit protocol")
	}
}
