package oneclick

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"infinite-canvas/backend/internal/creativestudio"
)

// Long video policy: every source or generated duration above 30 seconds is
// split into deterministic whole-second segments. A single provider call never
// receives more than 15 seconds, and completed segments stay committed so a
// retry only re-runs missing or failed work.
const (
	maxLongVideoSec   = 180
	segmentMinSec     = 4
	segmentMaxSec     = 15
	longVideoBoundary = 30
	maxLongSegments   = 12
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

type videoPlan struct {
	Lines        []plannedLine
	Mode         string
	TotalSeconds int
	Segments     []int
	EditDuration float64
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
func resolveVideoPlan(ctx context.Context, owner, kind string, raw json.RawMessage, assets AssetGuard) (videoPlan, error) {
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
		ReferenceMode  string   `json:"referenceMode"`
		ReferenceVideo string   `json:"referenceVideo"`
		AvatarRef      string   `json:"avatarRef"`
		ProductRefs    []string `json:"productRefs"`
		AudioRefs      []string `json:"audioRefs"`
		Duration       int      `json:"duration"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return plan, ErrInvalid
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

// ResumePreview describes the steps that a failed ad-reference task may still
// execute without charging completed segments again.
type ResumePreview struct {
	Available bool         `json:"available"`
	Total     int64        `json:"total"`
	Lines     []BudgetLine `json:"lines,omitempty"`
}

func (s *BudgetService) ResumePreview(ctx context.Context, owner, jobID string) (ResumePreview, error) {
	if s == nil || !identity.MatchString(owner) || !identity.MatchString(jobID) {
		return ResumePreview{}, ErrInvalid
	}
	job, err := s.queue.Get(ctx, owner, jobID)
	if err != nil {
		return ResumePreview{}, err
	}
	if job.Kind != "ad-reference" || job.Status != "failed" {
		return ResumePreview{}, ErrConflict
	}
	plan, err := resolveVideoPlan(ctx, owner, job.Kind, json.RawMessage(job.Input), s.assets)
	if err != nil {
		return ResumePreview{}, err
	}
	preview := ResumePreview{}
	err = s.queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&BudgetQuote{}).Where("job_id = ? AND owner = ? AND status = ?", job.ID, owner, "reserved").Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrConflict
		}
		missing, err := missingPlanLines(tx, job, plan)
		if err != nil {
			return err
		}
		lines, total, err := buildBudgetLines(tx, job.Kind, []byte(job.Input), missing, "")
		if err != nil {
			return err
		}
		preview = ResumePreview{Available: len(lines) > 0, Total: total, Lines: lines}
		return nil
	})
	if err != nil {
		return ResumePreview{}, err
	}
	return preview, nil
}

func missingPlanLines(tx *gorm.DB, job *Job, plan videoPlan) ([]plannedLine, error) {
	var steps []Step
	if err := tx.Where("job_id = ? AND owner = ?", job.ID, job.Owner).Find(&steps).Error; err != nil {
		return nil, err
	}
	ready := make(map[string]bool, len(steps))
	failed := make(map[string]bool)
	for _, step := range steps {
		switch step.Status {
		case "ready":
			ready[step.Name] = true
		case "failed":
			failed[step.Name] = true
		default:
			// Unknown upstream outcomes must be reconciled first.
			return nil, ErrSubmissionUncertain
		}
	}
	missing := make([]plannedLine, 0, len(plan.Lines))
	missingNames := make(map[string]bool)
	for _, line := range plan.Lines {
		if ready[line.name] {
			continue
		}
		missing = append(missing, line)
		missingNames[line.name] = true
	}
	for name := range failed {
		if !missingNames[name] {
			return nil, ErrConflict
		}
	}
	if len(missing) == 0 {
		return nil, ErrConflict
	}
	return missing, nil
}

// Resume re-prices and atomically reserves only the missing plan steps of a
// failed ad-reference task, then requeues the same job. Completed segments are
// left committed on the earlier settled quote and are reused by the executor.
func (s *BudgetService) Resume(ctx context.Context, owner, jobID string) (*Job, error) {
	if s == nil || !identity.MatchString(owner) || !identity.MatchString(jobID) {
		return nil, ErrInvalid
	}
	job, err := s.queue.Get(ctx, owner, jobID)
	if err != nil {
		return nil, err
	}
	if job.Kind != "ad-reference" || job.Status != "failed" {
		return nil, ErrConflict
	}
	plan, err := resolveVideoPlan(ctx, owner, job.Kind, json.RawMessage(job.Input), s.assets)
	if err != nil {
		return nil, err
	}
	var resumed *Job
	err = s.queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current Job
		if err := tx.Where("id = ? AND owner = ?", job.ID, owner).Take(&current).Error; err != nil {
			return ErrNotFound
		}
		if current.Kind != "ad-reference" || current.Status != "failed" {
			return ErrConflict
		}
		if err := checkActiveJobLimit(tx, owner, current.ID); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&BudgetQuote{}).Where("job_id = ? AND owner = ? AND status = ?", current.ID, owner, "reserved").Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrConflict
		}
		missing, err := missingPlanLines(tx, &current, plan)
		if err != nil {
			return err
		}
		now := s.queue.now()
		quote := BudgetQuote{ID: uuid.NewString(), Owner: owner, Kind: current.Kind, Input: current.Input, Status: "reserved", JobID: current.ID, CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(15 * time.Minute)}
		lines, total, err := buildBudgetLines(tx, current.Kind, []byte(current.Input), missing, quote.ID)
		if err != nil {
			return err
		}
		quote.Total = total
		res := tx.Model(&Job{}).Where("id = ? AND owner = ? AND status = ?", current.ID, owner, "failed").Updates(map[string]any{"status": "queued", "error": "", "lease_token": "", "lease_until": nil, "updated_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrConflict
		}
		debit := tx.Model(&creativestudio.Account{}).Where("id = ? AND disabled = ? AND credits >= ?", owner, false, total).UpdateColumn("credits", gorm.Expr("credits - ?", total))
		if debit.Error != nil {
			return debit.Error
		}
		if debit.RowsAffected != 1 {
			return creativestudio.ErrInsufficientCredits
		}
		if err := tx.Create(&quote).Error; err != nil {
			return err
		}
		if err := tx.Create(&lines).Error; err != nil {
			return err
		}
		if total > 0 {
			if err := tx.Create(&creativestudio.Ledger{ID: "budget-retry-debit:" + quote.ID, AccountID: owner, ActorID: "system", Delta: -total, Reason: "generation_budget_retry", CreatedAt: now}).Error; err != nil {
				return err
			}
		}
		names := make([]string, 0, len(missing))
		for _, line := range missing {
			names = append(names, line.name)
		}
		if err := tx.Where("job_id = ? AND owner = ? AND status = ? AND name IN ?", current.ID, owner, "failed", names).Delete(&Step{}).Error; err != nil {
			return err
		}
		if err := tx.Create(&HistoryRecord{ID: uuid.NewString(), JobID: current.ID, Owner: owner, Stage: current.Stage, Status: "retry_requested", Message: "补跑未完成步骤", CreatedAt: now}).Error; err != nil {
			return err
		}
		current.Status = "queued"
		current.Error = ""
		current.LeaseToken = ""
		current.LeaseUntil = nil
		current.UpdatedAt = now
		resumed = &current
		return nil
	})
	if err != nil {
		return nil, err
	}
	return resumed, nil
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
	return fmt.Sprintf("\n\n【长视频分段编辑】本请求只处理原视频的第 %d/%d 段（约 %d-%d 秒，本段 %d 秒）。请仅修改这一段的画面内容，保持人物、产品、光线、场景、镜头运动和整体风格与前后段一致；不要添加字幕、水印、转场或额外镜头。", index+1, count, startSec, endSec, segDuration)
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
