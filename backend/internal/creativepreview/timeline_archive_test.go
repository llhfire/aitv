package creativepreview

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/legacyimport"
	"infinite-canvas/backend/internal/tosassets"
)

func TestTimelineArchiveOriginals(t *testing.T) {
	f := newCanvasTaskFixture(t)
	original := creativeToolsTestVideo(t)
	video := creativeToolsSeedVideo(t, f, f.a.ID, original)
	png := canvasBindPNG(t, 32, 18)
	image := f.seedImageResource(f.a.ID, "still.png", png)
	audio, _, err := f.tos.StoreStream(f.ctx, f.a.ID, "audio", "voice.wav", "audio/wav", int64(len(canvasTaskAudioBytes)), 0, 0, 500, bytes.NewReader(canvasTaskAudioBytes), nil)
	if err != nil {
		t.Fatal(err)
	}
	canvasBindCreateCanvas(f, f.at, f.a.ID, "story", []any{
		map[string]any{"id": "shot", "type": "video", "title": "开场", "metadata": map[string]any{"storageKey": "resource:" + video}},
	})
	body := map[string]any{"projectId": "story", "clientOperationId": "same-click", "timeline": map[string]any{
		"version": 2, "output": map[string]any{"burnSubtitles": false},
		"tracks": []any{
			map[string]any{"id": "v", "kind": "video", "muted": true},
			map[string]any{"id": "m", "kind": "audio", "muted": true},
			map[string]any{"id": "hidden", "kind": "video", "visible": false},
			map[string]any{"id": "s", "kind": "subtitle"},
			map[string]any{"id": "a", "kind": "audio", "label": "=1+1"},
		},
		"clips": []any{
			map[string]any{"id": "repeat", "kind": "video", "trackId": "v", "startMs": 1000, "durationMs": 400, "directMedia": map[string]any{"storageKey": "resource:" + video}},
			map[string]any{"id": "last", "kind": "subtitle", "trackId": "s", "startMs": 1400, "durationMs": 300, "text": "结束"},
			map[string]any{"id": "hidden", "kind": "video", "trackId": "hidden", "durationMs": 1, "nodeId": "missing"},
			map[string]any{"id": "ignored", "kind": "audio", "trackId": "m", "durationMs": 1, "nodeId": "missing"},
			map[string]any{"id": "first", "kind": "video", "trackId": "v", "nodeId": "shot", "durationMs": 500, "sourceStartMs": 100, "speed": 2, "volume": 0.4},
			map[string]any{"id": "caption", "kind": "subtitle", "trackId": "s", "startMs": 75, "durationMs": 500, "text": "第一行\n第二行"},
			map[string]any{"id": "img", "kind": "image", "trackId": "v", "title": "../片头", "startMs": 500, "durationMs": 500, "directMedia": map[string]any{"storageKey": "resource:" + image, "url": "https://example.invalid/secret"}},
			map[string]any{"id": "audio", "kind": "audio", "trackId": "a", "title": "旁白", "startMs": 200, "durationMs": 300, "directMedia": map[string]any{"storageKey": "resource:" + audio.ID}},
		},
	}}
	submit := func() map[string]any {
		return decodeCanvasTaskData(t, f.request(http.MethodPost, timelineArchivePath, f.at, f.a.ID, body))
	}
	created := submit()
	id := created["id"].(string)
	if created["type"] != timelineArchiveTask || created["estimatedBytes"] != float64(len(original)+len(png)+len(canvasTaskAudioBytes)) || created["inputJson"] != nil || submit()["id"] != id {
		t.Fatalf("unexpected archive submission: %#v", created)
	}
	done := f.waitTerminal(f.at, f.a.ID, id)
	if done["status"] != "succeeded" || done["progress"] != float64(100) {
		t.Fatalf("archive failed: %#v", done)
	}
	path := "/api/tasks/" + id + "/archive"
	for token, status := range map[string]int{"": 401, f.bt: 404, f.at: 200} {
		if got := f.request(http.MethodHead, path, token, "", nil); got.Code != status {
			t.Fatalf("archive access got %d want %d", got.Code, status)
		}
	}
	rec := f.request(http.MethodGet, path, f.at, "", nil)
	_, disp, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
	result := canvasTaskResult(t, done)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/zip" || err != nil || disp["filename"] != "story-素材包.zip" || result["size"] != float64(rec.Body.Len()) || result["mediaCount"] != float64(3) {
		t.Fatalf("bad download: %d %v %#v", rec.Code, rec.Header(), result)
	}
	rangeReq := httptest.NewRequest("GET", f.origin+path, nil)
	rangeReq.AddCookie(&http.Cookie{Name: "creative_session", Value: f.at})
	rangeReq.Header.Set("Range", "bytes=17-82")
	partial := httptest.NewRecorder()
	f.server.ServeHTTP(partial, rangeReq)
	if partial.Code != http.StatusPartialContent || !bytes.Equal(partial.Body.Bytes(), rec.Body.Bytes()[17:83]) {
		t.Fatal("unexpected archive range response")
	}
	archive, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, entry := range archive.File {
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name], err = io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(archive.File) != 6 || !bytes.Equal(files["视频/001_开场.mp4"], original) || !bytes.Equal(files["图片/001_片头.png"], png) || !bytes.Equal(files["音频/001_旁白.wav"], canvasTaskAudioBytes) {
		for path := range files {
			t.Log(path)
		}
		t.Fatal("expected original, unmodified media")
	}
	if string(files["字幕/完整文案.txt"]) != "第一行\n第二行\n结束\n" || !strings.Contains(string(files["字幕/完整字幕.srt"]), "00:00:00,075 --> 00:00:00,575\n第一行\n第二行") {
		t.Fatal("missing draft subtitles")
	}
	rows, err := csv.NewReader(bytes.NewReader(files["素材清单.csv"])).ReadAll()
	if err != nil || len(rows) != 5 || rows[1][1] != rows[4][1] || strings.Join(rows[1][3:], ",") != "0,500,100,1100,2,0.4,true" || rows[2][2] != "'=1+1" || bytes.Contains(files["素材清单.csv"], []byte("https:")) {
		t.Fatalf("invalid manifest: %v %v", rows, err)
	}
	if len(f.upstream.callsSnapshot()) > 0 {
		t.Fatal("archive used a model")
	}
	task, err := f.server.findCanvasTask(f.ctx, f.a.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	disk := f.server.archivePath(*task)
	past := time.Now().Add(-archiveTTL - time.Minute)
	if err := os.Chtimes(disk, past, past); err != nil {
		t.Fatal(err)
	}
	f.server.resumeArchiveCleanup()
	if _, err := os.Stat(disk); !os.IsNotExist(err) || f.request("GET", path, f.at, "", nil).Code != 410 {
		t.Fatal("expired package still accessible")
	}
}

