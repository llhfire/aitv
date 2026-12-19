package creativepreview

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/protocol"
)

func verifyCanvasSub2APIStage(t *testing.T, f *canvasTaskFixture, stage, model, key string) {
	t.Helper()
	proto := protocol.Sub2APIVideoProtocol
	input := creativestudio.StageInput{Stage: stage, Model: model, Endpoint: f.upstream.url + "/v1", Key: key, VideoProtocol: &proto}
	if err := f.store.SaveStageModel(f.ctx, f.a.ID, f.modelDir, input); err != nil {
		t.Fatalf("save sub2api stage %s: %v", stage, err)
	}
	if err := f.store.VerifyStageModel(f.ctx, f.a.ID, f.modelDir, stage, previewStageVerifier{}); err != nil {
		t.Fatalf("verify sub2api stage %s: %v", stage, err)
	}
}

func seedCanvasTaskMedia(t *testing.T, f *canvasTaskFixture, kind, fileName string, data []byte) string {
	t.Helper()
	res, _, err := f.tos.StoreStream(f.ctx, f.a.ID, kind, fileName, kind+"/"+strings.TrimPrefix(fileName, "."), int64(len(data)), 0, 0, 0, bytes.NewReader(data), nil)
	if err != nil || res == nil || res.ID == "" {
		t.Fatalf("seed %s resource: %v %#v", kind, err, res)
	}
	return res.ID
}

func TestCanvasTaskSub2APIPureImageDurationAndRole(t *testing.T) {
	f := newCanvasTaskFixture(t)
	verifyCanvasSub2APIStage(t, f, "video_generate", canvasTaskVideoModel, canvasTaskVideoKey)
	imageID := f.seedImageResource(f.a.ID, "sub2api-ref.png", canvasTaskRefPNG)
	makeTask := func(seconds any) string {
		return f.createTask(f.at, f.a.ID, map[string]any{
			"projectId": "canvas-sub2api", "nodeId": "node-sub2api-image", "type": "canvas_video",
			"prompt": "海边日落", "model": "creative-managed::" + canvasTaskVideoModel,
			"input": map[string]any{
				"mode": "video", "operation": "reference_to_video",
				"referenceImages": []any{map[string]any{"storageKey": "resource:" + imageID}},
				"config":          map[string]any{"size": "16:9", "videoSeconds": seconds, "vquality": float64(720)},
			},
		})
	}

	badID := makeTask(float64(4))
	badView := f.waitTerminal(f.at, f.a.ID, badID)
	if badView["status"] != "failed" {
		t.Fatalf("4s pure image task status = %v", badView["status"])
	}
	if submissions := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/contents/generations/tasks"); len(submissions) != 0 {
		t.Fatalf("4s pure image must not POST, got %d", len(submissions))
	}

	okID := makeTask(float64(5))
	okView := f.waitTerminal(f.at, f.a.ID, okID)
	if okView["status"] != "succeeded" {
		t.Fatalf("5s pure image task status = %v error=%v", okView["status"], okView["error"])
	}
	submissions := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/contents/generations/tasks")
	if len(submissions) != 1 {
		t.Fatalf("video submissions = %d", len(submissions))
	}
	var payload map[string]any
	if err := json.Unmarshal(submissions[0].Body, &payload); err != nil {
		t.Fatalf("decode submit: %v", err)
	}
	if payload["duration"] != float64(5) || payload["ratio"] != "16:9" || payload["resolution"] != "720p" || payload["watermark"] != false {
		t.Fatalf("sub2api pure image payload = %s", submissions[0].Body)
	}
	if _, ok := payload["omni_reference_task_type"]; ok {
		t.Fatalf("pure image reference must not send omni: %s", submissions[0].Body)
	}
	if _, ok := payload["generate_audio"]; ok {
		t.Fatalf("nil generateAudio must be omitted: %s", submissions[0].Body)
	}
	content, _ := payload["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("content = %#v", content)
	}
	part, _ := content[1].(map[string]any)
	if part["type"] != "image_url" || part["role"] != "reference_image" {
		t.Fatalf("pure image role = %#v", part)
	}
}

