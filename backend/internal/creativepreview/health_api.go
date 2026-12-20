package creativepreview

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// serveHealth serves unauthenticated liveness and readiness probes for container
// orchestration. It intentionally exposes no tenant data, configuration or model
// state and does not require the configured browser Host header.
func (s *Server) serveHealth(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/api/health/live" && r.URL.Path != "/api/health/ready" {
		return false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "方法不允许", http.StatusMethodNotAllowed)
		return true
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Path == "/api/health/live" {
		writeHealthJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{"status": "ok"}, "msg": "ok"})
		return true
	}
	checks := map[string]bool{"database": s.healthDatabaseReady(r.Context())}
	ready := checks["database"]
	if !ready {
		writeHealthJSON(w, http.StatusServiceUnavailable, map[string]any{"code": http.StatusServiceUnavailable, "data": map[string]any{"status": "unhealthy", "checks": checks}, "msg": "服务暂未就绪"})
		return true
	}
	writeHealthJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{"status": "ok", "checks": checks}, "msg": "ok"})
	return true
}

func writeHealthJSON(w http.ResponseWriter, status int, payload map[string]any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *Server) healthDatabaseReady(parent context.Context) bool {
	if s == nil || s.store == nil || s.store.DB() == nil {
		return false
	}
	sqlDB, err := s.store.DB().DB()
	if err != nil || sqlDB == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	return sqlDB.PingContext(ctx) == nil
}
