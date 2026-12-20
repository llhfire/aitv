package oneclick

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/mediakit"
)

// Long video policy: every source or generated duration above 30 seconds is
// split into deterministic whole-second segments. Generated reference segments
// never exceed 15 seconds; hit-based edit segments follow source shots and stay
// within the Seedance edit provider's 4-30 second input contract. Completed
// segments stay committed so a retry only re-runs missing or failed work.
const (
	maxLongVideoSec      = 180
	segmentMinSec        = 4
	segmentMaxSec        = 15
	hitEditSegmentMaxSec = 30
	longVideoBoundary    = 30
	maxLongSegments      = 12
)

// ReferenceComposer is implemented by TOSComposer. It is optional so existing
// drama composition fakes keep compiling, while long reference/edit quotes
// require it at CheckQuote/execution time.
type ReferenceComposer interface {
	SplitEditSource(ctx context.Context, owner, job, sourceID string, durations []int) ([]string, error)
	ComposeGenerated(ctx context.Context, owner, job string, ids []string, ratio string) (string, error)
	ComposeEdited(ctx context.Context, owner, job, sourceID string, ids []string) (string, error)
}

type editDurationProber interface {
	ValidateEditWithDuration(ctx context.Context, owner, sourceID string, imageIDs, audioIDs []string) (float64, error)
}

type editInputValidator interface {
	ValidateEditInput(ctx context.Context, owner, sourceID string, imageIDs, audioIDs []string) error
}

// EditRangeSplitter cuts arbitrary whole-second ranges from the original video
// into owner-scoped segment resources. TOSComposer implements it for hit-based
// edit plans whose ranges do not tile the full source.
type EditRangeSplitter interface {
	SplitEditWindows(ctx context.Context, owner, job, sourceID string, ranges []EditHitSpan, windows [][]EditWindow) ([]string, error)
}

// EditedTimelineClip maps an edited provider input [StartSec, EndSec) to
// absolute windows in the source. Nil windows select the whole input.
type EditedTimelineClip struct {
	StartSec   int
	EndSec     int
	ResourceID string
	Windows    []EditWindow
	// Replica inputs start at the first effective frame, without lead padding.
	Replica bool
	Still   bool // A held image must match its retained frame count exactly.
}

type TimelineComposer interface {
	ComposeEditedTimeline(ctx context.Context, owner, job, sourceID string, totalSec int, clips []EditedTimelineClip) (string, error)
}

type videoPlan struct {
	Lines        []plannedLine
	Mode         string
	TotalSeconds int
	Segments     []int
	EditDuration float64
	// HitMode marks edit plans derived from vision hit detection. Edited
	// segments cover only the hit ranges; everything else keeps original frames.
	HitMode      bool
	EditSegments []EditHitSpan
	EditWindows  [][]EditWindow
	ReplicaShots []ReplicaShot
	layers       editLayers
}

func splitVideoSegments(total int) []int {
	if total <= 0 {
		return nil
	}
	if total <= segmentMaxSec {
		return []int{total}
	}
	count := (total + segmentMaxSec - 1) / segmentMaxSec
	if count > maxLongSegments {
		count = maxLongSegments
	}
	base := total / count
	rem := total % count
	out := make([]int, 0, count)
	for i := 0; i < count; i++ {
		size := base
		if i < rem {
			size++
		}
		out = append(out, size)
	}
	return out
}

// splitEditVideoSegments returns the edit-mode segment plan. By default only
// sources above 30 seconds are split. CREATIVE_EDIT_SEGMENT_SECONDS (4-15)
// optionally forces shorter deterministic segments for any source longer than
// that target, so a 29-second edit can run as parallel <=10-second segments.
func splitEditVideoSegments(total int) []int {
	if total <= 0 {
		return nil
	}
	if target := editSegmentTargetSeconds(); target > 0 && total > target {
		count := (total + target - 1) / target
		if count > maxLongSegments {
			count = maxLongSegments
		}
		if count >= 2 {
			segments := make([]int, count)
			base, rem := total/count, total%count
			valid := true
			for i := range segments {
				size := base
				if i < rem {
					size++
				}
				if size < segmentMinSec || size > target {
					valid = false
				}
				segments[i] = size
			}
			if valid {
				return segments
			}
		}
	}
	if total > longVideoBoundary && total <= maxLongVideoSec {
		return splitVideoSegments(total)
	}
	return nil
}

