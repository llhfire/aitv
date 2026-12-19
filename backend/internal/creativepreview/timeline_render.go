package creativepreview

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	"infinite-canvas/backend/internal/editing"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/mediatools"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/task"
	"infinite-canvas/backend/internal/timelinearchive"
	"infinite-canvas/backend/internal/timelinesources"
)

// Lookups are confined to one authenticated submission. Repeated cuts from
// the same source only need one metadata lookup.
type timelineResources struct {
	ctx   context.Context
	store creativeMediaStore
	ready map[string]*model.Resource
}

func (m timelineResources) OwnedReadyResource(owner, id string) (*model.Resource, error) {
	if res := m.ready[id]; res != nil && res.UserID == owner {
		return res, nil
	}
	res, err := m.store.LookupResource(m.ctx, owner, id)
	var appErr *kernel.AppError
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) && !errors.As(err, &appErr) {
		return nil, err
	}
	if err != nil || res == nil || res.UserID != owner || res.ID != id || res.Status != model.ResourceStatusReady {
		return nil, &timelinesources.Error{
			Kind: timelinesources.KindPreconditionFailed, Reason: "timeline_source_not_ready",
			Message: "时间线素材不存在、尚未就绪或无权访问",
		}
	}
	m.ready[id] = res
	return res, nil
}

func (s *Server) createTimelineTask(w http.ResponseWriter, r *http.Request, owner string) {
	var req task.TimelineRenderCreateRequest
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		previewError(w, http.StatusBadRequest, "invalid_request", "时间线参数无效")
		return
	}
	req.ProjectID = strings.TrimSpace(req.ProjectID)
	req.ClientOperationID = strings.TrimSpace(req.ClientOperationID)
	if !canvasID.MatchString(req.ProjectID) || len(req.ClientOperationID) > 191 {
		previewError(w, http.StatusBadRequest, "invalid_request", "画布或导出操作编号无效")
		return
	}
	store, ok := s.canvasMediaStore(w)
	if !ok {
		return
	}
	if _, ok := s.creativeToolObjects(w); !ok {
		return
	}
	raw, err := s.currentCanvas().UserCanvasProject(owner, req.ProjectID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		previewError(w, http.StatusNotFound, "canvas_not_found", "画布不存在或无权访问")
		return
	}
	var doc map[string]any
	if err != nil || json.Unmarshal(raw, &doc) != nil || doc == nil {
		previewError(w, http.StatusInternalServerError, "canvas_read_failed", "读取画布失败")
		return
	}
	// Resolve against the saved nodes, but allow owned media inserted directly
	// into the timeline draft before the canvas is saved again.
	resources := timelineResources{ctx: r.Context(), store: store, ready: make(map[string]*model.Resource)}
	if r.URL.Path == timelineArchivePath {
		plan, err := timelinearchive.Prepare(owner, doc, req.Timeline, resources)
		if err != nil {
			var sourceErr *timelinesources.Error
			if errors.As(err, &sourceErr) {
				timelineSourceError(w, sourceErr)
			} else {
				previewError(w, http.StatusBadRequest, "invalid_timeline", err.Error())
			}
			return
		}
		s.enqueueCanvasTask(w, r, archiveTask(owner, req.ProjectID, req.ClientOperationID, plan))
		return
	}
	sources, err := timelinesources.Resolve(owner, doc, &req.Timeline, timelinesources.Ports{Resources: resources}, timelinesources.Options{})
	if err != nil {
		var sourceErr *timelinesources.Error
		if !errors.As(err, &sourceErr) {
			previewError(w, http.StatusInternalServerError, "resource_read_failed", "读取时间线素材失败")
			return
		}
		timelineSourceError(w, sourceErr)
		return
	}
	if _, err := editing.Compile(req.Timeline, sources, req.Options); err != nil {
		previewError(w, http.StatusBadRequest, "invalid_timeline", err.Error())
		return
	}
	input, err := json.Marshal(task.TimelineRenderInput{ProjectID: req.ProjectID, Timeline: req.Timeline, Options: req.Options})
	if err != nil {
		previewError(w, http.StatusBadRequest, "invalid_timeline", "无法保存时间线快照")
		return
	}
	s.enqueueCanvasTask(w, r, canvasTaskRow{
		UserID: owner, ProjectID: req.ProjectID, ClientOperationID: req.ClientOperationID,
		Type: model.TaskTypeTimelineRender, Prompt: task.LocalExecutorRenderPrompt,
		Model: task.LocalExecutorRenderModel, InputJSON: string(input),
	})
}

