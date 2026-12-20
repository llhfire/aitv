package creativestudio

import (
	"context"
	"errors"
	"fmt"
	"infinite-canvas/backend/internal/mediakit"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
)

var scenarioKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{2,63}$`)

// ScenarioPrice is the admin-managed price for a user-facing creation scenario.
type ScenarioPrice struct {
	ScenarioKey string    `gorm:"primaryKey;size:64" json:"scenarioKey"`
	Category    string    `gorm:"not null;size:24" json:"category"`
	Label       string    `gorm:"not null;size:120" json:"label"`
	StageRef    string    `gorm:"not null;default:'';size:40" json:"stageRef"`
	Credits     int64     `gorm:"not null;default:0" json:"credits"`
	CostFen     int64     `gorm:"not null;default:0" json:"costFen"`
	BillingUnit string    `gorm:"not null;default:'per_call';size:24" json:"billingUnit"`
	Enabled     bool      `gorm:"not null;default:true" json:"enabled"`
	Version     int64     `gorm:"not null;default:1" json:"version"`
	UpdatedBy   string    `gorm:"not null;default:'';size:64" json:"updatedBy"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (ScenarioPrice) TableName() string { return "creative_scenario_prices" }

type ScenarioPriceInput struct {
	ScenarioKey string `json:"scenarioKey"`
	Category    string `json:"category"`
	Label       string `json:"label"`
	StageRef    string `json:"stageRef"`
	Credits     int64  `json:"credits"`
	CostFen     int64  `json:"costFen"`
	BillingUnit string `json:"billingUnit"`
	Enabled     *bool  `json:"enabled"`
}

type ScenarioPriceView struct {
	FixedBillingUnit bool      `json:"fixedBillingUnit,omitempty"`
	ScenarioKey      string    `json:"scenarioKey"`
	Category         string    `json:"category"`
	Label            string    `json:"label"`
	StageRef         string    `json:"stageRef"`
	Credits          int64     `json:"credits"`
	CostFen          int64     `json:"costFen"`
	BillingUnit      string    `json:"billingUnit"`
	Enabled          bool      `json:"enabled"`
	Version          int64     `json:"version"`
	UpdatedBy        string    `json:"updatedBy"`
	UpdatedAt        time.Time `json:"updatedAt"`
	Configured       bool      `json:"configured"`
	GrossMarginPct   float64   `json:"grossMarginPct"`
}

type scenarioDefinition struct {
	ScenarioKey string
	Category    string
	Label       string
	StageRef    string
	BillingUnit string
	Credits     int64
	CostFen     int64
}

var scenarioDefinitions = []scenarioDefinition{
	{"canvas.text_generate", "canvas", "画布文字生成", "general_text", "per_call", 2, 1},
	{"canvas.vision", "canvas", "画布图片理解", "vision", "per_call", 2, 1},
	{"canvas.image_generate", "canvas", "画布文生图", "image_generate", "per_call", 10, 30},
	{"canvas.image_edit", "canvas", "画布修图", "image_edit", "per_call", 8, 25},
	{"canvas.video_generate", "canvas", "画布视频生成", "video_generate", "per_sec", 20, 80},
	{"canvas.voice_generate", "canvas", "画布配音", "voice_generate", "per_call", 5, 15},
	{"canvas.local_compose", "canvas", "画布本地合成", "local_compose", "per_call", 0, 0},
	{"oneclick.marketing", "oneclick", "一键营销工坊", "", "per_call", 60, 180},
	{"oneclick.drama", "oneclick", "一键短剧工坊", "", "per_call", 100, 350},
	{"oneclick.ad_skit", "oneclick", "一键广告短剧工坊", "skit_draft", "per_call", 50, 150},
	{"oneclick.ad_reference", "oneclick", "一键参考视频复刻", "video_edit", "per_call", 40, 120},
	{"toolbox.keyframe", "toolbox", "工具箱视频抽帧", "", "per_call", 0, 0},
	{"toolbox.reframe", "toolbox", "工具箱视频改比例", "", "per_call", 0, 0},
	{"toolbox.transcribe", "toolbox", "工具箱字幕转写", "voice_transcribe", "per_min", 3, 8},
	{"toolbox.script_breakdown", "toolbox", "工具箱 AI 剧本拆解", "general_text", "per_call", 5, 12},
	{"commerce.selection_parse", "commerce", "带货选品解析", "", "per_call", 5, 12},
	{"commerce.script_plan", "commerce", "带货脚本策划", "", "per_call", 8, 20},
	{"commerce.ai_hook", "commerce", "带货 AI 钩子生成", "", "per_call", 30, 90},
	{"commerce.voice_align", "commerce", "带货口播对齐", "lip_sync", "per_sec", 6, 16},
	{"commerce.final_render", "commerce", "带货成片渲染", "local_compose", "per_call", 10, 25},
}

