package oneclick

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// EditHitPlan keeps the model’s coarse hit samples separate from exact camera
// cuts measured on the 30 fps composition timeline.
type EditHitPlan struct {
	Spans        []EditHitSpan      `json:"spans"`
	ShotFrames   []int              `json:"shotFrames"`
	SpeechFrames []int              `json:"speechFrames,omitempty"`
	Samples      []replicaHitSample `json:"samples,omitempty"`
}

// EditHitPlanner returns the hit and shot analysis shared by quoting, quote
// checks, resume and execution so every stage resolves the same deterministic
// edit plan.
type EditHitPlanner interface {
	PlanHits(ctx context.Context, req EditHitRequest) (EditHitPlan, error)
}

// Bump whenever the vision prompt, hit semantics or shot planning changes so
// cached analyses from older instructions are not reused.
const editHitPromptVersion = "edit-hit-v3"

type editHitPlanRecord struct {
	CacheKey  string    `gorm:"primaryKey;size:64"`
	Owner     string    `gorm:"not null;index;size:128"`
	Spans     string    `gorm:"not null;type:text"`
	ShotCuts  string    `gorm:"column:shot_cuts;not null;default:'';type:text"`
	CreatedAt time.Time `gorm:"not null"`
}

func (editHitPlanRecord) TableName() string { return "creative_edit_hit_plans" }

// CachedEditHitPlanner persists completed hit analyses keyed by the edit
// request content. Quoting can take tens of seconds on the first call; quote
// checks and resumed jobs then reuse the same spans without another model
// round-trip or a different segment plan.
type CachedEditHitPlanner struct {
	db       *gorm.DB
	detector EditHitDetector
}

func NewCachedEditHitPlanner(db *gorm.DB, detector EditHitDetector) (*CachedEditHitPlanner, error) {
	if db == nil || detector == nil {
		return nil, ErrInvalid
	}
	if err := db.AutoMigrate(&editHitPlanRecord{}); err != nil {
		return nil, err
	}
	return &CachedEditHitPlanner{db: db, detector: detector}, nil
}

func editHitCacheKey(req EditHitRequest) string {
	payload := struct {
		Version  string
		Owner    string
		Source   string
		Prompt   string
		Images   []string
		Duration string
	}{
		Version:  editHitPromptVersion,
		Owner:    req.Owner,
		Source:   req.SourceVideo,
		Prompt:   strings.TrimSpace(req.Prompt),
		Images:   req.ImageRefs,
		Duration: strconv.FormatFloat(req.Duration, 'f', 3, 64),
	}
	if req.DetectSpeech {
		payload.Version += "-speech-v2"
	}
	data, _ := json.Marshal(payload)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (p *CachedEditHitPlanner) PlanHits(ctx context.Context, req EditHitRequest) (EditHitPlan, error) {
	if p == nil || p.db == nil || p.detector == nil || ctx == nil || !identity.MatchString(req.Owner) || !identity.MatchString(req.SourceVideo) {
		return EditHitPlan{}, &sub2APIVideoValidationError{message: "原视频画面分析参数无效"}
	}
	key := editHitCacheKey(req)
	var record editHitPlanRecord
	err := p.db.WithContext(ctx).Where("cache_key = ? AND owner = ?", key, req.Owner).Take(&record).Error
	if err == nil {
		var plan EditHitPlan
		cutsJSON := strings.TrimSpace(record.ShotCuts)
		if cutsJSON == "" {
			cutsJSON = "[]"
		}
		if json.Unmarshal([]byte(record.Spans), &plan.Spans) == nil && json.Unmarshal([]byte(cutsJSON), plan.cachedCuts(req.DetectSpeech)) == nil {
			return normalizeEditHitPlan(plan), nil
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return EditHitPlan{}, err
	}
	plan, err := p.detector.DetectHits(ctx, req)
	if err != nil {
		return EditHitPlan{}, err
	}
	plan = normalizeEditHitPlan(plan)
	spansData, err := json.Marshal(plan.Spans)
	if err != nil {
		return EditHitPlan{}, ErrInvalid
	}
	cutsData, err := json.Marshal(plan.cachedCuts(req.DetectSpeech))
	if err != nil {
		return EditHitPlan{}, ErrInvalid
	}
	record = editHitPlanRecord{CacheKey: key, Owner: req.Owner, Spans: string(spansData), ShotCuts: string(cutsData), CreatedAt: time.Now()}
	if err := p.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "cache_key"}},
		DoUpdates: clause.AssignmentColumns([]string{"spans", "shot_cuts", "created_at"}),
	}).Create(&record).Error; err != nil {
		return EditHitPlan{}, err
	}
	return plan, nil
}

