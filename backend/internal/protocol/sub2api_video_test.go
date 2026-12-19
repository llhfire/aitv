package protocol

import (
	"reflect"
	"strings"
	"testing"
)

func TestSub2APIVideoApplyPlainDefaults(t *testing.T) {
	content := []any{map[string]any{"type": "text", "text": "hello"}}
	payload := map[string]any{"model": "doubao-seedance-2-5", "content": content, "text": "top-level"}
	err := ApplySub2APIVideoOptions(payload, Sub2APIVideoOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if payload["duration"] != 5 || payload["resolution"] != "720p" || payload["watermark"] != false {
		t.Fatalf("unexpected defaults: %#v", payload)
	}
	if _, ok := payload["ratio"]; ok {
		t.Fatalf("ratio should be omitted: %#v", payload)
	}
	if _, ok := payload["generate_audio"]; ok {
		t.Fatalf("generate_audio should be omitted: %#v", payload)
	}
	if _, ok := payload["omni_reference_task_type"]; ok {
		t.Fatalf("omni should be omitted: %#v", payload)
	}
	if !reflect.DeepEqual(payload["content"], content) || payload["text"] != "top-level" {
		t.Fatalf("content/text modified: %#v", payload)
	}
}

func TestSub2APIVideoDurations(t *testing.T) {
	cases := []struct {
		duration         int
		hasVideoOrAudio  bool
		wantErr          bool
		wantTextContains string
	}{
		{0, false, false, ""},
		{-1, false, false, ""},
		{5, false, false, ""},
		{30, false, false, ""},
		{4, false, true, "5-30"},
		{31, false, true, "5-30"},
		{-2, false, true, "5-30"},
		{4, true, false, ""},
		{30, true, false, ""},
		{-1, true, false, ""},
		{3, true, true, "4-30"},
		{31, true, true, "4-30"},
	}
	for _, tc := range cases {
		err := ValidateSub2APIVideoDuration(tc.duration, tc.hasVideoOrAudio)
		if tc.wantErr && err == nil {
			t.Errorf("Validate(%d,%v): expected error", tc.duration, tc.hasVideoOrAudio)
			continue
		}
		if !tc.wantErr && err != nil {
			t.Errorf("Validate(%d,%v): unexpected error: %v", tc.duration, tc.hasVideoOrAudio, err)
			continue
		}
		if tc.wantErr {
			msg := err.Error()
			if !strings.Contains(msg, tc.wantTextContains) || strings.Contains(msg, "http") {
				t.Errorf("unsafe/unclear error: %q", msg)
			}
		}
	}

	payload := map[string]any{}
	if err := ApplySub2APIVideoOptions(payload, Sub2APIVideoOptions{Duration: 4, ImageCount: 2}); err == nil {
		t.Fatal("expected pure image duration 4 to fail")
	}
	if err := ApplySub2APIVideoOptions(payload, Sub2APIVideoOptions{Duration: 31, VideoCount: 1}); err == nil || !strings.Contains(err.Error(), "4-30") {
		t.Fatalf("expected 4-30 error, got %v", err)
	}
	if err := ApplySub2APIVideoOptions(payload, Sub2APIVideoOptions{Duration: 0, VideoCount: 1}); err != nil || payload["duration"] != 5 {
		t.Fatalf("expected default 5, got %v payload=%#v", err, payload)
	}
}

func TestSub2APIVideoReferenceAndPureImage(t *testing.T) {
	// reference with video/audio sends omni
	payload := map[string]any{}
	if err := ApplySub2APIVideoOptions(payload, Sub2APIVideoOptions{Mode: "reference", VideoCount: 1, AudioCount: 1, Duration: -1, Ratio: "9:16", Resolution: "1080p", GenerateAudio: boolPtr(true)}); err != nil {
		t.Fatal(err)
	}
	if payload["omni_reference_task_type"] != "reference" || payload["duration"] != -1 || payload["ratio"] != "9:16" || payload["resolution"] != "1080p" || payload["generate_audio"] != true || payload["watermark"] != false {
		t.Fatalf("unexpected reference payload: %#v", payload)
	}

	// reference with only images: no omni, max 10
	payload = map[string]any{}
	if err := ApplySub2APIVideoOptions(payload, Sub2APIVideoOptions{Mode: "reference", ImageCount: 10, Ratio: "adaptive"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := payload["omni_reference_task_type"]; ok {
		t.Fatalf("pure images must not set omni: %#v", payload)
	}
	if _, ok := payload["ratio"]; ok {
		t.Fatalf("adaptive ratio must be omitted for normal generation: %#v", payload)
	}
	if err := ApplySub2APIVideoOptions(map[string]any{}, Sub2APIVideoOptions{ImageCount: 11}); err == nil {
		t.Fatal("expected 11 images to fail")
	}
}

func TestSub2APIVideoEdit(t *testing.T) {
	payload := map[string]any{}
	err := ApplySub2APIVideoOptions(payload, Sub2APIVideoOptions{Mode: "edit", VideoCount: 1, ImageCount: 1, Duration: 8, Ratio: "16:9", Resolution: "4k", GenerateAudio: boolPtr(true)})
	if err != nil {
		t.Fatal(err)
	}
	if payload["omni_reference_task_type"] != "edit" || payload["duration"] != -1 || payload["ratio"] != "adaptive" || payload["resolution"] != "720p" || payload["watermark"] != false || payload["generate_audio"] != true {
		t.Fatalf("unexpected edit payload: %#v", payload)
	}
	if err := ApplySub2APIVideoOptions(map[string]any{}, Sub2APIVideoOptions{Mode: "edit", VideoCount: 2}); err == nil {
		t.Fatal("expected edit with 2 videos to fail")
	}
	if err := ApplySub2APIVideoOptions(map[string]any{}, Sub2APIVideoOptions{Mode: "edit"}); err == nil {
		t.Fatal("expected edit with 0 videos to fail")
	}
}

func TestSub2APIVideoValidationAndAudio(t *testing.T) {
	// resolutions
	for _, res := range []string{"720p", "1080p", "1k", "2k", "4k", "1080P", ""} {
		if err := ApplySub2APIVideoOptions(map[string]any{}, Sub2APIVideoOptions{Resolution: res}); err != nil {
			t.Errorf("resolution %q should be accepted: %v", res, err)
		}
	}
	for _, res := range []string{"480p", "360p", "8k"} {
		if err := ApplySub2APIVideoOptions(map[string]any{}, Sub2APIVideoOptions{Resolution: res}); err == nil {
			t.Errorf("resolution %q should be rejected", res)
		}
	}
	// ratios
	for r := range sub2APIVideoRatios {
		if err := ApplySub2APIVideoOptions(map[string]any{}, Sub2APIVideoOptions{Ratio: r}); err != nil {
			t.Errorf("ratio %q should be accepted: %v", r, err)
		}
	}
	if err := ApplySub2APIVideoOptions(map[string]any{}, Sub2APIVideoOptions{Ratio: "5:4"}); err == nil {
		t.Fatal("expected invalid ratio to fail")
	}
	// generate_audio false must error and not mutate
	payload := map[string]any{"duration": 5}
	if err := ApplySub2APIVideoOptions(payload, Sub2APIVideoOptions{Duration: 8, GenerateAudio: boolPtr(false)}); err == nil {
		t.Fatal("expected generate_audio=false to fail")
	}
	if payload["duration"] != 5 {
		t.Fatalf("payload should not be modified on error: %#v", payload)
	}
	// invalid mode
	if err := ApplySub2APIVideoOptions(map[string]any{}, Sub2APIVideoOptions{Mode: "weird"}); err == nil {
		t.Fatal("expected invalid mode to fail")
	}
}

func boolPtr(v bool) *bool { return &v }
