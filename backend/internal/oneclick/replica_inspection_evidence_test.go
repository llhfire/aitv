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

func TestReplicaInspectionAmbiguity(t *testing.T) {
	row := `{"frame":1,"passed":true,"issues":[]}`
	ok := `{"results":[` + row + `]}`
	issue := `{"frame":1,"passed":false,"issues":[` + sampleInspection + `]}`
	problem := `{"results":[` + issue + `]}`
	cases := map[string]string{
		"explicit": ok, "explicit_issue": problem,
		"unicode_unique":          strings.Replace(ok, "passed", `pa\u0073sed`, 1),
		"unrelated":               strings.Replace(ok, "frame", "unrelated", 1),
		"bad_id":                  strings.Replace(ok, "1", "2", 1),
		"missing_frame":           strings.Replace(ok, `"frame":1,`, "", 1),
		"missing_passed":          strings.Replace(ok, `"passed":true,`, "", 1),
		"wrong_count":             `{"results":[]}`,
		"issue_with_passed":       strings.Replace(problem, "false", "true", 1),
		"unsafe_text":             strings.Replace(problem, "旧版文字", "声音不一致", 1),
		"duplicate_status":        strings.Replace(ok, `"passed":true`, `"passed":false,"passed":true`, 1),
		"duplicate_status_case":   strings.Replace(ok, `"passed":true`, `"Passed":false,"passed":true`, 1),
		"duplicate_status_escape": strings.Replace(ok, `"passed":true`, `"pa\u0073sed":false,"passed":true`, 1),
		"duplicate_issues":        strings.Replace(ok, `"issues":[]`, `"issues":[`+sampleInspection+`],"issues":[]`, 1),
		"duplicate_id":            strings.Replace(ok, `"frame":1`, `"frame":9,"frame":1`, 1),
		"duplicate_results":       `{"results":[` + issue + `],"results":[` + row + `]}`,
		"duplicate_both":          `{"results":[{"frame":1,"passed":false,"issues":[` + sampleInspection + `],"passed":true,"issues":[]}]}`,
		"duplicate_fact":          strings.Replace(problem, `"fact":`, `"fact":"不确定","fact":`, 1),
		"case_only":               strings.Replace(ok, `"frame":`, `"Frame":`, 1),
	}
	for name, p := range cases {
		rows, err := parseReplicaInspection(p, []editHitFrame{{Index: 1, Time: 0}})
		outcome := "blocked"
		if err == nil {
			outcome = "issue"
			if replicaInspectionVerdict(rows).Passed {
				outcome = "pass"
			}
		}
		t.Logf("sample %s %s", name, outcome)
		want := "blocked"
		if name == "explicit" || name == "unicode_unique" {
			want = "pass"
		}
		if name == "explicit_issue" {
			want = "issue"
		}
		if want != outcome {
			t.Errorf("unexpected outcome for %s", name)
		}
	}
}
func TestReplicaInspectionMixedBatches(t *testing.T) {
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{}}
	data := makeEditHitTestVideo(t, t.TempDir(), 10)
	for _, key := range []string{"clip", "candidate"} {
		store.items[key] = editHitTestStoreItem{data: data, kind: "video", mime: "video/mp4"}
	}
	store.items["product"] = editHitTestStoreItem{data: makeEditHitTestPNG(t), kind: "image", mime: "image/png"}
	var requests atomic.Int32
	completed := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		rec := decodeHitRequest(t, r)
		if _, first := rec.frames[1]; !first {
			select {
			case <-completed:
			case <-time.After(4 * time.Second):
				t.Error("first batch absent")
			}
			time.Sleep(50 * time.Millisecond)
			io.WriteString(w, encodeHitChatResponse(t, `{"results":[],"unexpected":"不应持久化样本"}`))
			return
		}
		defer close(completed)
		out := []map[string]any{}
		for i := range rec.frames {
			a := []json.RawMessage{}
			if i == 1 {
				a = append(a, json.RawMessage(sampleInspection))
			}
			out = append(out, map[string]any{"frame": i, "issues": a, "passed": len(a) == 0})
		}
		raw, _ := json.Marshal(map[string]any{"results": out})
		io.WriteString(w, encodeHitChatResponse(t, string(raw)))
	}))
	defer srv.Close()
	d, err := NewQwenEditHitDetector(editHitTestModels{endpoint: srv.URL, secret: "fixture"}, store)
	if err != nil {
		t.Fatal(err)
	}
	d.Client = srv.Client()
	req := EditReviewRequest{Owner: "user-a", SourceVideo: "clip", EditedVideo: "candidate", Duration: 10, Windows: []EditWindow{{0, 300}}, ImageRefs: []string{"product"}, Prompt: "只换包装"}
	val, err := d.ReviewReplicaVideo(context.Background(), req)
	if !errors.Is(err, errInspectionIncomplete) || val.Passed {
		t.Fatalf("missing interruption %v", err)
	}
	full := func() (EditReviewResult, error) { return val, err }
	e := Executor{EditReviewer: incompleteDetail{err: inspectionDescription}}
	final, fail := e.checkTrackedCandidate(context.Background(), ReplicaDetailRequest{}, full)
	logs := fmt.Sprint(final.Issues)
	retained := strings.Contains(logs, "旧版文字")
	if fail != nil || final.Passed || strings.Contains(logs, "不应持久化") || !strings.Contains(logs, "格式无效") || !strings.Contains(logs, "描述字段无效") {
		t.Fatalf("unsafe verdict %v", fail)
	}
	ids, _ := editReviewIndices(req.Duration, req.Windows)
	want := (len(ids) + editHitBatchFrames - 1) / editHitBatchFrames
	if want < 2 || int(requests.Load()) != want {
		t.Fatalf("unexpected batch count %d/%d", requests.Load(), want)
	}
	t.Logf("sample mixed requests=%d frames=%d blocked=%v evidence_retained=%v", requests.Load(), len(ids), !final.Passed, retained)
	if !retained {
		t.Error("lost valid findings")
	}
}

func TestReplicaInspectionVerifiedEvidenceOnly(t *testing.T) {
	for _, cause := range []error{inspectionFrame, context.DeadlineExceeded, errors.New("不应持久化")} {
		e := Executor{EditReviewer: incompleteDetail{err: inspectionDescription}}
		err := &interruptedInspection{cause: cause, findings: []string{"已核实的瓶身错位", strings.Repeat("甲", 2000)}}
		v, fail := e.checkTrackedCandidate(context.Background(), ReplicaDetailRequest{}, func() (EditReviewResult, error) {
			return EditReviewResult{Passed: true, Issues: []string{"不应持久化"}}, err
		})
		msg := fmt.Sprint(v.Issues)
		if fail != nil || v.Passed || !strings.Contains(msg, "已核实的瓶身错位") || !strings.Contains(msg, "商品局部") || strings.Contains(msg, "不应持久化") || len(msg) > 4000 {
			t.Errorf("incorrect public evidence for %T", cause)
		}
	}
}