func init() {
	for _, t := range mediakit.Catalog() {
		if !t.IsWorkflow() {
			scenarioDefinitions = append(scenarioDefinitions, scenarioDefinition{ScenarioKey: mediakit.PriceKey(t.ID), Category: "toolbox", Label: "视频 · " + t.Label, BillingUnit: "per_call"})
		}
	}
}
func findScenarioDefinition(key string) (scenarioDefinition, bool) {
	for _, def := range scenarioDefinitions {
		if def.ScenarioKey == key {
			return def, true
		}
	}
	return scenarioDefinition{}, false
}

func validScenarioCategory(category string) bool {
	return category == "canvas" || category == "oneclick" || category == "toolbox" || category == "commerce"
}

func validBillingUnit(unit string) bool {
	return unit == "per_call" || unit == "per_sec" || unit == "per_min"
}

// ScenarioGrossMarginPct exposes the single gross-margin formula used by both
// pricing management and operations analytics.
func ScenarioGrossMarginPct(credits, costFen, creditYuanRate int64) float64 {
	return scenarioGrossMarginPct(credits, costFen, creditYuanRate)
}

func scenarioGrossMarginPct(credits, costFen, creditYuanRate int64) float64 {
	if creditYuanRate <= 0 {
		creditYuanRate = 10
	}
	if credits <= 0 {
		if costFen <= 0 {
			return 0
		}
		return -100
	}
	revenueFen := float64(credits) * 100 / float64(creditYuanRate)
	if revenueFen <= 0 {
		if costFen <= 0 {
			return 0
		}
		return -100
	}
	margin := (revenueFen - float64(costFen)) * 100 / revenueFen
	return math.Round(margin*100) / 100
}

func buildScenarioView(row ScenarioPrice, configured bool, creditYuanRate int64) ScenarioPriceView {
	return ScenarioPriceView{
		ScenarioKey:      row.ScenarioKey,
		Category:         row.Category,
		Label:            row.Label,
		StageRef:         row.StageRef,
		Credits:          row.Credits,
		CostFen:          row.CostFen,
		BillingUnit:      row.BillingUnit,
		FixedBillingUnit: strings.HasPrefix(row.ScenarioKey, "mediakit."),
		Enabled:          row.Enabled,
		Version:          row.Version,
		UpdatedBy:        row.UpdatedBy,
		UpdatedAt:        row.UpdatedAt,
		Configured:       configured,
		GrossMarginPct:   scenarioGrossMarginPct(row.Credits, row.CostFen, creditYuanRate),
	}
}

// ListScenarioPrices merges persisted configuration with the predefined
// scenario catalogue and computes gross margin from the workspace credit rate.
func (s *Store) ListScenarioPrices(ctx context.Context, actorID string) ([]ScenarioPriceView, error) {
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, err
	}
	settings, err := s.GetRegistrationSettings(ctx)
	if err != nil {
		return nil, err
	}
	var rows []ScenarioPrice
	if err := s.db.WithContext(ctx).Find(&rows).Error; err != nil {
		return nil, err
	}
	byKey := make(map[string]ScenarioPrice, len(rows))
	for _, row := range rows {
		byKey[row.ScenarioKey] = row
	}
	result := make([]ScenarioPriceView, 0, len(scenarioDefinitions)+len(rows))
	seen := make(map[string]bool, len(scenarioDefinitions))
	for _, def := range scenarioDefinitions {
		seen[def.ScenarioKey] = true
		if row, ok := byKey[def.ScenarioKey]; ok {
			result = append(result, buildScenarioView(row, true, settings.CreditYuanRate))
			continue
		}
		result = append(result, buildScenarioView(ScenarioPrice{
			ScenarioKey: def.ScenarioKey,
			Category:    def.Category,
			Label:       def.Label,
			StageRef:    def.StageRef,
			Credits:     def.Credits,
			CostFen:     def.CostFen,
			BillingUnit: def.BillingUnit,
			Enabled:     !strings.HasPrefix(def.ScenarioKey, "mediakit."),
		}, false, settings.CreditYuanRate))
	}
	for _, row := range rows {
		if seen[row.ScenarioKey] {
			continue
		}
		result = append(result, buildScenarioView(row, true, settings.CreditYuanRate))
	}
	return result, nil
}

