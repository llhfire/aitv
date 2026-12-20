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
	return &BudgetService{q, assets}, nil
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

// plannedSteps is a conservative upper bound. Every line corresponds to a
// named executor stage; optional voice stages depend on the submitted input.
func plannedSteps(kind string, raw json.RawMessage) ([]plannedLine, error) {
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
			if videos < 1 || videos > 5 || images > 4 || in.NewVoice || strings.TrimSpace(in.ProductNote+in.ExtraNote) == "" || len(in.ProductNote)+len(in.ExtraNote) > 12000 || (in.Duration != -1 && (in.Duration < 4 || in.Duration > 30)) || !validReferenceRatio(in.Ratio) {
				return nil, ErrInvalid
			}
			add("reference-new", "video_generate")
			break
		}
		if in.ReferenceMode != "" && in.ReferenceMode != "edit" || len(in.ReferenceVideos) != 0 {
			return nil, ErrInvalid
		}
		if in.ReferenceVideo == "" || (in.AvatarRef == "" && len(in.ProductRefs) == 0 && !in.NewVoice) {
			return nil, ErrInvalid
		}
		if in.AvatarRef != "" || len(in.ProductRefs) > 0 {
			count := len(in.ProductRefs)
			if in.AvatarRef != "" {
				count++
			}
			if count > 4 || strings.TrimSpace(in.ProductNote+in.ExtraNote) == "" || len(in.ProductNote)+1+len(in.ExtraNote) > 12000 {
				return nil, ErrInvalid
			}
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
	plan, err := plannedSteps(kind, canonical)
	if err != nil {
		return nil, nil, err
	}
	now := s.queue.now()
	quote := BudgetQuote{ID: uuid.NewString(), Owner: owner, Kind: kind, Input: string(canonical), Status: "offered", CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(15 * time.Minute)}
	lines := make([]BudgetLine, 0, len(plan))
	err = s.queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var account creativestudio.Account
		if err := tx.Where("id = ? AND disabled = ?", owner, false).Take(&account).Error; err != nil {
			return ErrInvalid
		}
		for _, p := range plan {
			if p.stage == mediakit.Stage {
				line, err := mediaLine(tx, quote.ID, p.name)
				if err != nil || quote.Total > maxBudget-line.Price {
					return ErrInvalid
				}
				quote.Total += line.Price
				lines = append(lines, line)
				continue
			}
			var price creativestudio.StagePrice
			if err := tx.Where("stage = ?", p.stage).Take(&price).Error; err != nil {
				return ErrInvalid
			}
			if price.Amount < 0 || price.Amount > maxBudget || price.Version < 1 || quote.Total > maxBudget-price.Amount {
				return ErrInvalid
			}
			line := BudgetLine{QuoteID: quote.ID, Name: p.name, Stage: p.stage, Price: price.Amount, PriceVersion: price.Version, Status: "pending"}
			if p.stage != "local_compose" {
				var model creativestudio.StageModel
				if err := tx.Where("stage = ? AND verified = ?", p.stage, true).Take(&model).Error; err != nil || model.Version < 1 || model.Model == "" || model.Endpoint == "" || model.EncryptedKey == "" {
					return ErrInvalid
				}
				line.Model, line.ModelVersion = model.Model, model.Version
			}
			quote.Total += price.Amount
			lines = append(lines, line)
		}
		if err := tx.Create(&quote).Error; err != nil {
			return err
		}
		return tx.Create(&lines).Error
	})
	if err != nil {
		return nil, nil, err
	}
	return &quote, lines, nil
}

// confirm debits, creates the task and consumes the offered quote atomically.
// Repeating the same owner's confirmation returns the original task.
func (s *BudgetService) confirm(ctx context.Context, owner, id string) (*Job, error) {
	if s == nil || !identity.MatchString(owner) || !identity.MatchString(id) {
		return nil, ErrInvalid
	}
	var job *Job
	err := s.queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var quote BudgetQuote
		if err := tx.Where("id = ? AND owner = ?", id, owner).Take(&quote).Error; err != nil {
			return ErrNotFound
		}
		if quote.Status == "reserved" || quote.Status == "settled" {
			var err error
			job, err = (&Queue{db: tx, now: s.queue.now}).Get(ctx, owner, quote.JobID)
			return err
		}
		if quote.Status != "offered" || !s.queue.now().Before(quote.ExpiresAt) {
			return ErrConflict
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
		changed := tx.Model(&BudgetQuote{}).Where("id = ? AND owner = ? AND status = ?", id, owner, "offered").Updates(map[string]any{"status": "reserving", "updated_at": s.queue.now()})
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
