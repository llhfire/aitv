package legacyimport

import (
	"context"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/model"
	"path/filepath"
	"testing"
)

func TestCanvasMigrationIsAdditiveAndNeverOverwritesEdits(t *testing.T) {
	src, accounts, archive := databaseFixture(t)
	createArchiveFixtures(t, src)
	if _, err := src.Exec(`INSERT INTO WorkspaceProject VALUES ('one','user-a','{"version":1,"nodes":[],"edges":[]}',0); INSERT INTO WorkspaceProject VALUES ('two','user-b','{"version":1,"nodes":[{"type":"unknown"}],"edges":[]}',0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := ArchiveSnapshot(context.Background(), src, accounts, archive); err != nil {
		t.Fatal(err)
	}
	canvas, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "canvas.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := canvas.DB()
	defer raw.Close()
	if err = canvas.AutoMigrate(&model.CanvasProject{}); err != nil {
		t.Fatal(err)
	}
	report, err := ImportEmptyCanvases(context.Background(), archive, canvas)
	if err != nil || report.Imported != 1 || report.NeedsConversion != 1 {
		t.Fatalf("import %#v: %v", report, err)
	}
	var project model.CanvasProject
	if err = canvas.First(&project).Error; err != nil {
		t.Fatal(err)
	}
	if project.UserID != "user-a" || project.Revision != 1 {
		t.Fatal("wrong owner or revision")
	}
	if err = canvas.Model(&project).Updates(map[string]any{"title": "user edit", "revision": 2}).Error; err != nil {
		t.Fatal(err)
	}
	report, err = ImportEmptyCanvases(context.Background(), archive, canvas)
	if err != nil || report.AlreadyImported != 1 {
		t.Fatalf("replay %#v: %v", report, err)
	}
	var after model.CanvasProject
	if err = canvas.First(&after, "id = ?", project.ID).Error; err != nil || after.Title != "user edit" || after.Revision != 2 {
		t.Fatal("replay overwrote user edits")
	}
}
