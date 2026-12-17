// Package creativeobservability records privacy-safe business telemetry for
// the creative workbench. It never schedules, retries or recovers work; it only
// emits bounded-cardinality metrics, in-memory counters and redacted logs.
package creativeobservability

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// DefaultMeterName is the meter used when callers do not inject one.
const DefaultMeterName = "beeftv.creative"

const (
	metricJobTransitions    = "beeftv.creative.job.transitions"
	metricStageDuration     = "beeftv.creative.stage.duration"
	metricStageRuns         = "beeftv.creative.stage.runs"
	metricThumbnailLookups  = "beeftv.creative.thumbnail.lookups"
	metricLedgerSettlements = "beeftv.creative.ledger.settlements"
	metricLedgerCredits     = "beeftv.creative.ledger.credits"
)

const (
	attrKind    = "kind"
	attrStatus  = "status"
	attrStage   = "stage"
	attrOutcome = "outcome"
	attrTier    = "tier"
	attrAction  = "action"
)

// Fixed whitelists. Every label value is mapped to one of these canonical
// values (or "other") before touching a metric attribute or snapshot key, so
// untrusted IDs, URLs and free-form text can never create unbounded label sets.
var (
	jobKinds = []string{
		"marketing-studio", "drama-studio", "ad-reference", "ad-skit", "voice-only",
		"image", "video", "audio", "text",
		"canvas_image", "canvas_video", "canvas_text",
		"timeline",
	}
	jobStatuses = []string{"queued", "running", "completed", "failed", "needs_attention"}
	stageNames  = []string{
		"image_generate", "image_edit", "video_generate", "video_edit", "voice_generate",
		"general_text", "lip_sync", "local_compose", "compose", "generate",
		"storyboard", "script", "thumbnail", "upload", "download",
		"render", "export", "publish", "preview", "transcode",
	}
	stageOutcomes  = []string{"success", "failed", "canceled", "needs_attention", "timeout", "skipped"}
	thumbnailTiers = []string{"l1_disk", "l2_tos", "generated", "error"}
	ledgerActions  = []string{"reserve", "commit", "refund", "reconcile_needed"}
	otherLabel     = "other"
)

var (
	kindIndex     = buildIndex(jobKinds)
	statusIndex   = buildIndex(jobStatuses)
	stageIndex    = buildIndex(stageNames)
	outcomeIndex  = buildIndex(stageOutcomes)
	tierIndex     = buildIndex(thumbnailTiers)
	ledgerIndex   = buildIndex(ledgerActions)
	otherKind     = kindIndex[otherLabel]
	otherStatus   = statusIndex[otherLabel]
	otherStage    = stageIndex[otherLabel]
	otherOutcome  = outcomeIndex[otherLabel]
	otherTier     = tierIndex[otherLabel]
	otherLedger   = ledgerIndex[otherLabel]
	kindCount     = len(kindIndex)
	stageCount    = len(stageIndex)
	outcomeCount  = len(outcomeIndex)
	statusCount   = len(statusIndex)
	tierCount     = len(tierIndex)
	ledgerCount   = len(ledgerIndex)
	jobSlotCount  = kindCount * statusCount
	stageSlotSize = kindCount * stageCount * outcomeCount
)

func buildIndex(values []string) map[string]int {
	index := make(map[string]int, len(values)+1)
	for i, value := range values {
		index[value] = i
	}
	index[otherLabel] = len(values)
	return index
}

func normalizeKind(raw string) (int, string) {
	slot := slotFor(raw, kindIndex, otherKind)
	return slot, labelFor(jobKinds, slot)
}

func normalizeStatus(raw string) (int, string) {
	slot := slotFor(raw, statusIndex, otherStatus)
	return slot, labelFor(jobStatuses, slot)
}

func normalizeStage(raw string) (int, string) {
	slot := slotFor(raw, stageIndex, otherStage)
	return slot, labelFor(stageNames, slot)
}

func normalizeOutcome(raw string) (int, string) {
	value := strings.ToLower(strings.TrimSpace(raw))
	switch value {
	case "ok", "succeeded", "completed":
		value = "success"
	case "failure", "error":
		value = "failed"
	case "cancelled":
		value = "canceled"
	case "attention":
		value = "needs_attention"
	case "timed_out":
		value = "timeout"
	}
	slot := slotFor(value, outcomeIndex, otherOutcome)
	return slot, labelFor(stageOutcomes, slot)
}

