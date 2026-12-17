package creativepreview

import (
	"context"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"infinite-canvas/backend/internal/model"
)

type mediaLibraryItem struct {
	ID, Kind, MIME, Date string
	Image, Video, Audio  bool
	Tags                 []string
}
type mediaLibraryPage struct {
	Items                []mediaLibraryItem
	Owner, CSRF          string
	Page, Previous, Next int
}

type pagedMediaStore interface {
	ListResourcesPage(context.Context, string, int, int) ([]model.Resource, error)
}

var mediaLibraryTemplate = template.Must(template.New("media-library").Parse(`<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>素材库 · 创意工作台</title><link rel="stylesheet" href="/creative-preview.css"><link rel="stylesheet" href="/creative-media-library.css"></head>
<body><header class="topbar"><div class="brand"><img src="/creative-preview-logo.svg" alt="" width="28" height="28"><span>创意工作台</span><span class="badge">本机演练</span></div><nav aria-label="工作区"><a href="/">返回工作区</a></nav></header>
<main class="workspace"><div class="heading"><div><p class="eyebrow">我的素材</p><h1>素材库</h1><p class="muted">按保存时间展示当前账号的素材，点击可读取原文件。</p></div></div><section class="panel" aria-labelledby="media-list-title"><h2 id="media-list-title">本页素材（{{len .Items}}）</h2>
<ul class="media-grid" role="list">{{range .Items}}{{$item := .}}<li class="media-card"><div class="media-preview">{{if .Image}}<img src="/api/resources/{{.ID}}/file" alt="{{.Kind}}预览" loading="lazy" width="320" height="180">{{else if .Video}}<video controls loading="lazy" preload="none" width="320" height="180" aria-label="视频预览 {{.ID}}"><source src="/api/resources/{{.ID}}/file" type="{{.MIME}}"></video>{{else if .Audio}}<audio controls loading="lazy" preload="none" aria-label="音频预览 {{.ID}}"><source src="/api/resources/{{.ID}}/file" type="{{.MIME}}"></audio>{{else}}<p>此格式请打开原文件查看</p>{{end}}</div><div class="media-meta"><strong>{{.Kind}}</strong><span>{{.Date}}</span><a href="/api/resources/{{.ID}}/file" aria-label="打开原文件（{{.Kind}}，{{.ID}}）">打开原文件</a><a href="/materials/versions/{{.ID}}">版本与引用</a></div><div class="media-tags"><h3 id="tag-title-{{.ID}}">标签</h3>{{range .Tags}}<form method="post" action="/materials/tags" aria-label="移除标签 {{.}}"><input type="hidden" name="owner" value="{{$.Owner}}"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="resource" value="{{$item.ID}}"><input type="hidden" name="tag" value="{{.}}"><button type="submit" name="action" value="remove">{{.}} ×</button></form>{{end}}<form method="post" action="/materials/tags" aria-labelledby="tag-title-{{.ID}}"><input type="hidden" name="owner" value="{{$.Owner}}"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="resource" value="{{.ID}}"><label for="tag-{{.ID}}">添加标签（最多 32 字）</label><input id="tag-{{.ID}}" name="tag" maxlength="32" required><button type="submit" name="action" value="add">添加</button></form></div></li>{{else}}<li>暂无素材</li>{{end}}</ul><nav aria-label="素材分页">{{if .Previous}}<a rel="prev" href="/materials?page={{.Previous}}">上一页</a>{{end}} <span>第 {{.Page}} 页</span> {{if .Next}}<a rel="next" href="/materials?page={{.Next}}">下一页</a>{{end}}</nav></section></main></body></html>`))

const mediaLibraryCSS = `.media-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(240px,1fr));gap:16px;list-style:none;padding:0}.media-card{overflow:hidden;border:1px solid #e2e8f0;border-radius:12px;background:#fff}.media-preview{display:flex;align-items:center;justify-content:center;min-height:180px;background:#f3f5f7}.media-preview img,.media-preview video{width:100%;height:180px;object-fit:contain}.media-preview audio{width:90%}.media-meta{display:flex;align-items:center;gap:10px;flex-wrap:wrap;padding:14px}.media-meta span{color:#64748b;font-size:12px}.media-meta a{margin-left:auto;color:#315fbd}.media-tags{padding:0 14px 14px}.media-tags h3{font-size:14px;margin:0 0 8px}.media-tags form{display:inline-block;margin:4px 4px 4px 0}.media-tags label{display:block;font-size:12px}.media-tags input{font:inherit;max-width:140px;padding:5px;border:1px solid #767676;border-radius:4px}.media-tags button{font:inherit;padding:5px 8px;border:1px solid #667085;border-radius:4px;background:#fff;color:#1f2937;cursor:pointer}.media-meta a:focus-visible,.media-tags input:focus-visible,.media-tags button:focus-visible{outline:3px solid #315fbd;outline-offset:3px}`

