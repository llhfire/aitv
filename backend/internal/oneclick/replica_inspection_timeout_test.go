package oneclick

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type reviewTransport func(*http.Request) (*http.Response, error)

func (f reviewTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type reviewReadFailure struct{ err error }

func (f reviewReadFailure) Read([]byte) (int, error) { return 0, f.err }

type reviewTimeout struct{}

func (reviewTimeout) Timeout() bool   { return true }
func (reviewTimeout) Temporary() bool { return true }
func (reviewTimeout) Error() string   { return "不可外显" }

func TestReplicaSingleRequestOutcome(t *testing.T) {
	item := editHitTestStoreItem{data: makeEditHitTestPNG(t), kind: "image", mime: "image/png"}
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{"product": item, "original": item, "edited": item}}
	req := ReplicaDetailRequest{Owner: "user-a", Source: "original", Candidate: "edited", Product: "product", Prompt: "复核礼盒", Tracks: []ReplicaTrackFrame{{Frame: 1, Items: []ReplicaTrackItem{{ID: 1, Box: [4]int{60, 60, 400, 400}}}}}}
	for _, tc := range []struct{ name, want string }{
		{"ok", "pass"}, {"issue", "issue"}, {"wrapped", "timeout"}, {"net", "timeout"}, {"read", "timeout"}, {"read_net", "timeout"}, {"cancel", "cancel"}, {"read_cancel", "cancel"}, {"late", "cancel"}, {"http408", "gateway"}, {"http504", "gateway"}, {"http429", "unknown"}, {"http500", "unknown"}, {"broken", "unknown"}, {"fake", "unknown"}, {"bad_json", "format"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			d, err := NewQwenEditHitDetector(editHitTestModels{endpoint: "http://127.0.0.1:1", secret: "fixture"}, store)
			if err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			d.Client = &http.Client{Transport: reviewTransport(func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				rec := decodeHitRequest(t, r)
				checkInspectionList(t, rec)
				status := 200
				reply := encodeHitChatResponse(t, `{"results":[{"frame":1,"passed":true,"issues":[]}]}`)
				var stream io.Reader = strings.NewReader(reply)
				switch tc.name {
				case "issue":
					stream = strings.NewReader(encodeHitChatResponse(t, `{"results":[{"frame":1,"passed":false,"issues":[`+sampleInspection+`]}]}`))
				case "wrapped":
					return nil, fmt.Errorf("不可外显 %w", context.DeadlineExceeded)
				case "net":
					return nil, reviewTimeout{}
				case "read":
					stream = io.MultiReader(strings.NewReader(reply), reviewReadFailure{context.DeadlineExceeded})
				case "read_net":
					stream = reviewReadFailure{reviewTimeout{}}
				case "cancel":
					return nil, context.Canceled
				case "read_cancel":
					stream = reviewReadFailure{context.Canceled}
				case "late":
					cancel()
				case "http408":
					status = 408
				case "http504":
					status = 504
				case "http429":
					status = 429
				case "http500":
					status = 500
				case "broken":
					stream = reviewReadFailure{io.ErrUnexpectedEOF}
				case "fake":
					return nil, errors.New("不可外显 timeout")
				case "bad_json":
					stream = strings.NewReader("不可外显")
				}
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(stream)}, nil
			})}
			e := Executor{EditReviewer: d}
			result, fail := e.checkTrackedCandidate(ctx, req, func() (EditReviewResult, error) { return EditReviewResult{Passed: true}, nil })
			txt := fmt.Sprint(result.Issues)
			got := "unknown"
			switch {
			case result.Passed:
				got = "pass"
			case strings.Contains(txt, "旧版文字"):
				got = "issue"
			case strings.Contains(txt, "服务返回超时"):
				got = "gateway"
			case strings.Contains(txt, "复核超时"):
				got = "timeout"
			case strings.Contains(txt, "复核已取消"):
				got = "cancel"
			case strings.Contains(txt, "响应体格式无效"):
				got = "format"
			}
			t.Logf("timeout_case %s observed=%s expected=%s requests=%d", tc.name, got, tc.want, calls.Load())
			if calls.Load() != 1 || fail != nil || got != tc.want || strings.Contains(txt, "不可外显") || strings.Contains(txt, "127.0.0.1") || (!result.Passed && !strings.Contains(txt, "商品局部")) {
				t.Error("unexpected single-request result")
			}
		})
	}
}

func TestReplicaLoopbackDeadline(t *testing.T) {
	for _, phase := range []string{"headers", "body"} {
		t.Run(phase, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				io.Copy(io.Discard, r.Body)
				if phase == "body" {
					io.WriteString(w, `{"choices":[`)
					w.(http.Flusher).Flush()
				}
				select {
				case <-r.Context().Done():
				case <-time.After(3 * time.Second):
					t.Error("expected cancellation")
				}
			}))
			defer srv.Close()
			client := srv.Client()
			client.Timeout = 250 * time.Millisecond
			_, err := inspectReplicaBatch(context.Background(), client, srv.URL, ResolvedModel{Model: "fixture", Secret: "fixture"}, "复核", []any{}, []editHitFrame{{Index: 1}})
			t.Logf("loopback %s timeout=%t requests=%d", phase, errors.Is(err, context.DeadlineExceeded), calls.Load())
			if calls.Load() != 1 || !errors.Is(err, context.DeadlineExceeded) {
				t.Error("lost client deadline")
			}
		})
	}
}
