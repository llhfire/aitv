package oneclick

import (
	"context"
	"errors"
	"testing"
)

func TestProviderRouterOnlyDispatchesExplicitSupportedStages(t *testing.T) {
	provider := &testProvider{}
	router, err := NewProviderRouter(map[string]StageProvider{"video_generate": provider})
	if err != nil {
		t.Fatal(err)
	}
	if !router.Supports("video_generate") || router.Supports("image_generate") {
		t.Fatal("incorrect support projection")
	}
	if _, err = router.Submit(context.Background(), StageRequest{Model: ResolvedModel{Stage: "image_generate"}}); !errors.Is(err, ErrDefiniteFailure) {
		t.Fatal("unconfigured stage accepted")
	}
	if _, err = router.Await(context.Background(), StageRequest{Model: ResolvedModel{Stage: "image_generate"}}, "task"); !errors.Is(err, ErrSubmissionUncertain) {
		t.Fatal("unconfigured poll accepted")
	}
}
