package creativepreview

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func canvasBindPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func canvasBindEnvelopeData(t *testing.T, rec *httptest.ResponseRecorder) any {
	t.Helper()
	var envelope struct {
		Code   int             `json:"code"`
		Reason string          `json:"reason"`
		Msg    string          `json:"msg"`
		Data   json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response %d: %v body=%s", rec.Code, err, rec.Body)
	}
	if envelope.Code != 0 {
		t.Fatalf("response failed: code=%d reason=%s msg=%s body=%s", rec.Code, envelope.Reason, envelope.Msg, rec.Body)
	}
	var data any
	if len(envelope.Data) > 0 && string(envelope.Data) != "null" {
		if err := json.Unmarshal(envelope.Data, &data); err != nil {
			t.Fatalf("decode data: %v body=%s", err, rec.Body)
		}
	}
	return data
}

func canvasBindErrorReason(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var envelope struct {
		Code   int    `json:"code"`
		Reason string `json:"reason"`
		Msg    string `json:"msg"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode error response %d: %v body=%s", rec.Code, err, rec.Body)
	}
	if envelope.Code == 0 {
		t.Fatalf("expected error response, got success body=%s", rec.Body)
	}
	return envelope.Reason
}

func canvasBindRequestWithoutOrigin(f *canvasTaskFixture, method, path, token, workspace string, body any) *httptest.ResponseRecorder {
	f.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			f.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, f.origin+path, reader)
	req.RemoteAddr = "127.0.0.1:12345"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
	}
	if workspace != "" {
		req.Header.Set("X-Creative-Workspace-Id", workspace)
	}
	rec := httptest.NewRecorder()
	f.server.ServeHTTP(rec, req)
	return rec
}

func canvasBindCreateCanvas(f *canvasTaskFixture, token, workspace, canvasID string, nodes []any) {
	f.t.Helper()
	body := map[string]any{"project": map[string]any{
		"id": canvasID, "title": canvasID, "revision": 0, "nodes": nodes, "connections": []any{},
	}}
	rec := f.request(http.MethodPut, "/api/canvas-projects/"+canvasID, token, workspace, body)
	if rec.Code != http.StatusOK {
		f.t.Fatalf("create canvas %s: %d %s", canvasID, rec.Code, rec.Body)
	}
}

func canvasBindProject(f *canvasTaskFixture, token, workspace, canvasID string) map[string]any {
	f.t.Helper()
	rec := f.request(http.MethodGet, "/api/canvas-projects/"+canvasID, token, workspace, nil)
	if rec.Code != http.StatusOK {
		f.t.Fatalf("get canvas %s: %d %s", canvasID, rec.Code, rec.Body)
	}
	data, _ := canvasBindEnvelopeData(f.t, rec).(map[string]any)
	project, _ := data["project"].(map[string]any)
	if project == nil {
		f.t.Fatalf("canvas %s payload missing project: %s", canvasID, rec.Body)
	}
	return project
}

func canvasBindFindNode(t *testing.T, document map[string]any, nodeID string) map[string]any {
	t.Helper()
	nodes, ok := document["nodes"].([]any)
	if !ok {
		t.Fatalf("document nodes invalid: %#v", document["nodes"])
	}
	for _, raw := range nodes {
		node, _ := raw.(map[string]any)
		if id, _ := node["id"].(string); id == nodeID {
			return node
		}
	}
	t.Fatalf("node %s missing from document: %#v", nodeID, document)
	return nil
}

func canvasBindNodeMetadata(t *testing.T, node map[string]any) map[string]any {
	t.Helper()
	metadata, _ := node["metadata"].(map[string]any)
	if metadata == nil {
		t.Fatalf("node metadata missing: %#v", node)
	}
	return metadata
}

func canvasBindTaskIDs(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("task list: %d %s", rec.Code, rec.Body)
	}
	data, ok := canvasBindEnvelopeData(t, rec).([]any)
	if !ok {
		t.Fatalf("task list data = %s", rec.Body)
	}
	ids := make([]string, 0, len(data))
	for _, raw := range data {
		item, _ := raw.(map[string]any)
		if id, _ := item["id"].(string); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func canvasBindAssertIDs(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("task ids = %v want %v", got, want)
	}
	counts := map[string]int{}
	for _, id := range want {
		counts[id]++
	}
	for _, id := range got {
		counts[id]--
		if counts[id] < 0 {
			t.Fatalf("task ids = %v want %v", got, want)
		}
	}
}

func canvasBindImageNode(nodeID, taskID string) map[string]any {
	return map[string]any{
		"id": nodeID, "type": "image", "title": "图片节点",
		"position": map[string]any{"x": 10, "y": 20}, "width": 320, "height": 240,
		"metadata": map[string]any{"taskId": taskID},
	}
}

func TestCanvasTaskBindImageMaterializesAssetAndBindsCanvas(t *testing.T) {
	f := newCanvasTaskFixture(t)
	pngBytes := canvasBindPNG(t, 16, 12)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/images/generations" {
			writeCanvasTaskJSON(w, map[string]any{"data": []any{map[string]any{"b64_json": base64.StdEncoding.EncodeToString(pngBytes)}}})
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(upstream.Close)
	f.verifyStage("image_generate", canvasTaskImageModel, upstream.URL+"/v1", canvasTaskImageKey)

	const canvasID, nodeID = "canvas-bind-image", "node-bind-image"
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": canvasID, "nodeId": nodeID, "type": "canvas_image",
		"prompt": "真实尺寸的图片", "model": "creative-managed::" + canvasTaskImageModel,
		"input": map[string]any{"mode": "image", "config": map[string]any{"size": "1:1"}},
	})
	view := f.waitTerminal(f.at, f.a.ID, taskID)
	if view["status"] != "succeeded" {
		t.Fatalf("image task status = %v error=%v", view["status"], view["error"])
	}
	outcome, _ := view["outcome"].(map[string]any)
	if outcome["phase"] != "ready" {
		t.Fatalf("image outcome = %#v", view["outcome"])
	}
	resID := canvasTaskResourceID(t, view, "image")
	assetID := "creative-res-" + resID
	outputs, _ := view["outputs"].([]any)
	if len(outputs) != 1 {
		t.Fatalf("outputs = %#v", view["outputs"])
	}
	firstOutput, _ := outputs[0].(map[string]any)
	if firstOutput["materializedAssetId"] != assetID {
		t.Fatalf("output materializedAssetId = %#v want %s", firstOutput["materializedAssetId"], assetID)
	}
	result := canvasTaskResult(t, view)
	images, _ := result["images"].([]any)
	if len(images) != 1 {
		t.Fatalf("images = %#v", result["images"])
	}
	imageEntry, _ := images[0].(map[string]any)
	if imageEntry["width"] != float64(16) || imageEntry["height"] != float64(12) {
		t.Fatalf("image dimensions = %#v want 16x12", imageEntry)
	}

	assetRec := f.request(http.MethodGet, "/api/assets/"+assetID, f.at, f.a.ID, nil)
	if assetRec.Code != http.StatusOK {
		t.Fatalf("get asset: %d %s", assetRec.Code, assetRec.Body)
	}
	assetData := decodeCanvasTaskData(t, assetRec)
	asset, _ := assetData["asset"].(map[string]any)
	fileURL := "/api/resources/" + resID + "/file"
	if asset["id"] != assetID || asset["kind"] != "image" || asset["title"] != "生成图片" ||
		asset["coverUrl"] != fileURL || asset["status"] != "confirmed" || asset["source"] != "生成任务" {
		t.Fatalf("asset record = %#v", asset)
	}
	tags, _ := asset["tags"].([]any)
	if len(tags) != 1 || tags[0] != "生成" {
		t.Fatalf("asset tags = %#v", asset["tags"])
	}
	for _, key := range []string{"createdAt", "updatedAt"} {
		raw, _ := asset[key].(string)
		if _, err := time.Parse(time.RFC3339, raw); err != nil {
			t.Fatalf("asset %s = %q: %v", key, raw, err)
		}
	}
	assetFields, _ := asset["data"].(map[string]any)
	if assetFields["dataUrl"] != fileURL || assetFields["storageKey"] != "resource:"+resID ||
		assetFields["width"] != float64(16) || assetFields["height"] != float64(12) ||
		assetFields["bytes"] != float64(len(pngBytes)) || assetFields["mimeType"] != "image/png" {
		t.Fatalf("asset data = %#v", assetFields)
	}

	otherAssetRec := f.request(http.MethodGet, "/api/assets/"+assetID, f.bt, f.b.ID, nil)
	if otherAssetRec.Code != http.StatusNotFound || canvasBindErrorReason(t, otherAssetRec) != "asset_not_found" {
		t.Fatalf("foreign asset access = %d %s", otherAssetRec.Code, otherAssetRec.Body)
	}
	missingAssetRec := f.request(http.MethodGet, "/api/assets/plain-resource-id", f.at, f.a.ID, nil)
	if missingAssetRec.Code != http.StatusNotFound || canvasBindErrorReason(t, missingAssetRec) != "asset_not_found" {
		t.Fatalf("unprefixed asset access = %d %s", missingAssetRec.Code, missingAssetRec.Body)
	}

	canvasBindCreateCanvas(f, f.at, f.a.ID, canvasID, []any{canvasBindImageNode(nodeID, taskID)})
	effectKey := fmt.Sprintf("attach-node:%s:%s:0", taskID, nodeID)
	bindRec := f.request(http.MethodPost, "/api/ops/canvas.task.bind", f.at, f.a.ID, map[string]any{
		"opId": effectKey,
		"params": map[string]any{
			"canvasId": canvasID, "taskId": taskID, "nodeId": nodeID, "outputIndex": 0,
		},
	})
	if bindRec.Code != http.StatusOK {
		t.Fatalf("bind: %d %s", bindRec.Code, bindRec.Body)
	}
	bindData := decodeCanvasTaskData(t, bindRec)
	if bindData["op"] != "canvas.task.bind" || bindData["opId"] != effectKey ||
		bindData["replayed"] != false || bindData["caller"] != "manual" {
		t.Fatalf("bind envelope = %#v", bindData)
	}
	receipt, _ := bindData["result"].(map[string]any)
	if receipt["applied"] != true || receipt["bindingStatus"] != "bound" || receipt["alreadyBound"] != false ||
		receipt["canvasId"] != canvasID || receipt["nodeId"] != nodeID || receipt["taskId"] != taskID ||
		receipt["outputIndex"] != float64(0) || receipt["effectKey"] != effectKey || receipt["mediaType"] != "image" ||
		receipt["assetId"] != assetID || receipt["resourceId"] != resID ||
		receipt["storageKey"] != "resource:"+resID || receipt["content"] != fileURL {
		t.Fatalf("bind receipt = %#v", receipt)
	}
	revision, _ := receipt["revision"].(float64)
	if revision < 2 || bindData["revision"] != receipt["revision"] {
		t.Fatalf("bind revision = %#v envelope=%#v", receipt["revision"], bindData["revision"])
	}
	receiptCanvas, _ := receipt["canvas"].(map[string]any)
	if receiptCanvas["id"] != canvasID {
		t.Fatalf("receipt canvas id = %#v", receiptCanvas["id"])
	}
	if _, ok := receiptCanvas["connections"].([]any); !ok {
		t.Fatalf("receipt canvas missing connections: %#v", receiptCanvas)
	}
	receiptNode, _ := receipt["node"].(map[string]any)
	receiptMeta := canvasBindNodeMetadata(t, receiptNode)
	if receiptMeta["status"] != "success" || receiptMeta["taskId"] != taskID ||
		receiptMeta["content"] != fileURL || receiptMeta["storageKey"] != "resource:"+resID ||
		receiptMeta["assetId"] != assetID || receiptMeta["naturalWidth"] != float64(16) ||
		receiptMeta["naturalHeight"] != float64(12) || receiptMeta["mimeType"] != "image/png" {
		t.Fatalf("receipt node metadata = %#v", receiptMeta)
	}
	canvasReceiptNode := canvasBindFindNode(t, receiptCanvas, nodeID)
	canvasReceiptMeta := canvasBindNodeMetadata(t, canvasReceiptNode)
	if canvasReceiptMeta["status"] != "success" || canvasReceiptMeta["assetId"] != assetID || canvasReceiptMeta["content"] != fileURL {
		t.Fatalf("receipt canvas node metadata = %#v", canvasReceiptMeta)
	}

	project := canvasBindProject(f, f.at, f.a.ID, canvasID)
	if projectRevision, _ := project["revision"].(float64); projectRevision < 2 {
		t.Fatalf("project revision = %#v", project["revision"])
	}
	projectNode := canvasBindFindNode(t, project, nodeID)
	projectMeta := canvasBindNodeMetadata(t, projectNode)
	if projectMeta["status"] != "success" || projectMeta["taskId"] != taskID ||
		projectMeta["content"] != fileURL || projectMeta["storageKey"] != "resource:"+resID ||
		projectMeta["assetId"] != assetID || projectMeta["naturalWidth"] != float64(16) ||
		projectMeta["naturalHeight"] != float64(12) {
		t.Fatalf("project node metadata = %#v", projectMeta)
	}
}

func TestCanvasTaskRecoverLegacySucceededRowNormalizesMaterializedAsset(t *testing.T) {
	f := newCanvasTaskFixture(t)
	const legacyID = "41100ff808bd4b4dc9728dfb27663009"
	raw := canvasBindPNG(t, 8, 6)
	legacyRes, _, err := f.tos.StoreStream(f.ctx, f.a.ID, "image", "legacy.png", "image/png", int64(len(raw)), 0, 0, 0, bytes.NewReader(raw), nil)
	if err != nil || legacyRes == nil || legacyRes.ID == "" {
		t.Fatalf("seed legacy resource: %v %#v", err, legacyRes)
	}
	assetID := "creative-res-" + legacyRes.ID
	outputsJSON, _ := json.Marshal([]canvasTaskOutput{{OutputIndex: 0, MediaType: "image", ResourceID: legacyRes.ID}})
	resultJSON, _ := json.Marshal(map[string]any{
		"mode": "image",
		"images": []any{map[string]any{
			"dataUrl": "", "url": "/api/resources/" + legacyRes.ID + "/file",
			"storageKey": "resource:" + legacyRes.ID, "mimeType": "image/png", "bytes": len(raw),
		}},
	})
	now := time.Now().UTC()
	row := canvasTaskRow{
		ID: legacyID, UserID: f.a.ID, ProjectID: "canvas-legacy", NodeID: "node-legacy",
		Type: "canvas_image", Status: "succeeded", Stage: "succeeded", Progress: 100,
		Prompt: "历史图片任务", Model: canvasTaskImageModel, InputJSON: "{}",
		OutputsJSON: string(outputsJSON), ResultJSON: string(resultJSON), ResultState: "READY",
		OutcomeJSON: string(canvasTaskOutcome("succeeded")), LogsJSON: "[]",
		CreatedAt: now, UpdatedAt: now, CompletedAt: &now,
	}
	if err := f.server.tasks.db.Create(&row).Error; err != nil {
		t.Fatalf("seed legacy task: %v", err)
	}

	recoverRec := f.request(http.MethodPost, "/api/tasks/"+legacyID+"/recover", f.at, f.a.ID, nil)
	if recoverRec.Code != http.StatusOK {
		t.Fatalf("recover: %d %s", recoverRec.Code, recoverRec.Body)
	}
	view := decodeCanvasTaskData(t, recoverRec)
	if view["status"] != "succeeded" || view["id"] != legacyID {
		t.Fatalf("recover view = %#v", view)
	}
	outcome, _ := view["outcome"].(map[string]any)
	if outcome["phase"] != "ready" {
		t.Fatalf("recover outcome = %#v", view["outcome"])
	}
	outputs, _ := view["outputs"].([]any)
	if len(outputs) != 1 {
		t.Fatalf("recover outputs = %#v", view["outputs"])
	}
	output, _ := outputs[0].(map[string]any)
	if output["materializedAssetId"] != assetID {
		t.Fatalf("recovered materializedAssetId = %#v want %s", output["materializedAssetId"], assetID)
	}
	getView := decodeCanvasTaskData(t, f.request(http.MethodGet, "/api/tasks/"+legacyID, f.at, f.a.ID, nil))
	getOutputs, _ := getView["outputs"].([]any)
	if len(getOutputs) != 1 || getOutputs[0].(map[string]any)["materializedAssetId"] != assetID {
		t.Fatalf("task view did not normalize output: %#v", getView["outputs"])
	}

	assetRec := f.request(http.MethodGet, "/api/assets/"+assetID, f.at, f.a.ID, nil)
	if assetRec.Code != http.StatusOK {
		t.Fatalf("legacy asset: %d %s", assetRec.Code, assetRec.Body)
	}
	assetData := decodeCanvasTaskData(t, assetRec)
	asset, _ := assetData["asset"].(map[string]any)
	assetFields, _ := asset["data"].(map[string]any)
	if asset["id"] != assetID || asset["kind"] != "image" ||
		assetFields["width"] != float64(1024) || assetFields["height"] != float64(1024) ||
		assetFields["bytes"] != float64(len(raw)) || assetFields["dataUrl"] != "/api/resources/"+legacyRes.ID+"/file" {
		t.Fatalf("legacy asset = %#v", asset)
	}

	canvasBindCreateCanvas(f, f.at, f.a.ID, "canvas-legacy", []any{canvasBindImageNode("node-legacy", legacyID)})
	bindRec := f.request(http.MethodPost, "/api/ops/canvas.task.bind", f.at, f.a.ID, map[string]any{
		"opId":   fmt.Sprintf("attach-node:%s:node-legacy:0", legacyID),
		"params": map[string]any{"canvasId": "canvas-legacy", "taskId": legacyID, "nodeId": "node-legacy", "outputIndex": 0},
	})
	if bindRec.Code != http.StatusOK {
		t.Fatalf("legacy bind: %d %s", bindRec.Code, bindRec.Body)
	}
	bindData := decodeCanvasTaskData(t, bindRec)
	receipt, _ := bindData["result"].(map[string]any)
	if receipt["bindingStatus"] != "bound" || receipt["assetId"] != assetID || receipt["mediaType"] != "image" {
		t.Fatalf("legacy receipt = %#v", receipt)
	}
	receiptNode, _ := receipt["node"].(map[string]any)
	meta := canvasBindNodeMetadata(t, receiptNode)
	if meta["status"] != "success" || meta["assetId"] != assetID ||
		meta["naturalWidth"] != float64(1024) || meta["naturalHeight"] != float64(1024) ||
		meta["content"] != "/api/resources/"+legacyRes.ID+"/file" {
		t.Fatalf("legacy node metadata = %#v", meta)
	}
}

func TestCanvasTaskBindTextContentOntoCanvasNode(t *testing.T) {
	f := newCanvasTaskFixture(t)
	f.verifyStage("general_text", canvasTaskTextModel, f.upstream.url+"/v1", canvasTaskTextKey)
	const canvasID, nodeID = "canvas-text-bind", "node-text-bind"
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": canvasID, "nodeId": nodeID, "type": "canvas_text",
		"prompt": "写一句台词", "model": "creative-managed::" + canvasTaskTextModel,
		"input": map[string]any{"mode": "text"},
	})
	view := f.waitTerminal(f.at, f.a.ID, taskID)
	if view["status"] != "succeeded" || view["textDraft"] != canvasTaskTextOutput {
		t.Fatalf("text task = %#v", view)
	}
	node := map[string]any{
		"id": nodeID, "type": "text", "title": "文本节点",
		"position": map[string]any{"x": 0, "y": 0}, "width": 300, "height": 200,
		"metadata": map[string]any{"taskId": taskID},
	}
	canvasBindCreateCanvas(f, f.at, f.a.ID, canvasID, []any{node})
	bindRec := f.request(http.MethodPost, "/api/ops/canvas.task.bind", f.at, f.a.ID, map[string]any{
		"opId":   fmt.Sprintf("attach-node:%s:%s:0", taskID, nodeID),
		"params": map[string]any{"canvasId": canvasID, "taskId": taskID, "nodeId": nodeID, "outputIndex": 0},
	})
	if bindRec.Code != http.StatusOK {
		t.Fatalf("text bind: %d %s", bindRec.Code, bindRec.Body)
	}
	bindData := decodeCanvasTaskData(t, bindRec)
	receipt, _ := bindData["result"].(map[string]any)
	if receipt["bindingStatus"] != "bound" || receipt["mediaType"] != "text" ||
		receipt["content"] != canvasTaskTextOutput || receipt["resourceId"] != "" ||
		receipt["assetId"] != "" || receipt["storageKey"] != "" {
		t.Fatalf("text receipt = %#v", receipt)
	}
	if revision, _ := receipt["revision"].(float64); revision < 2 {
		t.Fatalf("text bind revision = %#v", receipt["revision"])
	}
	receiptNode, _ := receipt["node"].(map[string]any)
	meta := canvasBindNodeMetadata(t, receiptNode)
	if meta["status"] != "success" || meta["content"] != canvasTaskTextOutput || meta["taskId"] != taskID {
		t.Fatalf("text node metadata = %#v", meta)
	}
	project := canvasBindProject(f, f.at, f.a.ID, canvasID)
	projectMeta := canvasBindNodeMetadata(t, canvasBindFindNode(t, project, nodeID))
	if projectMeta["content"] != canvasTaskTextOutput || projectMeta["status"] != "success" {
		t.Fatalf("project text node metadata = %#v", projectMeta)
	}

	invalidRec := f.request(http.MethodPost, "/api/ops/canvas.task.bind", f.at, f.a.ID, map[string]any{
		"opId":   fmt.Sprintf("attach-node:%s:%s:1", taskID, nodeID),
		"params": map[string]any{"canvasId": canvasID, "taskId": taskID, "nodeId": nodeID, "outputIndex": 1},
	})
	if invalidRec.Code != http.StatusBadRequest || canvasBindErrorReason(t, invalidRec) != "invalid_params" {
		t.Fatalf("text outputIndex 1 = %d %s", invalidRec.Code, invalidRec.Body)
	}
}

func TestCanvasTaskBindIsolationAndSecurity(t *testing.T) {
	f := newCanvasTaskFixture(t)
	f.verifyStage("image_generate", canvasTaskImageModel, f.upstream.url+"/v1", canvasTaskImageKey)
	f.verifyStage("general_text", canvasTaskTextModel, f.upstream.url+"/v1", canvasTaskTextKey)
	const canvasID, nodeID = "canvas-a-secure", "node-a-secure"
	taskA := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": canvasID, "nodeId": nodeID, "type": "canvas_image",
		"prompt": "A 的图片", "model": "creative-managed::" + canvasTaskImageModel,
		"input": map[string]any{"mode": "image"},
	})
	viewA := f.waitTerminal(f.at, f.a.ID, taskA)
	if viewA["status"] != "succeeded" {
		t.Fatalf("A image task = %#v", viewA)
	}
	resIDA := canvasTaskResourceID(t, viewA, "image")
	assetIDA := "creative-res-" + resIDA
	canvasBindCreateCanvas(f, f.at, f.a.ID, canvasID, []any{canvasBindImageNode(nodeID, taskA)})
	bindBodyA := map[string]any{
		"opId": fmt.Sprintf("attach-node:%s:%s:0", taskA, nodeID),
		"params": map[string]any{
			"canvasId": canvasID, "taskId": taskA, "nodeId": nodeID, "outputIndex": 0,
		},
	}
	bindRecA := f.request(http.MethodPost, "/api/ops/canvas.task.bind", f.at, f.a.ID, bindBodyA)
	if bindRecA.Code != http.StatusOK {
		t.Fatalf("owner bind: %d %s", bindRecA.Code, bindRecA.Body)
	}

	// Account B cannot read A's generated asset.
	foreignAsset := f.request(http.MethodGet, "/api/assets/"+assetIDA, f.bt, f.b.ID, nil)
	if foreignAsset.Code != http.StatusNotFound || canvasBindErrorReason(t, foreignAsset) != "asset_not_found" {
		t.Fatalf("foreign asset = %d %s", foreignAsset.Code, foreignAsset.Body)
	}
	// Both lookup routes omit another account's assets while the owner sees them.
	for _, path := range []string{"/api/assets/lookup", "/api/assets/batch"} {
		foreignLookup := f.request(http.MethodPost, path, f.bt, f.b.ID, map[string]any{"ids": []string{assetIDA}})
		if foreignLookup.Code != http.StatusOK {
			t.Fatalf("foreign lookup: %d %s", foreignLookup.Code, foreignLookup.Body)
		}
		foreignLookupData := decodeCanvasTaskData(t, foreignLookup)
		if assets, _ := foreignLookupData["assets"].([]any); len(assets) != 0 {
			t.Fatalf("foreign lookup leaked assets = %#v", foreignLookupData)
		}
		ownerLookup := f.request(http.MethodPost, path, f.at, f.a.ID, map[string]any{"ids": []string{assetIDA, "creative-res-missing"}})
		if ownerLookup.Code != http.StatusOK {
			t.Fatalf("owner lookup: %d %s", ownerLookup.Code, ownerLookup.Body)
		}
		ownerLookupData := decodeCanvasTaskData(t, ownerLookup)
		ownerAssets, _ := ownerLookupData["assets"].([]any)
		if len(ownerAssets) != 1 {
			t.Fatalf("owner lookup assets = %#v", ownerLookupData)
		}
		if first, _ := ownerAssets[0].(map[string]any); first["id"] != assetIDA {
			t.Fatalf("owner lookup asset = %#v", ownerAssets[0])
		}
		if rec := f.request(http.MethodPost, path, f.at, f.a.ID, map[string]any{"ids": make([]string, 101)}); rec.Code != http.StatusBadRequest {
			t.Fatalf("oversized lookup %s = %d", path, rec.Code)
		}
		if rec := f.request(http.MethodGet, path, f.at, f.a.ID, nil); rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET lookup %s = %d", path, rec.Code)
		}
	}
	// Account B cannot recover A's task.
	foreignRecover := f.request(http.MethodPost, "/api/tasks/"+taskA+"/recover", f.bt, f.b.ID, nil)
	if foreignRecover.Code != http.StatusNotFound || canvasBindErrorReason(t, foreignRecover) != "task_not_found" {
		t.Fatalf("foreign recover = %d %s", foreignRecover.Code, foreignRecover.Body)
	}
	// Account B cannot bind A's task onto A's canvas.
	foreignBind := f.request(http.MethodPost, "/api/ops/canvas.task.bind", f.bt, f.b.ID, bindBodyA)
	if foreignBind.Code != http.StatusNotFound || canvasBindErrorReason(t, foreignBind) != "task_not_found" {
		t.Fatalf("foreign bind = %d %s", foreignBind.Code, foreignBind.Body)
	}
	// Account B cannot bind its own task onto A's canvas.
	taskB := f.createTask(f.bt, f.b.ID, map[string]any{
		"projectId": canvasID, "nodeId": "node-b-own", "type": "canvas_text",
		"prompt": "B 的文本", "model": "creative-managed::" + canvasTaskTextModel,
		"input": map[string]any{"mode": "text"},
	})
	viewB := f.waitTerminal(f.bt, f.b.ID, taskB)
	if viewB["status"] != "succeeded" {
		t.Fatalf("B text task = %#v", viewB)
	}
	foreignCanvasBind := f.request(http.MethodPost, "/api/ops/canvas.task.bind", f.bt, f.b.ID, map[string]any{
		"opId":   fmt.Sprintf("attach-node:%s:node-b-own:0", taskB),
		"params": map[string]any{"canvasId": canvasID, "taskId": taskB, "nodeId": "node-b-own", "outputIndex": 0},
	})
	if foreignCanvasBind.Code != http.StatusNotFound || canvasBindErrorReason(t, foreignCanvasBind) != "not_found" {
		t.Fatalf("foreign canvas bind = %d %s", foreignCanvasBind.Code, foreignCanvasBind.Body)
	}
	projectA := canvasBindProject(f, f.at, f.a.ID, canvasID)
	if nodes, _ := projectA["nodes"].([]any); len(nodes) != 1 {
		t.Fatalf("foreign bind changed canvas nodes = %#v", projectA["nodes"])
	}

	// POST writes require the configured Origin header.
	for _, tc := range []struct {
		path string
		body any
	}{
		{"/api/ops/canvas.task.bind", bindBodyA},
		{"/api/assets/lookup", map[string]any{"ids": []string{assetIDA}}},
		{"/api/assets/batch", map[string]any{"ids": []string{assetIDA}}},
		{"/api/tasks/" + taskA + "/recover", nil},
	} {
		rec := canvasBindRequestWithoutOrigin(f, http.MethodPost, tc.path, f.at, f.a.ID, tc.body)
		if rec.Code != http.StatusForbidden || canvasBindErrorReason(t, rec) != "origin_forbidden" {
			t.Fatalf("missing origin %s = %d %s", tc.path, rec.Code, rec.Body)
		}
	}
	if rec := f.request(http.MethodGet, "/api/ops/canvas.task.bind", f.at, f.a.ID, nil); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET bind = %d %s", rec.Code, rec.Body)
	}
}

func TestCanvasTaskMaskEditSendsImageAndMaskMultipartParts(t *testing.T) {
	f := newCanvasTaskFixture(t)
	endpoint := f.upstream.url + "/v1"
	f.verifyStage("image_edit", canvasTaskImageModel, endpoint, canvasTaskImageKey)
	refPNG := canvasBindPNG(t, 4, 4)
	editedPNG := canvasBindPNG(t, 4, 4)
	f.upstream.setEditOutput(editedPNG)
	refID := f.seedImageResource(f.a.ID, "reference.png", refPNG)
	maskBytes := canvasBindPNG(t, 4, 4)
	maskID := f.seedImageResource(f.a.ID, "mask.png", maskBytes)
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-mask-edit", "nodeId": "node-mask-edit", "type": "canvas_image",
		"prompt": "只重绘衣服区域", "model": "creative-managed::" + canvasTaskImageModel,
		"input": map[string]any{
			"mode":            "image",
			"referenceImages": []any{map[string]any{"storageKey": "resource:" + refID}},
			"mask":            map[string]any{"storageKey": "resource:" + maskID},
			"config":          map[string]any{"size": "1:1"},
		},
	})
	view := f.waitTerminal(f.at, f.a.ID, taskID)
	if view["status"] != "succeeded" {
		t.Fatalf("mask edit task status = %v error=%v", view["status"], view["error"])
	}
	compositedRec := f.request(http.MethodGet, "/api/resources/"+canvasTaskResourceID(t, view, "image")+"/file", f.at, f.a.ID, nil)
	if compositedRec.Code != http.StatusOK {
		t.Fatalf("mask edit composited resource = %d", compositedRec.Code)
	}
	if _, err := png.Decode(bytes.NewReader(compositedRec.Body.Bytes())); err != nil {
		t.Fatalf("mask edit composited output is not a valid png: %v", err)
	}
	calls := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/images/edits")
	if len(calls) != 1 {
		t.Fatalf("mask edit calls = %#v", calls)
	}
	mediaType, params, err := mime.ParseMediaType(calls[0].ContentType)
	if err != nil || mediaType != "multipart/form-data" {
		t.Fatalf("mask edit content type = %q err=%v", calls[0].ContentType, err)
	}
	form, err := multipart.NewReader(bytes.NewReader(calls[0].Body), params["boundary"]).ReadForm(24 << 20)
	if err != nil {
		t.Fatalf("decode mask edit multipart: %v", err)
	}
	defer form.RemoveAll()
	readPart := func(field, wantName string) []byte {
		t.Helper()
		files := form.File[field]
		if len(files) != 1 || files[0].Filename != wantName {
			t.Fatalf("%s files = %#v, want %q", field, files, wantName)
		}
		file, openErr := files[0].Open()
		if openErr != nil {
			t.Fatalf("open %s part: %v", field, openErr)
		}
		data, _ := io.ReadAll(file)
		_ = file.Close()
		return data
	}
	if refBytes := readPart("image", "ref-1.png"); !bytes.Equal(refBytes, refPNG) {
		t.Fatalf("edit image bytes = %q", refBytes)
	}
	if gotMask := readPart("mask", "mask.png"); !bytes.Equal(gotMask, maskBytes) {
		t.Fatalf("edit mask bytes = %q", gotMask)
	}
}

func TestCanvasTaskMaskEditRejectsForeignMaskResource(t *testing.T) {
	f := newCanvasTaskFixture(t)
	endpoint := f.upstream.url + "/v1"
	f.verifyStage("image_edit", canvasTaskImageModel, endpoint, canvasTaskImageKey)
	refID := f.seedImageResource(f.a.ID, "reference.png", canvasTaskRefPNG)
	foreignMaskID := f.seedImageResource(f.b.ID, "foreign-mask.png", canvasBindPNG(t, 4, 4))
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-mask-foreign", "nodeId": "node-mask-foreign", "type": "canvas_image",
		"prompt": "使用他人遮罩", "model": "creative-managed::" + canvasTaskImageModel,
		"input": map[string]any{
			"mode":            "image",
			"referenceImages": []any{map[string]any{"storageKey": "resource:" + refID}},
			"mask":            map[string]any{"storageKey": "resource:" + foreignMaskID},
		},
	})
	view := f.waitTerminal(f.at, f.a.ID, taskID)
	if view["status"] != "failed" {
		t.Fatalf("foreign mask task status = %v error=%v", view["status"], view["error"])
	}
	if message, _ := view["error"].(string); message == "" {
		t.Fatalf("foreign mask task error = %#v", view["error"])
	}
	if calls := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/images/edits"); len(calls) != 0 {
		t.Fatalf("foreign mask reached upstream: %#v", calls)
	}
}

func TestCanvasTaskAssetPutReceiptValidatesOriginAndOwnership(t *testing.T) {
	f := newCanvasTaskFixture(t)
	resID := f.seedImageResource(f.a.ID, "asset.png", canvasBindPNG(t, 8, 8))
	assetID := "creative-res-" + resID
	body := map[string]any{"asset": map[string]any{
		"id": assetID, "kind": "image", "title": "局部重绘", "category": "other",
		"data": map[string]any{"storageKey": "resource:" + resID, "url": "/api/resources/" + resID + "/file"},
	}}
	rec := f.request(http.MethodPut, "/api/assets/"+assetID, f.at, f.a.ID, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("put asset: %d %s", rec.Code, rec.Body)
	}
	asset, _ := decodeCanvasTaskData(t, rec)["asset"].(map[string]any)
	if asset["id"] != assetID || asset["title"] != "局部重绘" || asset["category"] != "other" || asset["status"] != "confirmed" {
		t.Fatalf("asset receipt = %#v", asset)
	}
	for _, key := range []string{"createdAt", "updatedAt"} {
		raw, _ := asset[key].(string)
		if _, err := time.Parse(time.RFC3339, raw); err != nil {
			t.Fatalf("asset receipt %s = %q: %v", key, raw, err)
		}
	}

	noOrigin := canvasBindRequestWithoutOrigin(f, http.MethodPut, "/api/assets/"+assetID, f.at, f.a.ID, body)
	if noOrigin.Code != http.StatusForbidden || canvasBindErrorReason(t, noOrigin) != "origin_forbidden" {
		t.Fatalf("put asset without origin = %d %s", noOrigin.Code, noOrigin.Body)
	}

	foreignResID := f.seedImageResource(f.b.ID, "foreign.png", canvasBindPNG(t, 8, 8))
	foreignAssetID := "creative-res-" + foreignResID
	foreignBody := map[string]any{"asset": map[string]any{
		"id": foreignAssetID, "kind": "image", "title": "他人素材",
		"data": map[string]any{"storageKey": "resource:" + foreignResID},
	}}
	foreignRec := f.request(http.MethodPut, "/api/assets/"+foreignAssetID, f.at, f.a.ID, foreignBody)
	if foreignRec.Code != http.StatusNotFound || canvasBindErrorReason(t, foreignRec) != "asset_not_found" {
		t.Fatalf("put foreign asset = %d %s", foreignRec.Code, foreignRec.Body)
	}
}

func canvasBindSeedTask(t *testing.T, f *canvasTaskFixture, id, userID, status string, created time.Time) {
	t.Helper()
	row := canvasTaskRow{
		ID: id, UserID: userID, Type: "canvas_text", Status: status, Stage: status,
		InputJSON: "{}", OutputsJSON: "[]", LogsJSON: "[]", OutcomeJSON: string(canvasTaskOutcome(status)),
		CreatedAt: created, UpdatedAt: created,
	}
	if err := f.server.tasks.db.Create(&row).Error; err != nil {
		t.Fatalf("seed task %s: %v", id, err)
	}
}

func TestCanvasTaskListFiltersByIDsAndActiveOnly(t *testing.T) {
	f := newCanvasTaskFixture(t)
	base := time.Now().UTC().Add(-10 * time.Minute)
	canvasBindSeedTask(t, f, "task-a-1", f.a.ID, "succeeded", base.Add(1*time.Minute))
	canvasBindSeedTask(t, f, "task-a-2", f.a.ID, "queued", base.Add(2*time.Minute))
	canvasBindSeedTask(t, f, "task-a-3", f.a.ID, "running", base.Add(3*time.Minute))
	canvasBindSeedTask(t, f, "task-a-4", f.a.ID, "failed", base.Add(4*time.Minute))
	canvasBindSeedTask(t, f, "task-b-1", f.b.ID, "succeeded", base.Add(1*time.Minute))
	canvasBindSeedTask(t, f, "task-b-2", f.b.ID, "queued", base.Add(2*time.Minute))

	list := func(token, workspace, rawQuery string) []string {
		rec := f.request(http.MethodGet, "/api/tasks?"+rawQuery, token, workspace, nil)
		return canvasBindTaskIDs(t, rec)
	}
	canvasBindAssertIDs(t, list(f.at, f.a.ID, "ids=task-a-1,task-a-2"), []string{"task-a-1", "task-a-2"})
	canvasBindAssertIDs(t, list(f.at, f.a.ID, "ids="+url.QueryEscape(" task-a-1 , task-a-1 , ../bad ")), []string{"task-a-1"})
	canvasBindAssertIDs(t, list(f.at, f.a.ID, "ids=task-b-1"), nil)
	canvasBindAssertIDs(t, list(f.at, f.a.ID, "ids=task-a-1,task-b-1"), []string{"task-a-1"})
	canvasBindAssertIDs(t, list(f.at, f.a.ID, "ids="), nil)
	canvasBindAssertIDs(t, list(f.at, f.a.ID, "ids=,,"), nil)
	canvasBindAssertIDs(t, list(f.bt, f.b.ID, "ids=task-b-1"), []string{"task-b-1"})

	canvasBindAssertIDs(t, list(f.at, f.a.ID, "activeOnly=true"), []string{"task-a-2", "task-a-3"})
	canvasBindAssertIDs(t, list(f.bt, f.b.ID, "activeOnly=true"), []string{"task-b-2"})
	canvasBindAssertIDs(t, list(f.at, f.a.ID, "activeOnly=true&ids=task-a-1,task-a-2"), []string{"task-a-2"})
	canvasBindAssertIDs(t, list(f.at, f.a.ID, "pageSize=100"), []string{"task-a-1", "task-a-2", "task-a-3", "task-a-4"})
	canvasBindAssertIDs(t, list(f.bt, f.b.ID, "pageSize=100"), []string{"task-b-1", "task-b-2"})
}
