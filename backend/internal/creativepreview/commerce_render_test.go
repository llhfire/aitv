package creativepreview

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func commercePutEDL(t *testing.T, f *canvasTaskFixture, token, workspace, projectID string, edl map[string]any) map[string]any {
	t.Helper()
	rec := f.request(http.MethodPut, "/api/commerce/projects/"+projectID+"/edl", token, workspace, map[string]any{"edl": edl})
	if rec.Code != http.StatusOK {
		t.Fatalf("put edl: %d %s", rec.Code, rec.Body)
	}
	return decodeCanvasTaskData(t, rec)
}

func commerceRenderRequest(t *testing.T, f *canvasTaskFixture, token, workspace, projectID string, payload map[string]any) map[string]any {
	t.Helper()
	rec := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/render", token, workspace, payload)
	if rec.Code != http.StatusOK {
		t.Fatalf("render: %d %s", rec.Code, rec.Body)
	}
	return decodeCanvasTaskData(t, rec)
}

func commerceProjectOutputs(t *testing.T, project map[string]any) []map[string]any {
	t.Helper()
	raw, ok := project["outputs"].([]any)
	if !ok {
		t.Fatalf("outputs is not an array: %#v", project["outputs"])
	}
	outputs := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		output, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("output item is not an object: %#v", item)
		}
		outputs = append(outputs, output)
	}
	return outputs
}

func commerceImportedImageIDs(t *testing.T, env *commerceTestEnv, projectID string) []string {
	t.Helper()
	rec := env.parseGoods(env.f.at, env.f.a.ID, projectID, "https://v.douyin.com/NyBSJhXLO-0/")
	if rec.Code != http.StatusOK {
		t.Fatalf("parse goods: %d %s", rec.Code, rec.Body)
	}
	data := decodeCanvasTaskData(t, rec)
	goods, _ := data["goods"].(map[string]any)
	raw, _ := goods["importedImageResourceIds"].([]any)
	if len(raw) < 2 {
		t.Fatalf("imported goods images = %#v", goods["importedImageResourceIds"])
	}
	ids := make([]string, 0, len(raw))
	for _, item := range raw {
		id, _ := item.(string)
		if id == "" {
			t.Fatalf("invalid imported image id: %#v", raw)
		}
		ids = append(ids, id)
	}
	return ids
}

