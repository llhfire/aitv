package creativepreview

import (
	"context"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOneclickPageRequiresSessionAndServesFixedAssets(t *testing.T) {
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "accounts.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	store := creativestudio.NewStore(db)
	if err = store.Migrate(); err != nil {
		t.Fatal(err)
	}
	const secret = "fixture-long-password-2026"
	if err = store.BootstrapAdmin(context.Background(), "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	token, _, err := store.Login(context.Background(), "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store}
	req := func(path string, authenticated bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://localhost:8896"+path, nil)
		if authenticated {
			r.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		}
		w := httptest.NewRecorder()
		if !s.ServeOneclickPage(w, r) {
			t.Fatal("not handled")
		}
		return w
	}
	if r := req("/oneclick", false); r.Code != 303 {
		t.Fatalf("anonymous %d", r.Code)
	}
	if r := req("/oneclick", true); r.Code != 200 || !strings.Contains(r.Body.String(), "一键制作") || !strings.Contains(r.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal("invalid page")
	}
	if r := req("/oneclick.js", false); r.Code != 200 || !strings.Contains(r.Body.String(), "capabilities") {
		t.Fatal("script unavailable")
	}
}
