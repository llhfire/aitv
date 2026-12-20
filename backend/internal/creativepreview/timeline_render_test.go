package creativepreview

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"infinite-canvas/backend/internal/mediatools"
)

const timelineRenderPath = "/api/timeline/renders"

func TestTimelineRenderExport(t *testing.T) {
	video := creativeToolsTestVideo(t)
	f := newCanvasTaskFixture(t)
	videoID := creativeToolsSeedVideo(t, f, f.a.ID, video)
	imageID := f.seedImageResource(f.a.ID, "end.png", canvasBindPNG(t, 32, 18))
	const project = "canvas-export"
	canvasBindCreateCanvas(f, f.at, f.a.ID, project, []any{
		map[string]any{"id": "shot", "type": "video", "metadata": map[string]any{"storageKey": "resource:" + videoID}},
	})
	// The editor sends the current draft, including direct media outside the saved canvas.
	body := map[string]any{
		"projectId": project, "clientOperationId": "export-once",
		"timeline": map[string]any{
			"version": 2, "durationMs": 1500,
			"tracks": []any{map[string]any{"id": "main", "kind": "video"}},
			"clips": []any{
				map[string]any{"id": "a", "nodeId": "shot", "trackId": "main", "kind": "video",
					"startMs": 0, "sourceStartMs": 500, "durationMs": 1000},
				map[string]any{"id": "b", "nodeId": "direct-image", "trackId": "main", "kind": "image",
					"startMs": 1000, "durationMs": 500,
					"directMedia": map[string]any{"storageKey": "resource:" + imageID, "url": "https://example.invalid/not-a-source"}},
			},
		},
		"options": map[string]any{"width": 240, "height": 160, "fps": 10, "sampleRate": 48000},
	}
	submit := func() map[string]any {
		t.Helper()
		rec := f.request(http.MethodPost, timelineRenderPath, f.at, f.a.ID, body)
		if rec.Code != http.StatusOK {
			t.Fatalf("submit export: %d %s", rec.Code, rec.Body)
		}
		return decodeCanvasTaskData(t, rec)
	}
	created := submit()
	id, _ := created["id"].(string)
	if id == "" || created["status"] != "queued" || created["type"] != "timeline_render" || created["projectId"] != project ||
		created["clientOperationId"] != "export-once" || strings.Contains(created["inputJson"].(string), "example.invalid") {
		t.Fatalf("unexpected render task: %#v", created)
	}
	if repeat := submit(); repeat["id"] != id {
		t.Fatalf("duplicate submission created new task: %#v", repeat)
	}
	done := f.waitTerminal(f.at, f.a.ID, id)
	if done["status"] != "succeeded" || done["progress"] != float64(100) {
		t.Fatalf("render failed: %#v", done)
	}
	result := canvasTaskResult(t, done)
	outputID := canvasTaskResourceID(t, done, "video")
	if result["resourceId"] != outputID || result["fileName"] != "timeline-render.mp4" {
		t.Fatalf("wrong download result: %#v", result)
	}
	path := "/api/resources/" + outputID + "/file?download=1"
	download := f.request(http.MethodGet, path, f.at, "", nil)
	if download.Code != http.StatusOK || download.Header().Get("Content-Type") != "video/mp4" ||
		download.Header().Get("Content-Disposition") != "attachment" || result["size"] != float64(download.Body.Len()) {
		t.Fatalf("download: status=%d headers=%v result=%v", download.Code, download.Header(), result)
	}
	file := filepath.Join(t.TempDir(), "download.mp4")
	if err := os.WriteFile(file, download.Body.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	meta, err := mediatools.ProbeLocal(f.ctx, file)
	if err != nil || !meta.HasAudio || !meta.HasVideo || meta.Width != 240 || meta.Height != 160 ||
		meta.DurationMs < 1400 || meta.DurationMs > 1600 || result["durationMs"] != float64(meta.DurationMs) {
		t.Fatalf("downloaded media: %+v, err=%v, result=%v", meta, err, result)
	}
	for _, endpoint := range []string{"/api/tasks/" + id, path} {
		if rec := f.request(http.MethodGet, endpoint, f.bt, f.b.ID, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("foreign download or task returned %d", rec.Code)
		}
	}
	if calls := f.upstream.callsSnapshot(); len(calls) != 0 {
		t.Fatalf("export made %d model requests", len(calls))
	}
}

func TestTimelineRenderAdmission(t *testing.T) {
	f := newCanvasTaskFixture(t)
	canvasBindCreateCanvas(f, f.at, f.a.ID, "mine", []any{})
	foreign := f.seedImageResource(f.b.ID, "other.png", canvasBindPNG(t, 32, 18))
	own := f.seedImageResource(f.a.ID, "mine.png", canvasBindPNG(t, 32, 18))
	request := func(project, id string) map[string]any {
		return map[string]any{
			"projectId": project,
			"timeline": map[string]any{"version": 2, "clips": []any{
				map[string]any{"id": "clip", "kind": "image", "durationMs": 500,
					"directMedia": map[string]any{"storageKey": "resource:" + id}},
			}},
		}
	}
	check := func(label string, got, want int) {
		t.Helper()
		if got != want {
			t.Errorf("%s status = %d, want %d", label, got, want)
		}
	}
	body := request("mine", own)
	check("anonymous", f.request(http.MethodPost, timelineRenderPath, "", "", body).Code, 401)
	check("workspace", f.request(http.MethodPost, timelineRenderPath, f.at, f.b.ID, body).Code, 409)
	check("origin", canvasBindRequestWithoutOrigin(f, http.MethodPost, timelineRenderPath, f.at, f.a.ID, body).Code, 403)
	check("method", f.request(http.MethodGet, timelineRenderPath, f.at, f.a.ID, nil).Code, 405)
	check("foreign canvas", f.request(http.MethodPost, timelineRenderPath, f.bt, f.b.ID, request("mine", foreign)).Code, 404)
	check("foreign resource", f.request(http.MethodPost, timelineRenderPath, f.at, f.a.ID, request("mine", foreign)).Code, 412)
	body["options"] = map[string]any{"width": 19}
	check("invalid output", f.request(http.MethodPost, timelineRenderPath, f.at, f.a.ID, body).Code, 400)
	check("generic task", f.request(http.MethodPost, "/api/tasks", f.at, f.a.ID, map[string]any{
		"type": "timeline_render", "input": body,
	}).Code, 400)
	if ids := canvasBindTaskIDs(t, f.request(http.MethodGet, "/api/tasks", f.at, f.a.ID, nil)); len(ids) != 0 {
		t.Fatalf("rejected requests queued tasks: %v", ids)
	}
}

func TestTimelineRenderCancellationAndInvalidMedia(t *testing.T) {
	requireCreativeToolFFmpeg(t)
	f := newCanvasTaskFixture(t)
	canvasBindCreateCanvas(f, f.at, f.a.ID, "draft", []any{})
	// An unreadable source with embedded URLs must fail without fetching
	// anything besides the authenticated media object.
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.NotFound(w, r)
	}))
	defer server.Close()
	playlist := "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1,\n" + server.URL + "/segment.ts\n#EXT-X-ENDLIST\n"
	id := creativeToolsSeedVideo(t, f, f.a.ID, []byte(playlist))
	submit := func() string {
		t.Helper()
		rec := f.request(http.MethodPost, timelineRenderPath, f.at, f.a.ID, map[string]any{
			"projectId": "draft",
			"timeline": map[string]any{"version": 2, "clips": []any{
				map[string]any{"id": "clip", "kind": "video", "durationMs": 500,
					"directMedia": map[string]any{"storageKey": "resource:" + id}},
			}},
		})
		return decodeCanvasTaskData(t, rec)["id"].(string)
	}
	// Keep the renderer waiting so cancellation does not race FFmpeg startup.
	func() {
		for range cap(activeCreativeToolJobs) {
			activeCreativeToolJobs <- struct{}{}
			defer func() { <-activeCreativeToolJobs }()
		}
		taskID := submit()
		f.waitTask(f.at, f.a.ID, taskID, func(view map[string]any) bool { return view["status"] == "running" })
		cancel := "/api/tasks/" + taskID + "/cancel"
		if rec := f.request(http.MethodPost, cancel, f.bt, f.b.ID, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("foreign cancel: %d", rec.Code)
		}
		rec := f.request(http.MethodPost, cancel, f.at, f.a.ID, nil)
		if view := decodeCanvasTaskData(t, rec); view["status"] != "cancelled" || len(view["outputs"].([]any)) != 0 {
			t.Fatalf("cancelled task: %#v", view)
		}
	}()
	failed := f.waitTerminal(f.at, f.a.ID, submit())
	if failed["status"] != "failed" || failed["error"] == "" || failed["resultJson"] != "" || len(failed["outputs"].([]any)) != 0 {
		t.Fatalf("invalid source produced a result: %#v", failed)
	}
	if hits.Load() != 0 || strings.Contains(failed["error"].(string), server.URL) {
		t.Fatal("embedded media address was fetched or disclosed")
	}
}