// ServeMediaLibrary renders only the authenticated owner's resources. Mount
// before the fallback router; asset bytes remain behind ServeMediaAPI.
func (s *Server) ServeMediaLibrary(w http.ResponseWriter, r *http.Request) bool {
	if s.serveMediaVersions(w, r) {
		return true
	}
	if s.serveMediaTags(w, r) {
		return true
	}
	if r.URL.Path == "/creative-media-library.css" && r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write([]byte(mediaLibraryCSS))
		return true
	}
	if r.URL.Path != "/materials" || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		http.Error(w, "请求来源无效", http.StatusForbidden)
		return true
	}
	if s.legacy == nil {
		http.NotFound(w, r)
		return true
	}
	store, ok := s.legacy.signer.(creativeMediaStore)
	if !ok {
		http.NotFound(w, r)
		return true
	}
	account, err := s.store.AuthenticateRequest(r)
	if err != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return true
	}
	pageNumber := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		n, parseErr := strconv.Atoi(raw)
		if parseErr != nil || n < 1 || n > 1000001 {
			http.Error(w, "页码无效", http.StatusBadRequest)
			return true
		}
		pageNumber = n
	}
	const pageSize = 60
	var resources []model.Resource
	if paged, ok := store.(pagedMediaStore); ok {
		resources, err = paged.ListResourcesPage(r.Context(), account.ID, pageSize+1, (pageNumber-1)*pageSize)
	} else {
		// Compatibility for backends that predate paged listing.
		resources, err = store.ListResources(r.Context(), account.ID, 1000)
		start := (pageNumber - 1) * pageSize
		if start >= len(resources) {
			resources = nil
		} else {
			resources = resources[start:]
			if len(resources) > pageSize+1 {
				resources = resources[:pageSize+1]
			}
		}
	}
	if err != nil {
		http.Error(w, "素材库暂不可用", http.StatusServiceUnavailable)
		return true
	}
	page := mediaLibraryPage{Items: make([]mediaLibraryItem, 0, len(resources)), Owner: account.ID, CSRF: mediaTagCSRF(r, account.ID), Page: pageNumber}
	if pageNumber > 1 {
		page.Previous = pageNumber - 1
	}
	if len(resources) > pageSize {
		page.Next = pageNumber + 1
		resources = resources[:pageSize]
	}
	var tags []mediaTag
	ids := make([]string, 0, len(resources))
	for _, resource := range resources {
		ids = append(ids, resource.ID)
	}
	if s.legacy.db == nil {
		http.Error(w, "素材标签暂不可用", http.StatusServiceUnavailable)
		return true
	}
	if len(ids) != 0 {
		if err := s.legacy.db.WithContext(r.Context()).Where("owner = ? AND resource_id IN ?", account.ID, ids).Order("tag").Find(&tags).Error; err != nil {
			http.Error(w, "素材标签暂不可用", http.StatusServiceUnavailable)
			return true
		}
	}
	tagMap := make(map[string][]string)
	for _, tag := range tags {
		tagMap[tag.ResourceID] = append(tagMap[tag.ResourceID], tag.Tag)
	}
	for _, res := range resources {
		if res.UserID != account.ID || !canvasID.MatchString(res.ID) {
			http.Error(w, "素材归属无法验证", http.StatusInternalServerError)
			return true
		}
		mime := strings.ToLower(strings.TrimSpace(strings.Split(res.MimeType, ";")[0]))
		item := mediaLibraryItem{ID: res.ID, MIME: mime, Date: res.CreatedAt.In(time.Local).Format("2006-01-02 15:04"), Kind: "文件", Tags: tagMap[res.ID]}
		switch mime {
		case "image/png", "image/jpeg", "image/webp", "image/gif":
			item.Kind = "图片"
			item.Image = true
		case "video/mp4", "video/webm", "video/quicktime":
			item.Kind = "视频"
			item.Video = true
		case "audio/mpeg", "audio/wave", "audio/wav", "audio/ogg", "audio/mp4":
			item.Kind = "音频"
			item.Audio = true
		}
		page.Items = append(page.Items, item)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Vary", "Sec-Fetch-Site")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; media-src 'self'; form-action 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
	if r.Method == http.MethodGet {
		_ = mediaLibraryTemplate.Execute(w, page)
	}
	return true
}
