package creativepreview

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativehistory"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
)

func TestCreativeHistoryAPIOwnerAndBinding(t *testing.T) {
	db, e := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "a.db")})
	if e != nil {
		t.Fatal(e)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	store := creativestudio.NewStore(db)
	if e = store.Migrate(); e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	secret := "history-fixture-secret"
	if e = store.BootstrapAdmin(ctx, "admin@example.test", secret); e != nil {
		t.Fatal(e)
	}
	at, a, e := store.Login(ctx, "admin@example.test", secret, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.CreateAccount(ctx, a.ID, "user@example.test", secret); e != nil {
		t.Fatal(e)
	}
	bt, b, e := store.Login(ctx, "user@example.test", secret, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&creativehistory.Task{}); e != nil {
		t.Fatal(e)
	}
	if e = db.Create(&creativehistory.Task{ID: "private-history", Owner: a.ID, Type: "canvas_video", Status: "failed", SourceFingerprint: strings.Repeat("a", 64)}).Error; e != nil {
		t.Fatal(e)
	}
	s := &Server{store: store}
	request := func(token, owner string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://localhost/api/creative-history/tasks?page=1&pageSize=1", nil)
		r.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		r.Header.Set("X-Creative-Workspace-Id", owner)
		w := httptest.NewRecorder()
		s.serveCreativeHistory(w, r)
		return w
	}
	if r := request(at, b.ID); r.Code != 409 {
		t.Fatal("stale binding accepted")
	}
	if r := request(bt, b.ID); r.Code != 200 || strings.Contains(r.Body.String(), "private-history") {
		t.Fatal("foreign task leaked")
	}
	if r := request(at, a.ID); r.Code != 200 || !strings.Contains(r.Body.String(), "private-history") || strings.Contains(r.Body.String(), strings.Repeat("a", 64)) {
		t.Fatal("owner projection incorrect")
	}
	keyDir := t.TempDir()
	if e = os.Chmod(keyDir, 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(keyDir, ".settings-key"), []byte(strings.Repeat("k", 32)), 0600); e != nil {
		t.Fatal(e)
	}
	source, e := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "src.db")})
	if e != nil {
		t.Fatal(e)
	}
	srcDB, _ := source.DB()
	defer srcDB.Close()
	for _, q := range []string{`create table resources(user_id text)`, `insert into resources values ('old')`, `create table tasks(id text,user_id text,error text,error_code text)`, `insert into tasks values ('private-history','old','请求失败 token=short','timeout')`, `create table task_logs(id text,user_id text,task_id text,trace_id text,request_id text,level text,message text,payload text,created_at datetime)`, `insert into task_logs values ('log-1','old','private-history','trace','req','error','处理失败','private payload','2026-01-01')`} {
		if e = source.Exec(q).Error; e != nil {
			t.Fatal(e)
		}
	}
	if _, _, e = creativehistory.ImportDetails(ctx, source, db, keyDir, strings.Repeat("a", 64), a.ID); e != nil {
		t.Fatal(e)
	}
	s.modelKeyDir = keyDir
	detail := func(token, owner string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://localhost/api/creative-history/tasks/private-history/detail", nil)
		r.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		r.Header.Set("X-Creative-Workspace-Id", owner)
		w := httptest.NewRecorder()
		s.serveCreativeHistory(w, r)
		return w
	}
	if w := detail(bt, b.ID); w.Code != 404 {
		t.Fatal("foreign details accessible")
	}
	if w := detail(at, b.ID); w.Code != 409 {
		t.Fatal("stale details accessible")
	}
	if w := detail(at, a.ID); w.Code != 200 || !strings.Contains(w.Body.String(), "处理失败") || strings.Contains(w.Body.String(), "short") || strings.Contains(w.Body.String(), "private payload") {
		t.Fatal("details projection unsafe")
	}
}
