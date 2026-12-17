package bootstrap

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/legacyimport"
	"infinite-canvas/backend/internal/model"
)

func TestMediaLineageScopesAllRelations(t *testing.T) {
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "canvas.db")})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	if err = db.AutoMigrate(&model.Asset{}, &model.AssetVersion{}, &model.AssetRepresentation{}, &model.CanvasProject{}, &model.CanvasSnapshot{}, &legacyimport.BeefTVSnapshotRef{}, &model.Project{}, &model.ProjectAssetLink{}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&model.Asset{ID: "asset-a", UserID: "owner-a", Title: "A"}, &model.Asset{ID: "asset-b", UserID: "owner-b", Title: "B"},
		&model.AssetVersion{ID: "version-a", AssetID: "asset-a", Version: 1}, &model.AssetVersion{ID: "version-b", AssetID: "asset-b", Version: 1},
		&model.AssetRepresentation{ID: "representation-a", TaskID: "task-a", AssetVersionID: "version-a", ResourceID: "shared", Role: "image"}, &model.AssetRepresentation{ID: "representation-b", TaskID: "task-b", AssetVersionID: "version-b", ResourceID: "shared", Role: "image"},
		&model.CanvasProject{ID: "canvas-a", UserID: "owner-a", Title: "A", PayloadJSON: `{"nodes":[{"metadata":{"storageKey":"resource:shared"}}]}`}, &model.CanvasProject{ID: "canvas-b", UserID: "owner-b", Title: "B", PayloadJSON: `{"nodes":[{"metadata":{"resourceId":"shared"}}]}`},
		&model.CanvasProject{ID: "canvas-noise", UserID: "owner-a", Title: "noise", PayloadJSON: `{"nodes":[{"metadata":{"prompt":"resource:shared","storageKey":"resource:shared-extra"}}]}`},
		&model.CanvasSnapshot{ID: "snapshot-a", CanvasID: "canvas-a", UserID: "owner-a", Revision: 1, PayloadJSON: "{}"}, &model.CanvasSnapshot{ID: "snapshot-b", CanvasID: "canvas-b", UserID: "owner-b", Revision: 1, PayloadJSON: "{}"},
		&legacyimport.BeefTVSnapshotRef{Owner: "owner-a", SnapshotID: "snapshot-a", ResourceID: "shared"}, &legacyimport.BeefTVSnapshotRef{Owner: "owner-b", SnapshotID: "snapshot-b", ResourceID: "shared"},
		&model.Project{ID: "project-a", UserID: "owner-a", Name: "A"}, &model.Project{ID: "project-b", UserID: "owner-b", Name: "B"},
		&model.ProjectAssetLink{ID: "link-a", ProjectID: "project-a", AssetID: "asset-a"}, &model.ProjectAssetLink{ID: "link-b", ProjectID: "project-b", AssetID: "asset-b"},
	} {
		if err = db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	r := &Runtime{db: db}
	got, err := r.ReadMediaLineage(context.Background(), "owner-a", "shared")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Versions) != 1 || got.Versions[0].AssetID != "asset-a" || len(got.History) != 1 || got.History[0].CanvasID != "canvas-a" || len(got.Projects) != 1 || got.Projects[0].ProjectID != "project-a" || len(got.Current) != 1 || got.Current[0].CanvasID != "canvas-a" {
		t.Fatalf("cross-owner lineage: %+v", got)
	}
	if err = db.Model(&model.CanvasProject{}).Where("id=?", "canvas-noise").Update("payload_json", "{").Error; err != nil {
		t.Fatal(err)
	}
	if _, err = r.ReadMediaLineage(context.Background(), "owner-a", "shared"); err == nil {
		t.Fatal("malformed current document was silently ignored")
	}
	if err = db.Model(&model.CanvasProject{}).Where("id=?", "canvas-noise").Update("payload_json", strings.Repeat("x", (8<<20)+1)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = r.ReadMediaLineage(context.Background(), "owner-a", "shared"); err == nil {
		t.Fatal("oversized scan silently incomplete")
	}
}
