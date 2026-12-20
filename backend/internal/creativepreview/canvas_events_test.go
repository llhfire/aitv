package creativepreview

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCanvasEventStreamUsesOwnerAndPublishesRevision(t *testing.T) {
	f := newCanvasTaskFixture(t)
	const canvasID = "canvas-stream-owner"
	canvasBindCreateCanvas(f, f.at, f.a.ID, canvasID, nil)
	path := "/api/canvas-projects/" + canvasID + "/events"
	if rec := f.request(http.MethodGet, path, f.bt, f.b.ID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("foreign canvas stream status = %d", rec.Code)
	}
	if rec := f.request(http.MethodGet, path, f.at, f.b.ID, nil); rec.Code != http.StatusConflict {
		t.Fatalf("stale workspace stream status = %d", rec.Code)
	}
	if rec := f.request(http.MethodPost, path, f.at, f.a.ID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("POST canvas stream status = %d", rec.Code)
	}
	server := httptest.NewServer(f.server)
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = strings.TrimPrefix(f.origin, "http://")
	req.AddCookie(&http.Cookie{Name: "creative_session", Value: f.at})
	req.Header.Set("X-Creative-Workspace-Id", f.a.ID)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("canvas stream status = %d, type = %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	reader := bufio.NewReader(resp.Body)
	readFrame := func() string {
		t.Helper()
		var frame strings.Builder
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatalf("read stream frame: %v", err)
			}
			if strings.TrimSpace(line) == "" {
				return frame.String()
			}
			frame.WriteString(line)
		}
	}
	if frame := readFrame(); !strings.Contains(frame, "event: ready") || !strings.Contains(frame, `"revision":1`) {
		t.Fatalf("initial frame = %q", frame)
	}
	node := map[string]any{"id": "stream-node", "type": "text", "title": "test", "position": map[string]int{"x": 0, "y": 0}, "width": 300, "height": 200, "metadata": map[string]any{"content": "test"}}
	patch := map[string]any{"opId": "stream-test-patch", "params": map[string]any{"canvasId": canvasID, "baseRevision": 1, "upsertNodes": []any{node}}}
	if rec := f.request(http.MethodPost, "/api/ops/canvas.document.patch", f.at, f.a.ID, patch); rec.Code != http.StatusOK {
		t.Fatalf("canvas update status = %d", rec.Code)
	}
	if frame := readFrame(); !strings.Contains(frame, "event: canvas.updated") || !strings.Contains(frame, `"revision":2`) {
		t.Fatalf("update frame = %q", frame)
	}
}
