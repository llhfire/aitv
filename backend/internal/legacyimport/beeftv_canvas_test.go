package legacyimport

import (
	"context"
	"gorm.io/gorm"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/model"
	"path/filepath"
	"strings"
	"testing"
)

type testMediaLookup struct{}

func (testMediaLookup) LookupResource(_ context.Context, owner, id string) (*model.Resource, error) {
	if owner != "new-owner" || id != "new-media" {
		return nil, gorm.ErrRecordNotFound
	}
	return &model.Resource{ID: id, UserID: owner, Status: model.ResourceStatusReady}, nil
}

func TestBeefTVGraphImportPreservesHistoryAndNeverOverwrites(t *testing.T) {
	var dbs []*gorm.DB
	for _, name := range []string{"source", "target"} {
		db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), name+".db")})
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := db.DB()
		defer raw.Close()
		if err = db.AutoMigrate(&model.CanvasProject{}, &model.CanvasLibraryFolder{}, &model.CanvasSnapshot{}, &model.CanvasSnapshotResource{}, &model.Resource{}, &model.Asset{}, &model.AssetVersion{}, &model.AssetRepresentation{}); err != nil {
			t.Fatal(err)
		}
		dbs = append(dbs, db)
	}
	src, dst := dbs[0], dbs[1]
	owner := "old-owner"
	for _, r := range []any{&model.Resource{ID: "old-media", UserID: owner, Status: model.ResourceStatusReady}, &model.CanvasLibraryFolder{ID: "folder", UserID: owner}, &model.CanvasProject{ID: "canvas", UserID: owner, LibraryFolderID: "folder", Title: "原作", Revision: 3, PayloadJSON: `{"nodes":[{"storageKey":"resource:old-media"}],"connections":[]}`}, &model.CanvasSnapshot{ID: "snapshot", CanvasID: "canvas", UserID: owner, Revision: 2, PayloadJSON: `{"nodes":[{"content":"/api/resources/old-media/file"}]}`}, &model.CanvasSnapshotResource{SnapshotID: "snapshot", ResourceID: "old-media"}} {
		if err := src.Create(r).Error; err != nil {
			t.Fatal(err)
		}
	}
	mapping := map[string]string{"old-media": "new-media"}
	fingerprint := strings.Repeat("a", 64)
	report, err := ImportBeefTVGraphs(context.Background(), src, dst, owner, "new-owner", fingerprint, mapping, testMediaLookup{})
	if err != nil || report.Canvases != 1 || report.Snapshots != 1 || report.SnapshotRefs != 1 {
		t.Fatalf("migration %#v %v", report, err)
	}
	var p model.CanvasProject
	if err = dst.First(&p, "id = ?", "canvas").Error; err != nil || p.UserID != "new-owner" || !strings.Contains(p.PayloadJSON, "resource:new-media") {
		t.Fatal("canvas mapping incorrect")
	}
	var snap model.CanvasSnapshot
	if err = dst.First(&snap, "id = ?", "snapshot").Error; err != nil || !strings.Contains(snap.PayloadJSON, "/api/resources/new-media/file") {
		t.Fatal("history mapping incorrect")
	}
	if err = dst.Model(&p).Update("title", "用户修改").Error; err != nil {
		t.Fatal(err)
	}
	report, err = ImportBeefTVGraphs(context.Background(), src, dst, owner, "new-owner", fingerprint, mapping, testMediaLookup{})
	if err != nil || !report.AlreadyImported {
		t.Fatal("replay failed")
	}
	var after model.CanvasProject
	if err = dst.First(&after, "id = ?", "canvas").Error; err != nil || after.Title != "用户修改" {
		t.Fatal("replay overwrote edits")
	}
	if _, err = ImportBeefTVGraphs(context.Background(), src, dst, owner, "other-owner", fingerprint, mapping, testMediaLookup{}); err == nil {
		t.Fatal("owner mismatch accepted")
	}
}
func TestBeefTVPayloadRejectsUnknownResource(t *testing.T) {
	_, err := mapBeefTVPayload(`{"nodes":[{"content":"resource:missing"}]}`, map[string]string{})
	if err == nil {
		t.Fatal("missing resource accepted")
	}
}

func TestBeefTVPayloadKeepsLargeIntegersAndRejectsTrailingJSON(t *testing.T) {
	result, err := mapBeefTVPayload(`{"large":9007199254740993,"ref":"resource:old-media"}`, map[string]string{"old-media": "new-media"})
	if err != nil || !strings.Contains(result, "9007199254740993") || !strings.Contains(result, "resource:new-media") {
		t.Fatalf("payload changed: %v", err)
	}
	if _, err = mapBeefTVPayload(`{} {}`, nil); err == nil {
		t.Fatal("trailing JSON accepted")
	}
}
