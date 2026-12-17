package creativepreview

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func fetchPreviewMetrics(t *testing.T, f *canvasTaskFixture, token, workspace string) map[string]any {
	t.Helper()
	rec := f.request(http.MethodGet, "/api/operations/metrics", token, workspace, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics status = %d body=%s", rec.Code, rec.Body)
	}
	var envelope struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode metrics: %v body=%s", err, rec.Body)
	}
	if envelope.Code != 0 || envelope.Data == nil {
		t.Fatalf("metrics envelope = %d data=%v body=%s", envelope.Code, envelope.Data, rec.Body)
	}
	return envelope.Data
}

func metricInt(t *testing.T, snapshot map[string]any, key string) int64 {
	t.Helper()
	value, ok := snapshot[key]
	if !ok {
		t.Fatalf("metrics missing %s: %#v", key, snapshot)
	}
	number, ok := value.(float64)
	if !ok {
		t.Fatalf("metrics %s is not numeric: %#v", key, value)
	}
	return int64(number)
}

func TestPreviewMetricsAdminSnapshotAndCounterAccess(t *testing.T) {
	f := newCanvasTaskFixture(t)

	unauthorized := f.request(http.MethodGet, "/api/operations/metrics", "", "", nil)
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated metrics = %d %s", unauthorized.Code, unauthorized.Body)
	}
	forbidden := f.request(http.MethodGet, "/api/operations/metrics", f.bt, f.b.ID, nil)
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("non-admin metrics = %d %s", forbidden.Code, forbidden.Body)
	}

	before := fetchPreviewMetrics(t, f, f.at, f.a.ID)
	for _, key := range []string{
		"canvasTasksCreated", "canvasTasksSucceeded", "canvasTasksFailed",
		"canvasTasksRateLimited", "canvasTasksOrphanReconciled", "canvasTasksRecovered",
		"httpRequestsTotal", "httpErrors5xx", "activeCanvasTasks",
		"uptimeSeconds", "goroutines", "memAllocBytes",
	} {
		if _, ok := before[key]; !ok {
			t.Fatalf("metrics snapshot missing %q: %#v", key, before)
		}
	}
	if goroutines := metricInt(t, before, "goroutines"); goroutines <= 0 {
		t.Fatalf("goroutines = %d", goroutines)
	}
	if memAlloc := metricInt(t, before, "memAllocBytes"); memAlloc <= 0 {
		t.Fatalf("memAllocBytes = %d", memAlloc)
	}
	if uptime := metricInt(t, before, "uptimeSeconds"); uptime < 0 {
		t.Fatalf("uptimeSeconds = %d", uptime)
	}

	f.verifyStage("general_text", canvasTaskTextModel, f.upstream.url+"/v1", canvasTaskTextKey)
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-metrics", "nodeId": "node-metrics-1", "type": "canvas_text",
		"prompt": "写入指标测试", "input": map[string]any{"mode": "text"},
	})
	view := f.waitTerminal(f.at, f.a.ID, taskID)
	if view["status"] != "succeeded" {
		t.Fatalf("task status = %v error=%v", view["status"], view["error"])
	}

	wantCreated := metricInt(t, before, "canvasTasksCreated") + 1
	wantSucceeded := metricInt(t, before, "canvasTasksSucceeded") + 1
	wantRequests := metricInt(t, before, "httpRequestsTotal") + 1
	deadline := time.Now().Add(2 * time.Second)
	var after map[string]any
	for {
		after = fetchPreviewMetrics(t, f, f.at, f.a.ID)
		if metricInt(t, after, "canvasTasksCreated") >= wantCreated &&
			metricInt(t, after, "canvasTasksSucceeded") >= wantSucceeded {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("metrics counters did not advance: before=%v after=%v", before, after)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if metricInt(t, after, "httpRequestsTotal") <= wantRequests {
		t.Fatalf("httpRequestsTotal did not advance: before=%d after=%d", metricInt(t, before, "httpRequestsTotal"), metricInt(t, after, "httpRequestsTotal"))
	}
	if active := metricInt(t, after, "activeCanvasTasks"); active != 0 {
		t.Fatalf("activeCanvasTasks after terminal task = %d", active)
	}
}
