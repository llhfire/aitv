package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
)

type submissionTestAssets struct{}

func (submissionTestAssets) VerifyOwned(_ context.Context, owner string, ids []string) error {
	for _, id := range ids {
		if owner != "user-a" || id != "product" {
			return errors.New("not owned")
		}
	}
	return nil
}
func (submissionTestAssets) ReferenceURL(_ context.Context, owner, id string) (string, error) {
	if owner != "user-a" || id != "product" {
		return "", errors.New("unauthorized")
	}
	return "https://tos.example.test/" + id, nil
}
func (submissionTestAssets) SaveVideo(context.Context, string, string, int64, io.Reader) (string, error) {
	return "", errors.New("unexpected save")
}

type submissionTestModels struct{}

func (submissionTestModels) Resolve(_ context.Context, stage string) (ResolvedModel, error) {
	return ResolvedModel{Stage: stage, Model: "opaque-video-model", Version: 1, Endpoint: "https://provider.example.test/api/v3", Secret: "fixture-secret"}, nil
}

func TestSeedanceSubmissionFailuresPreserveUncertainAndReservationWithSafeStatus(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"bad request", 400, `{"error":{"code":"InvalidParameter","message":"https://private.example/?token=secret"}}`},
		{"rate limited", 429, `{"error":{"code":"RateLimitExceeded","message":"Bearer fixture-secret https://private.example/?api_key=secret"}}`},
		{"server error", 500, `{"error":{"code":"upstream_error","message":"https://private.example/?token=secret"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			budget, q := budgetFixture(t, 100)
			if err := q.db.Model(&creativestudio.StageModel{}).Where("stage = ?", "video_generate").Updates(map[string]any{
				"model": "opaque-video-model", "version": 1, "verified": true, "endpoint": "https://provider.example.test/api/v3",
			}).Error; err != nil {
				t.Fatal(err)
			}
			input := `{"existingImage":"product","videoPrompt":"测试视频","plan":{"ratio":"9:16"},"resolution":"720p","duration":8}`
			quote, _, err := budget.Quote(ctx, "user-a", "marketing-studio", json.RawMessage(input))
			if err != nil {
				t.Fatal(err)
			}
			job, err := budget.Confirm(ctx, "user-a", quote.ID)
			if err != nil || balance(t, q) != 90 {
				t.Fatalf("confirm: %v balance=%d", err, balance(t, q))
			}
			job, err = q.ClaimQuoted(ctx, 30*time.Minute)
			if err != nil || job == nil {
				t.Fatalf("claim: %v %v", job, err)
			}
			submissions := 0
			client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				submissions++
				return seedanceResponse(r, tc.status, tc.body), nil
			})}
			provider := &Seedance{assets: submissionTestAssets{}, modelHTTP: client, validate: func(context.Context, string) error { return nil }}
			executor := &Executor{
				Queue: q, Budget: budget, Models: submissionTestModels{}, Assets: submissionTestAssets{},
				Credits: &testCredits{}, Prices: testPrices{}, Provider: provider,
			}
			err = executor.RunClaimed(ctx, job)
			if !errors.Is(err, ErrSubmissionUncertain) || errors.Is(err, ErrDefiniteFailure) {
				t.Fatalf("classification changed: %v", err)
			}
			if submissions != 1 {
				t.Fatalf("submissions = %d", submissions)
			}
			stored, err := q.Get(ctx, "user-a", job.ID)
			if err != nil || stored.Status != "needs_attention" {
				t.Fatalf("job status = %+v err=%v", stored, err)
			}
			want := fmt.Sprintf("结果待核对（模型服务 HTTP %d），请勿重复提交", tc.status)
			if stored.Error != want {
				t.Fatalf("safe diagnostic = %q, want %q", stored.Error, want)
			}
			for _, forbidden := range []string{"private.example", "secret", "InvalidParameter", "slow down", "Bearer", "upstream_error", "api_key"} {
				if strings.Contains(stored.Error, forbidden) {
					t.Fatalf("unsafe diagnostic leaked %q: %q", forbidden, stored.Error)
				}
			}
			if balance(t, q) != 90 {
				t.Fatalf("reservation changed, balance=%d", balance(t, q))
			}
			var savedQuote BudgetQuote
			if err := q.db.Where("id = ?", quote.ID).Take(&savedQuote).Error; err != nil || savedQuote.Status != "reserved" {
				t.Fatalf("quote = %+v err=%v", savedQuote, err)
			}
			var step Step
			if err := q.db.Where("job_id = ? AND name = ?", job.ID, "video").Take(&step).Error; err != nil || step.Status != "submitting" || step.ExternalID != "" {
				t.Fatalf("step = %+v err=%v", step, err)
			}
			var refunds int64
			if err := q.db.Model(&creativestudio.Ledger{}).Where("account_id = ? AND reason = ?", "user-a", "generation_budget_refund").Count(&refunds).Error; err != nil || refunds != 0 {
				t.Fatalf("unexpected refunds=%d err=%v", refunds, err)
			}
			if next, err := q.ClaimQuoted(ctx, time.Minute); err != nil || next != nil {
				t.Fatalf("uncertain job was resubmitted: %v %v", next, err)
			}
		})
	}
}

func TestArbitrarySubmissionErrorCannotInjectDiagnosticText(t *testing.T) {
	ctx := context.Background()
	budget, q := budgetFixture(t, 100)
	if err := q.db.Model(&creativestudio.StageModel{}).Where("stage = ?", "video_generate").Updates(map[string]any{
		"model": "opaque-video-model", "version": 1, "verified": true, "endpoint": "https://provider.example.test/api/v3",
	}).Error; err != nil {
		t.Fatal(err)
	}
	input := `{"existingImage":"product","videoPrompt":"测试视频","plan":{"ratio":"9:16"},"resolution":"720p","duration":8}`
	quote, _, err := budget.Quote(ctx, "user-a", "marketing-studio", json.RawMessage(input))
	if err != nil {
		t.Fatal(err)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	job, err = q.ClaimQuoted(ctx, 30*time.Minute)
	if err != nil || job == nil {
		t.Fatalf("claim: %v %v", job, err)
	}
	injected := errors.New("结果待核对（模型服务 HTTP 599）https://private.example/?token=secret")
	provider := &testProvider{fail: injected, failStep: "video"}
	executor := &Executor{
		Queue: q, Budget: budget, Models: submissionTestModels{}, Assets: submissionTestAssets{},
		Credits: &testCredits{}, Prices: testPrices{}, Provider: provider,
	}
	err = executor.RunClaimed(ctx, job)
	if !errors.Is(err, ErrSubmissionUncertain) {
		t.Fatalf("classification changed: %v", err)
	}
	stored, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || stored.Status != "needs_attention" || stored.Error != "结果待核对，请勿重复提交" {
		t.Fatalf("job = %+v err=%v", stored, err)
	}
	if len(provider.calls) != 1 || balance(t, q) != 90 {
		t.Fatalf("calls=%d balance=%d", len(provider.calls), balance(t, q))
	}
}
