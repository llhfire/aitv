package creativestudio

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestScenarioPricingAndMargin(t *testing.T) {
	store, db, adminID := bootstrapAdminFixture(t)
	ctx := context.Background()

	if _, err := store.ListScenarioPrices(ctx, "not-admin"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin list scenarios = %v", err)
	}
	prices, err := store.ListScenarioPrices(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	if len(prices) != 49 {
		t.Fatalf("scenario count = %d", len(prices))
	}
	categoryCounts := map[string]int{}
	keys := map[string]bool{}
	for _, price := range prices {
		categoryCounts[price.Category]++
		if keys[price.ScenarioKey] {
			t.Fatalf("duplicate scenario key %q", price.ScenarioKey)
		}
		keys[price.ScenarioKey] = true
		if price.Configured || price.Enabled == strings.HasPrefix(price.ScenarioKey, "mediakit.") || price.Version != 0 || price.Label == "" || price.BillingUnit == "" {
			t.Fatalf("unexpected default scenario: %#v", price)
		}
		switch price.ScenarioKey {
		case "canvas.image_generate":
			if price.GrossMarginPct != 70 {
				t.Fatalf("image margin = %v", price.GrossMarginPct)
			}
		case "canvas.local_compose":
			if price.GrossMarginPct != 0 {
				t.Fatalf("compose margin = %v", price.GrossMarginPct)
			}
		}
	}
	if categoryCounts["canvas"] != 7 || categoryCounts["oneclick"] != 4 || categoryCounts["toolbox"] != 33 || categoryCounts["commerce"] != 5 {
		t.Fatalf("category counts = %#v", categoryCounts)
	}

	if _, err = store.SaveScenarioPrice(ctx, "not-admin", ScenarioPriceInput{ScenarioKey: "canvas.video_generate"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin save scenario = %v", err)
	}
	for _, bad := range []ScenarioPriceInput{
		{ScenarioKey: "mediakit.video-ocr", BillingUnit: "per_min"},
		{ScenarioKey: "mediakit.video-ocr", StageRef: "video_generate"},
		{ScenarioKey: "BadKey", Credits: 1},
		{ScenarioKey: "canvas.missing", Credits: 1},
		{ScenarioKey: "canvas.text_generate", Category: "unknown"},
		{ScenarioKey: "canvas.custom_empty", Category: "canvas", Credits: 0},
		{ScenarioKey: "custom.scenario", Category: "canvas", Label: ""},
		{ScenarioKey: "canvas.text_generate", StageRef: "not_a_stage"},
		{ScenarioKey: "canvas.text_generate", Credits: -1},
		{ScenarioKey: "canvas.text_generate", CostFen: -1},
		{ScenarioKey: "canvas.text_generate", BillingUnit: "per_char"},
	} {
		if _, err = store.SaveScenarioPrice(ctx, adminID, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid scenario price accepted %#v: %v", bad, err)
		}
	}

	saved, err := store.SaveScenarioPrice(ctx, adminID, ScenarioPriceInput{
		ScenarioKey: "canvas.video_generate", Credits: 12, CostFen: 48,
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Category != "canvas" || saved.Label != "画布视频生成" || saved.StageRef != "video_generate" ||
		saved.BillingUnit != "per_sec" || !saved.Enabled || saved.Version != 1 || saved.UpdatedBy != adminID {
		t.Fatalf("saved scenario: %#v", saved)
	}
	stagePrice, err := store.StagePrice(ctx, "video_generate")
	if err != nil || stagePrice != 12 {
		t.Fatalf("synced stage price = %d %v", stagePrice, err)
	}
	var stageRow StagePrice
	if err = db.Where("stage = ?", "video_generate").Take(&stageRow).Error; err != nil || stageRow.Version != 1 || stageRow.UpdatedBy != adminID {
		t.Fatalf("synced stage price row: %#v %v", stageRow, err)
	}
	stageList, err := store.ListStagePrices(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	foundStage := false
	for _, item := range stageList {
		if item.Stage == "video_generate" && item.Amount == 12 && item.Configured {
			foundStage = true
		}
	}
	if !foundStage {
		t.Fatalf("synced stage missing from list: %#v", stageList)
	}
	var scenarioAudit, stageAudit int64
	db.Model(&Audit{}).Where("action = ?", "scenario_price_save").Count(&scenarioAudit)
	db.Model(&Audit{}).Where("action = ?", "model_stage_price").Count(&stageAudit)
	if scenarioAudit != 1 || stageAudit != 1 {
		t.Fatalf("pricing audits = %d/%d", scenarioAudit, stageAudit)
	}
	prices, err = store.ListScenarioPrices(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	for _, price := range prices {
		if price.ScenarioKey == "canvas.video_generate" {
			if !price.Configured || price.Version != 1 || price.GrossMarginPct != 60 {
				t.Fatalf("updated scenario view: %#v", price)
			}
		}
	}

	saved, err = store.SaveScenarioPrice(ctx, adminID, ScenarioPriceInput{
		ScenarioKey: "canvas.video_generate", Credits: 14, CostFen: 56,
	})
	if err != nil || saved.Version != 2 {
		t.Fatalf("second scenario save: %#v %v", saved, err)
	}
	if err = db.Where("stage = ?", "video_generate").Take(&stageRow).Error; err != nil || stageRow.Version != 2 || stageRow.Amount != 14 {
		t.Fatalf("second stage sync: %#v %v", stageRow, err)
	}

	settings, err := store.GetRegistrationSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	settings.CreditYuanRate = 20
	if _, err = store.UpdateRegistrationSettings(ctx, adminID, settings); err != nil {
		t.Fatal(err)
	}
	prices, err = store.ListScenarioPrices(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	for _, price := range prices {
		if price.ScenarioKey == "canvas.video_generate" && price.GrossMarginPct != 20 {
			t.Fatalf("margin at rate 20 = %v", price.GrossMarginPct)
		}
	}

	transcribe, err := store.SaveScenarioPrice(ctx, adminID, ScenarioPriceInput{
		ScenarioKey: "toolbox.transcribe", Credits: 4, CostFen: 8,
	})
	if err != nil || transcribe.StageRef != "voice_transcribe" {
		t.Fatalf("transcribe scenario: %#v %v", transcribe, err)
	}
	if amount, err := store.StagePrice(ctx, "voice_transcribe"); err != nil || amount != 4 {
		t.Fatalf("transcribe stage price = %d %v", amount, err)
	}
	disabled := false
	textPrice, err := store.SaveScenarioPrice(ctx, adminID, ScenarioPriceInput{
		ScenarioKey: "canvas.text_generate", Credits: 2, CostFen: 1, Enabled: &disabled,
	})
	if err != nil || textPrice.Enabled {
		t.Fatalf("disabled scenario: %#v %v", textPrice, err)
	}
	custom, err := store.SaveScenarioPrice(ctx, adminID, ScenarioPriceInput{
		ScenarioKey: "commerce.custom_bundle", Category: "commerce", Label: "自定义组合",
		Credits: 25, CostFen: 50, BillingUnit: "per_min",
	})
	if err != nil || custom.StageRef != "" || custom.Version != 1 {
		t.Fatalf("custom scenario: %#v %v", custom, err)
	}
	prices, err = store.ListScenarioPrices(ctx, adminID)
	if err != nil || len(prices) != 50 {
		t.Fatalf("scenario list after custom: %d %v", len(prices), err)
	}
	for _, price := range prices {
		switch price.ScenarioKey {
		case "commerce.custom_bundle":
			if !price.Configured || price.GrossMarginPct != 60 || price.BillingUnit != "per_min" {
				t.Fatalf("custom scenario view: %#v", price)
			}
		case "canvas.text_generate":
			if !price.Configured || price.Enabled || price.GrossMarginPct != 90 {
				t.Fatalf("disabled scenario view: %#v", price)
			}
		case "toolbox.transcribe":
			if !price.Configured || price.Credits != 4 || price.GrossMarginPct != 60 {
				t.Fatalf("transcribe scenario view: %#v", price)
			}
		}
	}
}

func TestAuditListingFiltersAndPaging(t *testing.T) {
	store, db, adminID := bootstrapAdminFixture(t)
	ctx := context.Background()
	base := time.Now().UTC().Add(-time.Minute)
	seeds := []Audit{
		{ID: "audit-001", ActorID: "actor-1", TargetID: "target-a", Action: "alpha", Detail: "one", CreatedAt: base.Add(1 * time.Second)},
		{ID: "audit-002", ActorID: "actor-2", TargetID: "target-b", Action: "beta", Detail: "two", CreatedAt: base.Add(2 * time.Second)},
		{ID: "audit-003", ActorID: "actor-1", TargetID: "target-b", Action: "alpha", Detail: "three", CreatedAt: base.Add(3 * time.Second)},
		{ID: "audit-004", ActorID: "actor-3", TargetID: "target-a", Action: "gamma", Detail: "four", CreatedAt: base.Add(4 * time.Second)},
		{ID: "audit-005", ActorID: "actor-2", TargetID: "target-c", Action: "beta", Detail: "five", CreatedAt: base.Add(5 * time.Second)},
	}
	if err := db.Create(&seeds).Error; err != nil {
		t.Fatal(err)
	}

	if _, _, err := store.ListAudits(ctx, "not-admin", AuditFilter{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin audits = %v", err)
	}
	rows, total, err := store.ListAudits(ctx, adminID, AuditFilter{Page: 0, PageSize: 0})
	if err != nil || total != 5 || len(rows) != 5 {
		t.Fatalf("all audits: total=%d len=%d %v", total, len(rows), err)
	}
	if rows[0].ID != "audit-005" || rows[4].ID != "audit-001" {
		t.Fatalf("audit ordering: %#v", rows)
	}
	rows, total, err = store.ListAudits(ctx, adminID, AuditFilter{Action: "alpha"})
	if err != nil || total != 2 || len(rows) != 2 || rows[0].ID != "audit-003" || rows[1].ID != "audit-001" {
		t.Fatalf("action filter: %#v %d %v", rows, total, err)
	}
	rows, total, err = store.ListAudits(ctx, adminID, AuditFilter{ActorID: "actor-2"})
	if err != nil || total != 2 || rows[0].ID != "audit-005" || rows[1].ID != "audit-002" {
		t.Fatalf("actor filter: %#v %d %v", rows, total, err)
	}
	rows, total, err = store.ListAudits(ctx, adminID, AuditFilter{TargetID: "target-b", Action: "alpha", ActorID: "actor-1"})
	if err != nil || total != 1 || rows[0].ID != "audit-003" {
		t.Fatalf("combined filter: %#v %d %v", rows, total, err)
	}
	rows, total, err = store.ListAudits(ctx, adminID, AuditFilter{Action: "missing"})
	if err != nil || total != 0 || rows == nil || len(rows) != 0 {
		t.Fatalf("empty audit result: %#v %d %v", rows, total, err)
	}
	rows, total, err = store.ListAudits(ctx, adminID, AuditFilter{Page: 1, PageSize: 2})
	if err != nil || total != 5 || len(rows) != 2 || rows[0].ID != "audit-005" || rows[1].ID != "audit-004" {
		t.Fatalf("first audit page: %#v %d %v", rows, total, err)
	}
	rows, _, err = store.ListAudits(ctx, adminID, AuditFilter{Page: 3, PageSize: 2})
	if err != nil || len(rows) != 1 || rows[0].ID != "audit-001" {
		t.Fatalf("last audit page: %#v %v", rows, err)
	}
	for _, bad := range []AuditFilter{
		{Page: -1},
		{PageSize: 201},
		{Action: strings.Repeat("a", 41)},
		{ActorID: strings.Repeat("a", 65)},
		{TargetID: "bad\nid"},
	} {
		if _, _, err = store.ListAudits(ctx, adminID, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid audit filter accepted %#v: %v", bad, err)
		}
	}
}
