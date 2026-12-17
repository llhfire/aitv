package creativepreview

import (
	"net/http"
	"runtime"
	"sync/atomic"
	"time"
)

// previewMetrics is a lightweight in-process counter registry for operational
// visibility. Counters are lock-free so hot request and task paths stay cheap;
// a process restart resets them and uptimeSeconds reports the window.
type previewMetrics struct {
	startedAt                   time.Time
	canvasTasksCreated          atomic.Int64
	canvasTasksSucceeded        atomic.Int64
	canvasTasksFailed           atomic.Int64
	canvasTasksRateLimited      atomic.Int64
	canvasTasksOrphanReconciled atomic.Int64
	canvasTasksRecovered        atomic.Int64
	httpRequestsTotal           atomic.Int64
	httpErrors5xx               atomic.Int64
}

var metrics = newPreviewMetrics()

func newPreviewMetrics() *previewMetrics {
	return &previewMetrics{startedAt: time.Now()}
}

func (m *previewMetrics) snapshot(activeCanvasTasks int) map[string]any {
	if m == nil {
		m = metrics
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	uptime := time.Since(m.startedAt)
	if uptime < 0 {
		uptime = 0
	}
	return map[string]any{
		"canvasTasksCreated":          m.canvasTasksCreated.Load(),
		"canvasTasksSucceeded":        m.canvasTasksSucceeded.Load(),
		"canvasTasksFailed":           m.canvasTasksFailed.Load(),
		"canvasTasksRateLimited":      m.canvasTasksRateLimited.Load(),
		"canvasTasksOrphanReconciled": m.canvasTasksOrphanReconciled.Load(),
		"canvasTasksRecovered":        m.canvasTasksRecovered.Load(),
		"httpRequestsTotal":           m.httpRequestsTotal.Load(),
		"httpErrors5xx":               m.httpErrors5xx.Load(),
		"activeCanvasTasks":           activeCanvasTasks,
		"uptimeSeconds":               int64(uptime / time.Second),
		"goroutines":                  runtime.NumGoroutine(),
		"memAllocBytes":               mem.Alloc,
	}
}

// metricsResponseWriter records the response status for HTTP error counters
// while preserving streaming behavior used by SSE task endpoints.
type metricsResponseWriter struct {
	http.ResponseWriter
	status int
}

func (w *metricsResponseWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *metricsResponseWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(body)
}

func (w *metricsResponseWriter) Flush() {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *metricsResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