func normalizeEditHitPlan(plan EditHitPlan) EditHitPlan {
	if plan.Spans == nil {
		plan.Spans = []EditHitSpan{}
	}
	if plan.ShotFrames == nil {
		plan.ShotFrames = []int{}
	}
	return plan
}

func normalizeHitSpans(spans []EditHitSpan, totalSec int) []EditHitSpan {
	out := make([]EditHitSpan, 0, len(spans))
	for _, span := range spans {
		start, end := span.StartSec, span.EndSec
		if start < 0 {
			start = 0
		}
		if end > totalSec {
			end = totalSec
		}
		if start >= end {
			continue
		}
		out = append(out, EditHitSpan{StartSec: start, EndSec: end})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartSec != out[j].StartSec {
			return out[i].StartSec < out[j].StartSec
		}
		return out[i].EndSec < out[j].EndSec
	})
	merged := make([]EditHitSpan, 0, len(out))
	for _, span := range out {
		if len(merged) > 0 && span.StartSec <= merged[len(merged)-1].EndSec {
			if span.EndSec > merged[len(merged)-1].EndSec {
				merged[len(merged)-1].EndSec = span.EndSec
			}
			continue
		}
		merged = append(merged, span)
	}
	return merged
}

func splitOversizedHitSpan(span EditHitSpan) []EditHitSpan {
	length := span.EndSec - span.StartSec
	if length <= hitEditSegmentMaxSec {
		return []EditHitSpan{span}
	}
	count := (length + hitEditSegmentMaxSec - 1) / hitEditSegmentMaxSec
	if count < 2 {
		count = 2
	}
	for count > 1 && length/count < segmentMinSec {
		count--
	}
	base, rem := length/count, length%count
	out := make([]EditHitSpan, 0, count)
	start := span.StartSec
	for i := 0; i < count; i++ {
		size := base
		if i < rem {
			size++
		}
		out = append(out, EditHitSpan{StartSec: start, EndSec: start + size})
		start += size
	}
	return out
}

// splitHitSpanAtCuts breaks one hit range at whole-second camera cuts inside it.
func splitHitSpanAtCuts(span EditHitSpan, cuts []int) []EditHitSpan {
	points := []int{span.StartSec}
	for _, cut := range cuts {
		if cut > points[len(points)-1] && cut < span.EndSec {
			points = append(points, cut)
		}
	}
	points = append(points, span.EndSec)
	pieces := make([]EditHitSpan, 0, len(points)-1)
	for i := 0; i < len(points)-1; i++ {
		pieces = append(pieces, EditHitSpan{StartSec: points[i], EndSec: points[i+1]})
	}
	return pieces
}

// packHitShotPieces merges short shot pieces into valid edit segments while
// maximizing the number of segments kept on real cut boundaries. Every group
// must stay within provider duration bounds; when no valid shot-aligned packing
// exists, callers fall back to splitting the whole hit range evenly.
func packHitShotPieces(pieces []EditHitSpan) ([]EditHitSpan, bool) {
	n := len(pieces)
	if n == 0 {
		return nil, false
	}
	prefix := make([]int, n+1)
	for i, piece := range pieces {
		prefix[i+1] = prefix[i] + piece.EndSec - piece.StartSec
	}
	dp := make([]int, n+1)
	prev := make([]int, n+1)
	for i := range dp {
		dp[i], prev[i] = -1, -1
	}
	dp[0] = 0
	for i := 1; i <= n; i++ {
		for j := 0; j < i; j++ {
			if dp[j] < 0 {
				continue
			}
			length := prefix[i] - prefix[j]
			if length < segmentMinSec || length > hitEditSegmentMaxSec {
				continue
			}
			if dp[j]+1 > dp[i] {
				dp[i] = dp[j] + 1
				prev[i] = j
			}
		}
	}
	if dp[n] < 0 {
		return nil, false
	}
	reversed := make([]EditHitSpan, 0, dp[n])
	for i := n; i > 0; {
		j := prev[i]
		reversed = append(reversed, EditHitSpan{StartSec: pieces[j].StartSec, EndSec: pieces[i-1].EndSec})
		i = j
	}
	groups := make([]EditHitSpan, len(reversed))
	for i := range reversed {
		groups[len(reversed)-1-i] = reversed[i]
	}
	return groups, true
}

