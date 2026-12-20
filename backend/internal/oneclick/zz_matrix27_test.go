package oneclick

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

type path27 struct {
	t          *testing.T
	kind, mode string
	store      *editHitTestStore
	calls      atomic.Int32
}

func fixture27(t *testing.T) *editHitTestStore {
	v := makeEditHitTestVideo(t, t.TempDir(), 4)
	p := makeEditHitTestPNG(t)
	im := editHitTestStoreItem{data: p, kind: "image", mime: "image/png"}
	vid := editHitTestStoreItem{data: v, kind: "video", mime: "video/mp4"}
	return &editHitTestStore{items: map[string]editHitTestStoreItem{"original": im, "product": im, "candidate": im, "cut": vid, "edited": vid}}
}
func (s *path27) RoundTrip(r *http.Request) (*http.Response, error) {
	s.calls.Add(1)
	rec := decodeHitRequest(s.t, r)
	if r.Method != "POST" || len(rec.frames) < 1 || rec.images < 2 {
		s.t.Error("bad request")
	}
	if s.mode == "timeout" {
		return nil, context.DeadlineExceeded
	}
	raw := s.response(len(rec.frames))
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}, nil
}
func (s *path27) run(ctx context.Context) (EditReviewResult, error) {
	d, e := NewQwenEditHitDetector(editHitTestModels{endpoint: "http://127.0.0.1:1", secret: "fixture"}, s.store)
	if e != nil {
		s.t.Fatal(e)
	}
	d.Client = &http.Client{Transport: s}
	prompt := "替换包装"

	ref := "product"

	const owner = "user-a"
	switch s.kind {
	case "still":
		return d.ReviewReplicaImage(ctx, owner, "original", ref, "candidate", prompt)
	case "video":
		return d.ReviewEdit(ctx, EditReviewRequest{Owner: owner, SourceVideo: "cut", EditedVideo: "edited", Prompt: prompt, ImageRefs: []string{ref}, Duration: 4, Windows: []EditWindow{{0, 120}}, LockSubtitles: true})
	case "keyframe":
		return d.ReviewReplicaKeyframe(ctx, owner, "original", ref, "candidate", prompt)
	case "detail":
		return d.ReviewReplicaDetail(ctx, ReplicaDetailRequest{Owner: owner, Source: "original", Candidate: "candidate", Product: ref, Prompt: prompt, Tracks: []ReplicaTrackFrame{{Frame: 1, Items: []ReplicaTrackItem{{ID: 1, Box: [4]int{120, 130, 800, 820}}}}}})
	}
	panic("bad path")
}

