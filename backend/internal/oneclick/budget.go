package oneclick

// The quote, reservation and executor share one frozen record per step.
import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"infinite-canvas/backend/internal/commerce"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/mediakit"
)

const maxBudget int64 = 1000000000

type BudgetQuote struct {
	ID        string    `gorm:"primaryKey;size:36" json:"id"`
	Owner     string    `gorm:"not null;index;size:128" json:"-"`
	Kind      string    `gorm:"not null;size:32" json:"kind"`
	Input     string    `gorm:"not null;type:text" json:"-"`
	Total     int64     `gorm:"not null" json:"total"`
	Status    string    `gorm:"not null;size:16" json:"status"`
	JobID     string    `gorm:"size:36" json:"jobId,omitempty"`
	ExpiresAt time.Time `gorm:"not null" json:"expiresAt"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"-"`

	// Only the initial quote has the already planned, padded provider ranges.
	// Reading a stored quote must not probe media or run the planner again.
	EditSegments []EditHitSpan `gorm:"-" json:"-"`
}

func (BudgetQuote) TableName() string { return "creative_oneclick_budget_quotes" }

type BudgetLine struct {
	QuoteID      string `gorm:"primaryKey;size:36" json:"-"`
	Name         string `gorm:"primaryKey;size:64" json:"name"`
	Stage        string `gorm:"not null;size:40" json:"stage"`
	Price        int64  `gorm:"not null" json:"price"`
	PriceVersion int64  `gorm:"not null" json:"priceVersion"`
	Model        string `gorm:"size:160" json:"model,omitempty"`
	ModelVersion int64  `json:"modelVersion,omitempty"`
	Status       string `gorm:"not null;size:16" json:"-"`
}

func (BudgetLine) TableName() string { return "creative_oneclick_budget_lines" }

type BudgetService struct {
	queue  *Queue
	assets AssetGuard
	// EditPlanner optionally enables hit-based edit planning. When nil the
	// legacy whole-video (or time-sliced) edit plan is used.
	EditPlanner EditHitPlanner
}

// Constructor and methods are deliberately unexported: no route may expose
// this prototype before provider, executor and confirmation UI integration.
func newBudgetService(q *Queue, assets AssetGuard) (*BudgetService, error) {
	if q == nil || q.db == nil || assets == nil {
		return nil, ErrInvalid
	}
	if err := q.db.AutoMigrate(&BudgetQuote{}, &BudgetLine{}); err != nil {
		return nil, err
	}
	return &BudgetService{queue: q, assets: assets}, nil
}

// NewBudgetService initializes budget tables in the isolated application DB.
// Callers must not enable execution until the entire provider path is verified.
func NewBudgetService(q *Queue, assets AssetGuard) (*BudgetService, error) {
	return newBudgetService(q, assets)
}

func (s *BudgetService) Quote(ctx context.Context, owner, kind string, input json.RawMessage) (*BudgetQuote, []BudgetLine, error) {
	return s.quote(ctx, owner, kind, input)
}

func (s *BudgetService) Confirm(ctx context.Context, owner, id string) (*Job, error) {
	return s.confirm(ctx, owner, id)
}

type plannedLine struct{ name, stage string }