func editSegmentTargetSeconds() int {
	raw := strings.TrimSpace(os.Getenv("CREATIVE_EDIT_SEGMENT_SECONDS"))
	if raw == "" {
		return 0
	}
	target, err := strconv.Atoi(raw)
	if err != nil || target < segmentMinSec || target > segmentMaxSec {
		return 0
	}
	return target
}

func isLongVideoDuration(duration int) bool {
	return duration > longVideoBoundary && duration <= maxLongVideoSec
}

func probeEditDuration(ctx context.Context, owner string, assets AssetGuard, sourceID string, images, audios []string) (float64, error) {
	if sourceID == "" {
		return 0, nil
	}
	if prober, ok := assets.(editDurationProber); ok {
		return prober.ValidateEditWithDuration(ctx, owner, sourceID, images, audios)
	}
	if validator, ok := assets.(editInputValidator); ok {
		if err := validator.ValidateEditInput(ctx, owner, sourceID, images, audios); err != nil {
			return 0, err
		}
	}
	return 0, nil
}

// resolveVideoPlan validates the submitted input and probes the real edit
// source duration when the asset adapter supports it. It is the single source
// of truth shared by quoting, confirmation checks and execution.
func resolveVideoPlan(ctx context.Context, owner, kind string, raw json.RawMessage, assets AssetGuard, planner EditHitPlanner) (videoPlan, error) {
	plan := videoPlan{}
	if kind != "ad-reference" {
		lines, err := plannedStepsFor(kind, raw, 0)
		if err != nil {
			return plan, err
		}
		plan.Lines = lines
		return plan, nil
	}
	var in struct {
		editLayers
		ReferenceMode  string   `json:"referenceMode"`
		ReferenceVideo string   `json:"referenceVideo"`
		AvatarRef      string   `json:"avatarRef"`
		ProductRefs    []string `json:"productRefs"`
		AudioRefs      []string `json:"audioRefs"`
		ProductNote    string   `json:"productNote"`
		ExtraNote      string   `json:"extraNote"`
		Duration       int      `json:"duration"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return plan, ErrInvalid
	}
	if in.editLayers != (editLayers{}) && (in.ReferenceMode != "edit" || planner == nil) {
		return plan, ErrInvalid
	}
	if in.ReferenceMode == "replica" {
		return resolveReplicaPlan(ctx, owner, raw, assets, planner)
	}
	if in.ReferenceMode == "reference" {
		lines, err := plannedStepsFor(kind, raw, 0)
		if err != nil {
			return plan, err
		}
		plan.Lines = lines
		plan.Mode = "reference"
		if isLongVideoDuration(in.Duration) {
			plan.TotalSeconds = in.Duration
			plan.Segments = splitVideoSegments(in.Duration)
		}
		return plan, nil
	}
	images := make([]string, 0, 4)
	if in.AvatarRef != "" {
		images = append(images, in.AvatarRef)
	}
	images = append(images, in.ProductRefs...)
	editDuration, err := probeEditDuration(ctx, owner, assets, in.ReferenceVideo, images, in.AudioRefs)
	if err != nil {
		return plan, err
	}
	lines, err := plannedStepsFor(kind, raw, editDuration)
	if err != nil {
		return plan, err
	}
	plan.Lines = lines
	plan.Mode = "edit"
	plan.EditDuration = editDuration
	plan.layers = in.editLayers
	if err := plan.layers.validate(ctx, owner, in.ReferenceVideo, assets, editDuration); err != nil {
		return plan, err
	}
	if planner != nil {
		if editDuration < minEditDurationSec || editDuration > maxEditDurationSec {
			return plan, &sub2APIVideoValidationError{message: "原视频时长需在 4 至 180 秒之间"}
		}
		hitPlan, planErr := planner.PlanHits(ctx, EditHitRequest{
			Owner:       owner,
			SourceVideo: in.ReferenceVideo,
			ImageRefs:   images,
			Prompt:      combineEditPrompt(in.ProductNote, in.ExtraNote),
			Duration:    editDuration,
		})
		if planErr != nil {
			return plan, planErr
		}
		if err := plan.planEditWindows(hitPlan); err != nil {
			return plan, err
		}
		plan.Lines = buildHitEditLines(plan)
		return plan, nil
	}
	if err := validateDirectEditDuration(editDuration, len(images)+len(in.AudioRefs) > 0); err != nil {
		return plan, err
	}
	if segments := splitEditVideoSegments(int(math.Round(editDuration))); len(segments) > 1 {
		plan.TotalSeconds = int(math.Round(editDuration))
		plan.Segments = segments
	}
	return plan, nil
}

// buildBudgetLines prices a frozen plan using the current stage prices and
// verified stage models. Callers must invoke it inside a transaction after
// loading/checking the account.
func buildBudgetLines(tx *gorm.DB, kind string, raw []byte, plan []plannedLine, quoteID string) ([]BudgetLine, int64, error) {
	lines := make([]BudgetLine, 0, len(plan))
	var total int64
	for _, p := range plan {
		if p.stage == mediakit.Stage {
			line, err := mediaLine(tx, quoteID, p.name)
			if err != nil || total > maxBudget-line.Price {
				return nil, 0, ErrInvalid
			}
			total += line.Price
			lines = append(lines, line)
			continue
		}
		var price creativestudio.StagePrice
		if err := tx.Where("stage = ?", p.stage).Take(&price).Error; err != nil {
			return nil, 0, ErrInvalid
		}
		if price.Amount < 0 || price.Amount > maxBudget || price.Version < 1 || total > maxBudget-price.Amount {
			return nil, 0, ErrInvalid
		}
		line := BudgetLine{QuoteID: quoteID, Name: p.name, Stage: p.stage, Price: price.Amount, PriceVersion: price.Version, Status: "pending"}
		if p.stage != "local_compose" {
			var model creativestudio.StageModel
			if err := tx.Where("stage = ? AND verified = ?", p.stage, true).Take(&model).Error; err != nil || model.Version < 1 || model.Model == "" || model.Endpoint == "" || model.EncryptedKey == "" {
				return nil, 0, ErrInvalid
			}
			if _, ok := segmentIndexFromLine(p.name, "replica-video-"); ok && !validReplicaModel(p.stage, model.Model) {
				return nil, 0, &sub2APIVideoValidationError{message: "整片复刻需要在后台配置并验证 Seedance 2.5 标准版视频模型"}
			}
			if err := validateSub2APIVideoQuote(kind, raw, model.VideoProtocol, p.name, p.stage); err != nil {
				return nil, 0, err
			}
			line.Model, line.ModelVersion = model.Model, model.Version
		}
		total += price.Amount
		lines = append(lines, line)
	}
	return lines, total, nil
}

func truncateUTF8(value string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(value) <= maxBytes {
		return value
	}
	cut := 0
	for index := range value {
		if index > maxBytes {
			break
		}
		cut = index
	}
	if cut == 0 {
		return ""
	}
	return value[:cut]
}

func referenceSegmentNote(index, count, segDuration, startSec, endSec, total int) string {
	return fmt.Sprintf("\n\n【长视频分段生成】本请求只生成新片的第 %d/%d 段（约 %d-%d 秒，本段 %d 秒，全片 %d 秒）。请保持人物、产品、场景、光线和镜头语言与其它分段一致，确保首尾画面自然衔接；不要添加字幕、水印或额外片头片尾。", index+1, count, startSec, endSec, segDuration, total)
}

func editSegmentNote(index, count, segDuration, startSec, endSec int) string {
	return fmt.Sprintf("\n\n【长视频分段编辑】本请求只处理原视频的第 %d/%d 段（约 %d-%d 秒，本段 %d 秒）。请仅修改这一段中需要替换的产品画面，保持人物、产品、光线、场景、镜头运动和整体风格与前后段一致；保留原片自带的字幕与花字，不要添加水印、转场、片头片尾或额外镜头。", index+1, count, startSec, endSec, segDuration)
}

func segmentPrompt(base, note string) string {
	return truncateUTF8(base, 12000-len(note)) + note
}

func segmentBounds(segments []int) [][2]int {
	bounds := make([][2]int, len(segments))
	start := 0
	for i, duration := range segments {
		bounds[i] = [2]int{start, start + duration}
		start += duration
	}
	return bounds
}

func segmentIndexFromLine(lineName, prefix string) (int, bool) {
	if !strings.HasPrefix(lineName, prefix) {
		return 0, false
	}
	suffix := strings.TrimPrefix(lineName, prefix)
	if len(suffix) != 2 {
		return 0, false
	}
	index := 0
	for _, ch := range suffix {
		if ch < '0' || ch > '9' {
			return 0, false
		}
		index = index*10 + int(ch-'0')
	}
	if index < 1 {
		return 0, false
	}
	return index - 1, true
}

func isReferenceNewLine(lineName string) bool {
	return lineName == "reference-new" || func() bool { _, ok := segmentIndexFromLine(lineName, "reference-new-"); return ok }()
}

func isReferenceEditLine(lineName string) bool {
	if lineName == "reference-edit" {
		return true
	}
	_, ok := segmentIndexFromLine(lineName, "reference-edit-")
	return ok
}
