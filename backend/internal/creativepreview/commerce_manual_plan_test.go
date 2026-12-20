package creativepreview

import (
	"net/http"
	"testing"
)

func TestCommercePlanWithManualProductInformation(t *testing.T) {
	env := newCommerceTestEnv(t)
	f := env.f
	llm := newCommerceLLMStub(t, "manual-plan-test-key")
	f.verifyStage("general_text", "mock-text-model", llm.server.URL+"/v1", "manual-plan-test-key")
	cases := []struct {
		name    string
		update  map[string]any
		allowed bool
	}{
		{"empty", nil, false},
		{"irrelevant profile", map[string]any{"profile": map[string]any{"creatorPersona": "达人"}}, false},
		{"whitespace selling point", map[string]any{"profile": map[string]any{"coreSellingPoints": []string{"  "}}}, false},
		{"brief", map[string]any{"briefText": "厨房收纳架，适合小户型"}, true},
		{"product name", map[string]any{"profile": map[string]any{"productName": "厨房收纳架"}}, true},
		{"selling point", map[string]any{"profile": map[string]any{"coreSellingPoints": []string{"免打孔"}}}, true},
		{"goods", map[string]any{"goods": map[string]any{"title": "厨房收纳架"}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			projectID := commerceProjectID(t, env.createProject(f.at, f.a.ID, ""))
			path := "/api/commerce/projects/" + projectID
			if tc.update != nil {
				rec := f.request(http.MethodPut, path, f.at, f.a.ID, tc.update)
				if rec.Code != http.StatusOK {
					t.Fatalf("update: %d %s", rec.Code, rec.Body)
				}
			}
			before := llm.callCount()
			rec := f.request(http.MethodPost, path+"/generate-plan", f.at, f.a.ID, map[string]any{"extraRequirements": "节奏快"})
			if !tc.allowed {
				if rec.Code != http.StatusBadRequest || canvasBindErrorReason(t, rec) != "goods_required" || llm.callCount() != before {
					t.Fatalf("empty project: %d %s, calls %d", rec.Code, rec.Body, llm.callCount()-before)
				}
				return
			}
			if rec.Code != http.StatusOK || llm.callCount() != before+1 {
				t.Fatalf("generate: %d %s", rec.Code, rec.Body)
			}
			planned := decodeCanvasTaskData(t, rec)
			if tc.name != "goods" && planned["goods"] != nil {
				t.Fatalf("invented goods: %#v", planned["goods"])
			}
			selected := f.request(http.MethodPost, path+"/select-version", f.at, f.a.ID, map[string]any{"versionId": "v1"})
			if selected.Code != http.StatusOK {
				t.Fatalf("select version: %d %s", selected.Code, selected.Body)
			}
			if tc.name != "goods" {
				data := decodeCanvasTaskData(t, selected)
				shots, _ := data["storyboard"].([]any)
				for _, raw := range shots {
					shot, _ := raw.(map[string]any)
					if id, _ := shot["productImageResourceId"].(string); id != "" {
						t.Fatalf("invented product image: %#v", shot)
					}
				}
			}
		})
	}
}