// plannedStepsFor maps the submitted input to named executor stages. editDuration
// is the server-probed duration of an original video (0 when not applicable).
func plannedStepsFor(kind string, raw json.RawMessage, editDuration float64) ([]plannedLine, error) {
	if kind == mediakit.Stage {
		_, t, err := mediakit.Parse(raw)
		if err != nil {
			return nil, err
		}
		var plan []plannedLine
		for _, step := range t.Steps {
			plan = append(plan, plannedLine{step, mediakit.Stage})
		}
		return plan, nil
	}
	var in struct {
		Plan struct {
			ProductImagePrompt string `json:"productImagePrompt"`
			VideoPrompt        string `json:"videoPrompt"`
		} `json:"plan"`
		Mode            string        `json:"mode"`
		Text            string        `json:"text"`
		Style           string        `json:"style"`
		Segments        int           `json:"segments"`
		ProductRefs     []string      `json:"productRefs"`
		AvatarRef       string        `json:"avatarRef"`
		ExistingImage   string        `json:"existingImage"`
		ReferenceVideo  string        `json:"referenceVideo"`
		ReferenceVideos []string      `json:"referenceVideos"`
		ReferenceMode   string        `json:"referenceMode"`
		Duration        int           `json:"duration"`
		Ratio           string        `json:"ratio"`
		NewVoice        bool          `json:"newVoice"`
		VoiceText       string        `json:"voiceText"`
		VideoPrompt     string        `json:"videoPrompt"`
		PromptOverride  string        `json:"promptOverride"`
		ProductNote     string        `json:"productNote"`
		ExtraNote       string        `json:"extraNote"`
		AudioRefs       []string      `json:"audioRefs"`
		Script          DramaScript   `json:"script"`
		Existing        DramaExisting `json:"existing"`
		Operation       string        `json:"operation"`
		Target          string        `json:"target"`
	}
	if !validKinds[kind] || json.Unmarshal(raw, &in) != nil || len(in.ProductRefs) > 4 {
		return nil, ErrInvalid
	}
	var lines []plannedLine
	add := func(n, s string) { lines = append(lines, plannedLine{n, s}) }
	if in.Mode == "script" {
		if (kind != "drama-studio" && kind != "ad-skit") || strings.TrimSpace(in.Text) == "" || len(in.Text) > 64<<10 || len(in.Style) > 200 || in.Segments < 0 || in.Segments == 1 || in.Segments > 8 {
			return nil, ErrInvalid
		}
		if kind == "drama-studio" {
			add("script-draft", "drama_draft")
			add("script-review", "drama_review")
			add("script-rewrite", "drama_rewrite")
		} else {
			add("script-draft", "skit_draft")
			add("script-review", "skit_review")
		}
		return lines, nil
	}
	if in.Mode != "" {
		return nil, ErrInvalid
	}
	switch kind {
	case "voice-only":
		if strings.TrimSpace(in.Text) == "" || len(in.Text) > 1024 || len(in.ProductRefs) != 0 || in.AvatarRef != "" || in.ReferenceVideo != "" || len(in.ReferenceVideos) != 0 || in.ExistingImage != "" {
			return nil, ErrInvalid
		}
		add("voice", "voice_generate")
	case "ad-skit":
		if strings.TrimSpace(in.Plan.VideoPrompt) == "" || len(in.Plan.VideoPrompt) > 12000 || (len(in.ProductRefs) == 0 && strings.TrimSpace(in.Plan.ProductImagePrompt) == "") {
			return nil, ErrInvalid
		}
		if len(in.ProductRefs) == 0 {
			add("product-image", "image_generate")
		}
		add("video", "video_generate")
	case "marketing-studio":
		if strings.TrimSpace(in.VideoPrompt) == "" || len(in.VideoPrompt) > 12000 || (in.ExistingImage == "" && strings.TrimSpace(in.PromptOverride) == "") {
			return nil, ErrInvalid
		}
		if in.ExistingImage == "" {
			stage := "image_generate"
			if len(in.ProductRefs) > 0 || in.AvatarRef != "" {
				stage = "image_edit"
			}
			add("first-frame", stage)
		}
		add("video", "video_generate")
	case "ad-reference":
		if in.ReferenceMode == "reference" {
			videos := len(in.ReferenceVideos)
			if in.ReferenceVideo != "" {
				videos++
			}
			images := len(in.ProductRefs)
			if in.AvatarRef != "" {
				images++
			}
			if videos < 1 || videos > 5 || images > 4 || in.NewVoice || strings.TrimSpace(in.ProductNote+in.ExtraNote) == "" || len(in.ProductNote)+len(in.ExtraNote) > 12000 || (in.Duration != -1 && (in.Duration < 4 || in.Duration > maxLongVideoSec)) || !validReferenceRatio(in.Ratio) {
				return nil, ErrInvalid
			}
			if isLongVideoDuration(in.Duration) {
				segments := splitVideoSegments(in.Duration)
				for i, duration := range segments {
					if duration < segmentMinSec || duration > segmentMaxSec {
						return nil, ErrInvalid
					}
					add(fmt.Sprintf("reference-new-%02d", i+1), "video_generate")
				}
				add("reference-merge", "local_compose")
				break
			}
			add("reference-new", "video_generate")
			break
		}
		if in.ReferenceMode != "" && in.ReferenceMode != "edit" || len(in.ReferenceVideos) != 0 {
			return nil, ErrInvalid
		}
		imageCount := len(in.ProductRefs)
		if in.AvatarRef != "" {
			imageCount++
		}
		if in.ReferenceVideo == "" || imageCount > 4 || len(in.AudioRefs) > 4 || !ValidEditPrompt(in.ProductNote, in.ExtraNote) {
			return nil, ErrInvalid
		}
		if editDuration > float64(maxLongVideoSec)+editDurationEpsilon || math.IsNaN(editDuration) || math.IsInf(editDuration, 0) {
			return nil, ErrInvalid
		}
		if segments := splitEditVideoSegments(int(math.Round(editDuration))); len(segments) > 1 {
			for i, duration := range segments {
				if duration < segmentMinSec || duration > segmentMaxSec {
					return nil, ErrInvalid
				}
				add(fmt.Sprintf("reference-edit-%02d", i+1), "video_edit")
			}
			add("reference-merge", "local_compose")
		} else {
			add("reference-edit", "video_edit")
		}
		if in.NewVoice {
			if len([]rune(strings.TrimSpace(in.VoiceText))) < 4 {
				add("reference-script", "general_text")
			}
			add("reference-voice", "voice_generate")
			add("reference-lipsync", "lip_sync")
		}
	case "drama-studio":
		op := in.Operation
		if op == "" {
			op = "all"
		}
		if !validDrama(in.Script, op, in.Target) {
			return nil, ErrInvalid
		}
		for _, c := range in.Script.Characters {
			if (op == "all" || op == "assets" || (op == "character" && c.Key == in.Target)) && (in.Existing.Characters[c.Key] == "" || op == "character") {
				add("character-"+c.Key, "image_generate")
			}
		}
		if (op == "all" || op == "assets" || op == "scene") && (in.Existing.Scene == "" || op == "scene") {
			add("scene", "image_generate")
		}
		if op == "all" || op == "shot" {
			for i := range in.Script.Segments {
				if op == "shot" && in.Target != strconv.Itoa(i) {
					continue
				}
				if i < len(in.Existing.Shots) && in.Existing.Shots[i] != "" && op != "shot" {
					continue
				}
				add(fmt.Sprintf("shot-%d", i), "video_generate")
			}
		}
		if op == "all" || op == "compose" {
			add("compose", "local_compose")
		}
	}
	if len(lines) == 0 || len(lines) > 64 {
		return nil, ErrInvalid
	}
	return lines, nil
}

