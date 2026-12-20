package creativepreview

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestCanvasVideoImageRolesFollowOmniMode(t *testing.T) {
	cases := []struct {
		name           string
		rowOperation   string
		inputOperation string
		imageCount     int
		wantRoles      []string
		wantOmni       string
		wantResolution string
	}{
		{name: "single reference image omni", inputOperation: "reference_to_video", imageCount: 1, wantRoles: []string{"reference_image"}, wantOmni: "reference", wantResolution: "720p"},
		{name: "single reference image from task row operation", rowOperation: "reference_to_video", imageCount: 1, wantRoles: []string{"reference_image"}, wantOmni: "reference", wantResolution: "720p"},
		{name: "two reference images omni", inputOperation: "reference_to_video", imageCount: 2, wantRoles: []string{"reference_image", "reference_image"}, wantOmni: "reference", wantResolution: "720p"},
		{name: "single first frame non omni", inputOperation: "first_frame", imageCount: 1, wantRoles: []string{"first_frame"}},
		{name: "first and last frame non omni", inputOperation: "first_last_frame", imageCount: 2, wantRoles: []string{"first_frame", "last_frame"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCanvasTaskFixture(t)
			f.verifyStage("video_generate", canvasTaskVideoModel, f.upstream.url+"/v1", canvasTaskVideoKey)
			images := make([]any, 0, tc.imageCount)
			for i := 0; i < tc.imageCount; i++ {
				id := f.seedImageResource(f.a.ID, "role.png", canvasTaskRefPNG)
				images = append(images, map[string]any{"storageKey": "resource:" + id})
			}
			input := map[string]any{
				"mode":            "video",
				"referenceImages": images,
				"config":          map[string]any{"size": "16:9", "videoSeconds": float64(5)},
			}
			if tc.inputOperation != "" {
				input["operation"] = tc.inputOperation
			}
			body := map[string]any{
				"projectId": "canvas-video-roles", "nodeId": "node-video-roles", "type": "canvas_video",
				"prompt": "角色动作", "model": "creative-managed::" + canvasTaskVideoModel,
				"input": input,
			}
			if tc.rowOperation != "" {
				body["operation"] = tc.rowOperation
			}
			taskID := f.createTask(f.at, f.a.ID, body)
			view := f.waitTerminal(f.at, f.a.ID, taskID)
			if view["status"] != "succeeded" {
				t.Fatalf("video task status = %v error=%v", view["status"], view["error"])
			}
			submissions := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/contents/generations/tasks")
			if len(submissions) != 1 {
				t.Fatalf("video submissions = %d", len(submissions))
			}
			var payload map[string]any
			if err := json.Unmarshal(submissions[0].Body, &payload); err != nil {
				t.Fatalf("decode video submit: %v", err)
			}
			if payload["ratio"] != "16:9" || payload["duration"] != float64(5) || payload["watermark"] != false {
				t.Fatalf("video submit payload = %s", submissions[0].Body)
			}
			if want := tc.wantOmni; want == "" {
				if _, ok := payload["omni_reference_task_type"]; ok {
					t.Fatalf("non-omni payload has omni_reference_task_type: %s", submissions[0].Body)
				}
			} else if payload["omni_reference_task_type"] != want {
				t.Fatalf("omni_reference_task_type = %v want %q body=%s", payload["omni_reference_task_type"], want, submissions[0].Body)
			}
			if want := tc.wantResolution; want == "" {
				if _, ok := payload["resolution"]; ok {
					t.Fatalf("non-omni payload has resolution: %s", submissions[0].Body)
				}
			} else if payload["resolution"] != want {
				t.Fatalf("resolution = %v want %q body=%s", payload["resolution"], want, submissions[0].Body)
			}
			content, _ := payload["content"].([]any)
			if len(content) != len(tc.wantRoles)+1 {
				t.Fatalf("content = %#v", content)
			}
			if text, _ := content[0].(map[string]any); text["type"] != "text" || text["text"] != "角色动作" {
				t.Fatalf("text content = %#v", content[0])
			}
			for i, wantRole := range tc.wantRoles {
				part, _ := content[i+1].(map[string]any)
				if part["type"] != "image_url" || part["role"] != wantRole {
					t.Fatalf("image content[%d] = %#v want role %q body=%s", i, part, wantRole, submissions[0].Body)
				}
				imageURL, _ := part["image_url"].(map[string]any)
				if url, _ := imageURL["url"].(string); url == "" {
					t.Fatalf("image content[%d] missing url: %#v", i, part)
				}
			}
		})
	}
}
