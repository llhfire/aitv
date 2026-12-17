package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/creativestudio"
)

func TestStandaloneVoiceQuotedWorkerAndOwnerIsolation(t *testing.T) {
	ctx := context.Background()
	budget, q := budgetFixture(t, 100)
	for _, raw := range []string{`{"text":""}`, `{"text":"hello","productRefs":["image-a"]}`, `{"text":"` + strings.Repeat("a", 1025) + `"}`} {
		if _, _, err := budget.Quote(ctx, "user-a", "voice-only", json.RawMessage(raw)); err == nil {
			t.Fatal("invalid quote accepted")
		}
	}
	quote, lines, err := budget.Quote(ctx, "user-a", "voice-only", json.RawMessage(`{"text":"你好，这是测试。"}`))
	if err != nil || quote.Total != 10 || len(lines) != 1 || lines[0].Stage != "voice_generate" {
		t.Fatal("quote", err)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	provider := &testProvider{}
	w := &Worker{Executor: &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: testAssets{}, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider}}
	if err = w.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || got.Status != "completed" || !strings.Contains(got.Output, "audioResourceId") || balance(t, q) != 90 {
		t.Fatal("completion", err)
	}
	if _, err = q.Get(ctx, "user-b", job.ID); err == nil {
		t.Fatal("foreign read")
	}
	if _, err = budget.Confirm(ctx, "user-a", quote.ID); err != nil || balance(t, q) != 90 || len(provider.calls) != 1 {
		t.Fatal("replay charged twice")
	}
}

type unavailableVoicePrice struct{}

func (unavailableVoicePrice) Price(context.Context, string) (int64, error) {
	return 0, errors.New("missing")
}

func TestStandaloneVoiceUnavailableWithoutConfiguredPrice(t *testing.T) {
	budget, q := budgetFixture(t, 100)
	w := &Worker{Executor: &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Prices: unavailableVoicePrice{}, Provider: &testProvider{}}}
	w.running.Store(true)
	if w.Available(context.Background(), "voice-only") == nil {
		t.Fatal("unpriced voice advertised")
	}
}

type qwenFixtureModels struct{}

func (qwenFixtureModels) Resolve(_ context.Context, stage string) (ResolvedModel, error) {
	return ResolvedModel{Stage: stage, Model: qwenTTSModel, Version: 1, Endpoint: "https://ws-test.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", Secret: "fixture-key"}, nil
}

func TestStandaloneVoiceUnknownSubmissionCannotBeRepeated(t *testing.T) {
	ctx := context.Background()
	budget, q := budgetFixture(t, 100)
	if err := q.db.Model(&creativestudio.StageModel{}).Where("stage=?", "voice_generate").Updates(map[string]any{"model": qwenTTSModel}).Error; err != nil {
		t.Fatal(err)
	}
	if err := q.db.AutoMigrate(&openAIResult{}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	provider := &QwenTTS{db: q.db, assets: &ttsStore{}, voice: "Cherry", validate: func(context.Context, string) error { return nil }, client: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { calls++; return nil, errors.New("connection lost") })}}
	quote, _, err := budget.Quote(ctx, "user-a", "voice-only", json.RawMessage(`{"text":"测试配音"}`))
	if err != nil {
		t.Fatal(err)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	w := &Worker{Executor: &Executor{Queue: q, Budget: budget, Models: qwenFixtureModels{}, Assets: testAssets{}, Credits: &testCredits{}, Prices: testPrices{}, Provider: provider}}
	if err = w.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || got.Status != "needs_attention" || calls != 1 || balance(t, q) != 90 {
		t.Fatal("uncertain submission not retained")
	}
	if err = q.RetryKnownResults(ctx, "user-a", job.ID); !errors.Is(err, ErrSubmissionUncertain) {
		t.Fatal("uncertain submission restarted")
	}
	if err = w.RunOnce(ctx); err != nil || calls != 1 {
		t.Fatal("repeated upstream submission")
	}
}
