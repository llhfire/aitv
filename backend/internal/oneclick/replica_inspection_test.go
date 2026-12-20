package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

const sampleInspection = `{"severity":"严重","position":"右下角","object":"下层礼盒","fact":"候选仍露出旧版文字","suggestion":"保留反光并替换下盒印刷"}`

func TestReplicaInspectionRequiresEvidence(t *testing.T) {
	batch := []editHitFrame{{Index: 13, Time: 2.5}, {Index: 14, Time: 3}}
	good := `{"results":[{"frame":14,"passed":true,"issues":[]},{"frame":13,"passed":false,"issues":[` + sampleInspection + `]}]}`
	rows, err := parseReplicaInspection(good, batch)
	if err != nil || len(rows[0]) != 1 || len(rows[1]) != 0 || !strings.Contains(rows[0][0], "2.50 秒") || !strings.Contains(rows[0][0], "旧版文字") || replicaInspectionVerdict(rows).Passed {
		t.Fatalf("wrong report %#v %v", rows, err)
	}
	for _, bad := range []string{
		strings.Replace(good, "14", "13", 1), strings.Replace(good, "14", "12", 1), strings.Replace(good, "false", "true", 1),
		strings.Replace(good, "[]", "null", 1), strings.Replace(good, `"passed":true,`, "", 1), strings.Replace(good, "严重", "通过", 1),
		strings.Replace(good, "下层礼盒", "", 1), strings.Replace(good, "旧版文字", "声音延迟", 1),
		strings.Replace(good, "右下角", "位置 https://example.test/private", 1), strings.Replace(good, "右下角", "位置 Bearer xyz", 1),
		good + "{}",
	} {
		if data, err := parseReplicaInspection(bad, batch); err == nil || data != nil {
			t.Fatal("unsafe, incomplete or contradictory result accepted")
		}
	}
}

func TestReplicaInspectionUsesOneDetailedVisionPath(t *testing.T) {
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{}}
	for _, id := range []string{"still", "source", "product"} {
		store.items[id] = editHitTestStoreItem{data: makeEditHitTestPNG(t), kind: "image", mime: "image/png"}
	}
	data := makeEditHitTestVideo(t, t.TempDir(), 8)
	for _, id := range []string{"clip", "candidate"} {
		store.items[id] = editHitTestStoreItem{data: data, kind: "video", mime: "video/mp4"}
	}
	store.items["cut"] = editHitTestStoreItem{data: makeEditHitTestShotVideo(t, t.TempDir(), 8), kind: "video", mime: "video/mp4"}
	var calls atomic.Int32
	var passed atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		record := decodeHitRequest(t, r)
		checkInspectionList(t, record)
		if record.model != "qwen4-max" || !strings.Contains(string(record.rawBody), "无音频") || !strings.Contains(string(record.rawBody), "只换包装") {
			t.Error("missing inspection constraints")
		}
		if len(record.frames) == 1 && record.images != 3 || len(record.frames) > 1 && record.images != len(record.frames)+1 {
			t.Error("wrong comparison inputs")
		}
		results := []map[string]any{}
		for i, sec := range record.frames {
			if sec >= 6 {
				t.Error("padding included")
			}
			issues := []json.RawMessage{}
			if !passed.Load() && (len(record.frames) == 1 || i == 1) {
				issues = append(issues, json.RawMessage(sampleInspection))
			}
			results = append(results, map[string]any{"frame": i, "passed": len(issues) == 0, "issues": issues})
		}
		raw, _ := json.Marshal(map[string]any{"results": results})
		_, _ = io.WriteString(w, encodeHitChatResponse(t, string(raw)))
	}))
	defer server.Close()
	d, err := NewQwenEditHitDetector(editHitTestModels{endpoint: server.URL, secret: "fixture"}, store)
	if err != nil {
		t.Fatal(err)
	}
	d.Client = server.Client()
	ctx := context.Background()
	image, err := d.ReviewReplicaKeyframe(ctx, "user-a", "source", "product", "still", "只换包装")
	if err != nil || image.Passed || !strings.Contains(fmt.Sprint(image.Issues), "关键帧") || !strings.Contains(fmt.Sprint(image.Issues), "下层礼盒") {
		t.Fatalf("image %+v %v", image, err)
	}
	req := EditReviewRequest{Owner: "user-a", SourceVideo: "clip", EditedVideo: "candidate", Duration: 8, Windows: []EditWindow{{15, 180}}, ImageRefs: []string{"product"}, Prompt: "只换包装"}
	review, err := d.ReviewReplicaVideo(ctx, req)
	if err != nil || review.Passed || len(review.Issues) != 1 || !strings.Contains(review.Issues[0], "0.50 秒") || !strings.Contains(review.Issues[0], "右下角") || !strings.Contains(review.Issues[0], "替换下盒印刷") {
		t.Fatalf("video %+v %v", review, err)
	}
	passed.Store(true)
	review, err = d.ReviewReplicaVideo(ctx, req)
	indices, _ := editReviewIndices(req.Duration, req.Windows)
	expected := int32(1 + 2*((len(indices)+editHitBatchFrames-1)/editHitBatchFrames))
	if err != nil || !review.Passed || calls.Load() != expected {
		t.Fatalf("review=%v err=%v calls=%d", review, err, calls.Load())
	}
	req.EditedVideo = "cut"
	review, err = d.ReviewReplicaVideo(ctx, req)
	if err != nil || review.Passed || !strings.Contains(fmt.Sprint(review.Issues), "切点") || calls.Load() != expected {
		t.Fatalf("changed cut was not caught locally %v %v", review, err)
	}
}