func (s *BudgetService) quote(ctx context.Context, owner, kind string, input json.RawMessage) (*BudgetQuote, []BudgetLine, error) {
	if s == nil || !identity.MatchString(owner) || len(input) == 0 || len(input) > 1<<20 || !json.Valid(input) {
		return nil, nil, ErrInvalid
	}
	var raw map[string]json.RawMessage
	var untrusted any
	if json.Unmarshal(input, &raw) != nil || raw == nil || json.Unmarshal(input, &untrusted) != nil || hasClientModelConfig(untrusted) {
		return nil, nil, ErrInvalid
	}
	for field := range raw {
		if strings.EqualFold(field, "_replicaShots") || strings.EqualFold(field, "_replicaParent") {
			return nil, nil, ErrInvalid
		}
	}
	if _, ok := raw["replicaTrial"]; ok {
		if kind != "ad-reference" {
			return nil, nil, ErrInvalid
		}
		var trialErr error
		raw, trialErr = s.trialInput(ctx, owner, input)
		if trialErr != nil {
			return nil, nil, trialErr
		}
	} else if kind == "ad-reference" {
		if err := defaultReplicaIntent(input, raw); err != nil {
			return nil, nil, err
		}
	}
	canonical, err := json.Marshal(raw)
	if err != nil {
		return nil, nil, ErrInvalid
	}
	var refs []string
	if kind == mediakit.Stage {
		in, _, parseErr := mediakit.Parse(canonical)
		if parseErr != nil {
			return nil, nil, parseErr
		}
		if in.Project != "" {
			if _, err := commerce.NewStore(s.queue.db).GetProject(ctx, owner, in.Project); err != nil {
				return nil, nil, ErrInvalid
			}
		}
		if in.TranscriptJob != "" {
			if _, err := mediaTranscript(s.queue.db.WithContext(ctx), owner, in); err != nil {
				return nil, nil, err
			}
		}
		if in.ScriptJob != "" {
			if _, err := mediaScriptID(s.queue.db.WithContext(ctx), owner, in.ScriptJob); err != nil {
				return nil, nil, err
			}
		}
		refs = in.Resources
	} else {
		refs, err = inputReferences(canonical)
	}
	if err != nil || s.assets.VerifyOwned(ctx, owner, refs) != nil {
		return nil, nil, ErrInvalid
	}
	if kind == "voice-only" && len(refs) != 0 {
		return nil, nil, ErrInvalid
	}
	plan, err := resolveVideoPlan(ctx, owner, kind, canonical, s.assets, s.EditPlanner)
	if err != nil {
		return nil, nil, err
	}
	// The transaction, quote check and worker all consume the same frozen
	// frame windows. No model re-analysis is needed after quoting.
	if plan.Mode == "replica" {
		raw["_replicaShots"], err = json.Marshal(plan.ReplicaShots)
		if err != nil {
			return nil, nil, err
		}
		canonical, err = json.Marshal(raw)
		if err != nil || len(canonical) > 1<<20 {
			return nil, nil, ErrInvalid
		}
	}
	now := s.queue.now()
	quote := BudgetQuote{ID: uuid.NewString(), Owner: owner, Kind: kind, Input: string(canonical), Status: "offered", CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(15 * time.Minute)}
	lines := make([]BudgetLine, 0, len(plan.Lines))
	err = s.queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var account creativestudio.Account
		if err := tx.Where("id = ? AND disabled = ?", owner, false).Take(&account).Error; err != nil {
			return ErrInvalid
		}
		var buildErr error
		lines, quote.Total, buildErr = buildBudgetLines(tx, kind, canonical, plan.Lines, quote.ID)
		if buildErr != nil {
			return buildErr
		}
		if err := tx.Create(&quote).Error; err != nil {
			return err
		}
		return tx.Create(&lines).Error
	})
	if err != nil {
		return nil, nil, err
	}
	if plan.Mode == "edit" {
		quote.EditSegments = plan.EditSegments
	}
	return &quote, lines, nil
}

