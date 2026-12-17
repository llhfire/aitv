package creativepreview

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/oneclick"
)

func TestOperationsDataRequiresAdminFiltersPagesAndHidesInputs(t *testing.T) {
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "account.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	store := creativestudio.NewStore(db)
	if err = store.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	secret := "test-password-for-operations"
	if err = store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	adminToken, admin, err := store.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.CreateAccount(ctx, admin.ID, "user@example.test", secret); err != nil {
		t.Fatal(err)
	}
	userToken, user, err := store.Login(ctx, "user@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = oneclick.New(db); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 32; i++ {
		status := "completed"
		if i == 0 {
			status = "failed"
		}
		j := oneclick.Job{ID: fmt.Sprintf("job-%02d", i), Owner: user.ID, Key: fmt.Sprintf("key-%02d", i), Kind: "ad-skit", Input: "private-secret-input", InputHash: "hash", Status: status, CreatedAt: time.Now().Add(time.Duration(i) * time.Second)}
		if err = db.Create(&j).Error; err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{store: store, host: "localhost:8896"}
	req := func(path, token, site string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://localhost:8896"+path, nil)
		if token != "" {
			r.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		}
		r.Header.Set("Sec-Fetch-Site", site)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	if w := req("/admin/data", userToken, ""); w.Code != 403 {
		t.Fatalf("ordinary user accessed admin: %d", w.Code)
	}
	if w := req("/admin/data?category=audit", userToken, ""); w.Code != 403 {
		t.Fatalf("ordinary user accessed audit: %d", w.Code)
	}
	if _, _, err := store.ListOperationalRecords(ctx, user.ID, "audit", "", "", 1); err == nil {
		t.Fatal("ordinary user accessed audit data directly")
	}
	if err = db.Create(&creativestudio.Audit{ID: "audit-sensitive", ActorID: admin.ID, TargetID: user.ID, Action: "model_stage_save", Detail: "private-model-credential", CreatedAt: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	if w := req("/admin/data?category=audit&owner="+user.ID, adminToken, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "audit-sensitive") || !strings.Contains(w.Body.String(), admin.ID) || !strings.Contains(w.Body.String(), "保存模型配置") || strings.Contains(w.Body.String(), "private-model-credential") {
		t.Fatalf("audit filter, projection or labels failed: %d", w.Code)
	}
	if w := req("/admin/data?category=audit&owner=foreign", adminToken, ""); w.Code != 200 || strings.Contains(w.Body.String(), "audit-sensitive") {
		t.Fatal("audit target filter failed")
	}
	if w := req("/admin/data", adminToken, "cross-site"); w.Code != 403 {
		t.Fatal("cross-site accepted")
	}
	if w := req("/admin/data", adminToken, ""); w.Code != 200 || strings.Contains(w.Body.String(), "private-secret-input") || !strings.Contains(w.Body.String(), "32 条") || !strings.Contains(w.Body.String(), "下一页") {
		t.Fatalf("bad page: %d", w.Code)
	}
	if w := req("/admin/data?category=jobs&owner="+user.ID+"&status=failed", adminToken, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "job-00") || strings.Contains(w.Body.String(), "job-01") {
		t.Fatal("filter failed")
	}
	if w := req("/admin/data?category=jobs&owner=foreign", adminToken, ""); w.Code != 200 || strings.Contains(w.Body.String(), "job-00") {
		t.Fatal("owner filter failed")
	}
	if w := req("/admin/data?category=jobs&page=2", adminToken, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "job-00") {
		t.Fatal("page 2 failed")
	}
	if w := req("/admin/data?category=assets", adminToken, ""); w.Code != 503 {
		t.Fatal("missing data should fail closed")
	}
	for _, statement := range []string{
		`CREATE TABLE creative_tos_resources (id TEXT, owner TEXT, kind TEXT, status TEXT, size INTEGER, created_at DATETIME, object_key TEXT)`,
		`CREATE TABLE creative_legacy_archive (source_key TEXT, owner TEXT, table_name TEXT, payload TEXT, created_at DATETIME)`,
		`INSERT INTO creative_tos_resources VALUES ('asset-a','tenant-a','video','ready',100,CURRENT_TIMESTAMP,'private-object-key')`,
		`INSERT INTO creative_tos_resources VALUES ('asset-b','tenant-b','image','ready',200,CURRENT_TIMESTAMP,'private-object-key')`,
		`INSERT INTO creative_legacy_archive VALUES ('work-a','tenant-a','Creation','private-work-content',CURRENT_TIMESTAMP)`,
	} {
		if err = db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	s.legacy = &legacyCatalog{db: db}
	if w := req("/admin/data?category=assets&owner=tenant-a", adminToken, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "asset-a") || strings.Contains(w.Body.String(), "asset-b") || strings.Contains(w.Body.String(), "private-object-key") {
		t.Fatal("asset projection or filter failed")
	}
	if w := req("/admin/data?category=works", adminToken, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "work-a") || strings.Contains(w.Body.String(), "private-work-content") {
		t.Fatal("work projection failed")
	}
	api := func(token, binding string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://localhost:8896/api/creative-operations/data?category=audit", nil)
		r.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		r.Header.Set("X-Creative-Workspace-Id", binding)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	if w := api(userToken, user.ID); w.Code != 403 {
		t.Fatal("ordinary user accessed audit API")
	}
	if w := api(adminToken, user.ID); w.Code != 409 {
		t.Fatal("stale admin tab accessed audit API")
	}
	if w := api(adminToken, admin.ID); w.Code != 200 || strings.Contains(w.Body.String(), "private-model-credential") || !strings.Contains(w.Body.String(), "audit-sensitive") {
		t.Fatal("audit API projection failed")
	}
}