func TestCanvasTaskSub2APIEditUsesEditStageAndFixedParams(t *testing.T) {
	f := newCanvasTaskFixture(t)
	const editModel = "sub2api-edit-model"
	const editKey = "fixture-key-video-edit-1234"
	verifyCanvasSub2APIStage(t, f, "video_generate", canvasTaskVideoModel, canvasTaskVideoKey)
	verifyCanvasSub2APIStage(t, f, "video_edit", editModel, editKey)
	imageID := f.seedImageResource(f.a.ID, "edit-ref.png", canvasTaskRefPNG)
	videoID := seedCanvasTaskMedia(t, f, "video", "edit-source.mp4", []byte("source-video-bytes"))
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-sub2api-edit", "nodeId": "node-sub2api-edit", "type": "canvas_video",
		"prompt": "替换人物衣服颜色", "model": "creative-managed::" + editModel,
		"input": map[string]any{
			"mode": "video", "operation": "replace_element",
			"referenceImages": []any{map[string]any{"storageKey": "resource:" + imageID}},
			"referenceVideos": []any{map[string]any{"storageKey": "resource:" + videoID}},
			"config":          map[string]any{"size": "9:16", "videoSeconds": float64(9), "vquality": float64(1080)},
		},
	})
	view := f.waitTerminal(f.at, f.a.ID, taskID)
	if view["status"] != "succeeded" {
		t.Fatalf("edit task status = %v error=%v", view["status"], view["error"])
	}
	submissions := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/contents/generations/tasks")
	if len(submissions) != 1 {
		t.Fatalf("video submissions = %d", len(submissions))
	}
	if submissions[0].Authorization != "Bearer "+editKey {
		t.Fatalf("edit submission auth = %q", submissions[0].Authorization)
	}
	var payload map[string]any
	if err := json.Unmarshal(submissions[0].Body, &payload); err != nil {
		t.Fatalf("decode edit submit: %v", err)
	}
	if payload["model"] != editModel || payload["omni_reference_task_type"] != "edit" ||
		payload["duration"] != float64(-1) || payload["ratio"] != "adaptive" ||
		payload["resolution"] != "720p" || payload["watermark"] != false {
		t.Fatalf("edit payload = %s", submissions[0].Body)
	}
	content, _ := payload["content"].([]any)
	if len(content) != 3 {
		t.Fatalf("edit content = %#v", content)
	}
	imagePart, _ := content[1].(map[string]any)
	videoPart, _ := content[2].(map[string]any)
	if imagePart["role"] != "reference_image" || videoPart["type"] != "video_url" || videoPart["role"] != "reference_video" {
		t.Fatalf("edit roles image=%#v video=%#v", imagePart, videoPart)
	}
}

func TestCanvasTaskSub2APIAudioRoleAndOptionsValidation(t *testing.T) {
	f := newCanvasTaskFixture(t)
	verifyCanvasSub2APIStage(t, f, "video_generate", canvasTaskVideoModel, canvasTaskVideoKey)
	audioID := seedCanvasTaskMedia(t, f, "audio", "voice.wav", canvasTaskAudioBytes)
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-sub2api-audio", "nodeId": "node-sub2api-audio", "type": "canvas_video",
		"prompt": "配乐动作", "model": "creative-managed::" + canvasTaskVideoModel,
		"input": map[string]any{
			"mode": "video", "operation": "reference_to_video",
			"referenceAudios": []any{map[string]any{"storageKey": "resource:" + audioID}},
			"config":          map[string]any{"size": "21:9", "videoSeconds": "5", "vquality": "1k"},
		},
	})
	view := f.waitTerminal(f.at, f.a.ID, taskID)
	if view["status"] != "succeeded" {
		t.Fatalf("audio task status = %v error=%v", view["status"], view["error"])
	}
	submissions := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/contents/generations/tasks")
	if len(submissions) != 1 {
		t.Fatalf("video submissions = %d", len(submissions))
	}
	var payload map[string]any
	if err := json.Unmarshal(submissions[0].Body, &payload); err != nil {
		t.Fatalf("decode audio submit: %v", err)
	}
	if payload["omni_reference_task_type"] != "reference" || payload["resolution"] != "1k" || payload["ratio"] != "21:9" {
		t.Fatalf("audio reference payload = %s", submissions[0].Body)
	}
	content, _ := payload["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("audio content = %#v", content)
	}
	audioPart, _ := content[1].(map[string]any)
	if audioPart["type"] != "audio_url" || audioPart["role"] != "reference_audio" {
		t.Fatalf("audio part = %#v", audioPart)
	}

	for _, tc := range []struct {
		name   string
		config map[string]any
	}{
		{name: "480p rejected", config: map[string]any{"size": "16:9", "videoSeconds": float64(5), "vquality": float64(480)}},
		{name: "generate audio false rejected", config: map[string]any{"size": "16:9", "videoSeconds": float64(5), "videoGenerateAudio": false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			taskID := f.createTask(f.at, f.a.ID, map[string]any{
				"projectId": "canvas-sub2api-invalid", "nodeId": "node-sub2api-invalid", "type": "canvas_video",
				"prompt": "测试", "model": "creative-managed::" + canvasTaskVideoModel,
				"input": map[string]any{"mode": "video", "operation": "reference_to_video", "config": tc.config},
			})
			view := f.waitTerminal(f.at, f.a.ID, taskID)
			if view["status"] != "failed" {
				t.Fatalf("status = %v", view["status"])
			}
		})
	}
}