// confirm debits, creates the task and consumes the offered quote atomically.
// Repeating the same owner's confirmation returns the original task.
func (s *BudgetService) confirm(ctx context.Context, owner, id string) (*Job, error) {
	return s.confirmWithLimit(ctx, owner, id, nil)
}

func (s *BudgetService) confirmWithLimit(ctx context.Context, owner, id string, limit *int64) (*Job, error) {
	if s == nil || !identity.MatchString(owner) || !identity.MatchString(id) {
		return nil, ErrInvalid
	}
	var job *Job
	err := s.queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var quote BudgetQuote
		if err := tx.Where("id = ? AND owner = ?", id, owner).Take(&quote).Error; err != nil {
			return ErrNotFound
		}
		if err := quote.checkReplicaLimit(limit); err != nil {
			return err
		}
		if quote.Status == "reserved" || quote.Status == "settled" {
			var err error
			job, err = (&Queue{db: tx, now: s.queue.now}).Get(ctx, owner, quote.JobID)
			return err
		}
		if quote.Status != "offered" || !s.queue.now().Before(quote.ExpiresAt) {
			return ErrConflict
		}
		if err := checkActiveJobLimit(tx, owner, ""); err != nil {
			return err
		}
		var lines []BudgetLine
		if err := tx.Where("quote_id = ?", id).Find(&lines).Error; err != nil {
			return err
		}
		if len(lines) == 0 {
			return ErrConflict
		}
		for _, line := range lines {
			if line.Stage == "local_compose" {
				continue
			}
			if !currentBinding(tx, line) {
				return ErrConflict
			}
		}
		changed := tx.Model(&BudgetQuote{}).Where("id = ? AND owner = ? AND status = ? AND total = ?", id, owner, "offered", quote.Total).Updates(map[string]any{"status": "reserving", "updated_at": s.queue.now()})
		if changed.Error != nil {
			return changed.Error
		}
		if changed.RowsAffected != 1 {
			return ErrConflict
		}
		// Even zero-cost tasks must belong to an enabled account.
		debit := tx.Model(&creativestudio.Account{}).Where("id = ? AND disabled = ? AND credits >= ?", owner, false, quote.Total).UpdateColumn("credits", gorm.Expr("credits - ?", quote.Total))
		if debit.Error != nil {
			return debit.Error
		}
		if debit.RowsAffected != 1 {
			return creativestudio.ErrInsufficientCredits
		}
		var err error
		job, err = (&Queue{db: tx, now: s.queue.now}).Enqueue(ctx, owner, quote.Kind, quote.ID, json.RawMessage(quote.Input))
		if err != nil {
			return err
		}
		if quote.Total > 0 {
			if err = tx.Create(&creativestudio.Ledger{ID: "budget-debit:" + id, AccountID: owner, ActorID: "system", Delta: -quote.Total, Reason: "generation_budget", CreatedAt: s.queue.now()}).Error; err != nil {
				return err
			}
		}
		return tx.Model(&BudgetQuote{}).Where("id = ? AND status = ?", id, "reserving").Updates(map[string]any{"status": "reserved", "job_id": job.ID, "updated_at": s.queue.now()}).Error
	})
	if err != nil {
		return nil, err
	}
	return job, nil
}

