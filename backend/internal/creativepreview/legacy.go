package creativepreview

import (
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/legacyimport"
	"infinite-canvas/backend/internal/model"
)

type legacySigner interface {
	PresignDownloadURL(ctx context.Context, owner, id, mode string) (*model.Resource, string, error)
}
type legacyCatalog struct {
	db      *gorm.DB
	signer  legacySigner
	objects taskObjectStore
}

func (s *Server) MountLegacy(db *gorm.DB, signer legacySigner) error {
	if db == nil || signer == nil || !db.Migrator().HasTable(&legacyimport.ArchivedRow{}) || !db.Migrator().HasTable(&legacyimport.MediaMapping{}) {
		return errors.New("旧数据归档不可用")
	}
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS creative_media_tags (owner TEXT NOT NULL, resource_id TEXT NOT NULL, tag TEXT NOT NULL, PRIMARY KEY(owner, resource_id, tag))`).Error; err != nil {
		return errors.New("素材标签存储不可用")
	}
	timestampType := "DATETIME"
	if db.Dialector != nil && db.Dialector.Name() == "postgres" {
		timestampType = "TIMESTAMP"
	}
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS creative_media_versions (owner TEXT NOT NULL, root_id TEXT NOT NULL, resource_id TEXT NOT NULL, sequence INTEGER NOT NULL, created_at ` + timestampType + ` NOT NULL, PRIMARY KEY(owner, root_id, sequence), UNIQUE(owner, resource_id))`).Error; err != nil {
		return errors.New("素材版本存储不可用")
	}
	s.legacy = &legacyCatalog{db: db, signer: signer}
	if objects, ok := signer.(taskObjectStore); ok {
		s.legacy.objects = objects
	}
	return nil
}

type legacyLink struct {
	Name string `json:"name"`
	ID   string `json:"id"`
}
type legacyWork struct {
	Title  string       `json:"title"`
	Type   string       `json:"type"`
	Status string       `json:"status"`
	Files  []legacyLink `json:"files"`
}
type legacyPage struct {
	Works    []legacyWork `json:"works"`
	Media    []legacyLink `json:"media"`
	Canvases int          `json:"canvases"`
}

var legacyTemplate = template.Must(template.ParseFS(pageFiles, "ui/legacy.html"))