func normalizeTier(raw string) (int, string) {
	slot := slotFor(raw, tierIndex, otherTier)
	return slot, labelFor(thumbnailTiers, slot)
}

func normalizeLedgerAction(raw string) (int, string) {
	slot := slotFor(raw, ledgerIndex, otherLedger)
	return slot, labelFor(ledgerActions, slot)
}

func slotFor(raw string, index map[string]int, fallback int) int {
	value := strings.ToLower(strings.TrimSpace(raw))
	if slot, ok := index[value]; ok {
		return slot
	}
	return fallback
}

func labelFor(values []string, slot int) string {
	if slot >= 0 && slot < len(values) {
		return values[slot]
	}
	return otherLabel
}

// Snapshot is a point-in-time copy of the in-memory counters. Keys are built
// from canonical whitelist labels only; JSON tags are intended for a future
// health endpoint.
type Snapshot struct {
	// JobTransitions is keyed by "<kind>:<status>".
	JobTransitions map[string]int64 `json:"job_transitions"`
	// StageRuns is keyed by "<kind>:<stage>:<outcome>".
	StageRuns map[string]int64 `json:"stage_runs"`
	// StageDurationMs is keyed by "<kind>:<stage>:<outcome>" and sums elapsed
	// milliseconds for each stage/outcome combination.
	StageDurationMs map[string]int64 `json:"stage_duration_ms"`
	// ThumbnailLookups is keyed by tier.
	ThumbnailLookups map[string]int64 `json:"thumbnail_lookups"`
	// LedgerSettlements is keyed by action.
	LedgerSettlements map[string]int64 `json:"ledger_settlements"`
	// LedgerCredits is keyed by action and sums reported credits.
	LedgerCredits map[string]int64 `json:"ledger_credits"`
}

// Recorder records creative business metrics. It is safe for concurrent use;
// copy it only by pointer.
type Recorder struct {
	jobTransitionsCounter metric.Int64Counter
	stageDurationHist     metric.Float64Histogram
	stageRunsCounter      metric.Int64Counter
	thumbnailCounter      metric.Int64Counter
	ledgerCounter         metric.Int64Counter
	ledgerCreditsCounter  metric.Int64Counter

	jobCounts       []atomic.Int64
	stageRunCounts  []atomic.Int64
	stageDurationNs []atomic.Int64
	thumbnailCounts []atomic.Int64
	ledgerCounts    []atomic.Int64
	ledgerCredits   []atomic.Int64
}

// NewRecorder builds a Recorder from an injected Meter. When no meter (or a
// nil meter) is supplied it uses otel.Meter(DefaultMeterName). Instrument
// creation failures fall back to no-op instruments while in-memory counters
// keep working.
func NewRecorder(meters ...metric.Meter) *Recorder {
	var meter metric.Meter
	if len(meters) > 0 {
		meter = meters[0]
	}
	if meter == nil {
		meter = otel.Meter(DefaultMeterName)
	}
	rec := &Recorder{
		jobCounts:       make([]atomic.Int64, jobSlotCount),
		stageRunCounts:  make([]atomic.Int64, stageSlotSize),
		stageDurationNs: make([]atomic.Int64, stageSlotSize),
		thumbnailCounts: make([]atomic.Int64, tierCount),
		ledgerCounts:    make([]atomic.Int64, ledgerCount),
		ledgerCredits:   make([]atomic.Int64, ledgerCount),
	}
	rec.jobTransitionsCounter = int64Counter(meter, metricJobTransitions,
		"Creative job state transitions", "{transition}")
	rec.stageDurationHist = float64Histogram(meter, metricStageDuration,
		"Creative job stage duration", "s")
	rec.stageRunsCounter = int64Counter(meter, metricStageRuns,
		"Creative job stage executions", "{run}")
	rec.thumbnailCounter = int64Counter(meter, metricThumbnailLookups,
		"Creative thumbnail lookups by source tier", "{lookup}")
	rec.ledgerCounter = int64Counter(meter, metricLedgerSettlements,
		"Creative ledger settlement operations", "{operation}")
	rec.ledgerCreditsCounter = int64Counter(meter, metricLedgerCredits,
		"Creative ledger credits reported by settlement operations", "{credit}")
	return rec
}

// discardInt64Counter and discardFloat64Histogram satisfy the OTel metric
// interfaces without depending on any provider.
type discardInt64Counter struct{ metric.Int64Counter }

