package creativepreview

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
)

func TestHealthProbesReportDatabaseReadiness(t *testing.T) {
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "accounts.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	store := creativestudio.NewStore(db)
	if err := store.Migrate(); err != nil {
		t.Fatal(err)
	}
	server := &Server{store: store}

	// Probes must work regardless of the configured browser Host header.
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/health/live", nil)
	req.Host = "127.0.0.1:8080"
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("live status = %d body=%s", rec.Code, rec.Body)
	}

	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/health/ready", nil)
	req.Host = "127.0.0.1:8080"
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("ready status = %d body=%s", rec.Code, rec.Body)
	}
	var ready struct {
		Code int `json:"code"`
		Data struct {
			Status string          `json:"status"`
			Checks map[string]bool `json:"checks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ready); err != nil {
		t.Fatal(err)
	}
	if ready.Code != 0 || ready.Data.Status != "ok" || !ready.Data.Checks["database"] {
		t.Fatalf("ready payload: %s", rec.Body)
	}

	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/health/ready", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("closed database ready status = %d body=%s", rec.Code, rec.Body)
	}
	var unavailable struct {
		Code int `json:"code"`
		Data struct {
			Checks map[string]bool `json:"checks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &unavailable); err != nil {
		t.Fatal(err)
	}
	if unavailable.Code != http.StatusServiceUnavailable || unavailable.Data.Checks["database"] {
		t.Fatalf("unavailable payload: %s", rec.Body)
	}
}