func (s *Server) executeTimelineRender(ctx context.Context, row canvasTaskRow) (canvasTaskExecResult, error) {
	var input task.TimelineRenderInput
	if json.Unmarshal([]byte(row.InputJSON), &input) != nil || input.ProjectID == "" || input.ProjectID != row.ProjectID {
		return canvasTaskExecResult{}, errors.New("任务缺少有效的时间线快照")
	}
	// Native compilation uses only the frozen resource IDs, never a node ID
	// or a newer canvas revision that may now point at another take.
	plan, err := editing.Compile(input.Timeline, nil, input.Options)
	if err != nil {
		return canvasTaskExecResult{}, err
	}
	objects, err := canvasTaskObjects(s)
	if err != nil {
		return canvasTaskExecResult{}, err
	}
	renderCtx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	s.updateCanvasTaskProgress(ctx, row.UserID, row.ID, 10, "等待渲染…")
	select {
	case activeCreativeToolJobs <- struct{}{}:
		defer func() { <-activeCreativeToolJobs }()
	case <-renderCtx.Done():
		return canvasTaskExecResult{}, errors.New("等待渲染超时")
	}
	renderer := editing.Renderer{Sources: editing.NewMIMEOpener(func(ctx context.Context, id string) (io.ReadCloser, string, error) {
		res, stream, _, err := objects.OpenStream(ctx, row.UserID, id, canvasMaxVideoBytes)
		if err != nil || stream == nil || res == nil || res.UserID != row.UserID || res.ID != id {
			if stream != nil {
				stream.Close()
			}
			return nil, "", errCreativeToolResourceNotFound
		}
		return stream, res.MimeType, nil
	})}
	output, cleanup, err := renderer.Render(renderCtx, plan, func(stage string, percent int) error {
		s.updateCanvasTaskProgress(renderCtx, row.UserID, row.ID, percent, stage)
		return renderCtx.Err()
	})
	if err != nil {
		if errors.Is(renderCtx.Err(), context.DeadlineExceeded) {
			return canvasTaskExecResult{}, errors.New("成片渲染超时")
		}
		if errors.Is(err, mediatools.ErrToolUnavailable) {
			return canvasTaskExecResult{}, errors.New("服务端视频处理工具不可用")
		}
		// Preserve media validation errors without publishing stderr, temporary
		// paths or object storage details in the task.
		for _, cause := range []error{editing.ErrMissingVideoTrack, editing.ErrMissingAudioTrack, editing.ErrUnreadableSource, editing.ErrInsufficientDuration} {
			if errors.Is(err, cause) {
				return canvasTaskExecResult{}, err
			}
		}
		return canvasTaskExecResult{}, errors.New("成片渲染失败，请检查时间线素材是否可读取")
	}
	defer cleanup()
	s.updateCanvasTaskProgress(renderCtx, row.UserID, row.ID, 90, "正在保存成片…")
	res, err := storeCreativeToolFile(renderCtx, objects, row.UserID, "video", task.TimelineRenderFileName, "video/mp4",
		output.Width, output.Height, output.DurationMs, output.Path)
	if err != nil {
		return canvasTaskExecResult{}, errors.New("保存成片失败")
	}
	result := map[string]any{
		"resourceId": res.ID, "fileName": task.TimelineRenderFileName, "size": res.Size, "durationMs": res.DurationMs,
		"video": map[string]any{"resourceId": res.ID, "mimeType": res.MimeType, "fileName": task.TimelineRenderFileName, "durationMs": res.DurationMs},
	}
	if output.SubtitleSRT != "" {
		result["subtitleSrt"] = output.SubtitleSRT
	}
	return canvasTaskExecResult{
		Outputs: []canvasTaskOutput{{MediaType: "video", ResourceID: res.ID}}, Result: result,
	}, nil
}

func timelineSourceError(w http.ResponseWriter, sourceErr *timelinesources.Error) {
	status := http.StatusBadRequest
	switch sourceErr.Kind {
	case timelinesources.KindPermissionDenied:
		status = http.StatusForbidden
	case timelinesources.KindPreconditionFailed:
		status = http.StatusPreconditionFailed
	}
	previewError(w, status, sourceErr.Reason, sourceErr.Message)
}
