package creativepreview

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func commerceStoryboardShots() []map[string]any {
	return []map[string]any{
		{
			"id": "shot-1", "order": 1, "section": "hook", "label": "开场", "durationSec": 3,
			"cameraNote": "近景", "actionNote": "展示", "spokenText": "开场口播", "overlayText": "开场花字",
			"soundEffect": "叮", "slotType": "live_action", "aiSuggestions": []any{}, "candidates": []any{},
			"selectedAssetId": "", "productImageResourceId": "",
		},
		{
			"id": "shot-2", "order": 2, "section": "cta", "label": "成交", "durationSec": 3,
			"cameraNote": "近景", "actionNote": "引导", "spokenText": "点击下方链接", "overlayText": "点击抢购",
			"soundEffect": "", "slotType": "live_action", "aiSuggestions": []any{}, "candidates": []any{},
			"selectedAssetId": "", "productImageResourceId": "",
		},
	}
}

func putCommerceStoryboard(t *testing.T, f *canvasTaskFixture, token, workspace, projectID string, shots []map[string]any) map[string]any {
	t.Helper()
	rec := f.request(http.MethodPut, "/api/commerce/projects/"+projectID+"/storyboard", token, workspace, map[string]any{"storyboard": shots})
	if rec.Code != http.StatusOK {
		t.Fatalf("put storyboard: %d %s", rec.Code, rec.Body)
	}
	return decodeCanvasTaskData(t, rec)
}

func commerceCandidateFromProject(t *testing.T, project map[string]any, shotIndex, candidateIndex int) (map[string]any, map[string]any) {
	t.Helper()
	storyboard, _ := project["storyboard"].([]any)
	if shotIndex >= len(storyboard) {
		t.Fatalf("storyboard shot %d missing: %#v", shotIndex, project["storyboard"])
	}
	shot, _ := storyboard[shotIndex].(map[string]any)
	candidates, _ := shot["candidates"].([]any)
	if candidateIndex >= len(candidates) {
		t.Fatalf("candidate %d missing on shot %d: %#v", candidateIndex, shotIndex, shot["candidates"])
	}
	candidate, _ := candidates[candidateIndex].(map[string]any)
	return shot, candidate
}

