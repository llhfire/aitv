package creativepreview

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (s *Server) listCanvasTasks(w http.ResponseWriter, r *http.Request, userID string) {
	query := r.URL.Query()
	page, size := 1, 50
	if raw := query.Get("page"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 1_000_000 {
			previewError(w, http.StatusBadRequest, "invalid_page", "页码无效")
			return
		}
		page = value
	}
	if raw := query.Get("pageSize"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 100 {
			previewError(w, http.StatusBadRequest, "invalid_page", "页码无效")
			return
		}
		size = value
	}
	dbq := s.tasks.db.WithContext(r.Context()).Model(&canvasTaskRow{}).Where("user_id = ?", userID)
	if values, present := query["ids"]; present {
		ids := canvasTaskQueryIDs(strings.Join(values, ","))
		if len(ids) == 0 {
			mediaOK(w, []map[string]any{})
			return
		}
		dbq = dbq.Where("id IN ?", ids)
	}
	if strings.EqualFold(strings.TrimSpace(query.Get("activeOnly")), "true") {
		dbq = dbq.Where("status IN ?", []string{"queued", "running"})
	}
	if pid := strings.TrimSpace(query.Get("projectId")); pid != "" {
		dbq = dbq.Where("project_id = ?", pid)
	}
	if nid := strings.TrimSpace(query.Get("videoNodeId")); nid != "" {
		dbq = dbq.Where("node_id = ?", nid)
	}
	var rows []canvasTaskRow
	if err := dbq.Order("created_at DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		previewError(w, http.StatusInternalServerError, "task_list_failed", "任务列表读取失败")
		return
	}
	views := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		views = append(views, row.view())
	}
	mediaOK(w, views)
}
func (s *Server) canvasTaskLogs(w http.ResponseWriter, r *http.Request, userID, id string) {
	row, found := s.loadCanvasTask(w, r, userID, id)
	if !found {
		return
	}
	logs := []any{}
	if raw := strings.TrimSpace(row.LogsJSON); raw != "" {
		var parsed []any
		if json.Unmarshal([]byte(raw), &parsed) == nil && parsed != nil {
			logs = parsed
		}
	}
	mediaOK(w, logs)
}
func canvasTaskCursor(r *http.Request) (int64, error) {
	var cursor int64
	for _, raw := range []string{r.URL.Query().Get("after"), r.Header.Get("Last-Event-ID")} {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 0 {
			return 0, errors.New("invalid cursor")
		}
		if value > cursor {
			cursor = value
		}
	}
	return cursor, nil
}

type canvasTaskTextDelta struct {
	ID        string    `json:"id"`
	TaskID    string    `json:"taskId"`
	Sequence  int       `json:"sequence"`
	Content   string    `json:"content"`
	ByteCount int       `json:"byteCount"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func canvasTaskReplay(row canvasTaskRow, after int64) map[string]any {
	deltas := []canvasTaskTextDelta{}
	if text := canvasTaskText(row); after < 1 && text != "" {
		created := row.CreatedAt
		if created.IsZero() {
			created = row.UpdatedAt
		}
		deltas = append(deltas, canvasTaskTextDelta{ID: row.ID + "-1", TaskID: row.ID, Sequence: 1, Content: text, ByteCount: len(text), CreatedAt: created, ExpiresAt: created.Add(24 * time.Hour)})
	}
	return map[string]any{"deltas": deltas, "textDraft": row.TextDraft, "finalText": canvasTaskFinalText(row), "complete": canvasTaskTerminal(row.Status), "status": row.Status, "progress": row.Progress, "error": row.Error}
}
func (s *Server) canvasTaskTextDeltas(w http.ResponseWriter, r *http.Request, userID, id string) {
	row, found := s.loadCanvasTask(w, r, userID, id)
	if !found {
		return
	}
	after, err := canvasTaskCursor(r)
	if err != nil {
		previewError(w, http.StatusBadRequest, "invalid_cursor", "游标无效")
		return
	}
	mediaOK(w, canvasTaskReplay(*row, after))
}
func writeCanvasTaskSSE(w http.ResponseWriter, flusher http.Flusher, event string, id int, value any) bool {
	data, err := json.Marshal(value)
	if err != nil {
		return false
	}
	if id > 0 {
		if _, err := fmt.Fprintf(w, "id: %d\n", id); err != nil {
			return false
		}
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil {
		return false
	}
	if flusher != nil {
		flusher.Flush()
	}
	return true
}
func (s *Server) canvasTaskTextEvents(w http.ResponseWriter, r *http.Request, userID, id string) {
	after, err := canvasTaskCursor(r)
	if err != nil {
		previewError(w, http.StatusBadRequest, "invalid_cursor", "游标无效")
		return
	}
	row, found := s.loadCanvasTask(w, r, userID, id)
	if !found {
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	_, _ = fmt.Fprint(w, ": connected\n\n")
	if flusher != nil {
		flusher.Flush()
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if after < 1 {
			if !writeCanvasTaskSSE(w, flusher, "delta", 1, map[string]any{"sequence": 1, "content": canvasTaskText(*row)}) {
				return
			}
			after = 1
		}
		if canvasTaskTerminal(row.Status) {
			_ = writeCanvasTaskSSE(w, flusher, "terminal", 0, map[string]any{"status": row.Status, "textDraft": row.TextDraft, "finalText": canvasTaskFinalText(*row), "error": row.Error})
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			next, err := s.findCanvasTask(r.Context(), userID, id)
			if err != nil {
				_ = writeCanvasTaskSSE(w, flusher, "error", 0, map[string]string{"message": "任务不存在"})
				return
			}
			row = next
		}
	}
}

func canvasTaskQueryIDs(raw string) []string {
	seen := map[string]struct{}{}
	ids := make([]string, 0)
	for _, part := range strings.Split(raw, ",") {
		id := strings.TrimSpace(part)
		if id == "" || !canvasID.MatchString(id) {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
		if len(ids) >= 100 {
			break
		}
	}
	return ids
}
