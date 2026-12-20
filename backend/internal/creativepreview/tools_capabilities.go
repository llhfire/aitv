package creativepreview

import (
	"context"
	"net/http"
	"os/exec"
	"strings"

	"infinite-canvas/backend/internal/creativestudio"
)

// serveCreativeTools handles the tenant-isolated creative toolbox endpoints.
// Every route binds the browser-tab identity gate, and POST routes require the
// configured same-origin Origin header before touching local media tools.
func (s *Server) serveCreativeTools(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	if !strings.HasPrefix(path, creativeToolsPrefix) {
		return false
	}
	account, ok := s.authorizePreviewAccount(w, r)
	if !ok {
		return true
	}
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method == http.MethodPost && (s.origin == "" || r.Header.Get("Origin") != s.origin) {
		previewError(w, http.StatusForbidden, "origin_forbidden", "请求来源无效")
		return true
	}
	switch strings.TrimPrefix(path, creativeToolsPrefix) {
	case "capabilities":
		if r.Method != http.MethodGet {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		s.creativeToolsCapabilities(w, r)
	case "keyframes":
		if r.Method != http.MethodPost {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		s.creativeToolsKeyframes(w, r, account.ID)
	case "reframe":
		if r.Method != http.MethodPost {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		s.creativeToolsReframe(w, r, account.ID)
	case "transcribe":
		if r.Method != http.MethodPost {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		s.creativeToolsTranscribe(w, r, account.ID)
	case "reference-prompt":
		if r.Method != http.MethodPost {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		s.creativeReferencePrompt(w, r, account.ID)
	case "script-breakdown":
		if r.Method != http.MethodPost {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		s.creativeToolsScriptBreakdown(w, r, account.ID)
	default:
		previewError(w, http.StatusNotFound, "not_found", "接口不存在")
	}
	return true
}

// resolveScriptBreakdownModel mirrors the actual model fallback used by the tool.
func (s *Server) resolveScriptBreakdownModel(ctx context.Context) (creativestudio.RuntimeModel, error) {
	resolved, err := s.resolveCanvasStage(ctx, "vision")
	if err != nil {
		return s.resolveCanvasStage(ctx, "general_text")
	}
	return resolved, nil
}

func (s *Server) creativeToolsCapabilities(w http.ResponseWriter, r *http.Request) {
	_, ffmpegErr := exec.LookPath("ffmpeg")
	_, ffprobeErr := exec.LookPath("ffprobe")
	breakdown, breakdownErr := s.resolveScriptBreakdownModel(r.Context())
	asrCfg, asrSource, asrOK := s.resolveCreativeASRConfig(r.Context(), "")
	asrModel := ""
	if asrOK {
		asrModel = strings.TrimSpace(asrCfg.Model)
	}
	mediaOK(w, map[string]any{
		"ffmpeg":                    ffmpegErr == nil && ffprobeErr == nil,
		"asrConfigured":             asrOK,
		"asrModel":                  asrModel,
		"asrSource":                 asrSource,
		"visionConfigured":          breakdownErr == nil && breakdown.Stage == "vision",
		"scriptBreakdownConfigured": breakdownErr == nil,
	})
}