// planHitEditSegments converts model-reported hit spans into ordered provider
// edit segments. Hit ranges are shortened only by real shot cuts: a continuous
// one-take hit stays whole up to the 30-second edit provider limit, while
// multi-shot hits are split at whole-second cut boundaries and tiny shot
// pieces are grouped into segments of at least 4 seconds.
func planHitEditSegments(spans []EditHitSpan, totalSec int, shotCuts []int) ([]EditHitSpan, error) {
	if totalSec < minEditDurationSec || totalSec > maxLongVideoSec {
		return nil, &sub2APIVideoValidationError{message: "原视频时长需在 4 至 180 秒之间"}
	}
	hit := normalizeHitSpans(spans, totalSec)
	if len(hit) == 0 {
		return nil, &sub2APIVideoValidationError{message: "原视频中未识别到符合编辑需求的目标画面，无法执行替换"}
	}
	for {
		expanded := false
		for i := range hit {
			length := hit[i].EndSec - hit[i].StartSec
			if length >= segmentMinSec {
				continue
			}
			need := segmentMinSec - length
			if hit[i].EndSec < totalSec {
				extend := need
				if totalSec-hit[i].EndSec < extend {
					extend = totalSec - hit[i].EndSec
				}
				hit[i].EndSec += extend
				need -= extend
			}
			if need > 0 && hit[i].StartSec > 0 {
				shift := need
				if hit[i].StartSec < shift {
					shift = hit[i].StartSec
				}
				hit[i].StartSec -= shift
			}
			expanded = true
		}
		hit = normalizeHitSpans(hit, totalSec)
		if !expanded {
			break
		}
	}
	cuts := make([]int, 0, len(shotCuts))
	for _, cut := range shotCuts {
		if cut > 0 && cut < totalSec {
			cuts = append(cuts, cut)
		}
	}
	sort.Ints(cuts)
	cuts = slices.Compact(cuts)

	var segments []EditHitSpan
	for _, span := range hit {
		pieces := splitHitSpanAtCuts(span, cuts)
		var normalizedPieces []EditHitSpan
		for _, piece := range pieces {
			normalizedPieces = append(normalizedPieces, splitOversizedHitSpan(piece)...)
		}
		groups, ok := packHitShotPieces(normalizedPieces)
		if !ok {
			groups = splitOversizedHitSpan(span)
		}
		segments = append(segments, groups...)
	}
	if len(segments) > maxLongSegments {
		// Fragmented hit plans fall back to the hit envelope so the provider
		// call count remains bounded.
		envelope := EditHitSpan{StartSec: hit[0].StartSec, EndSec: hit[len(hit)-1].EndSec}
		segments = splitOversizedHitSpan(envelope)
		if len(segments) > maxLongSegments {
			return nil, &sub2APIVideoValidationError{message: "命中片段过多，无法生成编辑计划"}
		}
	}
	for _, segment := range segments {
		length := segment.EndSec - segment.StartSec
		if length < segmentMinSec || length > hitEditSegmentMaxSec || segment.StartSec < 0 || segment.EndSec > totalSec {
			return nil, &sub2APIVideoValidationError{message: "命中片段计划无效"}
		}
	}
	return segments, nil
}

func hitPlanWholeVideo(plan videoPlan) bool {
	if len(plan.EditSegments) != 1 || len(plan.EditWindows) != 1 || plan.EditDuration != float64(plan.TotalSeconds) {
		return false
	}
	next := 0
	for _, win := range plan.EditWindows[0] {
		if win.StartFrame != next {
			return false
		}
		next = win.EndFrame
	}
	return next == plan.TotalSeconds*editFPS
}

func buildHitEditLines(plan videoPlan) []plannedLine {
	segments, planned := plan.EditSegments, plan.Lines
	lines := make([]plannedLine, 0, len(segments)+1+len(planned))
	if hitPlanWholeVideo(plan) {
		lines = append(lines, plannedLine{name: "reference-edit", stage: "video_edit"})
	} else {
		for i := range segments {
			lines = append(lines, plannedLine{name: fmt.Sprintf("reference-edit-%02d", i+1), stage: "video_edit"})
		}
		lines = append(lines, plannedLine{name: "reference-merge", stage: "local_compose"})
	}
	for _, line := range planned {
		if line.stage == "local_compose" || line.name == "reference-merge" || isReferenceEditLine(line.name) {
			continue
		}
		lines = append(lines, line)
	}
	return lines
}
