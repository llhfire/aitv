package legacyimport

import (
	"context"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/model"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type rehearsalLookup struct{ sizes map[string]int64 }

func (l rehearsalLookup) LookupResource(_ context.Context, owner, id string) (*model.Resource, error) {
	return &model.Resource{ID: id, UserID: owner, Status: model.ResourceStatusReady, Size: l.sizes[id]}, nil
}
func TestBeefTVSnapshotRehearsal(t *testing.T) {
	path := os.Getenv("CREATIVE_TEST_BEEFTV_SNAPSHOT")
	if path == "" {
		t.Skip("no external fixture")
	}
	source, err := gorm.Open(sqlite.Open("file:"+path+"?mode=ro"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	srcDB, _ := source.DB()
	defer srcDB.Close()
	target, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "target.db")})
	if err != nil {
		t.Fatal(err)
	}
	dstDB, _ := target.DB()
	defer dstDB.Close()
	if err = target.AutoMigrate(&model.CanvasProject{}, &model.CanvasLibraryFolder{}, &model.CanvasSnapshot{}, &model.Asset{}, &model.AssetVersion{}, &model.AssetRepresentation{}); err != nil {
		t.Fatal(err)
	}
	var resources []model.Resource
	if err = source.Find(&resources).Error; err != nil {
		t.Fatal(err)
	}
	if len(resources) != 5 {
		t.Fatalf("expected 5 resources got %d", len(resources))
	}
	oldOwner := resources[0].UserID
	mapping := map[string]string{}
	sizes := map[string]int64{}
	for _, r := range resources {
		if r.UserID != oldOwner {
			t.Fatal("snapshot is not single owner")
		}
		mapping[r.ID] = "new-" + r.ID
		sizes["new-"+r.ID] = r.Size
	}
	report, err := ImportBeefTVGraphs(context.Background(), source, target, oldOwner, "user-a", strings.Repeat("f", 64), mapping, rehearsalLookup{sizes})
	if err != nil {
		t.Fatal(err)
	}
	if report.Canvases != 2 || report.Snapshots != 16 || report.Assets != 5 || report.Versions != 5 || report.Representations != 5 || report.SnapshotRefs != 16 {
		t.Fatalf("unexpected counts %#v", report)
	}
	again, err := ImportBeefTVGraphs(context.Background(), source, target, oldOwner, "user-a", strings.Repeat("f", 64), mapping, rehearsalLookup{sizes})
	if err != nil || !again.AlreadyImported {
		t.Fatalf("replay %v", err)
	}
}
