package creativeobservability

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

type observedAdd struct {
	name  string
	value int64
	attrs map[string]string
}

type observedRecord struct {
	name  string
	value float64
	attrs map[string]string
}

type spySink struct {
	mu      sync.Mutex
	adds    []observedAdd
	records []observedRecord
}

func (s *spySink) snapshot() ([]observedAdd, []observedRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]observedAdd(nil), s.adds...), append([]observedRecord(nil), s.records...)
}

func attrMap(set attribute.Set) map[string]string {
	out := make(map[string]string, set.Len())
	for _, kv := range set.ToSlice() {
		out[string(kv.Key)] = kv.Value.Emit()
	}
	return out
}

type spyMeter struct {
	metric.Meter
	sink *spySink
}

func newSpyMeter() *spyMeter {
	return &spyMeter{sink: &spySink{}}
}

func (m *spyMeter) Int64Counter(name string, _ ...metric.Int64CounterOption) (metric.Int64Counter, error) {
	return &spyInt64Counter{name: name, sink: m.sink}, nil
}

func (m *spyMeter) Float64Histogram(name string, _ ...metric.Float64HistogramOption) (metric.Float64Histogram, error) {
	return &spyFloat64Histogram{name: name, sink: m.sink}, nil
}

type spyInt64Counter struct {
	metric.Int64Counter
	name string
	sink *spySink
}

func (c *spyInt64Counter) Add(_ context.Context, incr int64, options ...metric.AddOption) {
	cfg := metric.NewAddConfig(options)
	c.sink.mu.Lock()
	c.sink.adds = append(c.sink.adds, observedAdd{
		name:  c.name,
		value: incr,
		attrs: attrMap(cfg.Attributes()),
	})
	c.sink.mu.Unlock()
}

type spyFloat64Histogram struct {
	metric.Float64Histogram
	name string
	sink *spySink
}

func (h *spyFloat64Histogram) Record(_ context.Context, value float64, options ...metric.RecordOption) {
	cfg := metric.NewRecordConfig(options)
	h.sink.mu.Lock()
	h.sink.records = append(h.sink.records, observedRecord{
		name:  h.name,
		value: value,
		attrs: attrMap(cfg.Attributes()),
	})
	h.sink.mu.Unlock()
}

type spyMeterProvider struct {
	metric.MeterProvider
	meterName string
	sink      *spySink
}

func (p *spyMeterProvider) Meter(name string, _ ...metric.MeterOption) metric.Meter {
	p.meterName = name
	return &spyMeter{sink: p.sink}
}

type failingMeter struct {
	metric.Meter
}

func (failingMeter) Int64Counter(string, ...metric.Int64CounterOption) (metric.Int64Counter, error) {
	return nil, errors.New("instrument unavailable")
}

func (failingMeter) Float64Histogram(string, ...metric.Float64HistogramOption) (metric.Float64Histogram, error) {
	return nil, errors.New("instrument unavailable")
}