func TestCommerceRenderSingleAndBatchHooks(t *testing.T) {
	rawVideo := creativeToolsTestVideo(t)
	env := newCommerceTestEnv(t)
	f := env.f
	env.enableExternalConfigs()

	projectID := commerceProjectID(t, env.createProject(f.at, f.a.ID, "成片渲染"))
	imageIDs := commerceImportedImageIDs(t, env, projectID)
	rawID := creativeToolsSeedVideo(t, f, f.a.ID, rawVideo)

	shots := commerceStoryboardShots()
	shots[0]["productImageResourceId"] = imageIDs[0]
	shots[0]["candidates"] = []map[string]any{
		{"id": "hook-a", "taskId": "task-a", "resourceId": imageIDs[0], "mediaKind": "image", "style": "anime", "label": "钩子A", "status": "succeeded", "selected": false},
		{"id": "hook-b", "taskId": "task-b", "resourceId": imageIDs[1], "mediaKind": "image", "style": "promo", "label": "钩子B", "status": "succeeded", "selected": false},
		{"id": "hook-pending", "taskId": "task-p", "resourceId": "", "mediaKind": "video", "style": "live", "label": "待生成", "status": "queued", "selected": false},
		{"id": "hook-empty", "taskId": "task-e", "resourceId": "", "mediaKind": "image", "style": "live", "label": "缺资源", "status": "succeeded", "selected": false},
	}
	putCommerceStoryboard(t, f, f.at, f.a.ID, projectID, shots)

	edl := map[string]any{
		"aspectRatio":     "9:16",
		"targetFps":       10,
		"removedSegments": []map[string]any{{"startMs": 100, "endMs": 200, "reason": "停顿"}},
		"items": []map[string]any{
			{
				"id": "item-1", "shotId": "shot-1", "section": "hook", "kind": "live_clip",
				"sourceResourceId": rawID, "startMs": 0, "endMs": 500, "speed": 1, "enabled": true,
				"spokenText": "真实开场", "overlayText": "开场花字", "pipResourceId": "", "pipPosition": "",
			},
			{
				"id": "item-2", "shotId": "shot-2", "section": "proof", "kind": "image_clip",
				"sourceResourceId": imageIDs[1], "startMs": 0, "endMs": 500, "speed": 1, "enabled": true,
				"spokenText": "卖点证明", "overlayText": "静图花字", "pipResourceId": imageIDs[0], "pipPosition": "bottom-left",
			},
			{
				"id": "item-3", "shotId": "shot-2", "section": "cta", "kind": "image_clip",
				"sourceResourceId": "", "startMs": 0, "endMs": 400, "speed": 1, "enabled": false,
				"spokenText": "", "overlayText": "", "pipResourceId": "", "pipPosition": "",
			},
		},
		"subtitles": []map[string]any{
			{"startMs": 100, "endMs": 450, "text": "经口无毒", "highlight": true},
			{"startMs": 520, "endMs": 950, "text": "点击下方链接", "highlight": false},
		},
	}
	saved := commercePutEDL(t, f, f.at, f.a.ID, projectID, edl)
	savedEDL, _ := saved["edl"].(map[string]any)
	if savedEDL["aspectRatio"] != "9:16" || savedEDL["targetFps"] != float64(10) {
		t.Fatalf("saved edl = %#v", saved["edl"])
	}
	if items, _ := savedEDL["items"].([]any); len(items) != 3 {
		t.Fatalf("saved edl items = %#v", savedEDL["items"])
	}

	foreign := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/render", f.bt, f.b.ID, map[string]any{})
	if foreign.Code != http.StatusNotFound || canvasBindErrorReason(t, foreign) != "not_found" {
		t.Fatalf("cross-user render = %d %s", foreign.Code, foreign.Body)
	}

	single := commerceRenderRequest(t, f, f.at, f.a.ID, projectID, map[string]any{})
	outputs := commerceProjectOutputs(t, single)
	if len(outputs) != 1 {
		t.Fatalf("single render outputs = %#v", outputs)
	}
	first := outputs[0]
	firstID, _ := first["id"].(string)
	firstResourceID, _ := first["resourceId"].(string)
	if burned, ok := first["burnedSubs"].(bool); !ok {
		t.Fatalf("single output burnedSubs is not bool: %#v", first["burnedSubs"])
	} else {
		_ = burned
	}
	if !strings.HasPrefix(firstID, "out-") || first["variantLabel"] != "成片" || first["hookCandidateId"] != "" ||
		first["width"] != float64(1080) || first["height"] != float64(1920) {
		t.Fatalf("single output record = %#v", first)
	}
	if duration, _ := first["durationMs"].(float64); duration <= 0 {
		t.Fatalf("single output duration = %#v", first["durationMs"])
	}
	if raw, _ := first["createdAt"].(string); raw == "" {
		t.Fatalf("single output createdAt missing: %#v", first["createdAt"])
	}
	if parsed, err := time.Parse(time.RFC3339Nano, first["createdAt"].(string)); err != nil || parsed.IsZero() {
		t.Fatalf("single output createdAt = %v (%#v)", err, first["createdAt"])
	}
	stored, err := f.tos.LookupResource(f.ctx, f.a.ID, firstResourceID)
	if err != nil || stored == nil || stored.Kind != "video" || stored.MimeType != "video/mp4" ||
		stored.Width != 1080 || stored.Height != 1920 || stored.Size <= 0 {
		t.Fatalf("single output resource = %v %#v", err, stored)
	}
	fileRec := f.request(http.MethodGet, "/api/resources/"+firstResourceID+"/file", f.at, f.a.ID, nil)
	if fileRec.Code != http.StatusOK || fileRec.Body.Len() == 0 {
		t.Fatalf("single output file = %d len=%d", fileRec.Code, fileRec.Body.Len())
	}
	foreignFile := f.request(http.MethodGet, "/api/resources/"+firstResourceID+"/file", f.bt, f.b.ID, nil)
	if foreignFile.Code != http.StatusNotFound {
		t.Fatalf("cross-user output file = %d %s", foreignFile.Code, foreignFile.Body)
	}
	edlAfterSingle, _ := single["edl"].(map[string]any)
	singleItems, _ := edlAfterSingle["items"].([]any)
	firstItem, _ := singleItems[0].(map[string]any)
	if len(singleItems) != 3 || firstItem["sourceResourceId"] != rawID || firstItem["kind"] != "live_clip" || firstItem["overlayText"] != "开场花字" {
		t.Fatalf("render mutated base edl: %#v", single["edl"])
	}

	batch := commerceRenderRequest(t, f, f.at, f.a.ID, projectID, map[string]any{
		"hookCandidateIds": []string{"hook-a", "hook-b", "hook-a"}, "variantLabel": "批量",
	})
	outputs = commerceProjectOutputs(t, batch)
	if len(outputs) != 3 {
		t.Fatalf("batch render outputs = %#v", outputs)
	}
	if outputs[0]["id"] != firstID || outputs[0]["resourceId"] != firstResourceID {
		t.Fatalf("batch render replaced existing output: %#v", outputs[0])
	}
	wanted := []struct {
		hookID string
		label  string
	}{{"hook-a", "批量-钩子A"}, {"hook-b", "批量-钩子B"}}
	seenIDs := map[string]bool{firstID: true, firstResourceID: true}
	for index, want := range wanted {
		output := outputs[index+1]
		id, _ := output["id"].(string)
		resourceID, _ := output["resourceId"].(string)
		if !strings.HasPrefix(id, "out-") || seenIDs[id] || resourceID == "" || seenIDs[resourceID] {
			t.Fatalf("batch output %d id/resource not distinct: %#v", index, output)
		}
		seenIDs[id], seenIDs[resourceID] = true, true
		if _, ok := output["burnedSubs"].(bool); !ok {
			t.Fatalf("batch output %d burnedSubs is not bool: %#v", index, output["burnedSubs"])
		}
		if output["variantLabel"] != want.label || output["hookCandidateId"] != want.hookID ||
			output["width"] != float64(1080) || output["height"] != float64(1920) {
			t.Fatalf("batch output %d = %#v", index, output)
		}
		if duration, _ := output["durationMs"].(float64); duration <= 0 {
			t.Fatalf("batch output %d duration = %#v", index, output["durationMs"])
		}
		res, err := f.tos.LookupResource(f.ctx, f.a.ID, resourceID)
		if err != nil || res == nil || res.Kind != "video" || res.MimeType != "video/mp4" || res.Size <= 0 {
			t.Fatalf("batch output %d resource = %v %#v", index, err, res)
		}
	}
	edlAfterBatch, _ := batch["edl"].(map[string]any)
	batchItems, _ := edlAfterBatch["items"].([]any)
	batchFirst, _ := batchItems[0].(map[string]any)
	if len(batchItems) != 3 || batchFirst["sourceResourceId"] != rawID || edlAfterBatch["aspectRatio"] != "9:16" {
		t.Fatalf("batch render mutated base edl: %#v", batch["edl"])
	}
}

