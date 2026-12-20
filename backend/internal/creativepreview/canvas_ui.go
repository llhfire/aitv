package creativepreview

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"html/template"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"golang.org/x/net/html"
)

type canvasUI struct {
	files  fs.FS
	entry  string
	styles []string
}

// MountCanvasUI accepts a built frontend filesystem, not a user-controlled
// directory. The caller must supply a filesystem that prevents symlink escape.
func (s *Server) MountCanvasUI(files fs.FS) error {
	if files == nil {
		return errors.New("画布界面目录缺失")
	}
	index, err := fs.ReadFile(files, "index.html")
	if err != nil || len(index) > 1<<20 {
		return errors.New("画布界面构建文件不可用")
	}
	doc, err := html.Parse(bytes.NewReader(index))
	if err != nil {
		return errors.New("画布界面构建文件无效")
	}
	ui := &canvasUI{files: files}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			attrs := map[string]string{}
			for _, a := range n.Attr {
				attrs[a.Key] = a.Val
			}
			if n.Data == "script" && attrs["type"] == "module" && ui.entry == "" {
				ui.entry = safeBuiltAsset(attrs["src"])
			}
			if n.Data == "link" && attrs["rel"] == "stylesheet" {
				if asset := safeBuiltAsset(attrs["href"]); asset != "" {
					ui.styles = append(ui.styles, asset)
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	if ui.entry == "" || len(ui.styles) == 0 {
		return errors.New("画布界面入口或样式缺失")
	}
	for _, asset := range append([]string{ui.entry}, ui.styles...) {
		info, err := fs.Stat(files, strings.TrimPrefix(asset, "/"))
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("画布界面资源缺失")
		}
	}
	s.ui = ui
	return nil
}

func safeBuiltAsset(value string) string {
	value = strings.TrimPrefix(value, "./")
	value = strings.TrimPrefix(value, "/")
	if !strings.HasPrefix(value, "static/") || !fs.ValidPath(value) || strings.ContainsAny(value, "?#\\") {
		return ""
	}
	return "/" + value
}

var canvasHTML = template.Must(template.New("canvas").Parse(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>画布 · 创意工作台</title>{{range .Styles}}<link rel="stylesheet" href="{{.}}">{{end}}<script nonce="{{.Nonce}}" type="module" src="{{.Entry}}"></script></head><body><div id="root"></div></body></html>`))

func (s *Server) serveCanvasUI(w http.ResponseWriter, r *http.Request) bool {
	if s.ui == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	p := r.URL.Path
	parts := strings.Split(p, "/")
	adminPage := p == "/admin" || p == "/admin/analytics" || p == "/admin/users" || p == "/admin/orgs" || p == "/admin/pricing" || p == "/admin/promotions" || p == "/admin/tasks" || p == "/admin/models" || p == "/admin/audits"
	studioDetail := len(parts) == 4 && parts[1] == "studio" && (parts[2] == "marketing" || parts[2] == "drama" || parts[2] == "skit" || parts[2] == "reference") && (parts[3] == "new" || canvasID.MatchString(parts[3]))
	page := adminPage || p == "/canvas" || p == "/studio/oneclick" || p == "/studio/marketing" || p == "/studio/drama" || p == "/studio/skit" || p == "/studio/reference" || p == "/studio/tools" || p == "/studio/commerce" || studioDetail || (len(parts) == 4 && parts[1] == "studio" && parts[2] == "commerce" && canvasID.MatchString(parts[3])) || p == "/tasks" || p == "/library" || p == "/credits" || p == "/promoter" || p == "/archive" || p == "/operations" || (len(parts) == 3 && parts[1] == "canvas" && canvasID.MatchString(parts[2]))
	if page {
		account, err := s.store.AuthenticateRequest(r)
		if err != nil {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return true
		}
		if (p == "/operations" || adminPage) && account.Role != "admin" {
			http.Error(w, "无权访问", http.StatusForbidden)
			return true
		}
		if p == "/promoter" && account.Role != "promoter" {
			http.Error(w, "无权访问", http.StatusForbidden)
			return true
		}
		var nonceBytes [18]byte
		if _, err := rand.Read(nonceBytes[:]); err != nil {
			http.Error(w, "画布暂不可用", 500)
			return true
		}
		nonce := base64.StdEncoding.EncodeToString(nonceBytes[:])
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'nonce-"+nonce+"' 'strict-dynamic' 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' data: blob:; font-src 'self' data:; worker-src 'self' blob:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		if r.Method == http.MethodGet {
			_ = canvasHTML.Execute(w, struct {
				Entry  string
				Styles []string
				Nonce  string
			}{s.ui.entry, s.ui.styles, nonce})
		}
		return true
	}
	name := strings.TrimPrefix(p, "/")
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\") {
		return false
	}
	if !(strings.HasPrefix(name, "static/") || strings.HasPrefix(name, "fonts/") || strings.HasPrefix(name, "icons/") || strings.HasPrefix(name, "images/") || strings.HasPrefix(name, "canvas/models/")) {
		return false
	}
	file, err := s.ui.files.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return true
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<20 {
		http.NotFound(w, r)
		return true
	}
	if typ := mime.TypeByExtension(path.Ext(name)); typ != "" {
		w.Header().Set("Content-Type", typ)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	if seeker, ok := file.(io.ReadSeeker); ok {
		http.ServeContent(w, r, name, time.Time{}, seeker)
		return true
	}
	data, err := io.ReadAll(io.LimitReader(file, 64<<20))
	if err != nil {
		http.Error(w, "资源读取失败", 500)
		return true
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
	return true
}
