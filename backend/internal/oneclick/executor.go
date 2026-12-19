package oneclick

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

// Only a confirmed, non-billable provider failure permits an automatic refund.
var ErrDefiniteFailure = errors.New("confirmed_nonbillable_failure")
var ErrSubmissionUncertain = errors.New("submission_needs_reconciliation")
var errDiagnosticPersistence = errors.New("upstream_diagnostic_persistence_failed")

type upstreamStageFailure struct {
	stage, code string
	sync        bool
}

func (*upstreamStageFailure) Error() string { return "upstream task failed; reconciliation required" }
func (*upstreamStageFailure) Unwrap() error { return ErrSubmissionUncertain }

type AssetGuard interface {
	VerifyOwned(context.Context, string, []string) error
}
type CreditPort interface {
	ReserveGeneration(context.Context, string, string, int64) error
	FinishGeneration(context.Context, string, string, bool) error
}
type PricePort interface {
	Price(context.Context, string) (int64, error)
}
type StageRequest struct {
	JobID, Owner, Kind, Step, IdempotencyKey string
	Model                                    ResolvedModel
	Prompt                                   string
	References                               []string
	Duration                                 int
	Ratio, Resolution                        string
	Input                                    json.RawMessage
	SystemPrompt                             string
	// SourceVideo overrides input.referenceVideo for internally split edit segments.
	SourceVideo string
	BeforeSend  func(context.Context) error
}

// Submit must return as soon as an upstream task ID is available. Await must
// persist any returned media through the account-scoped asset service.
type StageProvider interface {
	Submit(context.Context, StageRequest) (string, error)
	Await(context.Context, StageRequest, string) (string, error)
}

// Compose must create an owner-scoped TOS resource and must not overwrite its
// inputs; a crash or unknown result requires reconciliation.
type CompositionPort interface {
	Compose(context.Context, string, string, []string, string) (string, error)
}
type Executor struct {
	Queue    *Queue
	Budget   *BudgetService
	Models   ModelResolver
	Assets   AssetGuard
	Credits  CreditPort
	Prices   PricePort
	Provider StageProvider
	Composer CompositionPort
	// EditPlanner must match the BudgetService planner so execution resolves
	// the same hit-based segment plan that was quoted.
	EditPlanner EditHitPlanner
}

type DramaCharacter struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Appearance string `json:"appearance"`
	Persona    string `json:"persona"`
}
type DramaSegment struct {
	Scene    string   `json:"scene"`
	Action   string   `json:"action"`
	Dialogue string   `json:"dialogue"`
	Cast     []string `json:"cast"`
	Product  bool     `json:"product"`
	Duration int      `json:"durationSec"`
}
type DramaScript struct {
	Title            string           `json:"title"`
	Setting          string           `json:"setting"`
	SceneImagePrompt string           `json:"sceneImagePrompt"`
	Characters       []DramaCharacter `json:"characters"`
	Segments         []DramaSegment   `json:"segments"`
}
type DramaExisting struct {
	Characters map[string]string `json:"characters"`
	Scene      string            `json:"scene"`
	Shots      []string          `json:"shots"`
}

