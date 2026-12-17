package creativepreview

import (
	"embed"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"infinite-canvas/backend/internal/bootstrap"
	"infinite-canvas/backend/internal/creativestudio"
)

//go:embed ui/operations.html
var operationsFiles embed.FS
var operationsTemplate = template.Must(template.ParseFS(operationsFiles, "ui/operations.html"))

type operationsPage struct {
	Category, Owner, Status string
	Rows                    []creativestudio.OperationalRecord
	Total                   int64
	Page                    int
	Previous, Next          string
}

func (s *Server) serveOperations(w http.ResponseWriter, r *http.Request) bool {
	api := r.URL.Path == "/api/creative-operations/data"
	if r.URL.Path != "/admin/data" && !api {
		return false
	}
	if r.Method != http.MethodGet {
		http.Error(w, "方法不允许", http.StatusMethodNotAllowed)
		return true
	}
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		http.Error(w, "请求来源无效", http.StatusForbidden)
		return true
	}
	actor, err := s.store.AuthenticateRequest(r)
	if err != nil {
		http.Error(w, "请先登录", http.StatusUnauthorized)
		return true
	}
	if actor.Role != "admin" {
		http.Error(w, "无权访问", http.StatusForbidden)
		return true
	}
	if api && r.Header.Get("X-Creative-Workspace-Id") != actor.ID {
		previewError(w, http.StatusConflict, "workspace_session_changed", "账号会话已变化，请重新打开工作区")
		return true
	}
	category := r.URL.Query().Get("category")
	if category == "" {
		category = "jobs"
	}
	owner, status := strings.TrimSpace(r.URL.Query().Get("owner")), strings.TrimSpace(r.URL.Query().Get("status"))
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 || page > 100000 {
			http.Error(w, "页码无效", 400)
			return true
		}
	}
	if len(owner) > 128 || len(status) > 32 {
		http.Error(w, "筛选条件无效", 400)
		return true
	}
	data := operationsPage{Category: category, Owner: owner, Status: status, Page: page}
	switch category {
	case "jobs", "ledger", "audit":
		data.Rows, data.Total, err = s.store.ListOperationalRecords(r.Context(), actor.ID, category, owner, status, page)
	case "canvases":
		if s.canvas == nil || status != "" {
			http.Error(w, "数据暂不可用", http.StatusServiceUnavailable)
			return true
		}
		var rows []bootstrap.OperationalCanvas
		rows, data.Total, err = s.canvas.OperationalCanvasPage(r.Context(), owner, page)
		for _, row := range rows {
			data.Rows = append(data.Rows, creativestudio.OperationalRecord{ID: row.ID, Owner: row.Owner, Kind: row.Kind, Amount: row.Amount, CreatedAt: row.CreatedAt})
		}
	case "assets", "works":
		if s.legacy == nil || status != "" {
			http.Error(w, "数据暂不可用", http.StatusServiceUnavailable)
			return true
		}
		db := s.legacy.db.WithContext(r.Context())
		table, fields := "creative_tos_resources", "id, owner, kind, status, size AS amount, created_at"
		if category == "works" {
			table = "creative_legacy_archive"
			fields = "source_key AS id, owner, table_name AS kind, created_at"
		}
		if !db.Migrator().HasTable(table) {
			http.Error(w, "数据暂不可用", http.StatusServiceUnavailable)
			return true
		}
		q := db.Table(table)
		if category == "works" {
			q = q.Where("table_name = ?", "Creation")
		}
		if owner != "" {
			q = q.Where("owner = ?", owner)
		}
		if err = q.Count(&data.Total).Error; err == nil {
			err = q.Select(fields).Order("created_at DESC").Limit(30).Offset((page - 1) * 30).Scan(&data.Rows).Error
		}
	default:
		http.Error(w, "数据类型无效", 400)
		return true
	}
	if err != nil {
		http.Error(w, "数据暂不可用", http.StatusServiceUnavailable)
		return true
	}
	statuses := map[string]string{"queued": "等待中", "running": "执行中", "completed": "已完成", "failed": "失败", "needs_attention": "待核对", "ready": "可用"}
	kinds := map[string]string{"marketing-studio": "产品口播广告", "drama-studio": "短剧创作", "ad-reference": "参考广告创作", "ad-skit": "搞笑带货小剧场", "image": "图片", "video": "视频", "audio": "音频", "Creation": "旧作品", "create_account": "创建账号", "grant_credits": "调整积分", "model_stage_save": "保存模型配置", "model_stage_verify": "验证模型配置", "model_stage_price": "设置阶段积分"}
	for i := range data.Rows {
		if text, ok := statuses[data.Rows[i].Status]; ok {
			data.Rows[i].Status = text
		}
		if text, ok := kinds[data.Rows[i].Kind]; ok && category != "canvases" {
			data.Rows[i].Kind = text
		}
	}
	if api {
		w.Header().Set("Cache-Control", "private, no-store")
		mediaOK(w, map[string]any{"rows": data.Rows, "total": data.Total, "page": page})
		return true
	}
	link := func(p int) string {
		v := url.Values{"category": {category}, "page": {strconv.Itoa(p)}}
		if owner != "" {
			v.Set("owner", owner)
		}
		if status != "" {
			v.Set("status", status)
		}
		return "/admin/data?" + v.Encode()
	}
	if page > 1 {
		data.Previous = link(page - 1)
	}
	if int64(page)*30 < data.Total {
		data.Next = link(page + 1)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	_ = operationsTemplate.Execute(w, data)
	return true
}
