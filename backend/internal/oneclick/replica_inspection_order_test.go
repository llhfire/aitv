package oneclick

import (
	"context"
	"encoding/json"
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

// Four batches with three workers. Only batch two can complete before the
// fourth starts, so the ordering proof requires no scheduler sleeps.
func TestReplicaInspectionLaterFailure(t *testing.T) {
	media := makeEditHitTestVideo(t, t.TempDir(), 18)
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{
		"product":   {data: makeEditHitTestPNG(t), kind: "image", mime: "image/png"},
		"source":    {data: media, kind: "video", mime: "video/mp4"},
		"candidate": {data: media, kind: "video", mime: "video/mp4"},
	}}
	req := EditReviewRequest{Owner: "user-a", SourceVideo: "source", EditedVideo: "candidate", Duration: 18, Windows: []EditWindow{{0, 540}}, ImageRefs: []string{"product"}, Prompt: "只换包装"}
	for _, mode := range []string{"http", "missing", "truncated"} {
		t.Run(mode, func(t *testing.T) {
			var calls [4]atomic.Int32
			started := make(chan int, 2)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				rec := decodeHitRequest(t, r)
				checkInspectionList(t, rec)
				if len(rec.frames) != 12 {
					t.Error("unexpected batch size")
					return
				}
				var index int
				for index = 0; index < 4; index++ {
					if _, found := rec.frames[12*index+1]; found {
						break
					}
				}
				if index >= 4 || calls[index].Add(1) != 1 {
					t.Error("unexpected batch")
					return
				}
				switch index {
				case 0, 2:
					started <- index
					select {
					case <-r.Context().Done():
					case <-time.After(10 * time.Second):
						t.Error("missing cancellation")
					}
					return
				case 1:
					for i := 0; i < 2; i++ {
						select {
						case <-started:
						case <-time.After(6 * time.Second):
							t.Error("missing peer")
							return
						}
					}
				case 3:
					if mode == "http" {
						w.WriteHeader(503)
						io.WriteString(w, "不可回显")
						return
					}
					if mode == "missing" {
						io.WriteString(w, encodeHitChatResponse(t, `{"results":[]}`))
						return
					}
				}
				var rows []map[string]any
				for i := range rec.frames {
					entries := []json.RawMessage{}
					if i == 13 {
						entries = append(entries, json.RawMessage(sampleInspection))
					}
					rows = append(rows, map[string]any{"frame": i, "passed": len(entries) == 0, "issues": entries})
				}
				data, _ := json.Marshal(map[string]any{"results": rows})
				reply := encodeHitChatResponse(t, string(data))
				if index == 3 {
					reply = strings.Replace(reply, `"message":`, `"finish_reason":"length","message":`, 1)
				}
				io.WriteString(w, reply)
			}))
			defer server.Close()
			d, err := NewQwenEditHitDetector(editHitTestModels{endpoint: server.URL, secret: "fixture"}, store)
			if err != nil {
				t.Fatal(err)
			}
			d.Client = server.Client()
			whole, err := d.ReviewReplicaVideo(context.Background(), req)
			e := Executor{EditReviewer: incompleteDetail{err: inspectionDescription}}
			result, fail := e.checkTrackedCandidate(context.Background(), ReplicaDetailRequest{}, func() (EditReviewResult, error) { return whole, err })
			text := fmt.Sprint(result.Issues)
			for i := range calls {
				if calls[i].Load() != 1 {
					t.Fatalf("batch %d count %d", i, calls[i].Load())
				}
			}
			t.Logf("later %s requests=4 interrupted=%t kept=%t blocked=%t", mode, err != nil, strings.Contains(text, "旧版文字"), !result.Passed)
			if fail != nil || err == nil || errors.Is(err, context.Canceled) || result.Passed || !strings.Contains(text, "旧版文字") || !strings.Contains(text, "商品局部") || strings.Contains(text, "不可回显") {
				t.Error("lost validated evidence or incorrect verdict")
			}
		})
	}
}

func TestReplicaInspectionSeparateLegacyChat(t *testing.T) {
	raw := `{"choices":[{"message":{"content":[{"type":"text","text":"原"},{"type":"other"},{"text":"文"}]}},{"message":{"content":"其他"}}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, raw) }))
	defer srv.Close()
	text, err := postVision(context.Background(), srv.Client(), srv.URL, "fixture", []byte("{}"))
	if err != nil || text != "原文" {
		t.Fatal("changed non-inspection behavior")
	}
}
