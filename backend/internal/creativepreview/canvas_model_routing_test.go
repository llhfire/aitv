package creativepreview

import (
	"encoding/json"
	"net/http"
	"testing"

	"infinite-canvas/backend/internal/creativestudio"
)

func TestCanvasTextUsesSelectedPublishedChannel(t *testing.T) {
	f := newCanvasTaskFixture(t)
	f.verifyStage("general_text", canvasTaskTextModel, f.upstream.url+"/v1", canvasTaskTextKey)
	const selected = "catalog-text-model"
	const selectedKey = "catalog-fixture-key"
	channel, err := f.store.SaveModelChannel(f.ctx, f.a.ID, f.modelDir, creativestudio.ModelChannelInput{
		Name: "Catalog", Protocol: "openai-compatible", BaseURL: f.upstream.url + "/v1", Key: selectedKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := f.store.SaveCatalogModel(f.ctx, f.a.ID, creativestudio.CatalogModelInput{
		ChannelID: channel.ID, ModelID: selected, Capability: "text", Enabled: true, Verified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	taskID := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "catalog-text", "nodeId": "catalog-node", "type": "canvas_text",
		"prompt": "测试", "model": "creative-managed::" + selected,
		"input": map[string]any{"mode": "text"},
	})
	view := f.waitTerminal(f.at, f.a.ID, taskID)
	if view["status"] != "succeeded" {
		t.Fatalf("task status = %v, error = %v", view["status"], view["error"])
	}
	calls := canvasTaskCallsByPath(f.upstream.callsSnapshot(), http.MethodPost, "/v1/chat/completions")
	if len(calls) != 1 || calls[0].Authorization != "Bearer "+selectedKey {
		t.Fatalf("selected channel was not used")
	}
	var payload struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(calls[0].Body, &payload); err != nil || payload.Model != selected {
		t.Fatalf("selected model = %q, error = %v", payload.Model, err)
	}
	if _, err := f.store.SaveCatalogModel(f.ctx, f.a.ID, creativestudio.CatalogModelInput{
		ID: entry.ID, ChannelID: channel.ID, ModelID: selected, Capability: "text", Enabled: true, Verified: false,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.server.resolveCanvasTextModel(f.ctx, selected); err == nil {
		t.Fatal("unverified selected model fell back to another model")
	}
}
