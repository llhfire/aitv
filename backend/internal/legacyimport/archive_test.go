package legacyimport

import (
	"context"
	"database/sql"
	"testing"
)

func createArchiveFixtures(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, statement := range []string{
		`CREATE TABLE Creation (id TEXT PRIMARY KEY,userId TEXT,prompt TEXT,outputs TEXT)`,
		`CREATE TABLE WorkspaceProject (id TEXT PRIMARY KEY,userId TEXT,document TEXT,revision INTEGER)`,
		`CREATE TABLE WorkspaceRevision (projectId TEXT,revision INTEGER,userId TEXT,document TEXT)`,
		`CREATE TABLE WorkspaceTimeline (projectId TEXT,userId TEXT,document TEXT)`,
		`CREATE TABLE WorkspaceTimelineRevision (projectId TEXT,revision INTEGER,userId TEXT,document TEXT)`,
		`CREATE TABLE CanvasWorkflow (id TEXT,userId TEXT,document TEXT)`,
		`CREATE TABLE WorkspaceRun (id TEXT,userId TEXT,status TEXT)`,
		`CREATE TABLE MediaAssetGroup (id TEXT,userId TEXT,currentKey TEXT)`,
		`CREATE TABLE MediaAssetVersion (mediaKey TEXT,userId TEXT,groupId TEXT)`,
		`CREATE TABLE MediaAssetTag (groupId TEXT,userId TEXT,value TEXT)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
}
func TestArchivePreservesDataAndRefusesChangedSnapshot(t *testing.T) {
	src, accounts, target := databaseFixture(t)
	createArchiveFixtures(t, src)
	_, err := src.Exec(`INSERT INTO Creation VALUES ('one','user-a','中文创意',NULL);INSERT INTO WorkspaceProject VALUES ('two','user-b','{"nodes":[]}',3)`)
	if err != nil {
		t.Fatal(err)
	}
	report, err := ArchiveSnapshot(context.Background(), src, accounts, target)
	if err != nil || report.Imported != 2 {
		t.Fatalf("initial %#v: %v", report, err)
	}
	var rows []ArchivedRow
	if err = target.Order("table_name").Find(&rows).Error; err != nil || len(rows) != 2 {
		t.Fatal("archive missing rows")
	}
	values, err := DecodeArchivedRow(rows[0])
	if err != nil || values["prompt"] != "中文创意" || values["outputs"] != nil || rows[0].Owner != "user-a" {
		t.Fatalf("lost raw values: %v", err)
	}
	report, err = ArchiveSnapshot(context.Background(), src, accounts, target)
	if err != nil || report.AlreadyImported != 2 || report.Imported != 0 {
		t.Fatalf("replay %#v: %v", report, err)
	}
	if _, err = src.Exec(`UPDATE Creation SET prompt='changed' WHERE id='one';INSERT INTO WorkspaceProject VALUES ('three','user-a','{}',0)`); err != nil {
		t.Fatal(err)
	}
	if _, err = ArchiveSnapshot(context.Background(), src, accounts, target); err == nil {
		t.Fatal("modified snapshot accepted")
	}
	var n int64
	if err = target.Model(&ArchivedRow{}).Count(&n).Error; err != nil || n != 2 {
		t.Fatal("failed import partially changed archive")
	}
}
func TestArchiveFailsBeforeWritesForUnknownOwner(t *testing.T) {
	src, accounts, target := databaseFixture(t)
	createArchiveFixtures(t, src)
	if _, err := src.Exec(`INSERT INTO Creation VALUES ('one','missing','x',NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := ArchiveSnapshot(context.Background(), src, accounts, target); err == nil {
		t.Fatal("missing owner accepted")
	}
	var n int64
	if err := target.Model(&ArchivedRow{}).Count(&n).Error; err != nil || n != 0 {
		t.Fatal("partial archive")
	}
}
