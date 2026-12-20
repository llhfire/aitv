package oneclick

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"testing"
)

func TestReplicaPartCropChoosesVisibleMarkAndPreservesContext(t *testing.T) {
	tr, err := parseReplicaTracking(trackingPair, 3)
	if err != nil {
		t.Fatal(err)
	}
	tr.Parts = []ReplicaPart{
		{ID: 1, Name: "盖面", Color: "蓝色", Material: "哑光", Print: "Dirovo", Box: []int{510, 200, 930, 700}, Seen: []int{1, 3}},
		{ID: 2, Name: "织带", Color: "白色", Material: "编织", Print: "竖排花西子", Box: []int{10, 300, 100, 560}, Seen: []int{1}},
		{ID: 1, Name: "侧面", Color: "白色", Material: "光滑", Print: "无印字", Box: []int{20, 20, 60, 100}, Seen: []int{1, 2, 3}},
	}
	p, ok := tr.FeaturedPart(1)
	if !ok || p.Name != "织带" {
		t.Fatal(p)
	}
	if _, ok := tr.FeaturedPart(2); ok {
		t.Fatal("occluded or unprinted crop")
	}
	if v, ok := tr.FeaturedPart(3); !ok || v.Name != "盖面" {
		t.Fatal(v)
	}
	red, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	store := &replicaMediaStore{newLongComposeStore(), &editHitTestStore{items: map[string]editHitTestStoreItem{"pack": detailTestImage(t, 400, red, blue)}}}
	c := &TOSComposer{store: store, root: t.TempDir()}
	ctx := context.Background()
	if _, err = c.ReplicaPartCrop(ctx, "other", "job", "pack", p); err == nil {
		t.Fatal("foreign reference accepted")
	}
	for _, box := range [][]int{nil, {0, 0, 1000, 1000}, {1, 3, 5, 5}, {500, 5, 900, 1001}, {2, 1, 5}} {
		bad := p
		bad.Box = box
		if _, err = c.ReplicaPartCrop(ctx, "user-a", "job", "pack", bad); err == nil {
			t.Fatal("invalid print box accepted", box)
		}
	}
	id, err := c.ReplicaPartCrop(ctx, "user-a", "job", "pack", p)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(store.images.items[id].data))
	if err != nil {
		t.Fatal(err)
	}
	region := partRegion(image.Rect(0, 0, 400, 400), [4]int(p.Box))
	if !image.Rect(4, 120, 40, 224).In(region) || region.Dx() < 130 || region.Dy() < 130 || region.Max.X > 200 {
		t.Fatal("lost context", region)
	}
	b := img.Bounds()
	if b.Dx()*region.Dy()-b.Dy()*region.Dx() > region.Dx() || b.Dy()*region.Dx()-b.Dx()*region.Dy() > region.Dx() {
		t.Fatal("distorted reference", b, region)
	}
	if got := color.RGBAModel.Convert(img.At(b.Dx()/2, b.Dy()/2)); got != red {
		t.Fatal("wrong part", got)
	}
	if next, e := c.ReplicaPartCrop(ctx, "user-a", "job", "pack", p); e != nil || next != id {
		t.Fatal("unstable crop id", e)
	}
}

func TestReplicaPartSentAsThirdImageReference(t *testing.T) {
	for _, name := range []string{"gptfree-pool/gpt-image-2.6", "doubao-seedream-5-0-pro"} {
		t.Run(name, func(t *testing.T) {
			s, assets := openAIFixture(t)
			sent := 0
			s.client.Transport = openAITransport(func(r *http.Request) (*http.Response, error) {
				sent++
				if isOpenAIMultipartImageEditModel(name) {
					if err := r.ParseMultipartForm(maxImageBytes); err != nil {
						t.Fatal(err)
					}
					files := r.MultipartForm.File["image"]
					if len(files) != 3 || files[2].Filename != "ref-3.png" {
						t.Fatal("missing third image")
					}
				} else {
					var payload struct {
						Image []string `json:"image"`
					}
					if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Image) != 3 {
						t.Fatal("missing signed image", err)
					}
				}
				return openAIResponse(fmt.Sprintf(`{"data":[{"b64_json":%q}]}`, base64.StdEncoding.EncodeToString(assets.image))), nil
			})
			req := requestStage("image_edit")
			req.Model.Model = name
			req.References = []string{"reference", "reference2", "output"}
			if _, err := s.Submit(context.Background(), req); err != nil || sent != 1 {
				t.Fatal("third input rejected", err, sent)
			}
		})
	}
}

func TestReplicaRimDoesNotExposePrintedFront(t *testing.T) {
	tr, err := parseReplicaTracking(trackingPair, 3)
	if err != nil {
		t.Fatal(err)
	}
	tr.Parts = []ReplicaPart{
		{ID: 1, Name: "外盖", Color: "白色", Material: "亮面", Print: "中央品牌", Box: []int{150, 280, 720, 720}, Seen: []int{1, 3}, PrintSeen: []int{3}},
		{ID: 2, Name: "背面", Color: "未知", Material: "未知", Print: "未知", Seen: []int{1}},
	}
	if err := tr.Validate(3); err != nil {
		t.Fatal(err)
	}
	if _, ok := tr.FeaturedPart(1); ok {
		t.Fatal("crop on hidden mark")
	}
	if _, ok := tr.FeaturedPart(3); !ok {
		t.Fatal("missing visible mark")
	}
	if got := (ReplicaDetailRequest{Tracks: tr.Frames, Parts: tr.Parts}).partCloseups()[0]; got != 3 {
		t.Fatal(got)
	}
	tr.Parts[0].PrintSeen = []int{2}
	if tr.Validate(3) == nil {
		t.Fatal("print present on absent part")
	}
	tr.Parts[0].PrintSeen = nil
	tr.Frames[0].Items[0].Face = "倾斜仅露盖缘"
	if _, ok := tr.FeaturedPart(1); ok {
		t.Fatal("crop on visible edge")
	}
}