func (discardInt64Counter) Add(context.Context, int64, ...metric.AddOption) {}

type discardFloat64Histogram struct{ metric.Float64Histogram }

func (discardFloat64Histogram) Record(context.Context, float64, ...metric.RecordOption) {}

func int64Counter(meter metric.Meter, name, description, unit string) metric.Int64Counter {
	instrument, err := meter.Int64Counter(name, metric.WithDescription(description), metric.WithUnit(unit))
	if err != nil || instrument == nil {
		return discardInt64Counter{}
	}
	return instrument
}

func float64Histogram(meter metric.Meter, name, description, unit string) metric.Float64Histogram {
	instrument, err := meter.Float64Histogram(name, metric.WithDescription(description), metric.WithUnit(unit))
	if err != nil || instrument == nil {
		return discardFloat64Histogram{}
	}
	return instrument
}

func nonNilContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func (r *Recorder) jobSlot(kindSlot, statusSlot int) int {
	return kindSlot*statusCount + statusSlot
}

func (r *Recorder) stageSlotFor(kindSlot, stageSlot, outcomeSlot int) int {
	return (kindSlot*stageCount+stageSlot)*outcomeCount + outcomeSlot
}

// RecordJobTransition increments the transition counter for a one-click job.
// Both kind and status are normalized against fixed whitelists; unknown values
// are reported as "other".
func (r *Recorder) RecordJobTransition(ctx context.Context, kind, status string) {
	if r == nil {
		return
	}
	ctx = nonNilContext(ctx)
	kindSlot, kindLabel := normalizeKind(kind)
	statusSlot, statusLabel := normalizeStatus(status)

	r.jobCounts[r.jobSlot(kindSlot, statusSlot)].Add(1)
	r.jobTransitionsCounter.Add(ctx, 1, metric.WithAttributes(
		attribute.String(attrKind, kindLabel),
		attribute.String(attrStatus, statusLabel),
	))
}

// RecordStageDuration records one execution of a creative stage: a duration
// histogram sample, a run counter, and the matching in-memory totals.
// Negative durations are clamped to zero.
func (r *Recorder) RecordStageDuration(ctx context.Context, kind, stage, outcome string, duration time.Duration) {
	if r == nil {
		return
	}
	ctx = nonNilContext(ctx)
	if duration < 0 {
		duration = 0
	}
	kindSlot, kindLabel := normalizeKind(kind)
	stageSlot, stageLabel := normalizeStage(stage)
	outcomeSlot, outcomeLabel := normalizeOutcome(outcome)

	slot := r.stageSlotFor(kindSlot, stageSlot, outcomeSlot)
	r.stageRunCounts[slot].Add(1)
	r.stageDurationNs[slot].Add(duration.Nanoseconds())

	attrs := metric.WithAttributes(
		attribute.String(attrKind, kindLabel),
		attribute.String(attrStage, stageLabel),
		attribute.String(attrOutcome, outcomeLabel),
	)
	r.stageDurationHist.Record(ctx, duration.Seconds(), attrs)
	r.stageRunsCounter.Add(ctx, 1, attrs)
}

// RecordThumbnailLookup counts a thumbnail lookup by cache tier. Unknown tiers
// collapse into "other" to keep the tier attribute bounded.
func (r *Recorder) RecordThumbnailLookup(ctx context.Context, tier string) {
	if r == nil {
		return
	}
	ctx = nonNilContext(ctx)
	slot, label := normalizeTier(tier)
	r.thumbnailCounts[slot].Add(1)
	r.thumbnailCounter.Add(ctx, 1, metric.WithAttributes(
		attribute.String(attrTier, label),
	))
}

// RecordLedgerSettlement counts a ledger settlement operation and accumulates
// the credits it reports. Unknown actions collapse into "other".
func (r *Recorder) RecordLedgerSettlement(ctx context.Context, action string, credits int64) {
	if r == nil {
		return
	}
	ctx = nonNilContext(ctx)
	slot, label := normalizeLedgerAction(action)
	r.ledgerCounts[slot].Add(1)
	if credits != 0 {
		r.ledgerCredits[slot].Add(credits)
	}
	attrs := metric.WithAttributes(attribute.String(attrAction, label))
	r.ledgerCounter.Add(ctx, 1, attrs)
	if credits != 0 {
		r.ledgerCreditsCounter.Add(ctx, credits, attrs)
	}
}

