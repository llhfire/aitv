package creativepreview

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCanvasMaskResultPreservesUnselectedPixels(t *testing.T) {
	bounds := image.Rect(0, 0, 2, 1)
	source := image.NewNRGBA(bounds)
	source.SetNRGBA(0, 0, color.NRGBA{B: 255, A: 255})
	source.SetNRGBA(1, 0, color.NRGBA{B: 255, A: 255})
	mask := image.NewNRGBA(bounds)
	mask.SetNRGBA(0, 0, color.NRGBA{A: 255})
	mask.SetNRGBA(1, 0, color.NRGBA{})
	edited := image.NewNRGBA(bounds)
	edited.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	edited.SetNRGBA(1, 0, color.NRGBA{R: 255, A: 255})
	var raw bytes.Buffer
	if err := png.Encode(&raw, edited); err != nil {
		t.Fatal(err)
	}
	result, err := compositeCanvasMaskResult(context.Background(), source, mask, raw.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := png.Decode(bytes.NewReader(result))
	if err != nil {
		t.Fatal(err)
	}
	if got := color.NRGBAModel.Convert(decoded.At(0, 0)); got != source.NRGBAAt(0, 0) {
		t.Fatalf("unselected pixel changed: %v", got)
	}
	if got := color.NRGBAModel.Convert(decoded.At(1, 0)); got != edited.NRGBAAt(1, 0) {
		t.Fatalf("selected pixel did not change: %v", got)
	}
	if _, err := compositeCanvasMaskResult(context.Background(), source, image.NewNRGBA(image.Rect(0, 0, 1, 1)), raw.Bytes()); err == nil {
		t.Fatal("mismatched mask size was accepted")
	}
}

func TestCanvasMaskTaskPersistsCompositedImage(t *testing.T) {
	f := newCanvasTaskFixture(t)
	bounds := image.Rect(0, 0, 2, 1)
	source := image.NewNRGBA(bounds)
	mask := image.NewNRGBA(bounds)
	edited := image.NewNRGBA(bounds)
	for x := 0; x < 2; x++ {
		source.SetNRGBA(x, 0, color.NRGBA{B: 255, A: 255})
		edited.SetNRGBA(x, 0, color.NRGBA{R: 255, A: 255})
	}
	mask.SetNRGBA(0, 0, color.NRGBA{A: 255})
	encode := func(img image.Image) []byte {
		t.Helper()
		var out bytes.Buffer
		if err := png.Encode(&out, img); err != nil {
			t.Fatal(err)
		}
		return out.Bytes()
	}
	editedBytes := encode(edited)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/images/edits" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"b64_json": base64.StdEncoding.EncodeToString(editedBytes)}}})
	}))
	t.Cleanup(upstream.Close)
	f.verifyStage("image_edit", canvasTaskImageModel, upstream.URL+"/v1", canvasTaskImageKey)
	sourceID := f.seedImageResource(f.a.ID, "source.png", encode(source))
	maskID := f.seedImageResource(f.a.ID, "mask.png", encode(mask))
	id := f.createTask(f.at, f.a.ID, map[string]any{
		"projectId": "mask-test", "nodeId": "mask-node", "type": "canvas_image", "prompt": "修改局部",
		"model": "creative-managed::" + canvasTaskImageModel,
		"input": map[string]any{"mode": "image", "referenceImages": []any{map[string]any{"storageKey": "resource:" + sourceID}}, "mask": map[string]any{"storageKey": "resource:" + maskID}},
	})
	view := f.waitTerminal(f.at, f.a.ID, id)
	if view["status"] != "succeeded" {
		t.Fatalf("mask task = %v, error = %v", view["status"], view["error"])
	}
	resourceID := canvasTaskResourceID(t, view, "image")
	rec := f.request(http.MethodGet, "/api/resources/"+resourceID+"/file", f.at, f.a.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("read output: %d", rec.Code)
	}
	result, err := png.Decode(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	if color.NRGBAModel.Convert(result.At(0, 0)) != source.NRGBAAt(0, 0) || color.NRGBAModel.Convert(result.At(1, 0)) != edited.NRGBAAt(1, 0) {
		t.Fatal("persisted result did not respect the mask")
	}
}
