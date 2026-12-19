package operations

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/canvas"
	"infinite-canvas/backend/internal/model"
)

type projectExportDomain struct {
	timelineDomain
	exports int
}

func (d *projectExportDomain) ExportCanvasProjectArchive(_ context.Context, user, id string, write ArchiveWriter) (*model.Resource, error) {
	d.exports++
	return &model.Resource{ID: "archive", UserID: user, Status: model.ResourceStatusReady, MimeType: "application/zip", Size: 100}, nil
}

func TestCanvasProjectExportRevisionAndPortableReceipt(t *testing.T) {
	d := &projectExportDomain{timelineDomain: timelineDomain{doc: json.RawMessage(`{"id":"canvas","revision":4,"title":"雨夜/书店"}`)}}
	ctx := &Context{Context: context.Background(), UserID: "owner", OperationID: "stable", Domain: d}
	if _, err := opCanvasProjectExport(ctx, json.RawMessage(`{"canvasId":"canvas","expectedRevision":3}`)); err == nil || d.exports != 0 {
		t.Fatal("exported stale snapshot")
	}
	result, err := opCanvasProjectExport(ctx, json.RawMessage(`{"canvasId":"canvas","expectedRevision":4}`))
	if err != nil {
		t.Fatal(err)
	}
	value := result.(map[string]any)
	if value["resourceId"] != "archive" || value["fileName"] != "雨夜_书店.zip" || value["sourceRevision"] != int64(4) || value["editable"] != true {
		t.Fatalf("bad receipt %+v", value)
	}
	r := NewRegistry(nil, nil)
	registerCanvasProjectExportOps(r)
	desc, ok := r.Descriptor("canvas.project.export")
	if !ok || desc.ReadOnly || desc.Replay != "safe" || desc.Scope != ScopeCanvas {
		t.Fatalf("bad descriptor %+v", desc)
	}
}

type mediaExportDomain struct {
	projectExportDomain
	content bytes.Buffer
}

func (d *mediaExportDomain) OwnedReadyResource(owner, id string) (*model.Resource, error) {
	if owner != "owner" || id != "media" {
		return nil, PermissionDenied("foreign_resource", "forbidden")
	}
	return &model.Resource{ID: id, UserID: owner, MimeType: "video/mp4", Status: model.ResourceStatusReady, Size: 8}, nil
}
func (d *mediaExportDomain) OpenArchiveMedia(_ context.Context, id string) (canvas.ArchiveMedia, error) {
	if id != "media" {
		return canvas.ArchiveMedia{}, PermissionDenied("foreign_resource", "forbidden")
	}
	return canvas.ArchiveMedia{Body: io.NopCloser(strings.NewReader("original")), Bytes: 8}, nil
}
func (d *mediaExportDomain) ExportCanvasProjectArchive(ctx context.Context, user, id string, write ArchiveWriter) (*model.Resource, error) {
	if err := write(ctx, &d.content, d); err != nil {
		return nil, err
	}
	return d.projectExportDomain.ExportCanvasProjectArchive(ctx, user, id, write)
}

func TestCanvasProjectExportTimelineMedia(t *testing.T) {
	d := &mediaExportDomain{}
	d.doc = json.RawMessage(`{"id":"canvas","revision":4,"title":"作品","nodes":[{"id":"n","title":"原片","metadata":{"storageKey":"resource:media"}}],"timeline":{"version":2,"clips":[{"kind":"video","nodeId":"n","durationMs":500}]}}`)
	ctx := &Context{Context: context.Background(), UserID: "owner", OperationID: "archive", Domain: d}
	result, err := opCanvasProjectExport(ctx, json.RawMessage(`{"canvasId":"canvas","expectedRevision":4,"format":"timeline_media"}`))
	if err != nil {
		t.Fatal(err)
	}
	value := result.(map[string]any)
	if value["fileName"] != "作品-素材包.zip" || value["editable"] != false || value["charged"] != false {
		t.Fatalf("bad receipt %v", value)
	}
	z, err := zip.NewReader(bytes.NewReader(d.content.Bytes()), int64(d.content.Len()))
	if err != nil || len(z.File) != 2 || z.File[0].Name != "视频/001_原片.mp4" || z.File[1].Name != "素材清单.csv" {
		t.Fatalf("invalid media archive %v", err)
	}
	if _, err := opCanvasProjectExport(ctx, json.RawMessage(`{"canvasId":"canvas","expectedRevision":4,"format":"project","timeline":{}}`)); err == nil || d.exports != 1 {
		t.Fatal("unexpected draft for full project export")
	}
}