func TestCommerceRenderValidationAndIsolation(t *testing.T) {
	env := newCommerceTestEnv(t)
	f := env.f
	env.enableExternalConfigs()

	emptyProjectID := commerceProjectID(t, env.createProject(f.at, f.a.ID, "空EDL"))
	noEDL := f.request(http.MethodPost, "/api/commerce/projects/"+emptyProjectID+"/render", f.at, f.a.ID, map[string]any{})
	if noEDL.Code != http.StatusBadRequest || canvasBindErrorReason(t, noEDL) != "edl_empty" {
		t.Fatalf("render without edl = %d %s", noEDL.Code, noEDL.Body)
	}

	projectID := commerceProjectID(t, env.createProject(f.at, f.a.ID, "校验项目"))
	imageIDs := commerceImportedImageIDs(t, env, projectID)
	shots := commerceStoryboardShots()
	shots[0]["candidates"] = []map[string]any{
		{"id": "hook-pending", "taskId": "task-p", "resourceId": "", "mediaKind": "video", "style": "live", "label": "待生成", "status": "queued", "selected": false},
		{"id": "hook-empty", "taskId": "task-e", "resourceId": "", "mediaKind": "image", "style": "live", "label": "缺资源", "status": "succeeded", "selected": false},
	}
	putCommerceStoryboard(t, f, f.at, f.a.ID, projectID, shots)

	commercePutEDL(t, f, f.at, f.a.ID, projectID, map[string]any{
		"aspectRatio": "9:16", "targetFps": 30, "removedSegments": []any{},
		"items": []map[string]any{{
			"id": "item-1", "shotId": "shot-1", "section": "hook", "kind": "image_clip",
			"sourceResourceId": imageIDs[0], "startMs": 0, "endMs": 400, "speed": 1, "enabled": true,
			"spokenText": "", "overlayText": "", "pipResourceId": "", "pipPosition": "",
		}},
		"subtitles": []any{},
	})

	tooMany := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/render", f.at, f.a.ID, map[string]any{
		"hookCandidateIds": []string{"a", "b", "c", "d", "e", "f"},
	})
	if tooMany.Code != http.StatusBadRequest || canvasBindErrorReason(t, tooMany) != "too_many_variants" {
		t.Fatalf("too many variants = %d %s", tooMany.Code, tooMany.Body)
	}
	unknown := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/render", f.at, f.a.ID, map[string]any{
		"hookCandidateIds": []string{"hook-a", "missing-hook"},
	})
	if unknown.Code != http.StatusBadRequest || canvasBindErrorReason(t, unknown) != "hook_candidate_not_found" {
		t.Fatalf("unknown hook = %d %s", unknown.Code, unknown.Body)
	}
	pending := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/render", f.at, f.a.ID, map[string]any{
		"hookCandidateIds": []string{"hook-pending"},
	})
	if pending.Code != http.StatusBadRequest || canvasBindErrorReason(t, pending) != "hook_candidate_not_ready" {
		t.Fatalf("pending hook = %d %s", pending.Code, pending.Body)
	}
	missingResource := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/render", f.at, f.a.ID, map[string]any{
		"hookCandidateIds": []string{"hook-empty"},
	})
	if missingResource.Code != http.StatusBadRequest || canvasBindErrorReason(t, missingResource) != "hook_candidate_not_ready" {
		t.Fatalf("empty-resource hook = %d %s", missingResource.Code, missingResource.Body)
	}
	projectAfterFailure := decodeCanvasTaskData(t, f.request(http.MethodGet, "/api/commerce/projects/"+projectID, f.at, f.a.ID, nil))
	if outputs := commerceProjectOutputs(t, projectAfterFailure); len(outputs) != 0 {
		t.Fatalf("failed render appended outputs: %#v", outputs)
	}

	errorCases := []struct {
		name   string
		edl    map[string]any
		status int
		reason string
	}{
		{
			name: "missing source",
			edl: map[string]any{"aspectRatio": "9:16", "targetFps": 30, "items": []map[string]any{{
				"id": "item-1", "section": "hook", "kind": "image_clip", "sourceResourceId": "",
				"startMs": 0, "endMs": 400, "speed": 1, "enabled": true,
			}}},
			status: http.StatusBadRequest, reason: "render_source_missing",
		},
		{
			name: "unsupported speed",
			edl: map[string]any{"aspectRatio": "9:16", "targetFps": 30, "items": []map[string]any{{
				"id": "item-1", "section": "hook", "kind": "image_clip", "sourceResourceId": imageIDs[0],
				"startMs": 0, "endMs": 400, "speed": 3, "enabled": true,
			}}},
			status: http.StatusBadRequest, reason: "invalid_edl",
		},
		{
			name: "unknown clip kind",
			edl: map[string]any{"aspectRatio": "9:16", "targetFps": 30, "items": []map[string]any{{
				"id": "item-1", "section": "hook", "kind": "weird_clip", "sourceResourceId": imageIDs[0],
				"startMs": 0, "endMs": 400, "speed": 1, "enabled": true,
			}}},
			status: http.StatusBadRequest, reason: "invalid_edl",
		},
		{
			name: "media kind mismatch",
			edl: map[string]any{"aspectRatio": "9:16", "targetFps": 30, "items": []map[string]any{{
				"id": "item-1", "section": "hook", "kind": "live_clip", "sourceResourceId": imageIDs[0],
				"startMs": 0, "endMs": 400, "speed": 1, "enabled": true,
			}}},
			status: http.StatusBadRequest, reason: "invalid_media",
		},
		{
			name: "disabled only",
			edl: map[string]any{"aspectRatio": "9:16", "targetFps": 30, "items": []map[string]any{{
				"id": "item-1", "section": "hook", "kind": "image_clip", "sourceResourceId": imageIDs[0],
				"startMs": 0, "endMs": 400, "speed": 1, "enabled": false,
			}}},
			status: http.StatusBadRequest, reason: "edl_empty",
		},
	}
	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			commercePutEDL(t, f, f.at, f.a.ID, projectID, tc.edl)
			rec := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/render", f.at, f.a.ID, map[string]any{})
			if rec.Code != tc.status || canvasBindErrorReason(t, rec) != tc.reason {
				t.Fatalf("render %s = %d %s", tc.name, rec.Code, rec.Body)
			}
		})
	}

	bProject := env.createProject(f.bt, f.b.ID, "租户B")
	bProjectID := commerceProjectID(t, bProject)
	foreignHook := putCommerceStoryboard(t, f, f.bt, f.b.ID, bProjectID, commerceStoryboardShots())
	_ = foreignHook
	commercePutEDL(t, f, f.bt, f.b.ID, bProjectID, map[string]any{
		"aspectRatio": "9:16", "targetFps": 30, "items": []map[string]any{{
			"id": "item-1", "shotId": "shot-1", "section": "hook", "kind": "image_clip", "sourceResourceId": imageIDs[0],
			"startMs": 0, "endMs": 400, "speed": 1, "enabled": true,
		}},
		"subtitles": []any{},
	})
	foreignSource := f.request(http.MethodPost, "/api/commerce/projects/"+bProjectID+"/render", f.bt, f.b.ID, map[string]any{})
	if foreignSource.Code != http.StatusNotFound || canvasBindErrorReason(t, foreignSource) != "resource_not_found" {
		t.Fatalf("foreign source render = %d %s", foreignSource.Code, foreignSource.Body)
	}
	crossProject := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/render", f.bt, f.b.ID, map[string]any{})
	if crossProject.Code != http.StatusNotFound || canvasBindErrorReason(t, crossProject) != "not_found" {
		t.Fatalf("cross-user render = %d %s", crossProject.Code, crossProject.Body)
	}
}
