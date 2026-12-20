package creativepreview

import (
	"embed"
	"net/http"
	"strings"
)

//go:embed ui/commerce-share.html ui/commerce-share.js ui/commerce-share.css
var commerceShareFiles embed.FS

const commerceSharePagePrefix = "/s/commerce/"

// serveCommerceSharePage exposes the public read-only plan preview page. The
// share token in the path is the capability; the page itself only fetches the
// token-scoped public JSON endpoint.
func (s *Server) serveCommerceSharePage(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	path := r.URL.Path
	var file, contentType string
	switch {
	case path == "/commerce-share.js":
		file, contentType = "ui/commerce-share.js", "text/javascript; charset=utf-8"
	case path == "/commerce-share.css":
		file, contentType = "ui/commerce-share.css", "text/css; charset=utf-8"
	case strings.HasPrefix(path, commerceSharePagePrefix):
		token := strings.TrimPrefix(path, commerceSharePagePrefix)
		token = strings.TrimSuffix(token, "/")
		if strings.Contains(token, "/") || !validCommerceShareToken(token) {
			http.NotFound(w, r)
			return true
		}
		file, contentType = "ui/commerce-share.html", "text/html; charset=utf-8"
	default:
		return false
	}
	data, err := commerceShareFiles.ReadFile(file)
	if err != nil {
		http.NotFound(w, r)
		return true
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Content-Type", contentType)
	if strings.HasSuffix(file, ".html") {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' https: http: data:; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		w.Header().Set("X-Frame-Options", "DENY")
	}
	if r.Method == http.MethodGet {
		_, _ = w.Write(data)
	}
	return true
}
