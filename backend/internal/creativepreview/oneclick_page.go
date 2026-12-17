package creativepreview

import (
	"embed"
	"net/http"
	"strings"
)

//go:embed ui/oneclick.html ui/oneclick.js ui/oneclick.css
var oneclickFiles embed.FS

// ServeOneclickPage exposes only this fixed page and its static assets; the
// caller must enforce the preview's exact Host before calling it.
func (s *Server) ServeOneclickPage(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	var file, contentType string
	switch r.URL.Path {
	case "/oneclick":
		file = "ui/oneclick.html"
		contentType = "text/html; charset=utf-8"
	case "/oneclick.js":
		file = "ui/oneclick.js"
		contentType = "text/javascript; charset=utf-8"
	case "/oneclick.css":
		file = "ui/oneclick.css"
		contentType = "text/css; charset=utf-8"
	default:
		return false
	}
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		http.Error(w, "请求来源无效", 403)
		return true
	}
	if r.URL.Path == "/oneclick" {
		if _, err := s.store.AuthenticateRequest(r); err != nil {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return true
		}
	}
	data, err := oneclickFiles.ReadFile(file)
	if err != nil {
		http.NotFound(w, r)
		return true
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Type", contentType)
	if r.URL.Path == "/oneclick" {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		w.Header().Set("X-Frame-Options", "DENY")
	}
	if r.Method == http.MethodGet {
		_, _ = w.Write(data)
	}
	return true
}