func textValue(m map[string]any, key string) string { v, _ := m[key].(string); return v }
func clipText(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return string(r)
}
func collectMedia(value any, links map[string]legacyLink, out map[string]legacyLink) {
	switch v := value.(type) {
	case string:
		parsed, err := url.Parse(v)
		if err == nil {
			const prefix = "/api/marketing-studio/media/"
			if strings.HasPrefix(parsed.Path, prefix) {
				key := strings.TrimPrefix(parsed.Path, prefix)
				if item, ok := links[key]; ok {
					out[key] = item
				}
			}
		}
	case []any:
		for _, x := range v {
			collectMedia(x, links, out)
		}
	case map[string]any:
		for _, x := range v {
			collectMedia(x, links, out)
		}
	}
}
func (s *Server) serveLegacy(w http.ResponseWriter, r *http.Request) bool {
	if s.legacy == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	isAPI := r.URL.Path == "/api/creative-legacy" && r.Method == http.MethodGet
	isPage := r.URL.Path == "/legacy" || isAPI
	prefix := "/legacy/media/"
	isMedia := strings.HasPrefix(r.URL.Path, prefix) && canvasID.MatchString(strings.TrimPrefix(r.URL.Path, prefix))
	if !isPage && !isMedia {
		return false
	}
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		http.Error(w, "请求来源无效", http.StatusForbidden)
		return true
	}
	account, err := s.store.AuthenticateRequest(r)
	if err != nil {
		if isAPI {
			previewError(w, http.StatusUnauthorized, "unauthenticated", "请先登录")
		} else {
			http.Redirect(w, r, "/", http.StatusSeeOther)
		}
		return true
	}
	if isAPI && r.Header.Get("X-Creative-Workspace-Id") != account.ID {
		previewError(w, http.StatusConflict, "workspace_session_changed", "账号会话已变化，请重新打开工作区")
		return true
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Vary", "Sec-Fetch-Site")
	if isMedia {
		id := strings.TrimPrefix(r.URL.Path, prefix)
		_, link, err := s.legacy.signer.PresignDownloadURL(r.Context(), account.ID, id, "inline")
		if err != nil {
			http.NotFound(w, r)
			return true
		}
		http.Redirect(w, r, link, http.StatusTemporaryRedirect)
		return true
	}
	var rows []legacyimport.ArchivedRow
	if err = s.legacy.db.WithContext(r.Context()).Where("owner = ? AND table_name IN ?", account.ID, []string{"Creation", "MediaAsset", "WorkspaceProject"}).Find(&rows).Error; err != nil {
		http.Error(w, "旧作品暂时无法读取", 500)
		return true
	}
	var mappings []legacyimport.MediaMapping
	if err = s.legacy.db.WithContext(r.Context()).Where("owner = ?", account.ID).Find(&mappings).Error; err != nil {
		http.Error(w, "旧素材暂时无法读取", 500)
		return true
	}
	links := map[string]legacyLink{}
	for _, m := range mappings {
		links[m.SourceKey] = legacyLink{Name: "查看素材", ID: m.ResourceID}
	}
	data := legacyPage{Works: []legacyWork{}, Media: []legacyLink{}}
	for _, row := range rows {
		values, err := legacyimport.DecodeArchivedRow(row)
		if err != nil {
			http.Error(w, "旧数据无法解析", 500)
			return true
		}
		switch row.Table {
		case "WorkspaceProject":
			data.Canvases++
		case "MediaAsset":
			key := textValue(values, "key")
			if l, ok := links[key]; ok {
				name := clipText(textValue(values, "displayName"), 80)
				if name == "" {
					name = "素材"
				}
				l.Name = name
				links[key] = l
				data.Media = append(data.Media, l)
			}
		}
	}
	names := map[string]string{"marketing-studio": "产品口播广告", "drama-studio": "短剧创作", "ad-reference": "参考广告创作", "ad-skit": "搞笑带货小剧场"}
	statuses := map[string]string{"completed": "已完成", "failed": "失败", "processing": "原记录处理中", "pending": "原记录待处理", "persisting": "原记录保存中"}
	for _, row := range rows {
		if row.Table != "Creation" {
			continue
		}
		v, err := legacyimport.DecodeArchivedRow(row)
		if err != nil {
			http.Error(w, "旧作品无法解析", 500)
			return true
		}
		name := names[textValue(v, "templateId")]
		if name == "" {
			name = "其他作品"
		}
		status := statuses[textValue(v, "status")]
		if status == "" {
			status = "未知"
		}
		title := clipText(textValue(v, "prompt"), 120)
		if title == "" {
			title = "未命名作品"
		}
		found := map[string]legacyLink{}
		for _, field := range []string{"outputs", "assets", "inputImage"} {
			raw := textValue(v, field)
			var parsed any
			if json.Unmarshal([]byte(raw), &parsed) == nil {
				collectMedia(parsed, links, found)
			} else {
				collectMedia(raw, links, found)
			}
		}
		work := legacyWork{Title: title, Type: name, Status: status, Files: []legacyLink{}}
		for _, l := range found {
			work.Files = append(work.Files, l)
		}
		sort.Slice(work.Files, func(i, j int) bool { return work.Files[i].ID < work.Files[j].ID })
		data.Works = append(data.Works, work)
	}
	sort.Slice(data.Media, func(i, j int) bool { return data.Media[i].Name < data.Media[j].Name })
	if isAPI {
		mediaOK(w, data)
		return true
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodGet {
		_ = legacyTemplate.Execute(w, data)
	}
	return true
}