type Step struct {
	JobID         string `gorm:"primaryKey;size:36"`
	Name          string `gorm:"primaryKey;size:64"`
	Owner         string `gorm:"not null;index;size:128"`
	Status        string `gorm:"not null;size:24"`
	Model         string `gorm:"size:128"`
	ModelVersion  int64
	Amount        int64
	ReservationID string `gorm:"size:64"`
	ExternalID    string `gorm:"size:256"`
	ResourceID    string `gorm:"size:128"`
	TextOutput    string `gorm:"type:text"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func isTextStage(stage string) bool {
	switch stage {
	case "general_text", "drama_draft", "drama_review", "drama_rewrite", "skit_draft", "skit_review":
		return true
	}
	return false
}

func (Step) TableName() string { return "creative_oneclick_steps" }
func (e *Executor) prepare(ctx context.Context, job *Job, name string, model ResolvedModel, amount int64, reservationID string) (*Step, error) {
	var step Step
	err := e.Queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := &Queue{db: tx, now: e.Queue.now}
		if err := q.transition(ctx, job.ID, job.LeaseToken, map[string]any{"stage": name}); err != nil {
			return err
		}
		err := tx.Where("job_id = ? AND name = ? AND owner = ?", job.ID, name, job.Owner).Take(&step).Error
		if err == nil {
			if step.Status == "ready" {
				return nil
			}
			return ErrSubmissionUncertain
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		now := e.Queue.now()
		if e.Budget != nil {
			if err := e.beginBudgetStep(tx, job, name, model, amount); err != nil {
				return err
			}
		}
		step = Step{JobID: job.ID, Name: name, Owner: job.Owner, Status: "submitting", Model: model.Model, ModelVersion: model.Version, Amount: amount, ReservationID: reservationID, CreatedAt: now, UpdatedAt: now}
		return tx.Create(&step).Error
	})
	if err != nil {
		return nil, err
	}
	return &step, nil
}
func (e *Executor) stage(ctx context.Context, job *Job, name, stage, prompt string, refs []string, duration int, ratio, resolution string) (string, error) {
	return e.stageSource(ctx, job, name, stage, prompt, refs, duration, ratio, resolution, "")
}

func (e *Executor) stageSource(ctx context.Context, job *Job, name, stage, prompt string, refs []string, duration int, ratio, resolution, sourceVideo string) (string, error) {
	var active int64
	if err := e.Queue.db.WithContext(ctx).Model(&Job{}).Where("id = ? AND owner = ? AND status = ? AND lease_token = ? AND lease_until > ?", job.ID, job.Owner, "running", job.LeaseToken, e.Queue.now()).Count(&active).Error; err != nil || active != 1 {
		return "", ErrSubmissionUncertain
	}
	var existing Step
	err := e.Queue.db.WithContext(ctx).Where("job_id = ? AND name = ? AND owner = ?", job.ID, name, job.Owner).Take(&existing).Error
	if err == nil && existing.Status == "ready" {
		if !isTextStage(stage) {
			if err = e.Assets.VerifyOwned(ctx, job.Owner, []string{existing.ResourceID}); err != nil {
				return "", ErrSubmissionUncertain
			}
		}
		if existing.Amount > 0 || e.Budget != nil {
			if err = e.commitStep(ctx, job, name); err != nil {
				return "", ErrSubmissionUncertain
			}
		}
		if isTextStage(stage) {
			return existing.TextOutput, nil
		}
		return existing.ResourceID, nil
	}
	if err == nil && existing.Status == "failed" {
		if existing.Amount > 0 || e.Budget != nil {
			if err = e.refundStep(ctx, job, name); err != nil {
				return "", ErrSubmissionUncertain
			}
		}
		return "", ErrDefiniteFailure
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}
	lookupErr := err
	model, err := e.Models.Resolve(ctx, stage)
	if err != nil {
		if lookupErr == nil {
			return "", ErrSubmissionUncertain
		}
		return "", fmt.Errorf("%w: model unavailable", ErrDefiniteFailure)
	}
	req := StageRequest{JobID: job.ID, Owner: job.Owner, Kind: job.Kind, Step: name, IdempotencyKey: job.ID + ":" + name, Model: model, Prompt: prompt, References: refs, Duration: duration, Ratio: ratio, Resolution: resolution, Input: json.RawMessage(job.Input), SystemPrompt: scriptSystemPromptForJob(stage, json.RawMessage(job.Input)), SourceVideo: sourceVideo}
	req.BeforeSend = func(ctx context.Context) error { return e.beforeModelSend(ctx, job, name, stage, model) }
	var frozen BudgetLine
	if e.Budget != nil {
		_, frozen, err = e.budgetStep(ctx, job, name, stage, model)
		if err != nil {
			return "", ErrSubmissionUncertain
		}
	}
	externalID := ""
	if lookupErr == nil && existing.Status == "submitted" {
		if existing.Model != model.Model || existing.ModelVersion != model.Version {
			return "", ErrSubmissionUncertain
		}
		externalID = existing.ExternalID
	} else if lookupErr == nil {
		return "", ErrSubmissionUncertain
	} else {
		if err := prepareVideoStage(&req); err != nil {
			return "", err
		}
		var amount int64
		var priceErr error
		if e.Budget != nil {
			amount = frozen.Price
		} else {
			amount, priceErr = e.Prices.Price(ctx, stage)
		}
		if priceErr != nil || amount < 0 {
			return "", fmt.Errorf("%w: price unavailable", ErrDefiniteFailure)
		}
		sum := sha256.Sum256([]byte(job.ID + ":" + name))
		reservationID := hex.EncodeToString(sum[:])
		step, err := e.prepare(ctx, job, name, model, amount, reservationID)
		if err != nil {
			return "", err
		}
		if step.Status == "ready" {
			if !isTextStage(stage) {
				if err = e.Assets.VerifyOwned(ctx, job.Owner, []string{step.ResourceID}); err != nil {
					return "", ErrSubmissionUncertain
				}
			}
			if err = e.commitStep(ctx, job, name); err != nil {
				return "", ErrSubmissionUncertain
			}
			if isTextStage(stage) {
				return step.TextOutput, nil
			}
			return step.ResourceID, nil
		}
		if amount > 0 && e.Budget == nil {
			if err = e.Credits.ReserveGeneration(ctx, job.Owner, reservationID, amount); err != nil {
				return "", ErrSubmissionUncertain
			}
		}
		if err = e.ensureLease(ctx, job); err != nil {
			return "", ErrSubmissionUncertain
		}
		externalID, err = e.Provider.Submit(ctx, req)
		if err != nil {
			var failure *upstreamFailure
			if errors.As(err, &failure) {
				return "", &upstreamStageFailure{stage: name, code: failure.code, sync: failure.sync}
			}
			if errors.Is(err, ErrDefiniteFailure) {
				if e.markStageFailed(ctx, job, name) != nil || e.refundStep(ctx, job, name) != nil {
					return "", ErrSubmissionUncertain
				}
			}
			return "", err
		}
		if !externalIdentity.MatchString(externalID) {
			return "", ErrSubmissionUncertain
		}
		err = e.Queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			q := &Queue{db: tx, now: e.Queue.now}
			if err := q.CheckpointExternal(ctx, job.ID, job.LeaseToken, name, externalID); err != nil {
				return err
			}
			updated := tx.Model(&Step{}).Where("job_id = ? AND name = ? AND owner = ? AND status = ?", job.ID, name, job.Owner, "submitting").Updates(map[string]any{"status": "submitted", "external_id": externalID, "updated_at": e.Queue.now()})
			if updated.Error != nil {
				return updated.Error
			}
			if updated.RowsAffected != 1 {
				return ErrConflict
			}
			return nil
		})
		if err != nil {
			return "", ErrSubmissionUncertain
		}
	}
	resourceID, err := e.Provider.Await(ctx, req, externalID)
	if err != nil {
		var failure *upstreamFailure
		if errors.As(err, &failure) {
			return "", &upstreamStageFailure{stage: name, code: failure.code, sync: failure.sync}
		}
		if errors.Is(err, ErrDefiniteFailure) {
			if e.markStageFailed(ctx, job, name) != nil || e.refundStep(ctx, job, name) != nil {
				return "", ErrSubmissionUncertain
			}
		}
		return "", err
	}
	isText := isTextStage(stage)
	if isText {
		if len(resourceID) > 128<<10 {
			return "", ErrSubmissionUncertain
		}
	} else {
		if !identity.MatchString(resourceID) {
			return "", ErrSubmissionUncertain
		}
		if err = e.Assets.VerifyOwned(ctx, job.Owner, []string{resourceID}); err != nil {
			return "", ErrSubmissionUncertain
		}
	}
	err = e.Queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := &Queue{db: tx, now: e.Queue.now}
		if err := q.transition(ctx, job.ID, job.LeaseToken, map[string]any{"stage": name, "external_id": externalID}); err != nil {
			return err
		}
		updates := map[string]any{"status": "ready", "updated_at": e.Queue.now()}
		if isText {
			updates["text_output"] = resourceID
		} else {
			updates["resource_id"] = resourceID
		}
		updated := tx.Model(&Step{}).Where("job_id = ? AND name = ? AND owner = ? AND status = ?", job.ID, name, job.Owner, "submitted").Updates(updates)
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrConflict
		}
		return nil
	})
	if err != nil {
		return "", ErrSubmissionUncertain
	}
	if err = e.commitStep(ctx, job, name); err != nil {
		return "", ErrSubmissionUncertain
	}
	return resourceID, nil
}

func (e *Executor) ensureLease(ctx context.Context, job *Job) error {
	var n int64
	err := e.Queue.db.WithContext(ctx).Model(&Job{}).Where("id = ? AND owner = ? AND status = ? AND lease_token = ? AND lease_until > ?", job.ID, job.Owner, "running", job.LeaseToken, e.Queue.now()).Count(&n).Error
	if err != nil || n != 1 {
		return ErrConflict
	}
	return nil
}

func (e *Executor) commitStep(ctx context.Context, job *Job, name string) error {
	if e.Budget != nil {
		return e.finishBudgetStep(ctx, job, name, "committed")
	}
	var step Step
	if err := e.Queue.db.WithContext(ctx).Where("job_id = ? AND owner = ? AND name = ?", job.ID, job.Owner, name).Take(&step).Error; err != nil {
		return err
	}
	if step.Amount == 0 {
		return nil
	}
	return e.Credits.FinishGeneration(ctx, job.Owner, step.ReservationID, true)
}
func (e *Executor) refundStep(ctx context.Context, job *Job, name string) error {
	if e.Budget != nil {
		return e.finishBudgetStep(ctx, job, name, "refunded")
	}
	var step Step
	if err := e.Queue.db.WithContext(ctx).Where("job_id = ? AND owner = ? AND name = ?", job.ID, job.Owner, name).Take(&step).Error; err != nil {
		return err
	}
	if step.Amount == 0 {
		return nil
	}
	return e.Credits.FinishGeneration(ctx, job.Owner, step.ReservationID, false)
}

func (e *Executor) markStageFailed(ctx context.Context, job *Job, name string) error {
	return e.Queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := &Queue{db: tx, now: e.Queue.now}
		if err := q.transition(ctx, job.ID, job.LeaseToken, map[string]any{"stage": name}); err != nil {
			return err
		}
		result := tx.Model(&Step{}).Where("job_id = ? AND owner = ? AND name = ? AND status IN ?", job.ID, job.Owner, name, []string{"submitting", "submitted"}).Updates(map[string]any{"status": "failed", "updated_at": e.Queue.now()})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrConflict
		}
		return nil
	})
}

// RunClaimed implements the original marketing and skit worker steps using
// account-scoped resource IDs. No model or price may be supplied by the user.
func (e *Executor) RunClaimed(ctx context.Context, job *Job) error {
	err := e.runClaimed(ctx, job)
	if e != nil && e.Budget != nil && job != nil {
		current, getErr := e.Queue.Get(context.WithoutCancel(ctx), job.Owner, job.ID)
		if getErr != nil {
			return errors.Join(err, getErr)
		}
		if current.Status == "completed" || current.Status == "failed" {
			var quote BudgetQuote
			if findErr := e.Queue.db.Where("job_id = ? AND owner = ? AND status = ?", job.ID, job.Owner, "reserved").Take(&quote).Error; findErr != nil {
				return errors.Join(err, findErr)
			}
			if releaseErr := e.Budget.release(context.WithoutCancel(ctx), job.Owner, quote.ID); releaseErr != nil {
				return errors.Join(err, releaseErr)
			}
		}
	}
	return err
}

func (e *Executor) runClaimed(ctx context.Context, job *Job) error {
	if e == nil || e.Queue == nil || e.Models == nil || e.Assets == nil || e.Credits == nil || e.Prices == nil || e.Provider == nil || job == nil || job.Status != "running" {
		return ErrInvalid
	}
	actual, err := e.Queue.Get(ctx, job.Owner, job.ID)
	if err != nil || actual.Status != "running" || actual.LeaseToken != job.LeaseToken || actual.LeaseUntil == nil || !actual.LeaseUntil.After(e.Queue.now()) {
		return ErrConflict
	}
	job = actual
	if err := e.Queue.db.AutoMigrate(&Step{}); err != nil {
		return err
	}
	var in struct {
		Plan struct {
			Idea               string `json:"idea"`
			ProductImagePrompt string `json:"productImagePrompt"`
			VideoPrompt        string `json:"videoPrompt"`
			Ratio              string `json:"ratio"`
		} `json:"plan"`
		ProductRefs     []string      `json:"productRefs"`
		AvatarRef       string        `json:"avatarRef"`
		ExistingImage   string        `json:"existingImage"`
		PromptOverride  string        `json:"promptOverride"`
		VideoPrompt     string        `json:"videoPrompt"`
		Duration        int           `json:"duration"`
		Resolution      string        `json:"resolution"`
		ReferenceVideo  string        `json:"referenceVideo"`
		ReferenceVideos []string      `json:"referenceVideos"`
		ReferenceMode   string        `json:"referenceMode"`
		AudioRefs       []string      `json:"audioRefs"`
		NewVoice        bool          `json:"newVoice"`
		VoiceText       string        `json:"voiceText"`
		ProductNote     string        `json:"productNote"`
		ExtraNote       string        `json:"extraNote"`
		Mode            string        `json:"mode"`
		Text            string        `json:"text"`
		Style           string        `json:"style"`
		Segments        int           `json:"segments"`
		Script          DramaScript   `json:"script"`
		Existing        DramaExisting `json:"existing"`
		Operation       string        `json:"operation"`
		Target          string        `json:"target"`
		Ratio           string        `json:"ratio"`
	}
	if json.Unmarshal([]byte(job.Input), &in) != nil || len(in.ProductRefs) > 4 {
		return e.failBeforeCharge(ctx, job)
	}
	refs := append([]string{}, in.ProductRefs...)
	refs = append(refs, in.ReferenceVideos...)
	refs = append(refs, in.AudioRefs...)
	if in.AvatarRef != "" {
		refs = append(refs, in.AvatarRef)
	}
	if in.ExistingImage != "" {
		refs = append(refs, in.ExistingImage)
	}
	if in.ReferenceVideo != "" {
		refs = append(refs, in.ReferenceVideo)
	}
	if job.Kind == "drama-studio" && in.Mode != "script" {
		for _, id := range in.Existing.Characters {
			if id != "" {
				refs = append(refs, id)
			}
		}
		if in.Existing.Scene != "" {
			refs = append(refs, in.Existing.Scene)
		}
		for _, id := range in.Existing.Shots {
			if id != "" {
				refs = append(refs, id)
			}
		}
	}
	for _, id := range refs {
		if !identity.MatchString(id) {
			return e.failBeforeCharge(ctx, job)
		}
	}
	if err := e.Assets.VerifyOwned(ctx, job.Owner, refs); err != nil {
		return e.failBeforeCharge(ctx, job)
	}
	isScript := in.Mode == "script" && (job.Kind == "drama-studio" || job.Kind == "ad-skit")
	if job.Kind != "ad-skit" && job.Kind != "marketing-studio" && job.Kind != "ad-reference" && job.Kind != "drama-studio" && job.Kind != "voice-only" {
		return e.failBeforeCharge(ctx, job)
	}
	if isScript && strings.TrimSpace(in.Text) == "" {
		return e.failBeforeCharge(ctx, job)
	}
	if job.Kind == "voice-only" && (strings.TrimSpace(in.Text) == "" || len(in.Text) > 1024 || len(refs) != 0) {
		return e.failBeforeCharge(ctx, job)
	}
	if isScript && (in.Segments < 0 || in.Segments == 1 || in.Segments > 8 || len(in.Text) > 64<<10 || len(in.Style) > 200) {
		return e.failBeforeCharge(ctx, job)
	}
	if job.Kind == "ad-skit" && !isScript && (in.Plan.VideoPrompt == "" || (len(in.ProductRefs) == 0 && in.Plan.ProductImagePrompt == "")) {
		return e.failBeforeCharge(ctx, job)
	}
	if job.Kind == "marketing-studio" && in.VideoPrompt == "" {
		return e.failBeforeCharge(ctx, job)
	}
	if job.Kind == "ad-reference" && in.ReferenceMode != "reference" {
		if in.ReferenceVideo == "" || len(in.ReferenceVideos) != 0 || len(in.ProductRefs) > 4 || len(in.AudioRefs) > 4 || (in.AvatarRef != "" && len(in.ProductRefs) > 3) || combineEditPrompt(in.ProductNote, in.ExtraNote) == "" || len(combineEditPrompt(in.ProductNote, in.ExtraNote)) > 12000 {
			return e.failBeforeCharge(ctx, job)
		}
	}
	if job.Kind == "drama-studio" && !isScript {
		if !validDrama(in.Script, in.Operation, in.Target) {
			return e.failBeforeCharge(ctx, job)
		}
		if (in.Operation == "" || in.Operation == "all" || in.Operation == "compose") && e.Composer == nil {
			return e.failBeforeCharge(ctx, job)
		}
	}
	var refPlan videoPlan
	if job.Kind == "ad-reference" {
		var planErr error
		refPlan, planErr = resolveVideoPlan(ctx, job.Owner, job.Kind, json.RawMessage(job.Input), e.Assets, e.EditPlanner)
		if planErr != nil {
			message := "任务参数或素材无效"
			var validation *sub2APIVideoValidationError
			if errors.As(planErr, &validation) && strings.TrimSpace(validation.Error()) != "" {
				message = validation.Error()
			}
			return e.failBeforeChargeMessage(ctx, job, message)
		}
	}
	var output string
	var dramaResult map[string]any
	if job.Kind == "voice-only" {
		output, err = e.stage(ctx, job, "voice", "voice_generate", in.Text, nil, 0, "", "")
	} else if isScript {
		output, err = e.runScript(ctx, job, in.Text, in.Style, in.Segments, refs)
	} else if job.Kind == "drama-studio" {
		dramaResult, err = e.runDrama(ctx, job, in.Script, in.Existing, in.ProductRefs, in.Operation, in.Target, in.Ratio, in.Resolution)
	} else if job.Kind == "ad-reference" {
		if refPlan.Mode == "reference" {
			videos := append([]string{}, in.ReferenceVideos...)
			if in.ReferenceVideo != "" {
				videos = append([]string{in.ReferenceVideo}, videos...)
			}
			media := append([]string{}, videos...)
			if in.AvatarRef != "" {
				media = append(media, in.AvatarRef)
			}
			media = append(media, in.ProductRefs...)
			basePrompt := in.ProductNote + "\n" + in.ExtraNote
			if len(refPlan.Segments) > 0 {
				output, err = e.runLongReference(ctx, job, refPlan, basePrompt, media, in.Ratio)
			} else {
				output, err = e.stage(ctx, job, "reference-new", "video_generate", basePrompt, media, in.Duration, in.Ratio, "720p")
			}
		} else if refPlan.HitMode {
			output, err = e.runReferenceEditHits(ctx, job, refPlan, in.ReferenceVideo, in.ProductRefs, in.AvatarRef, in.AudioRefs, in.NewVoice, in.VoiceText, in.ProductNote, in.ExtraNote)
		} else if len(refPlan.Segments) > 0 {
			output, err = e.runReferenceEditLong(ctx, job, refPlan, in.ReferenceVideo, in.ProductRefs, in.AvatarRef, in.AudioRefs, in.NewVoice, in.VoiceText, in.ProductNote, in.ExtraNote)
		} else {
			output, err = e.runReference(ctx, job, in.ReferenceVideo, in.ProductRefs, in.AvatarRef, in.AudioRefs, in.NewVoice, in.VoiceText, in.ProductNote, in.ExtraNote, in.Duration)
		}
	} else {
		output, err = e.run(ctx, job, in.Plan.ProductImagePrompt, in.Plan.VideoPrompt, in.Plan.Ratio, in.ProductRefs, in.AvatarRef, in.ExistingImage, in.PromptOverride, in.VideoPrompt, in.Duration, in.Resolution)
	}
	if err != nil {
		if errors.Is(err, ErrInvalidScriptOutput) {
			_ = e.Queue.Fail(ctx, job.ID, job.LeaseToken, "模型返回的剧本结构无效，请重新生成")
			return err
		}
		if errors.Is(err, ErrDefiniteFailure) {
			message := "生成步骤失败，未计费步骤已退回"
			var definite *definiteFailureError
			if errors.As(err, &definite) && strings.TrimSpace(definite.message) != "" {
				message = definite.message
			}
			_ = e.Queue.Fail(ctx, job.ID, job.LeaseToken, message)
			return err
		}
		var failure *upstreamStageFailure
		if errors.As(err, &failure) {
			if e.recordUpstreamFailure(ctx, job, failure) != nil {
				return errors.Join(ErrSubmissionUncertain, errDiagnosticPersistence)
			}
		} else {
			_ = e.Queue.transition(ctx, job.ID, job.LeaseToken, map[string]any{"status": "needs_attention", "error": uncertainJobMessage(err), "lease_token": "", "lease_until": nil})
		}
		return ErrSubmissionUncertain
	}
	var body []byte
	if isScript {
		body, _ = json.Marshal(map[string]any{"script": json.RawMessage(output)})
	} else if job.Kind == "drama-studio" {
		body, _ = json.Marshal(dramaResult)
	} else if job.Kind == "voice-only" {
		body, _ = json.Marshal(map[string]any{"audioResourceId": output})
	} else {
		body, _ = json.Marshal(map[string]any{"videoResourceId": output})
	}
	return e.Queue.Complete(ctx, job.ID, job.LeaseToken, body)
}

// uncertainJobMessage keeps reconciliation guidance stable while surfacing
// only server-owned diagnostic detail (fixed categories and safe status/codes).
func uncertainJobMessage(err error) string {
	message := "结果待核对，请勿重复提交"
	var uncertain *submissionUncertainError
	if !errors.As(err, &uncertain) {
		return message
	}
	detail := strings.TrimSpace(uncertain.detail)
	statusOK := uncertain.status >= 100 && uncertain.status <= 599
	switch {
	case statusOK && detail != "":
		return fmt.Sprintf("结果待核对（模型服务 HTTP %d，%s），请勿重复提交", uncertain.status, detail)
	case statusOK:
		return fmt.Sprintf("结果待核对（模型服务 HTTP %d），请勿重复提交", uncertain.status)
	case detail != "":
		return fmt.Sprintf("结果待核对（%s），请勿重复提交", detail)
	}
	return message
}

func (e *Executor) failBeforeCharge(ctx context.Context, job *Job) error {
	return e.failBeforeChargeMessage(ctx, job, "任务参数或素材无效")
}
func (e *Executor) failBeforeChargeMessage(ctx context.Context, job *Job, message string) error {
	message = strings.TrimSpace(message)
	if message == "" {
		message = "任务参数或素材无效"
	}
	_ = e.Queue.Fail(ctx, job.ID, job.LeaseToken, message)
	return ErrInvalid
}
func (e *Executor) run(ctx context.Context, job *Job, imagePrompt, skitVideo, ratio string, products []string, avatar, existing, override, videoPrompt string, duration int, resolution string) (string, error) {
	if job.Kind == "ad-skit" {
		refs := products
		if len(refs) == 0 {
			image, err := e.stage(ctx, job, "product-image", "image_generate", imagePrompt, nil, 0, "", "")
			if err != nil {
				return "", err
			}
			refs = []string{image}
		}
		return e.stage(ctx, job, "video", "video_generate", skitVideo, refs, 15, "", "")
	}
	first := existing
	if first == "" {
		refs := append([]string{}, products...)
		if avatar != "" {
			refs = append(refs, avatar)
		}
		stage := "image_generate"
		if len(refs) > 0 {
			stage = "image_edit"
		}
		image, err := e.stage(ctx, job, "first-frame", stage, override, refs, 0, ratio, resolution)
		if err != nil {
			return "", err
		}
		first = image
	}
	return e.stage(ctx, job, "video", "video_generate", videoPrompt, []string{first}, duration, ratio, resolution)
}

// runReference edits the original video once and optionally adds new speech.
func (e *Executor) runReference(ctx context.Context, job *Job, video string, products []string, avatar string, audios []string, newVoice bool, voiceText, productNote, extraNote string, duration int) (string, error) {
	refs := []string{video}
	if avatar != "" {
		refs = append(refs, avatar)
	}
	refs = append(refs, products...)
	refs = append(refs, audios...)
	final, err := e.stage(ctx, job, "reference-edit", "video_edit", combineEditPrompt(productNote, extraNote), refs, duration, "", "")
	if err != nil {
		return "", err
	}
	if newVoice {
		return e.applyReferenceVoice(ctx, job, final, products, avatar, voiceText, productNote, extraNote, duration)
	}
	return final, nil
}

func (e *Executor) runScript(ctx context.Context, job *Job, text, style string, segments int, refs []string) (string, error) {
	requirements := map[string]any{"topic_or_product": text, "style": style}
	if segments > 0 {
		requirements["targetSegments"] = segments
	}
	input, _ := json.Marshal(map[string]any{"requirements": requirements})
	draftStage, reviewStage := "skit_draft", "skit_review"
	if job.Kind == "drama-studio" {
		draftStage, reviewStage = "drama_draft", "drama_review"
	}
	draft, err := e.stage(ctx, job, "script-draft", draftStage, string(input), refs, 0, "", "")
	if err != nil {
		return "", err
	}
	if job.Kind == "drama-studio" {
		draft, err = validDramaOutput(draft, segments)
	} else {
		draft, err = validSkitOutput(draft)
	}
	if err != nil {
		return "", err
	}
	reviewInput, _ := json.Marshal(map[string]any{"requirements": requirements, "draft": json.RawMessage(draft)})
	reviewed, err := e.stage(ctx, job, "script-review", reviewStage, string(reviewInput), refs, 0, "", "")
	if err != nil {
		return "", err
	}
	if job.Kind != "drama-studio" {
		return validSkitOutput(reviewed)
	}
	critique, err := validCritique(reviewed)
	if err != nil {
		return "", err
	}
	rewriteInput, _ := json.Marshal(map[string]any{"requirements": requirements, "draft": json.RawMessage(draft), "critique": json.RawMessage(critique)})
	rewritten, err := e.stage(ctx, job, "script-rewrite", "drama_rewrite", string(rewriteInput), refs, 0, "", "")
	if err != nil {
		return "", err
	}
	return validDramaOutput(rewritten, segments)
}

func validDrama(script DramaScript, operation, target string) bool {
	if len(script.Characters) > 12 || len(script.Segments) == 0 || len(script.Segments) > 24 {
		return false
	}
	keys := map[string]bool{}
	for _, person := range script.Characters {
		if !identity.MatchString(person.Key) || len(person.Key) > 48 || keys[person.Key] {
			return false
		}
		keys[person.Key] = true
	}
	for _, segment := range script.Segments {
		for _, key := range segment.Cast {
			if !keys[key] {
				return false
			}
		}
	}
	switch operation {
	case "", "all", "assets", "scene", "compose":
		return true
	case "character":
		return keys[target]
	case "shot":
		index, err := strconv.Atoi(target)
		return err == nil && index >= 0 && index < len(script.Segments)
	default:
		return false
	}
}
func (e *Executor) compose(ctx context.Context, job *Job, shots []string, ratio string) (string, error) {
	var old Step
	err := e.Queue.db.WithContext(ctx).Where("job_id = ? AND owner = ? AND name = ?", job.ID, job.Owner, "compose").Take(&old).Error
	if err == nil {
		if old.Status == "ready" {
			if err = e.Assets.VerifyOwned(ctx, job.Owner, []string{old.ResourceID}); err != nil {
				return "", ErrSubmissionUncertain
			}
			if old.Amount > 0 || e.Budget != nil {
				if err = e.commitStep(ctx, job, "compose"); err != nil {
					return "", ErrSubmissionUncertain
				}
			}
			return old.ResourceID, nil
		}
		return "", ErrSubmissionUncertain
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}
	var amount int64
	var priceErr error
	if e.Budget != nil {
		_, line, err := e.budgetStep(ctx, job, "compose", "local_compose", ResolvedModel{})
		if err != nil {
			return "", ErrSubmissionUncertain
		}
		amount = line.Price
	} else {
		amount, priceErr = e.Prices.Price(ctx, "local_compose")
	}
	if priceErr != nil || amount < 0 {
		return "", ErrDefiniteFailure
	}
	sum := sha256.Sum256([]byte(job.ID + ":compose"))
	reservationID := hex.EncodeToString(sum[:])
	if _, err = e.prepare(ctx, job, "compose", ResolvedModel{Model: "local-ffmpeg", Version: 1}, amount, reservationID); err != nil {
		return "", err
	}
	if amount > 0 && e.Budget == nil {
		if err = e.Credits.ReserveGeneration(ctx, job.Owner, reservationID, amount); err != nil {
			return "", ErrSubmissionUncertain
		}
	}
	if err = e.ensureLease(ctx, job); err != nil {
		return "", ErrSubmissionUncertain
	}
	resource, err := e.Composer.Compose(ctx, job.Owner, job.ID, shots, ratio)
	if err != nil {
		return "", err
	}
	if !identity.MatchString(resource) || e.Assets.VerifyOwned(ctx, job.Owner, []string{resource}) != nil {
		return "", ErrSubmissionUncertain
	}
	err = e.Queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := &Queue{db: tx, now: e.Queue.now}
		if err := q.transition(ctx, job.ID, job.LeaseToken, map[string]any{"stage": "compose"}); err != nil {
			return err
		}
		result := tx.Model(&Step{}).Where("job_id = ? AND owner = ? AND name = ? AND status = ?", job.ID, job.Owner, "compose", "submitting").Updates(map[string]any{"status": "ready", "resource_id": resource, "updated_at": e.Queue.now()})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrConflict
		}
		return nil
	})
	if err != nil {
		return "", ErrSubmissionUncertain
	}
	if err = e.commitStep(ctx, job, "compose"); err != nil {
		return "", ErrSubmissionUncertain
	}
	return resource, nil
}
func (e *Executor) runDrama(ctx context.Context, job *Job, script DramaScript, existing DramaExisting, products []string, operation, target, ratio, resolution string) (map[string]any, error) {
	if operation == "" {
		operation = "all"
	}
	characters := map[string]string{}
	for _, p := range script.Characters {
		characters[p.Key] = existing.Characters[p.Key]
	}
	scene := existing.Scene
	shots := make([]string, len(script.Segments))
	copy(shots, existing.Shots)
	for _, p := range script.Characters {
		if operation != "all" && operation != "assets" && !(operation == "character" && p.Key == target) {
			continue
		}
		if characters[p.Key] == "" || operation == "character" {
			prompt := fmt.Sprintf("角色定妆图：%s。外观：%s %s。全身，自然光，无文字。", p.Name, p.Appearance, p.Persona)
			id, err := e.stage(ctx, job, "character-"+p.Key, "image_generate", prompt, nil, 0, "3:4", resolution)
			if err != nil {
				return nil, err
			}
			characters[p.Key] = id
		}
	}
	if (operation == "all" || operation == "assets" || operation == "scene") && (scene == "" || operation == "scene") {
		prompt := script.SceneImagePrompt
		if prompt == "" {
			prompt = script.Setting
		}
		if prompt == "" {
			prompt = "短剧场景全景，无人物，无文字"
		}
		id, err := e.stage(ctx, job, "scene", "image_generate", prompt, nil, 0, ratio, resolution)
		if err != nil {
			return nil, err
		}
		scene = id
	}
	result := map[string]any{"characters": characters, "sceneResourceId": scene, "shotResourceIds": shots}
	if operation == "assets" || operation == "character" || operation == "scene" {
		return result, nil
	}
	if operation != "compose" && scene == "" {
		return nil, ErrDefiniteFailure
	}
	type shotRequest struct {
		index    int
		prompt   string
		refs     []string
		duration int
	}
	var pending []shotRequest
	for i, segment := range script.Segments {
		if operation == "compose" || (operation == "shot" && target != strconv.Itoa(i)) {
			continue
		}
		if shots[i] != "" && operation != "shot" {
			continue
		}
		refs, prompt, err := buildDramaShotRequest(script, segment, products, characters, scene)
		if err != nil {
			return nil, err
		}
		duration := segment.Duration
		pending = append(pending, shotRequest{i, prompt, refs, duration})
	}
	// Bound provider concurrency and drain every started operation before changing
	// job state. An unknown outcome takes precedence over a definite failure:
	// otherwise a sibling's still-billable work could be incorrectly refunded.
	const maxParallelShots = 3
	for start := 0; start < len(pending); start += maxParallelShots {
		end := start + maxParallelShots
		if end > len(pending) {
			end = len(pending)
		}
		type shotResult struct {
			index int
			id    string
			err   error
		}
		results := make(chan shotResult, end-start)
		for _, shot := range pending[start:end] {
			go func(s shotRequest) {
				id, err := e.stage(ctx, job, fmt.Sprintf("shot-%d", s.index), "video_generate", s.prompt, s.refs, s.duration, ratio, resolution)
				results <- shotResult{s.index, id, err}
			}(shot)
		}
		var failure, uncertain error
		for i := start; i < end; i++ {
			r := <-results
			if r.err == nil {
				shots[r.index] = r.id
				continue
			}
			if !errors.Is(r.err, ErrDefiniteFailure) {
				uncertain = errors.Join(uncertain, r.err)
			} else if failure == nil {
				failure = r.err
			}
		}
		if uncertain != nil {
			return nil, uncertain
		}
		if failure != nil {
			return nil, failure
		}
	}
	result["shotResourceIds"] = shots
	if operation == "shot" {
		return result, nil
	}
	for _, id := range shots {
		if id == "" {
			return nil, ErrDefiniteFailure
		}
	}
	final, err := e.compose(ctx, job, shots, ratio)
	if err != nil {
		return nil, err
	}
	result["videoResourceId"] = final
	return result, nil
}