func waitCommerceCandidate(t *testing.T, f *canvasTaskFixture, token, workspace, projectID string, shotIndex, candidateIndex int) (map[string]any, map[string]any, map[string]any) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for {
		rec := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/sync-slots", token, workspace, map[string]any{})
		if rec.Code != http.StatusOK {
			t.Fatalf("sync slots: %d %s", rec.Code, rec.Body)
		}
		project := decodeCanvasTaskData(t, rec)
		shot, candidate := commerceCandidateFromProject(t, project, shotIndex, candidateIndex)
		status, _ := candidate["status"].(string)
		if status == "succeeded" || status == "failed" {
			return project, shot, candidate
		}
		if time.Now().After(deadline) {
			t.Fatalf("candidate did not finish: status=%s shot=%#v candidate=%#v", status, shot, candidate)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func commerceGenerateSlot(t *testing.T, f *canvasTaskFixture, token, workspace, projectID string, payload map[string]any) map[string]any {
	t.Helper()
	rec := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/generate-slot", token, workspace, payload)
	if rec.Code != http.StatusOK {
		t.Fatalf("generate slot: %d %s", rec.Code, rec.Body)
	}
	return decodeCanvasTaskData(t, rec)
}

func TestCommerceGenerateSlotSyncSlots(t *testing.T) {
	env := newCommerceTestEnv(t)
	f := env.f
	projectID := commerceProjectID(t, env.createProject(f.at, f.a.ID, "槽位生成"))
	putCommerceStoryboard(t, f, f.at, f.a.ID, projectID, commerceStoryboardShots())

	foreign := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/generate-slot", f.bt, f.b.ID, map[string]any{
		"shotId": "shot-1", "style": "anime", "mediaKind": "image", "prompt": "越权",
	})
	if foreign.Code != http.StatusNotFound {
		t.Fatalf("cross-user generate slot = %d %s", foreign.Code, foreign.Body)
	}
	missingShot := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/generate-slot", f.at, f.a.ID, map[string]any{
		"shotId": "shot-missing", "style": "anime", "mediaKind": "image", "prompt": "x",
	})
	if missingShot.Code != http.StatusNotFound || canvasBindErrorReason(t, missingShot) != "shot_not_found" {
		t.Fatalf("missing shot generate-slot = %d %s", missingShot.Code, missingShot.Body)
	}
	badKind := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/generate-slot", f.at, f.a.ID, map[string]any{
		"shotId": "shot-1", "style": "anime", "mediaKind": "audio", "prompt": "x",
	})
	if badKind.Code != http.StatusBadRequest || canvasBindErrorReason(t, badKind) != "invalid_params" {
		t.Fatalf("invalid media kind = %d %s", badKind.Code, badKind.Body)
	}
	emptyPrompt := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/generate-slot", f.at, f.a.ID, map[string]any{
		"shotId": "shot-1", "style": "anime", "mediaKind": "image", "prompt": "  ",
	})
	if emptyPrompt.Code != http.StatusBadRequest {
		t.Fatalf("empty prompt accepted = %d %s", emptyPrompt.Code, emptyPrompt.Body)
	}

	f.verifyStage("image_generate", canvasTaskImageModel, f.upstream.url+"/v1", canvasTaskImageKey)
	f.verifyStage("video_generate", canvasTaskVideoModel, f.upstream.url+"/v1", canvasTaskVideoKey)

	firstGen := commerceGenerateSlot(t, f, f.at, f.a.ID, projectID, map[string]any{
		"shotId": "shot-1", "style": "anime", "label": "动漫风", "mediaKind": "image", "prompt": "动漫风消毒喷雾开场",
	})
	_, firstCand := commerceCandidateFromProject(t, firstGen, 0, 0)
	firstTaskID, _ := firstCand["taskId"].(string)
	firstCandidateID, _ := firstCand["id"].(string)
	if firstTaskID == "" || firstCandidateID == "" || firstCand["status"] != "queued" || firstCand["mediaKind"] != "image" ||
		firstCand["style"] != "anime" || firstCand["label"] != "动漫风" {
		t.Fatalf("queued image candidate = %#v", firstCand)
	}
	var taskRow canvasTaskRow
	if err := f.server.tasks.db.WithContext(f.ctx).Where("id = ? AND user_id = ?", firstTaskID, f.a.ID).Take(&taskRow).Error; err != nil {
		t.Fatalf("image task row missing: %v", err)
	}
	if taskRow.Type != "canvas_image" || taskRow.ProjectID != projectID || taskRow.NodeID != "shot-1" ||
		taskRow.Prompt != "动漫风消毒喷雾开场" || taskRow.Status == "" {
		t.Fatalf("image task row = %#v", taskRow)
	}
	project, shot, succeeded := waitCommerceCandidate(t, f, f.at, f.a.ID, projectID, 0, 0)
	if succeeded["status"] != "succeeded" || succeeded["selected"] != true {
		t.Fatalf("image candidate did not succeed: %#v", succeeded)
	}
	imageResourceID, _ := succeeded["resourceId"].(string)
	if imageResourceID == "" || shot["selectedAssetId"] != imageResourceID || shot["slotType"] != "ai_generated" {
		t.Fatalf("image candidate not auto-selected: shot=%#v candidate=%#v", shot, succeeded)
	}
	if res, err := f.tos.LookupResource(f.ctx, f.a.ID, imageResourceID); err != nil || res == nil || res.Kind != "image" || res.MimeType != "image/png" {
		t.Fatalf("generated image resource = %v %#v", err, res)
	}

	secondGen := commerceGenerateSlot(t, f, f.at, f.a.ID, projectID, map[string]any{
		"shotId": "shot-1", "style": "promo_hook", "label": "促销钩子", "mediaKind": "image", "prompt": "强促销钩子开场",
	})
	_, secondCand := commerceCandidateFromProject(t, secondGen, 0, 1)
	secondCandidateID, _ := secondCand["id"].(string)
	if secondCandidateID == "" || secondCandidateID == firstCandidateID {
		t.Fatalf("second candidate id = %#v", secondCand)
	}
	project, shot, secondDone := waitCommerceCandidate(t, f, f.at, f.a.ID, projectID, 0, 1)
	if secondDone["status"] != "succeeded" || secondDone["selected"] != false {
		t.Fatalf("second candidate state = %#v", secondDone)
	}
	_, firstAfter := commerceCandidateFromProject(t, project, 0, 0)
	if firstAfter["selected"] != true || firstAfter["status"] != "succeeded" || shot["selectedAssetId"] != imageResourceID {
		t.Fatalf("second success changed selected asset: first=%#v shot=%#v", firstAfter, shot)
	}
	if res, err := f.tos.LookupResource(f.ctx, f.a.ID, fmt.Sprint(secondDone["resourceId"])); err != nil || res == nil || res.Kind != "image" {
		t.Fatalf("second generated image = %v %#v", err, res)
	}

	videoGen := commerceGenerateSlot(t, f, f.at, f.a.ID, projectID, map[string]any{
		"shotId": "shot-2", "style": "live_contrast", "label": "实拍感", "mediaKind": "video", "prompt": "真人实拍感成交镜头", "durationSec": 4,
	})
	_, videoCand := commerceCandidateFromProject(t, videoGen, 1, 0)
	videoTaskID, _ := videoCand["taskId"].(string)
	var videoTaskRow canvasTaskRow
	if err := f.server.tasks.db.WithContext(f.ctx).Where("id = ? AND user_id = ?", videoTaskID, f.a.ID).Take(&videoTaskRow).Error; err != nil {
		var probe canvasTaskRow
		probeErr := f.server.tasks.db.WithContext(f.ctx).Where("id = ?", videoTaskID).Take(&probe).Error
		t.Fatalf("video task row missing: %v id=%q cand=%#v probeErr=%v probe=%#v", err, videoTaskID, videoCand, probeErr, probe)
	}
	if videoTaskRow.Type != "canvas_video" || videoTaskRow.Operation != "text_to_video" || videoTaskRow.NodeID != "shot-2" {
		t.Fatalf("video task row = %#v", videoTaskRow)
	}
	var videoInput struct {
		Mode   string         `json:"mode"`
		Prompt string         `json:"prompt"`
		Config map[string]any `json:"config"`
	}
	if err := json.Unmarshal([]byte(videoTaskRow.InputJSON), &videoInput); err != nil {
		t.Fatalf("video task input: %v %s", err, videoTaskRow.InputJSON)
	}
	if videoInput.Mode != "video" || videoInput.Prompt != "真人实拍感成交镜头" || videoInput.Config["size"] != "9:16" ||
		videoInput.Config["videoSeconds"] != float64(4) || videoInput.Config["vquality"] != "720p" {
		t.Fatalf("video task input = %#v", videoInput)
	}
	project, shot, videoDone := waitCommerceCandidate(t, f, f.at, f.a.ID, projectID, 1, 0)
	if videoDone["status"] != "succeeded" || videoDone["selected"] != true {
		t.Fatalf("video candidate state = %#v project=%#v", videoDone, project)
	}
	videoResourceID, _ := videoDone["resourceId"].(string)
	if videoResourceID == "" || shot["selectedAssetId"] != videoResourceID || shot["slotType"] != "ai_generated" {
		t.Fatalf("video candidate not auto-selected: shot=%#v", shot)
	}
	if res, err := f.tos.LookupResource(f.ctx, f.a.ID, videoResourceID); err != nil || res == nil || res.Kind != "video" {
		t.Fatalf("generated video resource = %v %#v", err, res)
	}

	f.upstream.setVideoFailure(map[string]any{
		"status": "failed",
		"error":  map[string]any{"code": "OutputVideoSensitiveContentDetected", "message": "blocked at https://secret.internal sk-123456"},
	})
	commerceGenerateSlot(t, f, f.at, f.a.ID, projectID, map[string]any{
		"shotId": "shot-2", "style": "promo_hook", "label": "失败视频", "mediaKind": "video", "prompt": "违规测试", "durationSec": 4,
	})
	_, shotAfterFailure, failed := waitCommerceCandidate(t, f, f.at, f.a.ID, projectID, 1, 1)
	if failed["status"] != "failed" {
		t.Fatalf("failed video candidate = %#v", failed)
	}
	errText, _ := failed["error"].(string)
	if !strings.Contains(errText, "OutputVideoSensitiveContentDetected") || !strings.Contains(errText, "安全审核") {
		t.Fatalf("failed candidate lost sanitized safety reason: %q", errText)
	}
	if strings.Contains(errText, "secret.internal") || strings.Contains(errText, "sk-123456") {
		t.Fatalf("failed candidate leaked upstream details: %q", errText)
	}
	if shotAfterFailure["selectedAssetId"] != videoResourceID {
		t.Fatalf("failed candidate replaced selected asset: %#v", shotAfterFailure)
	}

	noChangeRec := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/sync-slots", f.at, f.a.ID, map[string]any{})
	if noChangeRec.Code != http.StatusOK {
		t.Fatalf("idle sync slots: %d %s", noChangeRec.Code, noChangeRec.Body)
	}
	foreignSync := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/sync-slots", f.bt, f.b.ID, map[string]any{})
	if foreignSync.Code != http.StatusNotFound {
		t.Fatalf("cross-user sync slots = %d %s", foreignSync.Code, foreignSync.Body)
	}
}