func checkInspectionList(t *testing.T, rec hitRequestRecord) {
	t.Helper()
	ids := slices.Sorted(maps.Keys(rec.frames))
	list, err := json.Marshal(ids)
	if err != nil || len(ids) == 0 || !strings.Contains(string(rec.rawBody), "本批 frame 清单为 "+string(list)) {
		t.Errorf("inspection has no explicit checklist for %v", ids)
	}
}

type incompleteDetail struct {
	*QwenEditHitDetector
	err error
}

func (d incompleteDetail) ReviewReplicaDetail(context.Context, ReplicaDetailRequest) (EditReviewResult, error) {
	return EditReviewResult{}, d.err
}

func TestReplicaInspectionReportsOnlyFixedFailureReasons(t *testing.T) {
	batch := []editHitFrame{{Index: 1}, {Index: 2}}
	valid := `{"results":[{"frame":1,"passed":true,"issues":[]},{"frame":2,"passed":false,"issues":[` + sampleInspection + `]}]}`
	for _, tc := range []struct {
		content string
		want    inspectionFailure
	}{
		{valid + "无关信息", inspectionBody},
		{strings.Replace(valid, `"results":`, `"无关信息":0,"results":`, 1), inspectionBody},
		{`{"results":[]}`, inspectionCount},
		{strings.Replace(valid, `"frame":2`, `"frame":1`, 1), inspectionFrame},
		{strings.Replace(valid, "false", "true", 1), inspectionFrame},
		{strings.Replace(valid, "严重", "无关信息", 1), inspectionSeverity},
		{strings.Replace(valid, "下层礼盒", "ExampleLogo", 1), inspectionDescription},
		{strings.Replace(valid, "下层礼盒", "商标/无关信息", 1), inspectionDescription},
	} {
		rows, err := parseReplicaInspection(tc.content, batch)
		if rows != nil || !errors.Is(err, errInspectionIncomplete) || !errors.Is(err, tc.want) {
			t.Fatalf("wrong failure %v for %v", err, tc.want)
		}
		wrapped := fmt.Errorf("无关信息 %w", err)
		e := Executor{EditReviewer: incompleteDetail{err: wrapped}}
		result, err := e.checkTrackedCandidate(context.Background(), ReplicaDetailRequest{}, func() (EditReviewResult, error) {
			return EditReviewResult{}, wrapped
		})
		want := []string{"全画面 · " + tc.want.Error(), "商品局部 · " + tc.want.Error()}
		if err != nil || result.Passed || !slices.Equal(result.Issues, want) || strings.Contains(fmt.Sprint(result.Issues), "无关信息") {
			t.Fatalf("unexpected public outcome %+v %v", result, err)
		}
	}
	if rows, err := parseReplicaInspection(strings.Replace(valid, "下层礼盒", "ExampleLogo商标", 1), batch); err != nil || len(rows[1]) != 1 {
		t.Fatalf("brand with descriptive text rejected %v %v", rows, err)
	}
}