func TestCanvasTaskSub2APIIgnoresUserVideoStageOverride(t *testing.T) {
	f := newCanvasTaskFixture(t)
	const editModel = "sub2api-edit-model"
	const editKey = "{{SECRET_edit_stage_key_123456}}"
	verifyCanvasSub2APIStage(t, f, "video_generate", canvasTaskVideoModel, canvasTaskVideoKey)
	verifyCanvasSub2APIStage(t, f, "video_edit", editModel, editKey)
	imageID := f.seedImageResource(f.a.ID, "stage-ref.png", canvasTaskRefPNG)
	videoID := seedCanvasTaskMedia(t, f, "video", "stage-source.mp4", []byte("stage-source-video"))

	genID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-sub2api-stage", "nodeId": "node-sub2api-stage-gen", "type": "canvas_video",
		"prompt": "普通参考生成", "model": "creative-managed::" + canvasTaskVideoModel,
		"input": map[string]any{
			"mode": "video", "operation": "reference_to_video", "_videoStage": "video_edit",
			"referenceImages": []any{map[string]any{"storageKey": "resource:" + imageID}},
			"config":          map[string]any{"size": "16:9", "videoSeconds": float64(5), "vquality": float64(720)},
		},
	})
	genView := f.waitTerminal(f.at, f.a.ID, genID)
	if genView["status"] != "succeeded" {
		t.Fatalf("generate task status = %v error=%v", genView["status"], genView["error"])
	}
	var genRow canvasTaskRow
	if err := f.server.tasks.db.Where("id = ?", genID).Take(&genRow).Error; err != nil {
		t.Fatalf("load generate row: %v", err)
	}
	if genRow.UpstreamStage != "" {
		t.Fatalf("generate upstream_stage = %q, want empty", genRow.UpstreamStage)
	}
	submissions := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/contents/generations/tasks")
	if len(submissions) != 1 || submissions[0].Authorization != "Bearer "+canvasTaskVideoKey {
		t.Fatalf("generate submission used wrong stage: %#v", submissions)
	}

	editID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-sub2api-stage", "nodeId": "node-sub2api-stage-edit", "type": "canvas_video",
		"prompt": "替换人物衣服颜色", "model": "creative-managed::" + editModel,
		"input": map[string]any{
			"mode": "video", "operation": "replace_element", "_videoStage": "video_generate",
			"customMeta":      map[string]any{"keep": "yes"},
			"referenceImages": []any{map[string]any{"storageKey": "resource:" + imageID}},
			"referenceVideos": []any{map[string]any{"storageKey": "resource:" + videoID}},
			"config":          map[string]any{"size": "9:16", "videoSeconds": float64(9), "vquality": float64(1080)},
		},
	})
	editView := f.waitTerminal(f.at, f.a.ID, editID)
	if editView["status"] != "succeeded" {
		t.Fatalf("edit task status = %v error=%v", editView["status"], editView["error"])
	}
	var editRow canvasTaskRow
	if err := f.server.tasks.db.Where("id = ?", editID).Take(&editRow).Error; err != nil {
		t.Fatalf("load edit row: %v", err)
	}
	if editRow.UpstreamStage != "video_edit" || editRow.ExternalTaskID == "" {
		t.Fatalf("edit row upstream_stage=%q external_task_id=%q", editRow.UpstreamStage, editRow.ExternalTaskID)
	}
	if !strings.Contains(editRow.InputJSON, `"customMeta"`) {
		t.Fatalf("edit input metadata was overwritten: %s", editRow.InputJSON)
	}
	submissions = canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/contents/generations/tasks")
	if len(submissions) != 2 || submissions[1].Authorization != "Bearer "+editKey {
		t.Fatalf("edit submission used wrong stage: %#v", submissions)
	}
	var editPayload map[string]any
	if err := json.Unmarshal(submissions[1].Body, &editPayload); err != nil {
		t.Fatalf("decode edit submit: %v", err)
	}
	if editPayload["model"] != editModel || editPayload["omni_reference_task_type"] != "edit" {
		t.Fatalf("edit payload = %s", submissions[1].Body)
	}

	if err := f.server.tasks.db.Model(&canvasTaskRow{}).Where("id = ?", editID).
		Updates(map[string]any{"status": "failed", "stage": "recovery_stopped", "error": "服务已重启", "completed_at": time.Now().UTC()}).Error; err != nil {
		t.Fatalf("mark edit task failed: %v", err)
	}
	beforeRecover := len(f.upstream.callsSnapshot())
	recoverRec := f.request(http.MethodPost, "/api/tasks/"+editID+"/recover", f.at, f.a.ID, nil)
	if recoverRec.Code != http.StatusOK {
		t.Fatalf("recover edit task: %d %s", recoverRec.Code, recoverRec.Body)
	}
	recoveredView := f.waitTerminal(f.at, f.a.ID, editID)
	if recoveredView["status"] != "succeeded" {
		t.Fatalf("recovered edit task status = %v error=%v", recoveredView["status"], recoveredView["error"])
	}
	calls := f.upstream.callsSnapshot()
	if got := len(canvasTaskCallsByPath(calls, http.MethodPost, "/v1/contents/generations/tasks")); got != 2 {
		t.Fatalf("edit recovery resubmitted task, POST count = %d", got)
	}
	polled := false
	for _, call := range calls[beforeRecover:] {
		if call.Method == http.MethodGet && call.Path == "/v1/contents/generations/tasks/"+editRow.ExternalTaskID {
			polled = true
			if call.Authorization != "Bearer "+editKey {
				t.Fatalf("edit recovery poll auth = %q", call.Authorization)
			}
		}
	}
	if !polled {
		t.Fatalf("edit recovery did not poll existing upstream task")
	}
}

