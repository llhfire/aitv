package oneclick

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestReplicaDescribeOwnedSceneAndPack(t *testing.T) {
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{}}
	for _, key := range []string{"base", "pack"} {
		store.items[key] = editHitTestStoreItem{data: makeEditHitTestPNG(t), kind: "image", mime: "image/png"}
	}
	var count atomic.Int32
	const observation = "两只礼盒，提绳遮挡下盒"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content json.RawMessage }
		}
		var parts []struct {
			Type, Text string
			Image      struct{ URL string } `json:"image_url"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) != 2 ||
			json.Unmarshal(req.Messages[1].Content, &parts) != nil || len(parts) != 3 ||
			parts[0].Type != "text" || !strings.Contains(parts[0].Text, "只换印刷") ||
			!strings.HasPrefix(parts[1].Image.URL, "data:image/") || !strings.HasPrefix(parts[2].Image.URL, "data:image/") {
			t.Error("expected the brief and two owned images")
		}
		reply := observation
		if count.Add(1) > 1 {
			reply = "https://example.com/"
		}
		_, _ = io.WriteString(w, encodeHitChatResponse(t, reply))
	}))
	defer server.Close()
	detector, err := NewQwenEditHitDetector(editHitTestModels{endpoint: server.URL, secret: "fixture"}, store)
	if err != nil {
		t.Fatal(err)
	}
	detector.Client = server.Client()
	describe := func(owner, pack string) (string, error) {
		return detector.DescribeReplicaScene(context.Background(), owner, "base", pack, "只换印刷")
	}
	if _, err = describe("user-b", "pack"); err == nil {
		t.Fatal("foreign asset accepted")
	}
	if _, err = describe("user-a", "base"); err == nil || count.Load() != 0 {
		t.Fatal("invalid materials reached model")
	}
	if text, err := describe("user-a", "pack"); err != nil || text != observation {
		t.Fatal(text, err)
	}
	if _, err = describe("user-a", "pack"); err == nil || count.Load() != 2 {
		t.Fatal("URL forwarded to copywriter")
	}
}

func TestReplicaDescribeSequenceAndReadCaptions(t *testing.T) {
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{}}
	for _, key := range []string{"start", "middle", "end", "pack"} {
		store.items[key] = editHitTestStoreItem{data: makeEditHitTestPNG(t), kind: "image", mime: "image/png"}
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := decodeHitRequest(t, r)
		calls.Add(1)
		if rec.model != "qwen4-max" {
			t.Error("wrong model")
		}
		var reply string
		switch rec.images {
		case 4:
			if !strings.Contains(string(rec.rawBody), "逐帧独立观察") || !strings.Contains(string(rec.rawBody), "只换印刷") {
				t.Error("missing sequence constraints")
			}
			reply = `{"frames":[{"frame":1,"text":"左手提盒"},{"frame":2,"text":"两盒并排，手指遮住提绳"},{"frame":3,"text":"上盒遮挡下盒"}],"product":"红色底纹和黄色标识"}`
		case 3:
			if !strings.Contains(string(rec.rawBody), "白字黑边") || strings.Contains(string(rec.rawBody), "只换印刷") {
				t.Error("caption request contaminated by production brief")
			}
			reply = `{"frames":[{"frame":1,"text":"到手99元"},{"frame":2,"text":""},{"frame":3,"text":"九十九元"}]}`
		case 12:
			var rows []map[string]any
			for i := 1; i <= 12; i++ {
				rows = append(rows, map[string]any{"frame": i, "text": ""})
			}
			data, _ := json.Marshal(map[string]any{"frames": rows})
			reply = string(data)
		default:
			t.Errorf("images %d", rec.images)
		}
		_, _ = io.WriteString(w, encodeHitChatResponse(t, reply))
	}))
	defer server.Close()
	d, err := NewQwenEditHitDetector(editHitTestModels{endpoint: server.URL, secret: "fixture"}, store)
	if err != nil {
		t.Fatal(err)
	}
	d.Client = server.Client()
	ctx := context.Background()
	ids := []string{"start", "middle", "end"}
	if _, err = d.DescribeReplicaSequence(ctx, "user-a", ids, "middle", "只换印刷"); err == nil {
		t.Fatal("scene reused as product")
	}
	if _, err = d.ReadReplicaCaptions(ctx, "user-b", ids); err == nil {
		t.Fatal("foreign image")
	}
	if _, err = d.ReadReplicaCaptions(ctx, "user-a", strings.Fields(strings.Repeat("start ", 13))); err == nil || calls.Load() != 0 {
		t.Fatal("invalid caption list reached model")
	}
	text, err := d.DescribeReplicaSequence(ctx, "user-a", ids, "pack", "只换印刷")
	if err != nil || text != "关键帧 1：左手提盒\n关键帧 2：两盒并排，手指遮住提绳\n关键帧 3：上盒遮挡下盒\n新包装参考：红色底纹和黄色标识" || strings.Contains(text, "只换印刷") {
		t.Fatalf("sequence = %q err=%v", text, err)
	}
	captions, err := d.ReadReplicaCaptions(ctx, "user-a", ids)
	if err != nil || strings.Join(captions, "|") != "到手99元||九十九元" || calls.Load() != 2 {
		t.Fatalf("captions=%v calls=%d err=%v", captions, calls.Load(), err)
	}
	captions, err = d.ReadReplicaCaptions(ctx, "user-a", strings.Fields(strings.Repeat("start ", 12)))
	if err != nil || len(captions) != 12 || strings.Join(captions, "") != "" || calls.Load() != 3 {
		t.Fatal("twelve unidentified frames must return twelve empty entries in one request")
	}
}

func TestReplicaObservationRejectsIncompleteOrSensitiveText(t *testing.T) {
	for _, raw := range []string{
		`{"frames":[]}`,
		`{"frames":[{"frame":2,"text":""}]}`,
		`{"frames":[{"frame":1,"text":null}]}`,
		`{"frames":[{"frame":1}]}`,
		`{"frames":[{"frame":1,"text":"正常"}],"product":"不应出现"}`,
		`{"frames":[{"frame":1,"text":"字幕","unknown":false}]}`,
		`{"frames":[{"frame":1,"text":"字幕\\n多行"}]}`,
		`{"frames":[{"frame":1,"text":"私有 https://example.test/"}]}`,
		`{"frames":[{"frame":1,"text":"Bearer fixture"}]}`,
		`{"frames":[{"frame":1,"text":"扫码 13011111111"}]}`,
		`{"frames":[{"frame":1,"text":"字幕"}]}{}`,
	} {
		if result, _, err := parseReplicaObservations(raw, 1, true); err == nil || result != nil {
			t.Fatal("accepted incomplete or sensitive caption")
		}
	}
	base := `{"frames":[{"frame":1,"text":"提绳在前"}]}`
	if _, _, err := parseReplicaObservations(base, 1, false); err == nil {
		t.Fatal("missing packaging reference")
	}
}
