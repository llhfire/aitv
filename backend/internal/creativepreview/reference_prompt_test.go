package creativepreview

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const referencePromptPath = "/api/creative-tools/reference-prompt"

func TestReferencePromptFrameIndices(t *testing.T) {
	for _, tc := range []struct {
		notes   referencePromptNotes
		indexed bool
	}{
		{referencePromptNotes{ProductNote: "替换帧1至帧6、帧12中的礼盒"}, true},
		{referencePromptNotes{ExtraNote: "保留第 12 帧的画面"}, true},
		{referencePromptNotes{ProductNote: "采用参考图1的外观", ExtraNote: "逐帧保留字幕和30帧画面节奏"}, false},
	} {
		if tc.notes.hasFrameIndex() != tc.indexed {
			t.Errorf("unexpected frame reference classification for %+v", tc.notes)
		}
	}
}

func TestCreativeReferencePromptGuards(t *testing.T) {
	f := newCanvasTaskFixture(t)
	call := func(video, note string, refs ...string) *httptest.ResponseRecorder {
		return f.request(http.MethodPost, referencePromptPath, f.at, f.a.ID, map[string]any{"referenceVideo": video, "productNote": note, "productRefs": refs})
	}
	if rec := f.request(http.MethodPost, referencePromptPath, "", "", nil); rec.Code != 401 {
		t.Fatalf("unauthenticated %d", rec.Code)
	}
	if rec := f.request(http.MethodGet, referencePromptPath, f.at, f.a.ID, nil); rec.Code != 405 {
		t.Fatalf("get %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodPost, f.origin+referencePromptPath, nil)
	req.AddCookie(&http.Cookie{Name: "creative_session", Value: f.at})
	req.Header.Set("Origin", "https://example.invalid")
	req.Header.Set("X-Creative-Workspace-Id", f.a.ID)
	rec := httptest.NewRecorder()
	f.server.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatalf("origin %d", rec.Code)
	}
	for _, invalid := range []*httptest.ResponseRecorder{
		call("", "改动"), call("source", " "), call("source", strings.Repeat("文", 4001)),
		call("source", "改动", "a", "b", "c", "d", "e"), call("source", "改动", "https://example.invalid"),
	} {
		if invalid.Code != 400 {
			t.Fatalf("params %d %s", invalid.Code, invalid.Body)
		}
	}
	f.verifyStage("general_text", "copy-model", f.upstream.url+"/v1", "text-fixture")
	if rec := call("source", "改动"); rec.Code != 503 || !strings.Contains(rec.Body.String(), "vision_not_configured") {
		t.Fatalf("vision fallback %d %s", rec.Code, rec.Body)
	}
	f.verifyStage("vision", "visual-model", f.upstream.url+"/v1", "vision-fixture")
	for range cap(activeCreativeToolJobs) {
		release, ok := acquireCreativeToolJob(httptest.NewRecorder())
		if !ok {
			t.Fatal("unexpected busy")
		}
		defer release()
	}
	if rec := call("source", "改动"); rec.Code != 429 {
		t.Fatalf("busy %d %s", rec.Code, rec.Body)
	}
}

func TestCreativeReferencePrompt(t *testing.T) {
	f := newCanvasTaskFixture(t)
	source := creativeToolsSeedVideo(t, f, f.a.ID, creativeToolsTestVideo(t))
	ref := f.seedImageResource(f.a.ID, "new.png", canvasTaskRefPNG)
	foreign := f.seedImageResource(f.b.ID, "foreign.png", canvasTaskRefPNG)
	call := func(refs ...string) *httptest.ResponseRecorder {
		return f.request(http.MethodPost, referencePromptPath, f.at, f.a.ID, map[string]any{"referenceVideo": source, "productRefs": refs, "extraNote": "保留字幕"})
	}
	var calls atomic.Int32
	var invalid atomic.Bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		number := calls.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected upstream route %s", r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		raw := string(body)
		if strings.Contains(raw, source) || strings.Contains(raw, ref) || !strings.Contains(raw, "保留字幕") {
			t.Error("wrong brief or leaked ids")
		}
		content := "展台上的蓝色杯子"
		if number%2 == 1 {
			if r.Header.Get("Authorization") != "Bearer vision-fixture" || !strings.Contains(raw, "visual-model") || !strings.Contains(raw, "data:image/jpeg;base64,") || strings.Contains(raw, "data:image/png;base64,") != (number == 1) {
				t.Error("wrong visual input")
			}
		} else {
			if r.Header.Get("Authorization") != "Bearer text-fixture" || !strings.Contains(raw, "copy-model") || !strings.Contains(raw, content) || strings.Contains(raw, "base64,") {
				t.Error("wrong text input")
			}
			content = "\x60\x60\x60json\n" + `{"productNote":" 将蓝色杯子改成图片1的款式 ","extraNote":"保留字幕"}` + "\n\x60\x60\x60"
			if invalid.Load() {
				content = `{"productNote":"unsafe-raw-response"}`
			}
		}
		writeCanvasTaskJSON(w, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}})
	}))
	defer up.Close()
	f.verifyStage("vision", "visual-model", up.URL+"/v1", "vision-fixture")
	if rec := call(ref); rec.Code != 503 || !strings.Contains(rec.Body.String(), "text_not_configured") {
		t.Fatalf("text unavailable %d %s", rec.Code, rec.Body)
	}
	f.verifyStage("general_text", "copy-model", up.URL+"/v1", "text-fixture")
	if rec := call(ref, foreign); rec.Code != 404 || !strings.Contains(rec.Body.String(), "第 2 张") {
		t.Fatalf("foreign ref %d %s", rec.Code, rec.Body)
	}
	if rec := f.request(http.MethodPost, referencePromptPath, f.bt, f.b.ID, map[string]any{"referenceVideo": source, "productNote": "换杯子"}); rec.Code != 404 {
		t.Fatalf("foreign video %d %s", rec.Code, rec.Body)
	}
	if calls.Load() != 0 {
		t.Fatal("invalid input reached provider")
	}
	before, err := f.tos.ListResources(f.ctx, f.a.ID, 100)
	if err != nil {
		t.Fatal(err)
	}
	rec := call(ref)
	if rec.Code != 200 {
		t.Fatalf("request %d %s", rec.Code, rec.Body)
	}
	data := decodeCanvasTaskData(t, rec)
	if data["productNote"] != "将蓝色杯子改成图片1的款式" || data["extraNote"] != "保留字幕" || len(data) != 2 || calls.Load() != 2 {
		t.Fatalf("wrong result %#v", data)
	}
	invalid.Store(true)
	rec = call()
	if rec.Code != 502 || !json.Valid(rec.Body.Bytes()) || strings.Contains(rec.Body.String(), "unsafe-raw-response") || calls.Load() != 4 {
		t.Fatalf("invalid response %d %s", rec.Code, rec.Body)
	}
	after, err := f.tos.ListResources(f.ctx, f.a.ID, 100)
	if err != nil || len(after) != len(before) {
		t.Fatalf("temporary frames persisted: %d -> %d, %v", len(before), len(after), err)
	}
}