func TestCanvasTaskSub2APILegacyResumeUsesGenerateStage(t *testing.T) {
	f := newCanvasTaskFixture(t)
	const editModel = "sub2api-edit-model"
	const editKey = "{{SECRET_edit_stage_key_654321}}"
	verifyCanvasSub2APIStage(t, f, "video_generate", canvasTaskVideoModel, canvasTaskVideoKey)
	verifyCanvasSub2APIStage(t, f, "video_edit", editModel, editKey)
	imageID := f.seedImageResource(f.a.ID, "legacy-ref.png", canvasTaskRefPNG)
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-sub2api-legacy", "nodeId": "node-sub2api-legacy", "type": "canvas_video",
		"prompt": "旧任务续查", "model": "creative-managed::" + canvasTaskVideoModel,
		"input": map[string]any{
			"mode": "video", "operation": "reference_to_video", "_videoStage": "video_edit",
			"referenceImages": []any{map[string]any{"storageKey": "resource:" + imageID}},
			"config":          map[string]any{"size": "16:9", "videoSeconds": float64(5), "vquality": float64(720)},
		},
	})
	view := f.waitTerminal(f.at, f.a.ID, taskID)
	if view["status"] != "succeeded" {
		t.Fatalf("legacy task status = %v error=%v", view["status"], view["error"])
	}
	var row canvasTaskRow
	if err := f.server.tasks.db.Where("id = ?", taskID).Take(&row).Error; err != nil {
		t.Fatalf("load legacy row: %v", err)
	}
	if row.UpstreamStage != "" || row.ExternalTaskID == "" {
		t.Fatalf("legacy row upstream_stage=%q external_task_id=%q", row.UpstreamStage, row.ExternalTaskID)
	}
	if err := f.server.tasks.db.Model(&canvasTaskRow{}).Where("id = ?", taskID).
		Updates(map[string]any{"status": "failed", "stage": "recovery_stopped", "error": "服务已重启", "completed_at": time.Now().UTC()}).Error; err != nil {
		t.Fatalf("mark legacy task failed: %v", err)
	}
	beforeRecover := len(f.upstream.callsSnapshot())
	recoverRec := f.request(http.MethodPost, "/api/tasks/"+taskID+"/recover", f.at, f.a.ID, nil)
	if recoverRec.Code != http.StatusOK {
		t.Fatalf("recover legacy task: %d %s", recoverRec.Code, recoverRec.Body)
	}
	recoveredView := f.waitTerminal(f.at, f.a.ID, taskID)
	if recoveredView["status"] != "succeeded" {
		t.Fatalf("recovered legacy status = %v error=%v", recoveredView["status"], recoveredView["error"])
	}
	calls := f.upstream.callsSnapshot()
	if got := len(canvasTaskCallsByPath(calls, http.MethodPost, "/v1/contents/generations/tasks")); got != 1 {
		t.Fatalf("legacy recovery resubmitted task, POST count = %d", got)
	}
	polled := false
	for _, call := range calls[beforeRecover:] {
		if call.Method == http.MethodGet && call.Path == "/v1/contents/generations/tasks/"+row.ExternalTaskID {
			polled = true
			if call.Authorization != "Bearer "+canvasTaskVideoKey {
				t.Fatalf("legacy recovery poll auth = %q", call.Authorization)
			}
		}
	}
	if !polled {
		t.Fatalf("legacy recovery did not poll existing upstream task")
	}
}

