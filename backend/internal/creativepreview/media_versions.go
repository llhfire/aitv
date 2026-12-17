package creativepreview

import (
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/bootstrap"
)

type mediaVersion struct {
	Owner      string    `json:"-"`
	RootID     string    `json:"-"`
	ResourceID string    `json:"resourceId"`
	Sequence   int       `json:"sequence"`
	CreatedAt  time.Time `json:"createdAt"`
}

func (mediaVersion) TableName() string { return "creative_media_versions" }

type mediaVersionPage struct {
	Owner, CSRF, ID string
	Options         []mediaOption
	Versions        []mediaVersion
	Lineage         bootstrap.MediaLineage
}
type mediaOption struct{ ID, Name string }

var versionTemplate = template.Must(template.New("versions").Parse(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>素材版本 · 创意工作台</title><link rel="stylesheet" href="/creative-preview.css"></head><body><main class="workspace"><a href="/materials">返回素材库</a><h1>素材版本与引用</h1><p>此处的版本关联不会覆盖任何文件。当前画布按已知素材引用字段精确扫描；历史与项目显示已记录的关联。最多扫描 1000 个画布、单个 8 MB、总计 64 MB；超限或无法解析时会报错。</p><h2>版本记录</h2><ul>{{range .Versions}}<li>版本 {{.Sequence}} · <a href="/api/resources/{{.ResourceID}}/file">查看文件</a></li>{{else}}<li>当前素材尚未关联其他版本</li>{{end}}</ul><h2>迁入的历史素材版本</h2><ul>{{range .Lineage.Versions}}<li>{{.Title}} · 版本 {{.Version}} · <a href="/api/resources/{{.ResourceID}}/file">查看文件</a></li>{{else}}<li>暂无记录</li>{{end}}</ul><h2>当前画布引用</h2><ul>{{range .Lineage.Current}}<li>{{.CanvasTitle}}</li>{{else}}<li>暂无记录</li>{{end}}</ul><h2>画布历史引用</h2><ul>{{range .Lineage.History}}<li>{{.CanvasTitle}} · 历史版本 {{.Revision}}</li>{{else}}<li>暂无记录</li>{{end}}</ul><h2>项目素材引用</h2><ul>{{range .Lineage.Projects}}<li>{{.ProjectName}}</li>{{else}}<li>暂无记录</li>{{end}}</ul><form method="post" action="/materials/versions/{{.ID}}"><input type="hidden" name="owner" value="{{.Owner}}"><input type="hidden" name="csrf" value="{{.CSRF}}"><label for="version-resource">关联已有素材作为新版本</label><select id="version-resource" name="resource" required><option value="">请选择素材</option>{{range .Options}}<option value="{{.ID}}">{{.Name}}</option>{{end}}</select><button type="submit">添加版本</button></form></main></body></html>`))

func (s *Server) serveMediaVersions(w http.ResponseWriter, r *http.Request) bool {
	prefix := "/materials/versions/"
	api := false
	if strings.HasPrefix(r.URL.Path, "/api/materials/lineage/") {
		prefix = "/api/materials/lineage/"
		api = true
	}
	if !strings.HasPrefix(r.URL.Path, prefix) {
		return false
	}
	id := strings.TrimPrefix(r.URL.Path, prefix)
	if !canvasID.MatchString(id) || s.legacy == nil || s.legacy.db == nil {
		http.NotFound(w, r)
		return true
	}
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		http.Error(w, "请求来源无效", 403)
		return true
	}
	account, err := s.store.AuthenticateRequest(r)
	if err != nil {
		http.Error(w, "请先登录", 401)
		return true
	}
	if api && r.Header.Get("X-Creative-Workspace-Id") != account.ID {
		http.Error(w, "账号会话已变化", 409)
		return true
	}
	store, ok := s.legacy.signer.(creativeMediaStore)
	if !ok {
		http.NotFound(w, r)
		return true
	}
	res, err := store.LookupResource(r.Context(), account.ID, id)
	if err != nil || res == nil || res.ID != id || res.UserID != account.ID {
		http.NotFound(w, r)
		return true
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodPost {
		if s.origin == "" || r.Header.Get("Origin") != s.origin {
			http.Error(w, "请求来源无效", 403)
			return true
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		var next string
		if api {
			var input struct {
				ResourceID string `json:"resourceId"`
			}
			decoder := json.NewDecoder(r.Body)
			decoder.DisallowUnknownFields()
			if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
				http.Error(w, "参数无效", 400)
				return true
			}
			next = input.ResourceID
		} else {
			if r.ParseForm() != nil {
				http.Error(w, "参数无效", 400)
				return true
			}
			if !secureMediaForm(r, account.ID) {
				http.Error(w, "账号会话已变化", 409)
				return true
			}
			next = r.Form.Get("resource")
		}
		if !canvasID.MatchString(next) || next == id {
			http.Error(w, "请选择其他素材", 400)
			return true
		}
		other, err := store.LookupResource(r.Context(), account.ID, next)
		if err != nil || other == nil || other.UserID != account.ID || other.ID != next {
			http.NotFound(w, r)
			return true
		}
		if strings.SplitN(res.MimeType, "/", 2)[0] != strings.SplitN(other.MimeType, "/", 2)[0] {
			http.Error(w, "素材类型不一致", 400)
			return true
		}
		err = s.legacy.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
			var current mediaVersion
			err := tx.Where("owner=? AND resource_id=?", account.ID, id).Take(&current).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				current = mediaVersion{Owner: account.ID, RootID: id, ResourceID: id, Sequence: 1, CreatedAt: time.Now().UTC()}
				if err = tx.Create(&current).Error; err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
			var existing mediaVersion
			err = tx.Where("owner=? AND resource_id=?", account.ID, next).Take(&existing).Error
			if err == nil {
				if existing.RootID == current.RootID {
					return nil
				}
				return gorm.ErrDuplicatedKey
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			var max int
			if err = tx.Model(&mediaVersion{}).Where("owner=? AND root_id=?", account.ID, current.RootID).Select("COALESCE(MAX(sequence),0)").Scan(&max).Error; err != nil {
				return err
			}
			if max >= 100 {
				return gorm.ErrInvalidData
			}
			return tx.Create(&mediaVersion{Owner: account.ID, RootID: current.RootID, ResourceID: next, Sequence: max + 1, CreatedAt: time.Now().UTC()}).Error
		})
		if err != nil {
			http.Error(w, "版本关联失败，素材可能已属于其他版本组", 409)
			return true
		}
		if api {
			mediaOK(w, map[string]any{"saved": true})
			return true
		}
		http.Redirect(w, r, prefix+id, 303)
		return true
	}
	if r.Method != http.MethodGet {
		http.Error(w, "请求方法不支持", 405)
		return true
	}
	if api && r.Header.Get("X-Creative-Workspace-Id") != account.ID {
		http.Error(w, "账号会话已变化", 409)
		return true
	}
	page := mediaVersionPage{Owner: account.ID, CSRF: mediaTagCSRF(r, account.ID), ID: id}
	var current mediaVersion
	err = s.legacy.db.WithContext(r.Context()).Where("owner=? AND resource_id=?", account.ID, id).Take(&current).Error
	if err == nil {
		if err = s.legacy.db.WithContext(r.Context()).Where("owner=? AND root_id=?", account.ID, current.RootID).Order("sequence").Find(&page.Versions).Error; err != nil {
			http.Error(w, "版本不可用", 500)
			return true
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		http.Error(w, "版本不可用", 500)
		return true
	}
	for _, v := range page.Versions {
		owned, e := store.LookupResource(r.Context(), account.ID, v.ResourceID)
		if e != nil || owned == nil || owned.UserID != account.ID || owned.ID != v.ResourceID {
			http.Error(w, "版本归属无法验证", 500)
			return true
		}
	}
	if s.canvas != nil {
		page.Lineage, err = s.canvas.ReadMediaLineage(r.Context(), account.ID, id)
		if err != nil {
			http.Error(w, "历史引用不可用", 500)
			return true
		}
		filtered := page.Lineage.Versions[:0]
		for _, v := range page.Lineage.Versions {
			owned, e := store.LookupResource(r.Context(), account.ID, v.ResourceID)
			if e == nil && owned != nil && owned.UserID == account.ID && owned.ID == v.ResourceID {
				filtered = append(filtered, v)
			}
		}
		page.Lineage.Versions = filtered
	}
	if api {
		mediaOK(w, map[string]any{"versions": page.Versions, "lineage": page.Lineage})
		return true
	}
	resources, err := store.ListResources(r.Context(), account.ID, 1000)
	if err != nil {
		http.Error(w, "素材不可用", 500)
		return true
	}
	for _, item := range resources {
		if item.UserID == account.ID && item.ID != id && canvasID.MatchString(item.ID) && strings.SplitN(item.MimeType, "/", 2)[0] == strings.SplitN(res.MimeType, "/", 2)[0] {
			page.Options = append(page.Options, mediaOption{ID: item.ID, Name: item.ID})
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	_ = versionTemplate.Execute(w, page)
	return true
}
