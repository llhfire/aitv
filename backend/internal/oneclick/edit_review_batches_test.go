package oneclick

import (
	"context"

	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type batchReviewTransport27 func(*http.Request) (*http.Response, error)

func (f batchReviewTransport27) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// No network. Both batch requests pass through the actual decoder and verdict path.
// The second response waits until the first response has been read completely.
type firstBody27 struct {
	io.Reader
	read chan struct{}
}

func (b *firstBody27) Close() error { close(b.read); return nil }

func TestReviewEditBatchIsolation(t *testing.T) {
	data := makeEditHitTestVideo(t, t.TempDir(), 8)
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{}}
	for _, id := range []string{"left", "right"} {
		store.items[id] = editHitTestStoreItem{data: data, kind: "video", mime: "video/mp4"}
	}
	req := EditReviewRequest{Owner: "user-a", SourceVideo: "left", EditedVideo: "right", Duration: 8, Prompt: "只换包装"}
	ids, err := editReviewIndices(req.Duration, nil)
	if err != nil || len(ids) != 17 || editHitBatchFrames != 12 {
		t.Fatal("unexpected batch fixture")
	}
	const private = "raw-private-fixture"
	for _, mode := range []string{"pass", "known", "duplicate_hit", "duplicate_hit_clean_first", "duplicate_frame", "bad_json", "bad_reason", "server_error", "bad_json_clean_first"} {
		t.Run(mode, func(t *testing.T) {
			d, err := NewQwenEditHitDetector(editHitTestModels{endpoint: "https://local.invalid/v1", secret: "synthetic"}, store)
			if err != nil {
				t.Fatal("detector fixture")
			}
			hasIssue := mode != "pass" && !strings.HasSuffix(mode, "_clean_first")
			incomplete := mode != "pass" && mode != "known"
			var first, second atomic.Int32
			read := make(chan struct{})
			d.Client = &http.Client{Transport: batchReviewTransport27(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				record := decodeHitRequest(t, r)
				_, early := record.frames[1]
				if early {
					if first.Add(1) != 1 || len(record.frames) != 12 {
						return nil, fmt.Errorf("first batch count")
					}
				} else {
					if second.Add(1) != 1 || len(record.frames) != 5 {
						return nil, fmt.Errorf("second batch count")
					}
					select {
					case <-read:
					case <-time.After(3 * time.Second):
						t.Error("first batch unavailable")
					}
				}
				rows := []string{}
				for i := 1; i <= len(ids); i++ {
					if _, ok := record.frames[i]; !ok {
						continue
					}
					row := fmt.Sprintf("{\"frame\":%d,\"hit\":false,\"reason\":\"通过\"}", i)
					if i == 1 && hasIssue {
						row = "{\"frame\":1,\"hit\":true,\"reason\":\"人物出框\"}"
					}
					if i == 13 {
						switch mode {
						case "duplicate_hit", "duplicate_hit_clean_first":
							row = "{\"frame\":13,\"hit\":true,\"hit\":false,\"reason\":\"通过\"}"
						case "duplicate_frame":
							row = "{\"frame\":14,\"hit\":true,\"reason\":\"目标漏改\"}"
						case "bad_reason":
							row = "{\"frame\":13,\"hit\":true,\"reason\":\"目标漏改\"}"
						}
					}
					if i == 14 && mode == "bad_reason" {
						row = "{\"frame\":14,\"hit\":false,\"reason\":\"" + private + "\"}"
					}
					rows = append(rows, row)
				}
				content := "{\"results\":[" + strings.Join(rows, ",") + "]}"
				if !early && strings.HasPrefix(mode, "bad_json") {
					content = "{\"results\":[\"" + private
				}
				wire := encodeHitChatResponse(t, content)
				code := http.StatusOK
				if !early && mode == "server_error" {
					code = http.StatusServiceUnavailable
					wire = private
				}
				var body io.ReadCloser = io.NopCloser(strings.NewReader(wire))
				if early {
					body = &firstBody27{strings.NewReader(wire), read}
				}
				return &http.Response{Body: body, StatusCode: code, Header: make(http.Header), Request: r}, nil
			})}
			got, err := d.ReviewEdit(context.Background(), req)
			var want []string
			if hasIssue {
				want = []string{"0.00 秒 人物出框"}
			}
			clean := !strings.Contains(fmt.Sprint(got.Issues, err), private)
			match := slices.Equal(got.Issues, want)
			t.Logf("result mode=%s first=%d second=%d passed=%v err=%v exact_issues=%v clean=%v", mode, first.Load(), second.Load(), got.Passed, err != nil, match, clean)
			if first.Load() != 1 || second.Load() != 1 || got.Passed != (mode == "pass") || (err != nil) != incomplete || !clean || !match {
				t.Error("batch isolation or evidence retention mismatch")
			}
		})
	}
}