func TestCanvasTaskSub2APIValidationAndDefaultRatio(t *testing.T) {
	f := newCanvasTaskFixture(t)
	verifyCanvasSub2APIStage(t, f, "video_generate", canvasTaskVideoModel, canvasTaskVideoKey)
	imageID := f.seedImageResource(f.a.ID, "validation-ref.png", canvasTaskRefPNG)
	if got := canvasSub2APIRatio(nil); got != "" {
		t.Fatalf("nil ratio = %q, want empty", got)
	}
	if got := canvasSub2APIRatio(""); got != "" {
		t.Fatalf("empty ratio = %q, want empty", got)
	}

	for _, tc := range []struct {
		name   string
		prompt string
		body   map[string]any
	}{
		{
			name:   "operation extend rejected",
			prompt: "扩展视频",
			body: map[string]any{
				"projectId": "canvas-sub2api-reject", "nodeId": "node-sub2api-extend", "type": "canvas_video",
				"model": "creative-managed::" + canvasTaskVideoModel,
				"input": map[string]any{
					"mode": "video", "operation": "extend", "_videoStage": "video_generate",
					"referenceVideos": []any{map[string]any{"storageKey": "resource:" + seedCanvasTaskMedia(t, f, "video", "extend.mp4", []byte("extend-video"))}},
					"config":          map[string]any{"size": "16:9", "videoSeconds": float64(5), "vquality": float64(720)},
				},
			},
		},
		{
			name:   "empty prompt rejected before post",
			prompt: "",
			body: map[string]any{
				"projectId": "canvas-sub2api-reject", "nodeId": "node-sub2api-prompt", "type": "canvas_video",
				"model": "creative-managed::" + canvasTaskVideoModel,
				"input": map[string]any{
					"mode": "video", "operation": "reference_to_video",
					"referenceImages": []any{map[string]any{"storageKey": "resource:" + imageID}},
					"config":          map[string]any{"size": "16:9", "videoSeconds": float64(5), "vquality": float64(720)},
				},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := tc.body
			body["prompt"] = tc.prompt
			taskID := f.createTask(f.at, f.a.ID, body)
			view := f.waitTerminal(f.at, f.a.ID, taskID)
			if view["status"] != "failed" {
				t.Fatalf("status = %v", view["status"])
			}
		})
	}
	if submissions := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/contents/generations/tasks"); len(submissions) != 0 {
		t.Fatalf("rejected requests must not POST, got %d", len(submissions))
	}

	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "canvas-sub2api-default-ratio", "nodeId": "node-sub2api-default-ratio", "type": "canvas_video",
		"prompt": "默认比例", "model": "creative-managed::" + canvasTaskVideoModel,
		"input": map[string]any{
			"mode": "video", "operation": "reference_to_video",
			"referenceImages": []any{map[string]any{"storageKey": "resource:" + imageID}},
			"config":          map[string]any{"videoSeconds": float64(5), "vquality": float64(720)},
		},
	})
	view := f.waitTerminal(f.at, f.a.ID, taskID)
	if view["status"] != "succeeded" {
		t.Fatalf("default ratio task status = %v error=%v", view["status"], view["error"])
	}
	submissions := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/contents/generations/tasks")
	if len(submissions) != 1 {
		t.Fatalf("default ratio submissions = %d", len(submissions))
	}
	var payload map[string]any
	if err := json.Unmarshal(submissions[0].Body, &payload); err != nil {
		t.Fatalf("decode default ratio submit: %v", err)
	}
	if _, ok := payload["ratio"]; ok {
		t.Fatalf("missing ratio must stay unset, payload = %s", submissions[0].Body)
	}
}