// SaveScenarioPrice persists a scenario price and, when it references a stage,
// mirrors the credit amount into creative_stage_prices in the same transaction.
func (s *Store) SaveScenarioPrice(ctx context.Context, actorID string, in ScenarioPriceInput) (*ScenarioPrice, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, err
	}
	key := strings.TrimSpace(in.ScenarioKey)
	if !scenarioKeyPattern.MatchString(key) {
		return nil, ErrInvalid
	}
	def, hasDef := findScenarioDefinition(key)
	category := strings.TrimSpace(in.Category)
	if category == "" && hasDef {
		category = def.Category
	}
	if !validScenarioCategory(category) {
		return nil, ErrInvalid
	}
	label := strings.TrimSpace(in.Label)
	if label == "" && hasDef {
		label = def.Label
	}
	if label == "" || utf8.RuneCountInString(label) > 120 || hasControlRune(label) {
		return nil, ErrInvalid
	}
	stageRef := strings.TrimSpace(in.StageRef)
	if stageRef == "" && hasDef {
		stageRef = def.StageRef
	}
	if stageRef != "" && !validPriceStage(stageRef) {
		return nil, ErrInvalid
	}
	if in.Credits < 0 || in.Credits > maxCredits || in.CostFen < 0 || in.CostFen > maxCredits {
		return nil, ErrInvalid
	}
	billingUnit := strings.TrimSpace(in.BillingUnit)
	if billingUnit == "" && hasDef {
		billingUnit = def.BillingUnit
	}
	if billingUnit == "" {
		billingUnit = "per_call"
	}
	if strings.HasPrefix(key, "mediakit.") && (!hasDef || stageRef != "" || billingUnit != "per_call" || category != "toolbox") {
		return nil, ErrInvalid
	}
	if !validBillingUnit(billingUnit) {
		return nil, ErrInvalid
	}
	auditID, err := randomID(16)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var result ScenarioPrice
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		var old ScenarioPrice
		lookup := tx.Where("scenario_key = ?", key).Take(&old).Error
		exists := lookup == nil
		if lookup != nil && !errors.Is(lookup, gorm.ErrRecordNotFound) {
			return lookup
		}
		enabled := !strings.HasPrefix(key, "mediakit.")
		if exists {
			enabled = old.Enabled
		}
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		row := ScenarioPrice{
			ScenarioKey: key,
			Category:    category,
			Label:       label,
			StageRef:    stageRef,
			Credits:     in.Credits,
			CostFen:     in.CostFen,
			BillingUnit: billingUnit,
			Enabled:     enabled,
			Version:     old.Version + 1,
			UpdatedBy:   actorID,
			UpdatedAt:   now,
		}
		if exists {
			res := tx.Model(&ScenarioPrice{}).Where("scenario_key = ? AND version = ?", key, old.Version).Updates(map[string]any{
				"category":     row.Category,
				"label":        row.Label,
				"stage_ref":    row.StageRef,
				"credits":      row.Credits,
				"cost_fen":     row.CostFen,
				"billing_unit": row.BillingUnit,
				"enabled":      row.Enabled,
				"version":      row.Version,
				"updated_by":   actorID,
				"updated_at":   now,
			})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return ErrConflict
			}
		} else {
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			if !enabled {
				if err := tx.Model(&ScenarioPrice{}).Where("scenario_key = ?", key).UpdateColumn("enabled", false).Error; err != nil {
					return err
				}
				row.Enabled = false
			}
		}
		if stageRef != "" {
			if err := upsertStagePrice(tx, actorID, stageRef, row.Credits, now); err != nil {
				return err
			}
		}
		detail := fmt.Sprintf("%d:%d", row.Credits, row.CostFen)
		if err := tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: key, Action: "scenario_price_save", Detail: detail, CreatedAt: now}).Error; err != nil {
			return err
		}
		result = row
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}