func findAdd(observations []observedAdd, name string, attrs map[string]string, value int64) bool {
	for _, obs := range observations {
		if obs.name != name || obs.value != value {
			continue
		}
		matched := true
		for key, want := range attrs {
			if obs.attrs[key] != want {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func findRecord(observations []observedRecord, name string, attrs map[string]string, compare func(float64) bool) bool {
	for _, obs := range observations {
		if obs.name != name || !compare(obs.value) {
			continue
		}
		matched := true
		for key, want := range attrs {
			if obs.attrs[key] != want {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func TestRecorderMetricsAndBoundedLabels(t *testing.T) {
	ctx := context.Background()
	meter := newSpyMeter()
	rec := NewRecorder(meter)

	rec.RecordJobTransition(ctx, "marketing-studio", "queued")
	rec.RecordJobTransition(ctx, " marketing-studio ", "QUEUED")
	rec.RecordJobTransition(ctx, "customer-42-private-id", "mystery-state")

	rec.RecordStageDuration(ctx, "ad-skit", "video_generate", "success", 1500*time.Millisecond)
	rec.RecordStageDuration(ctx, "ad-skit", "video_generate", "error", -5*time.Second)
	rec.RecordStageDuration(ctx, "tenant-private-kind", "secret-stage", "weird-outcome", 250*time.Millisecond)

	rec.RecordThumbnailLookup(ctx, "l1_disk")
	rec.RecordThumbnailLookup(ctx, "l1_disk")
	rec.RecordThumbnailLookup(ctx, "l2_tos")
	rec.RecordThumbnailLookup(ctx, "generated")
	rec.RecordThumbnailLookup(ctx, "error")
	rec.RecordThumbnailLookup(ctx, "tenant-99")

	rec.RecordLedgerSettlement(ctx, "reserve", 120)
	rec.RecordLedgerSettlement(ctx, "commit", 120)
	rec.RecordLedgerSettlement(ctx, "refund", -30)
	rec.RecordLedgerSettlement(ctx, "reconcile_needed", 0)
	rec.RecordLedgerSettlement(ctx, "private-action", 7)

	snap := rec.Snapshot()
	if got := snap.JobTransitions["marketing-studio:queued"]; got != 2 {
		t.Fatalf("expected 2 queued marketing-studio transitions, got %d (%+v)", got, snap.JobTransitions)
	}
	if got := snap.JobTransitions["other:other"]; got != 1 {
		t.Fatalf("expected unknown job transition under other:other, got %d (%+v)", got, snap.JobTransitions)
	}
	for key := range snap.JobTransitions {
		if strings.Contains(key, "customer-42") || strings.Contains(key, "mystery") {
			t.Fatalf("raw high-cardinality label leaked into snapshot key: %q", key)
		}
	}

	if got := snap.StageRuns["ad-skit:video_generate:success"]; got != 1 {
		t.Fatalf("expected success stage run, got %d (%+v)", got, snap.StageRuns)
	}
	if got := snap.StageDurationMs["ad-skit:video_generate:success"]; got != 1500 {
		t.Fatalf("expected 1500ms success duration, got %d (%+v)", got, snap.StageDurationMs)
	}
	if got := snap.StageRuns["ad-skit:video_generate:failed"]; got != 1 {
		t.Fatalf("expected error alias to normalize to failed, got %d (%+v)", got, snap.StageRuns)
	}
	if got := snap.StageDurationMs["ad-skit:video_generate:failed"]; got != 0 {
		t.Fatalf("expected negative duration clamped to 0ms, got %d", got)
	}
	if got := snap.StageRuns["other:other:other"]; got != 1 {
		t.Fatalf("expected unknown stage labels under other:other:other, got %d (%+v)", got, snap.StageRuns)
	}
	if got := snap.StageDurationMs["other:other:other"]; got != 250 {
		t.Fatalf("expected 250ms unknown stage duration, got %d", got)
	}

	for tier, want := range map[string]int64{
		"l1_disk": 2, "l2_tos": 1, "generated": 1, "error": 1, "other": 1,
	} {
		if got := snap.ThumbnailLookups[tier]; got != want {
			t.Fatalf("thumbnail tier %s: want %d, got %d (%+v)", tier, want, got, snap.ThumbnailLookups)
		}
	}
	for action, want := range map[string]int64{
		"reserve": 1, "commit": 1, "refund": 1, "reconcile_needed": 1, "other": 1,
	} {
		if got := snap.LedgerSettlements[action]; got != want {
			t.Fatalf("ledger action %s: want %d, got %d (%+v)", action, want, got, snap.LedgerSettlements)
		}
	}
	for action, want := range map[string]int64{
		"reserve": 120, "commit": 120, "refund": -30, "other": 7,
	} {
		if got := snap.LedgerCredits[action]; got != want {
			t.Fatalf("ledger credits %s: want %d, got %d (%+v)", action, want, got, snap.LedgerCredits)
		}
	}
	if _, ok := snap.LedgerCredits["reconcile_needed"]; ok {
		t.Fatalf("zero-credit settlement should not create a credits entry: %+v", snap.LedgerCredits)
	}

	adds, records := meter.sink.snapshot()
	if !findAdd(adds, metricJobTransitions, map[string]string{attrKind: "other", attrStatus: "other"}, 1) {
		t.Fatalf("missing normalized job transition observation: %+v", adds)
	}
	if !findAdd(adds, metricStageRuns, map[string]string{attrKind: "ad-skit", attrStage: "video_generate", attrOutcome: "failed"}, 1) {
		t.Fatalf("missing stage run observation: %+v", adds)
	}
	if !findAdd(adds, metricThumbnailLookups, map[string]string{attrTier: "other"}, 1) {
		t.Fatalf("missing thumbnail lookup observation: %+v", adds)
	}
	if !findAdd(adds, metricLedgerSettlements, map[string]string{attrAction: "reconcile_needed"}, 1) {
		t.Fatalf("missing ledger settlement observation: %+v", adds)
	}
	if !findAdd(adds, metricLedgerCredits, map[string]string{attrAction: "reserve"}, 120) {
		t.Fatalf("missing ledger credit observation: %+v", adds)
	}
	if !findRecord(records, metricStageDuration, map[string]string{
		attrKind: "ad-skit", attrStage: "video_generate", attrOutcome: "success",
	}, func(v float64) bool { return v == 1.5 }) {
		t.Fatalf("missing 1.5s stage duration sample: %+v", records)
	}
	if !findRecord(records, metricStageDuration, map[string]string{
		attrKind: "other", attrStage: "other", attrOutcome: "other",
	}, func(v float64) bool { return v == 0.25 }) {
		t.Fatalf("missing normalized stage duration sample: %+v", records)
	}
	for _, obs := range adds {
		for key, value := range obs.attrs {
			if strings.Contains(value, "customer-42") || strings.Contains(value, "tenant-private") || strings.Contains(value, "secret-stage") || strings.Contains(value, "private-action") {
				t.Fatalf("raw label leaked into metric attribute %s=%q", key, value)
			}
		}
	}
}

func TestRecorderDefaultsToCreativeMeterAndSurvivesInstrumentErrors(t *testing.T) {
	previous := otel.GetMeterProvider()
	t.Cleanup(func() { otel.SetMeterProvider(previous) })

	sink := &spySink{}
	provider := &spyMeterProvider{sink: sink}
	otel.SetMeterProvider(provider)

	rec := NewRecorder()
	if provider.meterName != DefaultMeterName {
		t.Fatalf("expected default meter name %q, got %q", DefaultMeterName, provider.meterName)
	}
	ctx := context.Background()
	rec.RecordJobTransition(ctx, "voice-only", "running")
	rec.RecordStageDuration(ctx, "voice-only", "voice_generate", "success", time.Second)
	rec.RecordThumbnailLookup(ctx, "generated")
	rec.RecordLedgerSettlement(ctx, "commit", 5)

	adds, records := sink.snapshot()
	if len(adds) < 4 || len(records) != 1 {
		t.Fatalf("default meter did not receive observations: adds=%+v records=%+v", adds, records)
	}

	broken := NewRecorder(failingMeter{})
	broken.RecordJobTransition(ctx, "image", "queued")
	broken.RecordStageDuration(ctx, "image", "render", "success", 2*time.Second)
	broken.RecordThumbnailLookup(ctx, "l1_disk")
	broken.RecordLedgerSettlement(ctx, "refund", 10)
	snap := broken.Snapshot()
	if snap.JobTransitions["image:queued"] != 1 ||
		snap.StageRuns["image:render:success"] != 1 ||
		snap.ThumbnailLookups["l1_disk"] != 1 ||
		snap.LedgerSettlements["refund"] != 1 ||
		snap.LedgerCredits["refund"] != 10 {
		t.Fatalf("in-memory counters stopped when instruments failed: %+v", snap)
	}
}

func TestRecorderConcurrentWritesAndSnapshots(t *testing.T) {
	rec := NewRecorder()
	ctx := context.Background()

	const (
		workers    = 12
		iterations = 200
	)
	kinds := []string{"marketing-studio", "ad-skit", "image", "unknown-kind-%d"}
	statuses := []string{"queued", "running", "completed", "failed", "needs_attention", "bogus"}
	stages := []string{"video_generate", "render", "thumbnail", "unknown-stage"}
	outcomes := []string{"success", "failed", "canceled", "timeout", "odd"}
	tiers := []string{"l1_disk", "l2_tos", "generated", "error", "other-tier"}
	actions := []string{"reserve", "commit", "refund", "reconcile_needed", "odd-action"}

	var wg sync.WaitGroup
	start := make(chan struct{})
	for worker := 0; worker < workers; worker++ {
		worker := worker
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for i := 0; i < iterations; i++ {
				kind := kinds[(worker+i)%len(kinds)]
				if strings.Contains(kind, "%d") {
					kind = kind + "-" + kinds[worker%len(kinds)]
				}
				rec.RecordJobTransition(ctx, kind, statuses[(worker+i)%len(statuses)])
				rec.RecordStageDuration(ctx, kinds[worker%len(kinds)], stages[i%len(stages)], outcomes[(worker+i)%len(outcomes)], time.Duration(worker+1)*time.Millisecond)
				rec.RecordThumbnailLookup(ctx, tiers[(worker+i)%len(tiers)])
				rec.RecordLedgerSettlement(ctx, actions[(worker+i)%len(actions)], int64(worker+1))
				if i%17 == 0 {
					_ = rec.Snapshot()
				}
			}
		}()
	}
	close(start)
	wg.Wait()

	wantRuns := int64(workers * iterations)
	snap := rec.Snapshot()
	sumJob := int64(0)
	for _, count := range snap.JobTransitions {
		sumJob += count
	}
	sumStage := int64(0)
	for _, count := range snap.StageRuns {
		sumStage += count
	}
	sumThumb := int64(0)
	for _, count := range snap.ThumbnailLookups {
		sumThumb += count
	}
	sumLedger := int64(0)
	for _, count := range snap.LedgerSettlements {
		sumLedger += count
	}
	sumCredits := int64(0)
	for _, credits := range snap.LedgerCredits {
		sumCredits += credits
	}
	if sumJob != wantRuns || sumStage != wantRuns || sumThumb != wantRuns || sumLedger != wantRuns {
		t.Fatalf("unexpected concurrent totals: jobs=%d stages=%d thumbs=%d ledger=%d want=%d", sumJob, sumStage, sumThumb, sumLedger, wantRuns)
	}
	wantCredits := int64(0)
	for worker := 0; worker < workers; worker++ {
		wantCredits += int64(iterations * (worker + 1))
	}
	if sumCredits != wantCredits {
		t.Fatalf("unexpected concurrent credit total: got %d want %d", sumCredits, wantCredits)
	}
	if snap.JobTransitions["marketing-studio:queued"] == 0 {
		t.Fatalf("expected some known labels to be counted: %+v", snap.JobTransitions)
	}
	if snap.JobTransitions["other:other"] == 0 {
		t.Fatalf("expected unknown labels to collapse into other:other: %+v", snap.JobTransitions)
	}
}

func TestLogNeedsAttentionOnlyEmitsSafeFields(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	LogNeedsAttention(logger, "job-123", "ad-skit", "video_generate", "upstream_timeout")
	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("log is not valid JSON: %v (%s)", err, buf.String())
	}
	if entry["job_id"] != "job-123" || entry["kind"] != "ad-skit" || entry["stage"] != "video_generate" || entry["reason_code"] != "upstream_timeout" {
		t.Fatalf("unexpected safe log fields: %+v", entry)
	}
	if entry["event"] != "creative.job.needs_attention" || entry["level"] != "WARN" {
		t.Fatalf("unexpected event metadata: %+v", entry)
	}
	allowedKeys := map[string]bool{"time": true, "level": true, "msg": true, "event": true, "job_id": true, "kind": true, "stage": true, "reason_code": true}
	for key := range entry {
		if !allowedKeys[key] {
			t.Fatalf("unexpected log key %q in %+v", key, entry)
		}
	}

	buf.Reset()
	LogNeedsAttention(logger, "user@example.com",
		"https://provider.example/path?token=abc",
		"prompt=secret body",
		"https://api.example.com/v1?key=sk-secret-123")
	raw := buf.String()
	for _, forbidden := range []string{"example.com", "sk-secret-123", "user@", "?key", "token=abc", "prompt=", "https://", "Bearer"} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("sensitive value %q leaked into log: %s", forbidden, raw)
		}
	}
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("redacted log is not valid JSON: %v (%s)", err, buf.String())
	}
	if entry["job_id"] != "redacted" || entry["kind"] != "other" || entry["stage"] != "other" || entry["reason_code"] != "redacted" {
		t.Fatalf("sensitive fields were not redacted: %+v", entry)
	}

	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(io.Discard, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	LogNeedsAttention(nil, "job-456", "voice-only", "voice_generate", "provider_timeout")
}
