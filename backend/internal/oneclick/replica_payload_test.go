package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/protocol"
)

type sceneAssets struct{ editAssets }

func (a *sceneAssets) ReferenceURL(ctx context.Context, owner, id string) (string, error) {
	if owner == "user-a" && id == "scene" {
		return "https://tos.example.test/scene", nil
	}
	return a.editAssets.ReferenceURL(ctx, owner, id)
}

func TestReplicaProviderUsesOneClipAndTwoImages(t *testing.T) {
	for _, videoProtocol := range []string{"", protocol.Sub2APIVideoProtocol} {
		calls := 0
		c := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			var body struct {
				Mode     string `json:"omni_reference_task_type"`
				Duration int
				Ratio    string
				Content  []struct {
					Role  string
					Image struct{ URL string } `json:"image_url"`
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Content) != 4 || body.Mode != "reference" || body.Duration != 4 || body.Ratio != "9:16" ||
				body.Content[1].Role != "reference_video" || body.Content[2].Role != "reference_image" || body.Content[3].Role != "reference_image" || !strings.HasSuffix(body.Content[2].Image.URL, "/image") || !strings.HasSuffix(body.Content[3].Image.URL, "/scene") {
				t.Fatalf("payload %+v err=%v", body, err)
			}
			return seedanceResponse(r, 200, `{"id":"video-abc"}`), nil
		})}
		p := &Seedance{assets: &sceneAssets{}, modelHTTP: c, validate: func(context.Context, string) error { return nil }}
		req := StageRequest{Owner: "user-a", Kind: "ad-reference", Step: "replica-video-01", IdempotencyKey: "job:replica-video-01", SourceVideo: "video", Prompt: "同场景替换", References: []string{"video", "image", "scene"}, Duration: 4, Ratio: "9:16", Resolution: "720p", Input: json.RawMessage(`{"referenceMode":"replica","referenceVideo":"original","productRefs":["image"]}`), BeforeSend: func(context.Context) error { return nil }, Model: ResolvedModel{Stage: "video_generate", Model: creativestudio.ManagedVideoStandard, Version: 1, Endpoint: "https://provider.example/api/v3", Secret: "fixture", VideoProtocol: videoProtocol}}
		if _, err := p.Submit(context.Background(), req); err != nil || calls != 1 {
			t.Fatal(err, calls)
		}
		for _, variant := range []string{"flash", "source", "image"} {
			bad := req
			switch variant {
			case "flash":
				bad.Model.Model = creativestudio.ManagedVideoFlash
			case "source":
				bad.SourceVideo = "original"
			case "image":
				bad.References = bad.References[:2]
			}
			if _, err := p.Submit(context.Background(), bad); !errors.Is(err, ErrDefiniteFailure) || calls != 1 {
				t.Fatal(variant, err, calls)
			}
		}
	}
}
