package oneclick

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestReplicaInspectionWire(t *testing.T) {
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{}}
	for _, id := range []string{"still", "source", "product"} {
		store.items[id] = editHitTestStoreItem{data: makeEditHitTestPNG(t), kind: "image", mime: "image/png"}
	}
	ok := `{"results":[{"frame":1,"passed":true,"issues":[]}]}`
	bad := `{"results":[{"frame":1,"passed":false,"issues":[` + sampleInspection + `]}]}`
	quote := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	msg := func(content string) string { return `{"role":"assistant","content":` + content + `}` }
	choice := func(s string) string { return `{"message":` + msg(quote(s)) + `}` }
	env := func(s string) string { return `{"choices":[` + s + `]}` }
	with := func(s string) string { return env(`{"message":` + msg(quote(ok)) + `,` + s + `}`) }
	parts := func(s string) string { return env(`{"message":` + msg("["+s+"]") + `}`) }
	a, b := choice(ok), choice(bad)
	cases := []struct{ name, body, want string }{
		{"legacy", env(a), "pass"},
		{"stop", with(`"finish_reason":"stop"`), "pass"},
		{"metadata", `{"id":"fixture","object":"chat.completion","usage":{"total_tokens":65},"error":null,"choices":[{"index":0,"finish_reason":"stop","message":{"reasoning_content":"说明","refusal":null,"role":"assistant","content":` + quote(ok) + `}}]}`, "pass"},
		{"text_parts", parts(`{"type":"text","text":` + quote(ok[:9]) + `},{"text":` + quote(ok[9:]) + `}`), "pass"},
		{"issue", env(b), "issue"},
		{"waiting", env(choice(strings.Replace(bad, "严重", "待核实", 1))), "issue"},
		{"parts_issue", parts(`{"type":"text","text":` + quote(bad) + `}`), "issue"},
		{"duplicate_inner", env(choice(strings.Replace(ok, `"passed":true`, `"passed":false,"passed":true`, 1))), "blocked"},
		{"bad_id", env(choice(strings.Replace(ok, "1", "2", 1))), "blocked"},
		{"missing_issues", env(choice(strings.Replace(ok, `,"issues":[]`, "", 1))), "blocked"},
		{"bad_text", env(choice(strings.Replace(bad, "旧版文字", "声音不一致", 1))), "blocked"},
		{"wrong_count", env(choice(`{"results":[]}`)), "blocked"},
		{"no_content", env(`{"message":{"content":null}}`), "blocked"},
		{"wrong_type", env(`{"message":{"content":` + ok + `}}`), "blocked"},
		{"broken", env(a) + "{}", "blocked"},
		{"oversize", env(a) + strings.Repeat(" ", int(editHitResponseLimit)), "blocked"},
		{"http_failure", env(a), "blocked"},
		{"duplicate_choices", `{"choices":[` + b + `],"choices":[` + a + `]}`, "blocked"},
		{"duplicate_message", with(`"message":` + msg(quote(ok))), "blocked"},
		{"duplicate_content", env(`{"message":{"content":` + quote(bad) + `,"content":` + quote(ok) + `}}`), "blocked"},
		{"alias_content", env(`{"message":{"Content":` + quote(bad) + `,"content":` + quote(ok) + `}}`), "blocked"},
		{"escaped_text", parts(`{"text":` + quote(bad) + `,"t\u0065xt":` + quote(ok) + `}`), "blocked"},
		{"two_choices", env(a + "," + b), "blocked"},
		{"null_finish", with(`"finish_reason":null`), "blocked"},
		{"length", with(`"finish_reason":"length"`), "blocked"},
		{"filtered", with(`"finish_reason":"content_filter"`), "blocked"},
		{"refusal", env(`{"message":{"refusal":"不可回显","content":` + quote(ok) + `}}`), "blocked"},
		{"error", `{"error":{"message":"不可回显"},"choices":[` + a + `]}`, "blocked"},
		{"duplicate_finish", with(`"finish_reason":"length","finish_reason":"stop"`), "blocked"},
		{"refusal_part", parts(`{"type":"refusal","refusal":"不可回显"},{"text":` + quote(ok) + `}`), "blocked"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				rec := decodeHitRequest(t, r)
				checkInspectionList(t, rec)
				var req struct {
					Stream      *bool
					Temperature *float64
					Messages    []struct{ Role string }
				}
				if r.URL.Path != "/v1/chat/completions" || r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Authorization") != "Bearer fixture" || rec.model != "qwen4-max" || len(rec.frames) != 1 || rec.images != 3 || json.Unmarshal(rec.rawBody, &req) != nil || req.Stream == nil || *req.Stream || req.Temperature == nil || *req.Temperature != 0 || len(req.Messages) != 2 || req.Messages[0].Role != "system" || req.Messages[1].Role != "user" {
					t.Error("unexpected request contract")
				}
				if tc.name == "http_failure" {
					w.WriteHeader(http.StatusServiceUnavailable)
				}
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			d, err := NewQwenEditHitDetector(editHitTestModels{endpoint: srv.URL + "/v1", secret: "fixture"}, store)
			if err != nil {
				t.Fatal(err)
			}
			d.Client = srv.Client()
			v, err := d.ReviewReplicaKeyframe(context.Background(), "user-a", "source", "product", "still", "只换包装")
			got := "blocked"
			if err == nil {
				if v.Passed && len(v.Issues) == 0 {
					got = "pass"
				} else if !v.Passed && len(v.Issues) == 1 && strings.Contains(v.Issues[0], "旧版文字") {
					got = "issue"
				} else {
					t.Fatal("inconsistent verdict")
				}
			}
			t.Logf("wire %s got=%s want=%s requests=%d", tc.name, got, tc.want, calls.Load())
			if calls.Load() != 1 || strings.Contains(fmt.Sprint(v, err), "不可回显") || got != tc.want {
				t.Error("unexpected review response")
			}
		})
	}
}
