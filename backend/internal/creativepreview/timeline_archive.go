package creativepreview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"infinite-canvas/backend/internal/canvas"
	"infinite-canvas/backend/internal/editing"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/operations"
	"infinite-canvas/backend/internal/timelinearchive"
)

const (
	timelineArchiveTask = "timeline_archive"
	timelineArchivePath = "/api/timeline/archives"
	archiveTTL          = 30 * time.Minute
)

func archiveTask(owner, project, operation string, plan timelinearchive.Plan) canvasTaskRow {
	snapshot, _ := json.Marshal(plan)
	return canvasTaskRow{UserID: owner, ProjectID: project, ClientOperationID: operation,
		Type: timelineArchiveTask, Prompt: "下载时间线素材包", InputJSON: string(snapshot)}
}

type archiveSources struct {
	objects taskObjectStore
	owner   string
}

func (a archiveSources) OpenArchiveMedia(ctx context.Context, id string) (canvas.ArchiveMedia, error) {
	res, body, n, err := a.objects.OpenStream(ctx, a.owner, id, 0)
	if err != nil || res == nil || res.UserID != a.owner || res.ID != id || body == nil {
		if body != nil {
			body.Close()
		}
		return canvas.ArchiveMedia{}, errCreativeToolResourceNotFound
	}
	return canvas.ArchiveMedia{Body: body, Bytes: n, MimeType: res.MimeType}, nil
}

// Use the server-issued ID and attempt, never a client-provided file path.
// Only successful tasks can open a file, so partial ZIPs are never downloadable.
func (s *Server) archivePath(row canvasTaskRow) string {
	return filepath.Join(s.archiveDir, fmt.Sprintf("%s-%d.zip", row.ID, row.Attempts))
}

func expireArchive(path string, modified time.Time) {
	remaining := time.Until(modified.Add(archiveTTL))
	if remaining <= 0 {
		_ = os.Remove(path)
		return
	}
	time.AfterFunc(remaining, func() { _ = os.Remove(path) })
}

// Re-arm expiration after a restart, including interrupted jobs.
func (s *Server) resumeArchiveCleanup() {
	files, _ := os.ReadDir(s.archiveDir)
	for _, file := range files {
		if !file.Type().IsRegular() || filepath.Ext(file.Name()) != ".zip" {
			continue
		}
		if info, err := file.Info(); err == nil {
			expireArchive(filepath.Join(s.archiveDir, file.Name()), info.ModTime())
		}
	}
}

func (s *Server) executeTimelineArchive(ctx context.Context, row canvasTaskRow) (canvasTaskExecResult, error) {
	var empty canvasTaskExecResult
	var plan timelinearchive.Plan
	if json.Unmarshal([]byte(row.InputJSON), &plan) != nil || plan.Name == "" || plan.Manifest == "" {
		return empty, errors.New("缺少素材包清单")
	}
	objects, err := canvasTaskObjects(s)
	if err != nil {
		return empty, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	s.updateCanvasTaskProgress(ctx, row.UserID, row.ID, 10, "等待打包")
	select {
	case activeCreativeToolJobs <- struct{}{}:
		defer func() { <-activeCreativeToolJobs }()
	case <-ctx.Done():
		return empty, errors.New("等待打包超时")
	}
	if err := os.MkdirAll(s.archiveDir, 0700); err != nil {
		return empty, errors.New("无法创建素材包临时目录")
	}
	path := s.archivePath(row)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return empty, errors.New("无法创建素材包文件")
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(path)
		}
	}()
	last := 0
	err = plan.Write(ctx, file, archiveSources{objects, row.UserID}, func(written int64) {
		percent := 10 + int(88*written/max(1, plan.MediaBytes))
		if percent > last {
			last = percent
			s.updateCanvasTaskProgress(ctx, row.UserID, row.ID, percent, "正在打包原始素材")
		}
	})
	info, statErr := file.Stat()
	closeErr := file.Close()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return empty, errors.New("素材包打包超时")
	}
	if err != nil {
		return empty, err
	}
	if statErr != nil || closeErr != nil {
		return empty, errors.New("保存素材包失败")
	}
	if ctx.Err() != nil {
		return empty, ctx.Err()
	}
	expireArchive(path, info.ModTime())
	keep = true
	return canvasTaskExecResult{Result: map[string]any{
		"fileName": plan.Name, "size": info.Size(), "mediaCount": len(plan.Files), "expiresAt": info.ModTime().Add(archiveTTL),
	}}, nil
}

func (s *Server) downloadTimelineArchive(w http.ResponseWriter, r *http.Request, owner, id string) {
	row, err := s.findCanvasTask(r.Context(), owner, id)
	if err != nil || row.Type != timelineArchiveTask || row.Status != "succeeded" {
		previewError(w, http.StatusNotFound, "archive_not_found", "素材包不存在或尚未就绪")
		return
	}
	var result struct {
		FileName  string    `json:"fileName"`
		ExpiresAt time.Time `json:"expiresAt"`
	}
	if json.Unmarshal([]byte(row.ResultJSON), &result) != nil || !time.Now().Before(result.ExpiresAt) {
		previewError(w, http.StatusGone, "archive_expired", "素材包已过期，请重新打包")
		return
	}
	file, err := os.Open(s.archivePath(*row))
	if err != nil {
		previewError(w, http.StatusGone, "archive_expired", "素材包已清理，请重新打包")
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": result.FileName}))
	http.ServeContent(w, r, result.FileName, time.Time{}, file)
}

// QueueTimelineArchive uses the very same authenticated source resolution and
// job runner for the assistant as the timeline's download button.
func (s *Server) QueueTimelineArchive(ctx context.Context, owner, project, op string, doc map[string]any, timeline editing.Project) (map[string]any, error) {
	if s.legacy == nil || s.tasks == nil || requireCanvasObjects(s) != nil {
		return nil, operations.Unsupported("media_unavailable", "素材服务不可用")
	}
	store, ok := s.legacy.signer.(creativeMediaStore)
	if !ok {
		return nil, operations.Unsupported("media_unavailable", "素材服务不可用")
	}
	plan, err := timelinearchive.Prepare(owner, doc, timeline, timelineResources{ctx: ctx, store: store, ready: make(map[string]*model.Resource)})
	if err != nil {
		return nil, operations.TimelineArchiveError(err)
	}
	row := archiveTask(owner, project, "assistant-archive:"+op, plan)
	if err = s.submitCanvasTask(ctx, &row); err != nil {
		return nil, operations.PreconditionFailed("archive_failed", "无法提交素材包任务", nil)
	}
	return map[string]any{"canvasId": project, "sourceRevision": doc["revision"], "status": row.Status, "taskId": row.ID, "fileName": plan.Name,
		"downloadPath": "/api/tasks/" + row.ID + "/archive", "charged": false, "editable": false}, nil
}