// Snapshot reads every in-memory counter atomically and returns an independent
// copy. Entries that were never observed are omitted.
func (r *Recorder) Snapshot() Snapshot {
	snap := Snapshot{
		JobTransitions:    make(map[string]int64),
		StageRuns:         make(map[string]int64),
		StageDurationMs:   make(map[string]int64),
		ThumbnailLookups:  make(map[string]int64),
		LedgerSettlements: make(map[string]int64),
		LedgerCredits:     make(map[string]int64),
	}
	if r == nil {
		return snap
	}
	for _, kindLabel := range allLabels(jobKinds) {
		kindSlot := kindIndex[kindLabel]
		for _, statusLabel := range allLabels(jobStatuses) {
			if count := r.jobCounts[r.jobSlot(kindSlot, statusIndex[statusLabel])].Load(); count != 0 {
				snap.JobTransitions[kindLabel+":"+statusLabel] = count
			}
		}
	}
	for _, kindLabel := range allLabels(jobKinds) {
		kindSlot := kindIndex[kindLabel]
		for _, stageLabel := range allLabels(stageNames) {
			stageSlot := stageIndex[stageLabel]
			for _, outcomeLabel := range allLabels(stageOutcomes) {
				slot := r.stageSlotFor(kindSlot, stageSlot, outcomeIndex[outcomeLabel])
				key := kindLabel + ":" + stageLabel + ":" + outcomeLabel
				if count := r.stageRunCounts[slot].Load(); count != 0 {
					snap.StageRuns[key] = count
				}
				if durationNs := r.stageDurationNs[slot].Load(); durationNs != 0 {
					snap.StageDurationMs[key] = durationNs / int64(time.Millisecond)
				}
			}
		}
	}
	for _, tierLabel := range allLabels(thumbnailTiers) {
		if count := r.thumbnailCounts[tierIndex[tierLabel]].Load(); count != 0 {
			snap.ThumbnailLookups[tierLabel] = count
		}
	}
	for _, actionLabel := range allLabels(ledgerActions) {
		slot := ledgerIndex[actionLabel]
		if count := r.ledgerCounts[slot].Load(); count != 0 {
			snap.LedgerSettlements[actionLabel] = count
		}
		if credits := r.ledgerCredits[slot].Load(); credits != 0 {
			snap.LedgerCredits[actionLabel] = credits
		}
	}
	return snap
}

func allLabels(values []string) []string {
	out := make([]string, len(values)+1)
	copy(out, values)
	out[len(values)] = otherLabel
	return out
}

var (
	safeIdentifier = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	safeReasonCode = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
)

var sensitiveMarkers = []string{
	"://", "?", "=", "@", " ", "\t", "\n",
	"sk-", "sk_", "eyj", "bearer", "authorization",
	"api_key", "apikey", "password", "passwd", "secret",
	"access_token", "refresh_token", "cookie",
}

func sanitizeIdentifier(raw string) string {
	value := strings.TrimSpace(raw)
	if !safeIdentifier.MatchString(value) || containsSensitiveMarker(value) {
		return "redacted"
	}
	return value
}

func sanitizeReasonCode(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	if !safeReasonCode.MatchString(value) || containsSensitiveMarker(value) {
		return "redacted"
	}
	return value
}

func containsSensitiveMarker(value string) bool {
	lower := strings.ToLower(value)
	for _, marker := range sensitiveMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// LogNeedsAttention emits a warning for a job that requires operator review.
// It accepts only identifiers and a machine-readable reason code: kind and
// stage run through the metric whitelists, while jobID and reasonCode must
// match strict safe-character patterns. Any URL, API key, prompt body, email
// or opaque value is replaced with "redacted" before reaching the logger.
func LogNeedsAttention(logger *slog.Logger, jobID, kind, stage, reasonCode string) {
	if logger == nil {
		logger = slog.Default()
	}
	_, kindLabel := normalizeKind(kind)
	_, stageLabel := normalizeStage(stage)
	logger.Warn("creative job needs attention",
		slog.String("event", "creative.job.needs_attention"),
		slog.String("job_id", sanitizeIdentifier(jobID)),
		slog.String("kind", kindLabel),
		slog.String("stage", stageLabel),
		slog.String("reason_code", sanitizeReasonCode(reasonCode)),
	)
}
