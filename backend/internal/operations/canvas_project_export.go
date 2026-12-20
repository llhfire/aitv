package operations

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"infinite-canvas/backend/internal/canvas"
	"infinite-canvas/backend/internal/editing"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/timelinearchive"
	"infinite-canvas/backend/internal/timelinesources"
)

// ArchiveWriter runs against the owner-scoped reader in the export transaction.
type ArchiveWriter func(context.Context, io.Writer, canvas.ArchiveSource) error

func ProjectArchive(document json.RawMessage) ArchiveWriter {
	return func(ctx context.Context, w io.Writer, source canvas.ArchiveSource) error {
		return canvas.WriteProjectArchive(ctx, w, document, source)
	}
}

// Only the authenticated creative workspace callback binds its TOS task queue.
type TimelineArchiveQueue interface {
	QueueTimelineArchive(context.Context, string, string, string, map[string]any, editing.Project) (map[string]any, error)
}
type timelineArchiveQueueKey struct{}

func WithTimelineArchiveQueue(ctx context.Context, queue TimelineArchiveQueue) context.Context {
	return context.WithValue(ctx, timelineArchiveQueueKey{}, queue)
}

type CanvasProjectExporter interface {
	ExportCanvasProjectArchive(context.Context, string, string, ArchiveWriter) (*model.Resource, error)
}

func registerCanvasProjectExportOps(r *Registry) {
	r.Register(Op{ID: "canvas.project.export", Summary: "导出可编辑工程 ZIP，或用 format=timeline_media 下载时间线原始素材、字幕和清单", Scope: ScopeCanvas, AssistantCanvas: true, ReplaySafe: true,
		Params: json.RawMessage(`{"type":"object","properties":{"canvasId":{"type":"string"},"expectedRevision":{"type":"integer","minimum":0},"format":{"type":"string","enum":["project","timeline_media"]},"timeline":` + timelineProjectSchema + `},"required":["canvasId","expectedRevision"]}`), Handler: opCanvasProjectExport})
}

func opCanvasProjectExport(ctx *Context, raw json.RawMessage) (any, error) {
	var args struct {
		CanvasID         string           `json:"canvasId"`
		Format           string           `json:"format"`
		Timeline         *editing.Project `json:"timeline"`
		ExpectedRevision *int64           `json:"expectedRevision"`
	}
	if err := decodeParams(raw, &args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.CanvasID) == "" || args.ExpectedRevision == nil || *args.ExpectedRevision < 0 || strings.TrimSpace(ctx.OperationID) == "" {
		return nil, InvalidArg("invalid_params", "canvasId、expectedRevision 和稳定操作标识必填")
	}
	mediaOnly := args.Format == "timeline_media"
	if !mediaOnly && ((args.Format != "" && args.Format != "project") || args.Timeline != nil) {
		return nil, InvalidArg("invalid_params", "只有 timeline_media 格式可传入时间线草稿")
	}
	exporter, ok := ctx.Domain.(CanvasProjectExporter)
	if !ok {
		return nil, Unsupported("project_export_unavailable", "当前工作区无法导出工程")
	}
	document, err := ctx.Domain.UserCanvasProject(ctx.UserID, args.CanvasID)
	if err != nil {
		return nil, mapDomainError(err)
	}
	var doc map[string]any
	if err = json.Unmarshal(document, &doc); err != nil {
		return nil, AsError(err)
	}
	if revision := canvasRevision(doc); revision != *args.ExpectedRevision {
		return nil, Conflict("revision_conflict", "画布已变化，请重新读取", map[string]any{"currentRevision": revision})
	}
	write := ProjectArchive(document)
	var archiveName string
	if mediaOnly {
		timeline := args.Timeline
		if timeline == nil {
			rawTimeline, _ := json.Marshal(doc["timeline"])
			if json.Unmarshal(rawTimeline, &timeline) != nil || timeline == nil {
				return nil, InvalidArg("invalid_timeline", "画布中没有已保存的时间线")
			}
		}
		if queue, ok := ctx.Context.Value(timelineArchiveQueueKey{}).(TimelineArchiveQueue); ok {
			return queue.QueueTimelineArchive(ctx.Context, ctx.UserID, args.CanvasID, ctx.OperationID, doc, *timeline)
		}
		plan, err := timelinearchive.Prepare(ctx.UserID, doc, *timeline, ctx.Domain)
		if err != nil {
			return nil, TimelineArchiveError(err)
		}
		archiveName = plan.Name
		write = func(c context.Context, w io.Writer, source canvas.ArchiveSource) error {
			return plan.Write(c, w, source, nil)
		}
	}
	resource, err := exporter.ExportCanvasProjectArchive(ctx.Context, ctx.UserID, ctx.OperationID, write)
	if err != nil {
		return nil, mapDomainError(err)
	}
	name, _ := doc["title"].(string)
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < 32 {
			return '_'
		}
		return r
	}, strings.TrimSpace(name))
	if name == "" {
		name = "BeefTV工程"
	}
	if archiveName == "" {
		archiveName = name + ".zip"
	}
	return map[string]any{"canvasId": args.CanvasID, "sourceRevision": *args.ExpectedRevision, "resourceId": resource.ID, "storageKey": "resource:" + resource.ID, "fileName": archiveName, "mimeType": resource.MimeType, "bytes": resource.Size, "local": true, "charged": false, "editable": !mediaOnly}, nil
}

func TimelineArchiveError(err error) error {
	var sourceErr *timelinesources.Error
	if errors.As(err, &sourceErr) {
		return mapTimelineSourceError(err)
	}
	return InvalidArg("invalid_timeline", err.Error())
}