func TestCommerceAnalyzeRawAndSaveEDL(t *testing.T) {
	env := newCommerceTestEnv(t)
	f := env.f
	env.enableExternalConfigs()
	projectID := commerceProjectID(t, env.createProject(f.at, f.a.ID, ""))
	if rec := env.parseGoods(f.at, f.a.ID, projectID, "https://v.douyin.com/NyBSJhXLO-0/"); rec.Code != http.StatusOK {
		t.Fatalf("parse goods: %d %s", rec.Code, rec.Body)
	}
	const llmKey = "llm-secret-key"
	llm := newCommerceLLMStub(t, llmKey)
	f.verifyStage("general_text", "mock-text-model", llm.server.URL+"/v1", llmKey)
	if rec := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/generate-plan", f.at, f.a.ID, map[string]any{}); rec.Code != http.StatusOK {
		t.Fatalf("generate plan: %d %s", rec.Code, rec.Body)
	}
	if rec := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/select-version", f.at, f.a.ID, map[string]any{"versionId": "v1"}); rec.Code != http.StatusOK {
		t.Fatalf("select version: %d %s", rec.Code, rec.Body)
	}

	rawVideo := creativeToolsTestVideo(t)
	rawID := creativeToolsSeedVideo(t, f, f.a.ID, rawVideo)

	var asrCalls atomic.Int32
	asr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asrCalls.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/audio/transcriptions" ||
			r.Header.Get("Authorization") != "Bearer asr-secret-key" {
			http.Error(w, "bad asr request", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"text":"我也是问了院里朋友才买的。经口无毒无色无味。","language":"zh","duration":2.0}`))
	}))
	defer asr.Close()
	t.Setenv("CREATIVE_ASR_ENDPOINT", asr.URL+"/v1/audio/transcriptions")
	t.Setenv("CREATIVE_ASR_API_KEY", "asr-secret-key")
	t.Setenv("CREATIVE_ASR_MODEL", "")

	emptyRaw := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/analyze-raw", f.at, f.a.ID, map[string]any{"rawVideoIds": []string{}})
	if emptyRaw.Code != http.StatusBadRequest || canvasBindErrorReason(t, emptyRaw) != "invalid_params" {
		t.Fatalf("empty raw list = %d %s", emptyRaw.Code, emptyRaw.Body)
	}
	foreign := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/analyze-raw", f.bt, f.b.ID, map[string]any{"rawVideoIds": []string{rawID}})
	if foreign.Code != http.StatusNotFound {
		t.Fatalf("cross-user analyze raw = %d %s", foreign.Code, foreign.Body)
	}
	bProject := env.createProject(f.bt, f.b.ID, "租户B")
	bProjectID := commerceProjectID(t, bProject)
	putCommerceStoryboard(t, f, f.bt, f.b.ID, bProjectID, commerceStoryboardShots())
	foreignRaw := f.request(http.MethodPost, "/api/commerce/projects/"+bProjectID+"/analyze-raw", f.bt, f.b.ID, map[string]any{"rawVideoIds": []string{rawID}})
	if foreignRaw.Code != http.StatusNotFound || canvasBindErrorReason(t, foreignRaw) != "resource_not_found" {
		t.Fatalf("cross-owner raw video = %d %s", foreignRaw.Code, foreignRaw.Body)
	}
	bAfter := decodeCanvasTaskData(t, f.request(http.MethodGet, "/api/commerce/projects/"+bProjectID, f.bt, f.b.ID, nil))
	if raw, _ := bAfter["rawVideoIds"].([]any); len(raw) != 0 {
		t.Fatalf("foreign raw ids persisted: %#v", raw)
	}

	analyzeRec := f.request(http.MethodPost, "/api/commerce/projects/"+projectID+"/analyze-raw", f.at, f.a.ID, map[string]any{"rawVideoIds": []string{rawID}})
	if analyzeRec.Code != http.StatusOK {
		t.Fatalf("analyze raw: %d %s", analyzeRec.Code, analyzeRec.Body)
	}
	if strings.Contains(analyzeRec.Body.String(), "asr-secret-key") || strings.Contains(analyzeRec.Body.String(), asr.URL) {
		t.Fatalf("analyze response leaked asr config: %s", analyzeRec.Body)
	}
	analyzed := decodeCanvasTaskData(t, analyzeRec)
	if rawIDs, _ := analyzed["rawVideoIds"].([]any); len(rawIDs) != 1 || rawIDs[0] != rawID {
		t.Fatalf("analyze raw ids = %#v", analyzed["rawVideoIds"])
	}
	edl, _ := analyzed["edl"].(map[string]any)
	if edl == nil || edl["aspectRatio"] != "9:16" || edl["targetFps"] != float64(30) {
		t.Fatalf("analyze edl = %#v", analyzed["edl"])
	}
	items, _ := edl["items"].([]any)
	if len(items) != 4 {
		t.Fatalf("analyze edl items = %d: %#v", len(items), edl["items"])
	}
	firstItem, _ := items[0].(map[string]any)
	if firstItem["shotId"] != "shot-1" || firstItem["kind"] != "ai_clip" ||
		firstItem["enabled"] != true || firstItem["id"] == "" {
		t.Fatalf("analyze edl first item = %#v", firstItem)
	}
	liveRawMatched := false
	for _, rawItem := range items {
		item, _ := rawItem.(map[string]any)
		if item["kind"] == "live_clip" && item["sourceResourceId"] == rawID {
			liveRawMatched = true
			break
		}
	}
	if !liveRawMatched {
		t.Fatalf("analyze edl missing live item matched to raw video: %#v", items)
	}
	for _, key := range []string{"id", "shotId", "section", "kind", "sourceResourceId", "startMs", "endMs", "speed", "enabled", "spokenText", "overlayText", "pipResourceId", "pipPosition"} {
		if _, ok := firstItem[key]; !ok {
			t.Fatalf("edl item missing %s: %#v", key, firstItem)
		}
	}
	if _, ok := edl["subtitles"].([]any); !ok {
		t.Fatalf("edl subtitles not array: %#v", edl["subtitles"])
	}
	if _, ok := edl["removedSegments"].([]any); !ok {
		t.Fatalf("edl removedSegments not array: %#v", edl["removedSegments"])
	}
	if asrCalls.Load() != 1 {
		t.Fatalf("asr calls = %d", asrCalls.Load())
	}
	if llm.callCount() < 2 {
		t.Fatalf("alignment llm not attempted: calls=%d", llm.callCount())
	}

	missingEDL := f.request(http.MethodPut, "/api/commerce/projects/"+projectID+"/edl", f.at, f.a.ID, map[string]any{})
	if missingEDL.Code != http.StatusBadRequest || canvasBindErrorReason(t, missingEDL) != "invalid_params" {
		t.Fatalf("missing edl = %d %s", missingEDL.Code, missingEDL.Body)
	}
	savedEDL := map[string]any{
		"aspectRatio":     "16:9",
		"targetFps":       24,
		"removedSegments": []any{},
		"items": []map[string]any{{
			"id": "item-1", "shotId": "shot-1", "section": "hook", "kind": "live_clip",
			"sourceResourceId": rawID, "startMs": 0, "endMs": 800, "speed": 1, "enabled": true,
			"spokenText": "改后口播", "overlayText": "改后花字", "pipResourceId": "", "pipPosition": "",
		}},
		"subtitles": []map[string]any{{"startMs": 0, "endMs": 800, "text": "改后字幕", "highlight": true}},
		"updatedAt": time.Now().UTC().Format(time.RFC3339Nano),
	}
	saveRec := f.request(http.MethodPut, "/api/commerce/projects/"+projectID+"/edl", f.at, f.a.ID, map[string]any{"edl": savedEDL})
	if saveRec.Code != http.StatusOK {
		t.Fatalf("save edl: %d %s", saveRec.Code, saveRec.Body)
	}
	savedData := decodeCanvasTaskData(t, saveRec)
	savedOut, _ := savedData["edl"].(map[string]any)
	if savedOut["aspectRatio"] != "16:9" || savedOut["targetFps"] != float64(24) {
		t.Fatalf("saved edl = %#v", savedData["edl"])
	}
	savedItems, _ := savedOut["items"].([]any)
	if len(savedItems) != 1 {
		t.Fatalf("saved edl items = %#v", savedOut["items"])
	}
	savedItem, _ := savedItems[0].(map[string]any)
	if savedItem["spokenText"] != "改后口播" || savedItem["overlayText"] != "改后花字" {
		t.Fatalf("saved edl item = %#v", savedItem)
	}
	// The flattened track is a cache when captions are bound to a take.
	// Exercise the HTTP write and a fresh read from the project store.
	item := savedEDL["items"].([]map[string]any)[0]
	item["speed"] = 2
	item["sourceSubtitles"] = []map[string]any{{"startMs": 200, "endMs": 900, "text": "跟随片段"}}
	for _, enabled := range []bool{true, false, true} {
		item["enabled"] = enabled
		rec := f.request(http.MethodPut, "/api/commerce/projects/"+projectID+"/edl", f.at, f.a.ID, map[string]any{"edl": savedEDL})
		if rec.Code != http.StatusOK {
			t.Fatalf("save source cues: %d %s", rec.Code, rec.Body)
		}
		project := decodeCanvasTaskData(t, f.request(http.MethodGet, "/api/commerce/projects/"+projectID, f.at, f.a.ID, nil))
		track := project["edl"].(map[string]any)["subtitles"].([]any)
		if !enabled {
			if len(track) != 0 {
				t.Fatalf("disabled captions: %v", track)
			}
			continue
		}
		if len(track) != 1 {
			t.Fatalf("captions: %v", track)
		}
		cue := track[0].(map[string]any)
		if cue["startMs"] != float64(100) || cue["endMs"] != float64(400) || cue["text"] != "跟随片段" {
			t.Fatalf("stale output track: %v", track)
		}
	}
	foreignEDL := f.request(http.MethodPut, "/api/commerce/projects/"+projectID+"/edl", f.bt, f.b.ID, map[string]any{"edl": savedEDL})
	if foreignEDL.Code != http.StatusNotFound {
		t.Fatalf("cross-user save edl = %d %s", foreignEDL.Code, foreignEDL.Body)
	}
}
