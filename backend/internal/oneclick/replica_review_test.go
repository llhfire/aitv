package oneclick

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestReplicaSubtitleMovement(t *testing.T) {
	// Use repeated short vertical strokes, not a font dependency.
	for _, tc := range []struct {
		left, right int
		moved       bool
	}{{430, 430, false}, {430, 438, false}, {430, 490, true}, {430, 78, true}, {0, 430, false}} {
		img := image.NewRGBA(image.Rect(0, 0, 756, 672))
		draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{176, 21, 25, 255}), image.Point{}, draw.Src)
		for side, y := range []int{tc.left, tc.right} {
			if y == 0 {
				continue
			}
			for x := 88 + side*378; x < 290+side*378; x += 6 {
				draw.Draw(img, image.Rect(x, y, x+6, y+20), image.Black, image.Point{}, draw.Src)
				draw.Draw(img, image.Rect(x+2, y+2, x+4, y+18), image.White, image.Point{}, draw.Src)
			}
		}
		var pair bytes.Buffer
		if err := jpeg.Encode(&pair, img, &jpeg.Options{Quality: 90}); err != nil {
			t.Fatal(err)
		}
		moved, err := subtitleMoved(pair.Bytes())
		if err != nil || moved != tc.moved {
			t.Fatalf("%+v got %v %v", tc, moved, err)
		}
	}
	if _, err := subtitleMoved([]byte("invalid")); err == nil {
		t.Fatal("corrupt pair accepted")
	}
}

func TestReplicaReviewImageRejectsMissingAndUncertainProof(t *testing.T) {
	store := &editHitTestStore{items: map[string]editHitTestStoreItem{}}
	for _, key := range []string{"source", "product", "still"} {
		store.items[key] = editHitTestStoreItem{data: makeEditHitTestPNG(t), kind: "image", mime: "image/png"}
	}
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := decodeHitRequest(t, r)
		if rec.images != 3 || len(rec.frames) != 1 || !bytes.Contains(rec.rawBody, []byte("只换包装")) {
			t.Error("missing image or instruction")
		}
		reply := `{"results":[{"frame":1,"hit":true,"reason":"无法确认"}]}`
		if count.Add(1) == 2 {
			reply = `{"results":[{"frame":1,"hit":false,"reason":"通过"}]}`
		}
		_, _ = io.WriteString(w, encodeHitChatResponse(t, reply))
	}))
	defer server.Close()
	detector, err := NewQwenEditHitDetector(editHitTestModels{endpoint: server.URL, secret: "fixture"}, store)
	if err != nil {
		t.Fatal(err)
	}
	detector.Client = server.Client()
	review := func(owner, id string) (EditReviewResult, error) {
		return detector.ReviewReplicaImage(context.Background(), owner, "source", "product", id, "只换包装")
	}
	if _, err := review("user-b", "still"); err == nil {
		t.Fatal("foreign frame accepted")
	}
	if _, err := review("user-a", "product"); err == nil {
		t.Fatal("product reused for candidate")
	}
	if _, err := review("user-a", "missing"); err == nil || count.Load() != 0 {
		t.Fatal("incomplete review reached model")
	}
	var wide bytes.Buffer
	if err := jpeg.Encode(&wide, image.NewGray(image.Rect(0, 0, 160, 90)), nil); err != nil {
		t.Fatal(err)
	}
	store.items["wide"] = editHitTestStoreItem{data: wide.Bytes(), kind: "image", mime: "image/jpeg"}
	if result, err := review("user-a", "wide"); err != nil || result.Passed || len(result.Issues) != 1 || count.Load() != 0 {
		t.Fatalf("unexpected aspect review %+v %v", result, err)
	}
	if result, err := review("user-a", "still"); err != nil || result.Passed || len(result.Issues) != 1 {
		t.Fatalf("uncertain result %+v %v", result, err)
	}
	if result, err := review("user-a", "still"); err != nil || !result.Passed || count.Load() != 2 {
		t.Fatalf("verified result %+v %v", result, err)
	}
}
