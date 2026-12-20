package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/protocol"
	"path/filepath"
	"testing"
	"time"
)

func budgetFixtureAt(t *testing.T, credits int64, path string) (*BudgetService, *Queue) {
	t.Helper()
	q := fixtureAt(t, path)
	store := creativestudio.NewStore(q.db)
	if err := store.Migrate(); err != nil {
		t.Fatal(err)
	}
	if err := q.db.Create(&creativestudio.Account{ID: "user-a", Username: "test-user", PasswordHash: "fixture", Role: "user", Credits: credits}).Error; err != nil {
		t.Fatal(err)
	}
	for _, stage := range []string{"image_generate", "image_edit", "video_generate", "drama_draft", "drama_review", "drama_rewrite", "skit_draft", "skit_review", "video_edit", "motion_transfer", "general_text", "voice_generate", "lip_sync", "local_compose"} {
		if err := q.db.Create(&creativestudio.StagePrice{Stage: stage, Amount: 10, Version: 1, UpdatedBy: "system"}).Error; err != nil {
			t.Fatal(err)
		}
		if stage != "local_compose" {
			model := &creativestudio.StageModel{Stage: stage, Model: "fixture-model", Endpoint: "https://provider.example", EncryptedKey: "fixture-encrypted", Version: 1, Verified: true, UpdatedBy: "system"}
			if stage == "video_edit" {
				model.VideoProtocol = protocol.Sub2APIVideoProtocol
			}
			if err := q.db.Create(model).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	svc, err := newBudgetService(q, testAssets{})
	if err != nil {
		t.Fatal(err)
	}
	return svc, q
}

func budgetFixture(t *testing.T, credits int64) (*BudgetService, *Queue) {
	t.Helper()
	return budgetFixtureAt(t, credits, filepath.Join(t.TempDir(), "jobs.sqlite"))
}
func balance(t *testing.T, q *Queue) int64 {
	t.Helper()
	var a creativestudio.Account
	if err := q.db.Where("id = ?", "user-a").Take(&a).Error; err != nil {
		t.Fatal(err)
	}
	return a.Credits
}
func TestBudgetQuoteFreezesPricesAndAtomicallySettles(t *testing.T) {
	s, q := budgetFixture(t, 100)
	ctx := context.Background()
	quote, lines, err := s.quote(ctx, "user-a", "ad-skit", json.RawMessage(`{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`))
	if err != nil || quote.Total != 20 || len(lines) != 2 || lines[0].PriceVersion != 1 || lines[0].ModelVersion != 1 {
		t.Fatalf("quote %#v %#v %v", quote, lines, err)
	}
	if err = q.db.Model(&creativestudio.StagePrice{}).Where("stage = ?", "video_generate").Updates(map[string]any{"amount": 90, "version": 2}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = s.confirm(ctx, "foreign", quote.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("cross owner confirmation")
	}
	job, err := s.confirm(ctx, "user-a", quote.ID)
	if err != nil || balance(t, q) != 80 {
		t.Fatalf("confirmation %v", err)
	}
	again, err := s.confirm(ctx, "user-a", quote.ID)
	if err != nil || again.ID != job.ID || balance(t, q) != 80 {
		t.Fatal("confirmation charged twice")
	}
	if err = s.line(ctx, "user-a", quote.ID, "product-image", "pending", "inflight"); err != nil {
		t.Fatal(err)
	}
	if err = q.db.Model(&Job{}).Where("id = ?", job.ID).Update("status", "failed").Error; err != nil {
		t.Fatal(err)
	}
	if err = s.release(ctx, "user-a", quote.ID); !errors.Is(err, ErrSubmissionUncertain) || balance(t, q) != 80 {
		t.Fatal("uncertain work refunded")
	}
	if err = s.line(ctx, "user-a", quote.ID, "product-image", "inflight", "committed"); err != nil {
		t.Fatal(err)
	}
	if err = s.release(ctx, "user-a", quote.ID); err != nil || balance(t, q) != 90 {
		t.Fatalf("release %v", err)
	}
	if err = s.release(ctx, "user-a", quote.ID); err != nil || balance(t, q) != 90 {
		t.Fatal("double refund")
	}
	var count int64
	if err = q.db.Model(&creativestudio.Ledger{}).Where("account_id = ?", "user-a").Count(&count).Error; err != nil || count != 2 {
		t.Fatal("incorrect budget ledger")
	}
}
func TestBudgetRejectsInsufficientExpiredAndChangedModel(t *testing.T) {
	s, q := budgetFixture(t, 10)
	ctx := context.Background()
	input := json.RawMessage(`{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`)
	quote, _, err := s.quote(ctx, "user-a", "ad-skit", input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.confirm(ctx, "user-a", quote.ID); !errors.Is(err, creativestudio.ErrInsufficientCredits) {
		t.Fatalf("insufficient %v", err)
	}
	var jobs int64
	q.db.Model(&Job{}).Count(&jobs)
	if jobs != 0 || balance(t, q) != 10 {
		t.Fatal("insufficient balance changed data")
	}
	if err = q.db.Model(&creativestudio.Account{}).Where("id = ?", "user-a").Update("credits", 100).Error; err != nil {
		t.Fatal(err)
	}
	if err = q.db.Model(&creativestudio.StageModel{}).Where("stage = ?", "video_generate").Updates(map[string]any{"version": 2, "verified": true}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = s.confirm(ctx, "user-a", quote.ID); !errors.Is(err, ErrConflict) || balance(t, q) != 100 {
		t.Fatal("changed model accepted")
	}
	quote, _, err = s.quote(ctx, "user-a", "ad-skit", input)
	if err != nil {
		t.Fatal(err)
	}
	q.now = func() time.Time { return quote.ExpiresAt.Add(time.Second) }
	if _, err = s.confirm(ctx, "user-a", quote.ID); !errors.Is(err, ErrConflict) || balance(t, q) != 100 {
		t.Fatal("expired quote accepted")
	}
}
func TestBudgetPlanIncludesReferenceEditAndDramaShots(t *testing.T) {
	ref, err := plannedStepsFor("ad-reference", json.RawMessage(`{"referenceVideo":"video","avatarRef":"avatar","productRefs":["prod"],"newVoice":true,"productNote":"替换产品"}`), 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"reference-edit", "reference-script", "reference-voice", "reference-lipsync"}
	if len(ref) != len(want) {
		t.Fatal(ref)
	}
	for i, n := range want {
		if ref[i].name != n {
			t.Fatal(ref)
		}
	}
	input := json.RawMessage(`{"script":` + dramaFixture("动作") + `,"operation":"all"}`)
	drama, err := plannedStepsFor("drama-studio", input, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(drama) != 7 || drama[0].name != "character-hero" || drama[1].name != "scene" || drama[6].name != "compose" {
		t.Fatal(drama)
	}
}

func TestConcurrentBudgetConfirmationDebitsOnlyOnce(t *testing.T) {
	s, q := budgetFixture(t, 100)
	ctx := context.Background()
	quote, _, err := s.quote(ctx, "user-a", "ad-skit", json.RawMessage(`{"plan":{"productImagePrompt":"p","videoPrompt":"v"}}`))
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 8)
	for i := 0; i < cap(results); i++ {
		go func() { _, err := s.confirm(ctx, "user-a", quote.ID); results <- err }()
	}
	for i := 0; i < cap(results); i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	var jobs, debits int64
	q.db.Model(&Job{}).Count(&jobs)
	q.db.Model(&creativestudio.Ledger{}).Where("account_id = ? AND reason = ?", "user-a", "generation_budget").Count(&debits)
	if jobs != 1 || debits != 1 || balance(t, q) != 80 {
		t.Fatal("concurrent confirmation created duplicate job or debit")
	}
}