func TestCanvasTaskNonSub2APIEditIntentKeepsLegacyOperation(t *testing.T) {
	f := newCanvasTaskFixture(t)
	f.verifyStage("video_generate", canvasTaskVideoModel, f.upstream.url+"/v1", canvasTaskVideoKey)
	imageID := f.seedImageResource(f.a.ID, "legacy-edit-ref.png", canvasTaskRefPNG)
	videoID := seedCanvasTaskMedia(t, f, "video", "legacy-edit-source.mp4", []byte("legacy-edit-video"))
	makeTask := func(nodeID, operation string) string {
		return f.createTask(f.at, f.a.ID, map[string]any{
			"projectId": "canvas-legacy-edit", "nodeId": nodeID, "type": "canvas_video",
			"prompt": "动作编辑", "model": "creative-managed::" + canvasTaskVideoModel,
			"input": map[string]any{
				"mode": "video", "operation": operation,
				"referenceImages": []any{map[string]any{"storageKey": "resource:" + imageID}},
				"referenceVideos": []any{map[string]any{"storageKey": "resource:" + videoID}},
				"config":          map[string]any{"size": "16:9", "videoSeconds": float64(5)},
			},
		})
	}
	replaceID := makeTask("node-legacy-replace", "replace_element")
	if view := f.waitTerminal(f.at, f.a.ID, replaceID); view["status"] != "succeeded" {
		t.Fatalf("replace task status = %v error=%v", view["status"], view["error"])
	}
	editID := makeTask("node-legacy-edit", "video_edit")
	if view := f.waitTerminal(f.at, f.a.ID, editID); view["status"] != "succeeded" {
		t.Fatalf("edit task status = %v error=%v", view["status"], view["error"])
	}
	submissions := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/contents/generations/tasks")
	if len(submissions) != 2 {
		t.Fatalf("submissions = %d", len(submissions))
	}
	var replacePayload, editPayload map[string]any
	if err := json.Unmarshal(submissions[0].Body, &replacePayload); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(submissions[1].Body, &editPayload); err != nil {
		t.Fatal(err)
	}
	if replacePayload["omni_reference_task_type"] == "edit" {
		t.Fatalf("non-sub2api replace_element must not use edit intent: %s", submissions[0].Body)
	}
	if editPayload["omni_reference_task_type"] != "edit" {
		t.Fatalf("non-sub2api video_edit must keep edit intent: %s", submissions[1].Body)
	}
}