func TestTimelineArchiveFailureAndRetry(t *testing.T) {
	f := newCanvasTaskFixture(t)
	canvasBindCreateCanvas(f, f.at, f.a.ID, "mine", []any{})
	foreign := f.seedImageResource(f.b.ID, "other.png", canvasTaskPNGOutput)
	own := f.seedImageResource(f.a.ID, "test.png", canvasTaskPNGOutput)
	submit := func(id string, workspace string) *bytes.Buffer {
		t.Helper()
		return f.request("POST", timelineArchivePath, f.at, workspace, map[string]any{"projectId": "mine", "timeline": map[string]any{"version": 2, "clips": []any{
			map[string]any{"id": "still", "kind": "image", "title": "片尾", "durationMs": 200, "directMedia": map[string]any{"storageKey": "resource:" + id}},
		}}}).Body
	}
	if rec := f.request("POST", "/api/tasks", f.at, f.a.ID, map[string]any{"type": timelineArchiveTask}); rec.Code != 400 {
		t.Fatal("unvalidated archive accepted")
	}
	if got := submit(foreign, f.a.ID).String(); !strings.Contains(got, "片尾") || !strings.Contains(got, "timeline_source_not_ready") {
		t.Fatalf("wrong missing clip error %s", got)
	}
	if got := submit(own, f.b.ID).String(); !strings.Contains(got, "workspace_session_changed") {
		t.Fatal(got)
	}
	res, _ := f.tos.LookupResource(f.ctx, f.a.ID, own)
	f.objects.mu.Lock()
	delete(f.objects.objects, res.ObjectKey)
	f.objects.mu.Unlock()
	var response struct{ Data struct{ ID string } }
	if err := json.Unmarshal(submit(own, f.a.ID).Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	id := response.Data.ID
	failed := f.waitTerminal(f.at, f.a.ID, id)
	if failed["status"] != "failed" || !strings.Contains(failed["error"].(string), "片尾") || strings.Contains(failed["error"].(string), res.ObjectKey) {
		t.Fatalf("failed: %#v", failed)
	}
	if files, _ := filepath.Glob(filepath.Join(f.server.archiveDir, "*.zip")); len(files) != 0 {
		t.Fatal("partial file retained")
	}
	f.objects.mu.Lock()
	f.objects.objects[res.ObjectKey] = canvasTaskPNGOutput
	f.objects.mu.Unlock()
	if rec := f.request("POST", "/api/tasks/"+id+"/retry", f.at, f.a.ID, nil); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	if retried := f.waitTerminal(f.at, f.a.ID, id); retried["status"] != "succeeded" {
		t.Fatalf("retry failed: %#v", retried)
	}
}

func TestTimelineArchiveCancel(t *testing.T) {
	f := newCanvasTaskFixture(t)
	canvasBindCreateCanvas(f, f.at, f.a.ID, "draft", []any{})
	for range cap(activeCreativeToolJobs) {
		activeCreativeToolJobs <- struct{}{}
		defer func() { <-activeCreativeToolJobs }()
	}
	rec := f.request("POST", timelineArchivePath, f.at, f.a.ID, map[string]any{"projectId": "draft", "timeline": map[string]any{"version": 2, "clips": []any{
		map[string]any{"id": "sub", "kind": "subtitle", "durationMs": 200, "text": "仅字幕"},
	}}})
	id := decodeCanvasTaskData(t, rec)["id"].(string)
	f.waitTask(f.at, f.a.ID, id, func(v map[string]any) bool { return v["status"] == "running" })
	if rec := f.request("GET", "/api/tasks/"+id+"/archive", f.at, "", nil); rec.Code != 404 {
		t.Fatal("served an unfinished package")
	}
	cancelled := decodeCanvasTaskData(t, f.request("POST", "/api/tasks/"+id+"/cancel", f.at, f.a.ID, nil))
	if cancelled["status"] != "cancelled" {
		t.Fatalf("cancelled: %v", cancelled)
	}
}

func TestTimelineArchiveAssistantCallback(t *testing.T) {
	f := newPreviewAssistantFixture(t)
	db := f.store.DB()
	if err := db.AutoMigrate(&legacyimport.ArchivedRow{}, &legacyimport.MediaMapping{}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := tosassets.New(db, newCanvasTaskObjectBackend(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.server.MountLegacy(db, store); err != nil {
		t.Fatal(err)
	}
	res, _, err := store.StoreStream(f.ctx, f.a.ID, "image", "image.png", "image/png", int64(len(canvasTaskPNGOutput)), 0, 0, 0, bytes.NewReader(canvasTaskPNGOutput), nil)
	if err != nil {
		t.Fatal(err)
	}
	turn := f.startTurn(f.aToken, f.a.ID, "canvas-a")
	raw, err := f.server.currentCanvas().UserCanvasProject(f.a.ID, "canvas-a")
	var doc struct{ Revision int64 }
	if err != nil || json.Unmarshal(raw, &doc) != nil {
		t.Fatal("missing canvas")
	}
	body, _ := json.Marshal(map[string]any{"opId": "archive-001", "params": map[string]any{
		"canvasId": "canvas-a", "expectedRevision": doc.Revision, "format": "timeline_media",
		"timeline": map[string]any{"version": 2, "durationMs": 500, "tracks": []any{map[string]any{"id": "v", "kind": "video"}}, "clips": []any{
			map[string]any{"id": "c", "trackId": "v", "kind": "image", "nodeId": "draft", "startMs": 0, "durationMs": 500, "directMedia": map[string]any{"storageKey": "resource:" + res.ID}},
		}},
	}})
	req, err := http.NewRequest("POST", f.server.InternalOpsBaseURL()+"/api/ops/canvas.project.export", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Beeftv-Agent-Token", f.agentToken)
	req.Header.Set("X-Beeftv-Web-Session-Token", f.aToken)
	req.Header.Set("X-Beeftv-User-Id", f.a.ID)
	req.Header.Set("X-Beeftv-Agent-Turn", turn)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !bytes.Contains(data, []byte("downloadPath")) {
		t.Fatalf("assistant response %d: %s", resp.StatusCode, data)
	}
}