// settle marks a submitted line only after a definite provider outcome; unknown
// outcomes remain inflight so release cannot refund them or unused budget.
func (s *BudgetService) line(ctx context.Context, owner, id, name, from, to string) error {
	if s == nil || !identity.MatchString(owner) || !identity.MatchString(id) || !identity.MatchString(name) || !((from == "pending" && to == "inflight") || (from == "inflight" && (to == "committed" || to == "refunded"))) {
		return ErrInvalid
	}
	return s.queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var q BudgetQuote
		if err := tx.Where("id = ? AND owner = ? AND status = ?", id, owner, "reserved").Take(&q).Error; err != nil {
			return ErrInvalid
		}
		var l BudgetLine
		if err := tx.Where("quote_id = ? AND name = ?", id, name).Take(&l).Error; err != nil {
			return ErrInvalid
		}
		if l.Status == to {
			return nil
		}
		if l.Status != from {
			return ErrConflict
		}
		res := tx.Model(&BudgetLine{}).Where("quote_id = ? AND name = ? AND status = ?", id, name, from).UpdateColumn("status", to)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrConflict
		}
		return nil
	})
}

func (s *BudgetService) release(ctx context.Context, owner, id string) error {
	if s == nil || !identity.MatchString(owner) || !identity.MatchString(id) {
		return ErrInvalid
	}
	return s.queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var q BudgetQuote
		if err := tx.Where("id = ? AND owner = ?", id, owner).Take(&q).Error; err != nil {
			return ErrNotFound
		}
		if q.Status == "settled" {
			return nil
		}
		if q.Status != "reserved" {
			return ErrConflict
		}
		var job Job
		if err := tx.Where("id = ? AND owner = ?", q.JobID, owner).Take(&job).Error; err != nil {
			return err
		}
		if job.Status != "completed" && job.Status != "failed" {
			return ErrConflict
		}
		var lines []BudgetLine
		if err := tx.Where("quote_id = ?", id).Find(&lines).Error; err != nil {
			return err
		}
		var refund int64
		for _, l := range lines {
			if l.Status == "inflight" {
				return ErrSubmissionUncertain
			}
			if l.Status == "pending" || l.Status == "refunded" {
				refund += l.Price
			} else if l.Status != "committed" {
				return ErrConflict
			}
		}
		if refund < 0 || refund > q.Total {
			return ErrConflict
		}
		res := tx.Model(&BudgetQuote{}).Where("id = ? AND owner = ? AND status = ?", id, owner, "reserved").Updates(map[string]any{"status": "settled", "updated_at": s.queue.now()})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrConflict
		}
		if refund > 0 {
			updated := tx.Model(&creativestudio.Account{}).Where("id = ? AND credits <= ?", owner, int64(math.MaxInt64)-refund).UpdateColumn("credits", gorm.Expr("credits + ?", refund))
			if updated.Error != nil {
				return updated.Error
			}
			if updated.RowsAffected != 1 {
				return ErrConflict
			}
			if err := tx.Create(&creativestudio.Ledger{ID: "budget-refund:" + id, AccountID: owner, ActorID: "system", Delta: refund, Reason: "generation_budget_refund", CreatedAt: s.queue.now()}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
