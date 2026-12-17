package creativehistory

import (
	"context"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestImportOwnerIsolationIdempotencyAndRollback(t *testing.T) {
	open := func() *gorm.DB {
		db, e := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/data.db"), &gorm.Config{})
		if e != nil {
			t.Fatal(e)
		}
		return db
	}
	src, canvas, dst := open(), open(), open()
	fingerprint := strings.Repeat("a", 64)
	for _, q := range []string{`create table resources (user_id text)`, `insert into resources values ('old-owner')`, `create table canvas_projects (id text,user_id text)`, `insert into canvas_projects values ('canvas-a','old-owner')`, `create table tasks (id text,user_id text,project_id text,type text,status text,created_at datetime,updated_at datetime,started_at datetime,completed_at datetime)`, `insert into tasks (id,user_id,project_id,type,status,created_at,updated_at) values ('task-a','old-owner','canvas-a','canvas_video','failed','2026-01-01 00:00:00','2026-01-01 00:01:00')`} {
		if e := src.Exec(q).Error; e != nil {
			t.Fatal(e)
		}
	}
	if e := canvas.Exec(`create table creative_beeftv_imports (id text,owner text)`).Error; e != nil {
		t.Fatal(e)
	}
	canvas.Exec(`insert into creative_beeftv_imports values (?,?)`, fingerprint, "owner-a")
	canvas.Exec(`create table canvas_projects (id text,user_id text)`)
	canvas.Exec(`insert into canvas_projects values ('canvas-a','owner-a')`)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		n, e := Import(ctx, src, canvas, dst, fingerprint)
		if e != nil || n != 1 {
			t.Fatalf("import %d: %d %v", i, n, e)
		}
	}
	rows, more, e := List(ctx, dst, "owner-a", 1, 30)
	if e != nil || more || len(rows) != 1 || rows[0].ProjectID != "canvas-a" || rows[0].Error == "" {
		t.Fatalf("bad projection: %+v %v", rows, e)
	}
	foreign, _, e := List(ctx, dst, "owner-b", 1, 30)
	if e != nil || len(foreign) != 0 {
		t.Fatal("foreign data visible")
	}
	if _, _, e = List(ctx, dst, "owner-a", 0, 30); e == nil {
		t.Fatal("invalid page accepted")
	}
	if e = src.Exec(`insert into tasks (id,user_id,project_id,type,status,created_at,updated_at) values ('task-b','foreign','canvas-a','canvas_video','failed',?,?)`, time.Now(), time.Now()).Error; e != nil {
		t.Fatal(e)
	}
	if _, e = Import(ctx, src, canvas, dst, fingerprint); e == nil {
		t.Fatal("foreign source accepted")
	}
	var count int64
	dst.Model(&Task{}).Count(&count)
	if count != 1 {
		t.Fatal("bad import changed history")
	}
}