// Valid wire controls use one response for the complete requested frame list.
// All intentionally ambiguous JSON is assembled as text; re-marshalling a map
// would silently remove the very duplicate keys this test exercises.
func (s *path27) response(n int) string {
	plain := s.kind == "still" || s.kind == "video"
	var rows []string
	for i := 1; i <= n; i++ {
		flag, good, bad, extra := "passed", "true", "false", `"issues":[]`
		if plain {
			flag, good, bad, extra = "hit", "false", "true", `"reason":"通过"`
		}
		head := fmt.Sprintf(`"frame":%d,`, i)
		fields := fmt.Sprintf(`"%s":%s`, flag, good)
		if s.mode == "ordinary_fields" {
			extra += `,"faceVisible":true,"speaking":false`
		}
		if i == n {
			escaped := fmt.Sprintf(`"\u%04x%s"`, flag[0], flag[1:])
			switch s.mode {
			case "issue":
				fields = fmt.Sprintf(`"%s":%s`, flag, bad)
				if plain {
					extra = `"reason":"目标漏改"`
				} else {
					extra = `"issues":[` + sampleInspection + `]`
				}
			case "inner_conflict":
				fields = fmt.Sprintf(`"%s":%s,`, flag, bad) + fields
			case "inner_same":
				fields += "," + fields
			case "inner_escape":
				fields = escaped + ":" + bad + "," + fields
			case "inner_case":
				fields = fmt.Sprintf(`"%s":%s,`, strings.ToUpper(flag), bad) + fields
			case "ordinary_optional_duplicate":
				extra += `,"faceVisible":false,"face\u0056isible":true,"speaking":false`
			case "wrong_id":
				head = fmt.Sprintf(`"frame":%d,`, n+1)
			case "missing_row":
				continue
			case "missing_flag":
				fields = ""
				head = strings.TrimSuffix(head, ",")
			case "contradiction":
				if plain {
					extra = `"reason":"目标漏改"`
				} else {
					extra = `"issues":[` + sampleInspection + `]`
				}
			}
		}
		rows = append(rows, "{"+head+fields+","+extra+"}")
	}
	if s.mode == "duplicate_row" {
		rows = append(rows, rows[0])
	}
	field := `"results":[` + strings.Join(rows, ",") + `]`
	if s.mode == "inner_results_escape" {
		field = `"resu\u006cts":[],` + field
	}
	content := "{" + field + "}"
	quote := func(x string) string { b, _ := json.Marshal(x); return string(b) }
	msg := `"content":` + quote(content)
	finish := ""
	switch s.mode {
	case "multipart":
		a, b, _ := strings.Cut(content, ":")
		msg = `"content":[{"type":"text","text":` + quote(a+":") + `},{"type":"text","text":` + quote(b) + `}]`
	case "metadata":
		finish = `"finish_reason":"stop","index":0,`
		msg = `"role":"assistant","refusal":null,` + msg
	case "outer_conflict":
		msg = `"content":"{}",` + msg
	case "outer_same":
		msg += "," + msg
	case "outer_escape":
		msg = `"con\u0074ent":"{}",` + msg
	case "outer_case":
		msg = `"Content":"{}",` + msg
	case "incomplete":
		finish = `"finish_reason":"length",`
	case "refusal":
		msg = `"refusal":"fixture",` + msg
	}
	choice := "{" + finish + `"message":{` + msg + "}}"
	header := ""
	switch s.mode {
	case "outer_choices_escape":
		header = `"choic\u0065s":[],`
	case "metadata":
		header = `"id":"fixture","usage":{"total_tokens":8},"error":null,`
	case "two_choices":
		choice += "," + choice
	}
	raw := "{" + header + `"choices":[` + choice + `]}`
	if !json.Valid([]byte(raw)) || !json.Valid([]byte(content)) {
		s.t.Error("invalid test fixture syntax")
	}
	return raw
}
func TestStrictReviewMatrix27(t *testing.T) {
	store := fixture27(t)
	for _, kind := range []string{"still", "video", "keyframe", "detail"} {
		modes := []string{"clean", "metadata", "multipart", "issue", "inner_conflict", "inner_same", "inner_escape", "inner_case", "inner_results_escape", "outer_conflict", "outer_same", "outer_escape", "outer_case", "outer_choices_escape", "wrong_id", "missing_row", "missing_flag", "duplicate_row", "contradiction", "incomplete", "refusal", "two_choices", "timeout"}
		if kind == "still" || kind == "video" {
			modes = append(modes, "ordinary_fields", "ordinary_optional_duplicate")
		}
		for _, mode := range modes {
			t.Run(kind+"/"+mode, func(t *testing.T) {
				s := &path27{t: t, kind: kind, mode: mode, store: store}
				v, e := s.run(context.Background())
				got := "inconsistent"
				if e == nil && v.Passed && len(v.Issues) == 0 {
					got = "clean"
				}
				if e != nil && !v.Passed && len(v.Issues) == 0 {
					got = "invalid"
				}
				if e == nil && !v.Passed && len(v.Issues) > 0 {
					got = "issue"
				}
				want := "invalid"
				switch mode {
				case "clean", "metadata", "multipart", "ordinary_fields":
					want = "clean"
				case "issue":
					want = "issue"
					token := "旧版文字"
					if kind == "still" || kind == "video" {
						token = "目标漏改"
					}
					if !strings.Contains(strings.Join(v.Issues, " "), token) {
						t.Error("known finding lost")
					}
					if kind == "detail" && !strings.Contains(strings.Join(v.Issues, " "), "商品 #1") {
						t.Error("physical identity lost")
					}
				}
				t.Logf("path=%s mode=%s want=%s got=%s calls=%d", kind, mode, want, got, s.calls.Load())
				if got != want || s.calls.Load() != 1 {
					t.Error("unexpected verdict or request count")
				}
			})
		}
	}
}
