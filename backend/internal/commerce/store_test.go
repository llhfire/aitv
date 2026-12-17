package commerce

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"infinite-canvas/backend/internal/database"
)

func storeFixture(t *testing.T) (*Store, *gorm.DB) {
	t.Helper()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "commerce.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	store := NewStore(db)
	if err := store.Migrate(); err != nil {
		t.Fatal(err)
	}
	return store, db
}

func TestCommerceProjectStoreOwnerIsolationAndSerialization(t *testing.T) {
	store, _ := storeFixture(t)
	ctx := context.Background()

	project := CommerceProject{
		Name: "  贝可食消毒喷雾带货  ",
		Goods: GoodsInfo{
			ProductID: "3672003964410397034",
			Title:     "消毒喷雾",
			SalePrice: 59,
			SKUs:      []GoodsSKU{{SKUID: "3399400430700546", Name: "300ml", Price: 59, DealPrice: 59}},
			Attributes: map[string][]string{
				"品牌": {"贝可食"},
			},
		},
		BriefText: "口播 30 秒",
		Profile:   ProductBriefProfile{TargetAudience: []string{"宝妈"}, CoreSellingPoints: []string{"免洗无毒"}, CreatorPersona: "宝妈实测"},
		ScriptPlan: ScriptPlan{
			StrategySummary: "痛点开场",
			Versions:        []ScriptVersion{{ID: "version-1", Name: "痛点版", Shots: []ScriptShot{{Label: "开场", DurationSec: 3}}}},
		},
		Storyboard:  []StoryboardShot{{ID: "shot-1", Order: 1, Section: "hook", Label: "开场", SlotType: "live_action"}},
		RawVideoIDs: []string{"raw-1"},
		EDL: CommerceEDL{
			Items: []EDLItem{{ID: "item-1", ShotID: "shot-1", Kind: "live_clip", StartMs: 0, EndMs: 3000, Enabled: true}},
		},
		Outputs: []OutputVideoRecord{{ID: "out-1", VariantLabel: "A", ResourceID: "res-1", DurationMs: 30000}},
	}
	created, err := store.CreateProject(ctx, "owner-a", project)
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.OwnerID != "owner-a" || created.Name != "贝可食消毒喷雾带货" || created.Version != 1 || created.Status != "draft" {
		t.Fatalf("unexpected created project: %#v", created)
	}
	if created.EDL.AspectRatio != "9:16" || created.EDL.TargetFPS != 30 {
		t.Fatalf("edl defaults missing: %#v", created.EDL)
	}

	if _, err = store.CreateProject(ctx, "", project); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty owner = %v", err)
	}
	if _, err = store.CreateProject(ctx, "owner-a", CommerceProject{Name: "   "}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty name = %v", err)
	}

	other, err := store.CreateProject(ctx, "owner-b", CommerceProject{Name: "其他项目"})
	if err != nil {
		t.Fatal(err)
	}

	got, err := store.GetProject(ctx, "owner-a", created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Goods.ProductID != "3672003964410397034" || len(got.Goods.SKUs) != 1 || got.Goods.SKUs[0].SKUID != "3399400430700546" || got.Goods.Attributes["品牌"][0] != "贝可食" {
		t.Fatalf("goods serialization round-trip failed: %#v", got.Goods)
	}
	if got.Profile.CreatorPersona != "宝妈实测" || got.ScriptPlan.Versions[0].Name != "痛点版" || len(got.Storyboard) != 1 || len(got.EDL.Items) != 1 || len(got.Outputs) != 1 {
		t.Fatalf("nested serialization round-trip failed: %#v", got)
	}

	if _, err = store.GetProject(ctx, "owner-b", created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner get = %v", err)
	}
	if _, err = store.UpdateProject(ctx, "owner-b", created); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner update = %v", err)
	}
	if err = store.DeleteProject(ctx, "owner-b", created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner delete = %v", err)
	}

	listA, err := store.ListProjects(ctx, "owner-a")
	if err != nil || len(listA) != 1 || listA[0].ID != created.ID {
		t.Fatalf("owner-a list: %#v %v", listA, err)
	}
	listB, err := store.ListProjects(ctx, "owner-b")
	if err != nil || len(listB) != 1 || listB[0].ID != other.ID {
		t.Fatalf("owner-b list: %#v %v", listB, err)
	}

	updated := got
	updated.Name = "改名后的项目"
	updated.Status = "generating"
	updated.Storyboard = append(updated.Storyboard, StoryboardShot{ID: "shot-2", Order: 2, Section: "cta", SlotType: "live_action"})
	updated.EDL.Items = append(updated.EDL.Items, EDLItem{ID: "item-2", ShotID: "shot-2", Kind: "live_clip", StartMs: 3000, EndMs: 6000, Enabled: true})
	updated.Goods.SalePrice = 49.9
	saved, err := store.UpdateProject(ctx, "owner-a", updated)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Version != 2 || saved.OwnerID != "owner-a" || saved.Name != "改名后的项目" || saved.Status != "generating" {
		t.Fatalf("unexpected update result: %#v", saved)
	}
	reloaded, err := store.GetProject(ctx, "owner-a", created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Version != 2 || len(reloaded.Storyboard) != 2 || len(reloaded.EDL.Items) != 2 || reloaded.Goods.SalePrice != 49.9 {
		t.Fatalf("updated fields not persisted: %#v", reloaded)
	}

	if err = store.DeleteProject(ctx, "owner-a", created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.GetProject(ctx, "owner-a", created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete = %v", err)
	}
}

func TestGoodsCacheHonorsTTLAndUpsert(t *testing.T) {
	store, _ := storeFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }

	if _, err := store.GetCachedGoods(ctx, "3672003964410397034"); err != nil {
		t.Fatal(err)
	}
	if got, err := store.GetCachedGoods(ctx, "missing"); err != nil || got != nil {
		t.Fatalf("missing cache: %#v %v", got, err)
	}
	if _, err := store.GetCachedGoods(ctx, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty key = %v", err)
	}
	first := GoodsInfo{ProductID: "3672003964410397034", Title: "消毒喷雾", SalePrice: 59}
	if err := store.PutCachedGoods(ctx, "3672003964410397034", first); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetCachedGoods(ctx, "3672003964410397034")
	if err != nil || got == nil || got.Title != "消毒喷雾" || got.SalePrice != 59 {
		t.Fatalf("cache hit: %#v %v", got, err)
	}

	// Still valid just before 24h, expired at 24h.
	now = now.Add(23*time.Hour + 59*time.Minute)
	if got, err = store.GetCachedGoods(ctx, "3672003964410397034"); err != nil || got == nil {
		t.Fatalf("cache should still be valid: %#v %v", got, err)
	}
	now = now.Add(time.Minute)
	if got, err = store.GetCachedGoods(ctx, "3672003964410397034"); err != nil || got != nil {
		t.Fatalf("expired cache returned: %#v %v", got, err)
	}

	second := GoodsInfo{ProductID: "3672003964410397034", Title: "消毒喷雾升级版", SalePrice: 49.9}
	if err = store.PutCachedGoods(ctx, "3672003964410397034", second); err != nil {
		t.Fatal(err)
	}
	got, err = store.GetCachedGoods(ctx, "3672003964410397034")
	if err != nil || got == nil || got.Title != "消毒喷雾升级版" || got.SalePrice != 49.9 {
		t.Fatalf("cache upsert: %#v %v", got, err)
	}
	if err = store.PutCachedGoods(ctx, "", first); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty cache key write = %v", err)
	}
}
