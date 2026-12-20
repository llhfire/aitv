package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestDramaShotsMapReferencesAndSpeakDialogueThroughProvider(t *testing.T) {
	script := map[string]any{
		"title":   "剧情",
		"setting": "室内",
		"characters": []any{
			map[string]any{"key": "hero", "name": "主角", "persona": "坚定", "appearance": "young lead"},
			map[string]any{"key": "mentor", "name": "导师", "persona": "沉稳", "appearance": "older mentor"},
		},
		"segments": []any{
			map[string]any{"scene": "仓库", "action": "主角把产品递给导师", "cast": []string{"mentor", "hero"}, "product": true, "durationSec": 6, "dialogue": "这批货必须在今晚发走。"},
			map[string]any{"scene": "街道", "action": "主角奔跑", "cast": []string{"hero"}, "product": false, "durationSec": 6, "dialogue": ""},
		},
	}
	payload, _ := json.Marshal(map[string]any{
		"script":      script,
		"productRefs": []string{"product-a", "product-b"},
		"ratio":       "9:16",
		"operation":   "all",
	})
	e, job, p, _ := setupExecutor(t, "drama-studio", string(payload))
	composer := &testComposer{}
	e.Composer = composer
	if err := e.RunClaimed(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	byStep := map[string]StageRequest{}
	for _, call := range p.calls {
		byStep[call.Step] = call
	}
	first, ok := byStep["shot-0"]
	if !ok {
		t.Fatal("missing first shot")
	}
	wantRefs := []string{"product-a", "product-b", "resource-character-mentor", "resource-character-hero", "resource-scene"}
	assertStrings(t, "shot-0 references", first.References, wantRefs)
	for _, marker := range []string{
		"@image1 is the product; keep its packaging, logo and colors identical",
		"@image2 is the product; keep its packaging, logo and colors identical",
		"@image3 is 导师; keep the same face, hairstyle and outfit",
		"@image4 is 主角; keep the same face, hairstyle and outfit",
		"@image5 is the scene/environment",
		"The characters speak this dialogue OUT LOUD with clear audible spoken voice and natural lip-sync: 这批货必须在今晚发走。",
	} {
		if !strings.Contains(first.Prompt, marker) {
			t.Fatalf("first shot prompt missing %q: %s", marker, first.Prompt)
		}
	}
	if strings.Contains(first.Prompt, "@image6") {
		t.Fatalf("first shot invented an extra reference marker: %s", first.Prompt)
	}
	second, ok := byStep["shot-1"]
	if !ok {
		t.Fatal("missing second shot")
	}
	assertStrings(t, "shot-1 references", second.References, []string{"resource-character-hero", "resource-scene"})
	for _, marker := range []string{
		"@image1 is 主角; keep the same face, hairstyle and outfit",
		"@image2 is the scene/environment",
		"Natural ambient sound only, no spoken language or dialogue.",
	} {
		if !strings.Contains(second.Prompt, marker) {
			t.Fatalf("second shot prompt missing %q: %s", marker, second.Prompt)
		}
	}
	for _, forbidden := range []string{"@image3", "OUT LOUD", "spoken audio", "voice", "speak"} {
		if strings.Contains(second.Prompt, forbidden) {
			t.Fatalf("second shot prompt has wrong references or dialogue mode (%q): %s", forbidden, second.Prompt)
		}
	}
	if composer.calls != 1 {
		t.Fatal("shots were not composed")
	}
}

func TestDramaSameResourceCanPlayMultipleRoles(t *testing.T) {
	for _, tc := range []struct {
		name       string
		existing   DramaExisting
		cast       []string
		wantRefs   []string
		wantPrompt []string
	}{
		{
			name: "shared character image",
			existing: DramaExisting{
				Characters: map[string]string{"hero": "shared-person", "mentor": "shared-person"},
				Scene:      "shared-scene",
			},
			cast:     []string{"hero", "mentor"},
			wantRefs: []string{"shared-person", "shared-person", "shared-scene"},
			wantPrompt: []string{
				"@image1 is 主角; keep the same face, hairstyle and outfit",
				"@image2 is 导师; keep the same face, hairstyle and outfit",
				"@image3 is the scene/environment",
			},
		},
		{
			name: "scene reuses character image",
			existing: DramaExisting{
				Characters: map[string]string{"hero": "shared-person", "mentor": "shared-mentor"},
				Scene:      "shared-person",
			},
			cast:     []string{"hero", "mentor"},
			wantRefs: []string{"shared-person", "shared-mentor", "shared-person"},
			wantPrompt: []string{
				"@image1 is 主角; keep the same face, hairstyle and outfit",
				"@image2 is 导师; keep the same face, hairstyle and outfit",
				"@image3 is the scene/environment",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := map[string]any{
				"characters": []any{
					map[string]any{"key": "hero", "name": "主角"},
					map[string]any{"key": "mentor", "name": "导师"},
				},
				"segments": []any{
					map[string]any{"scene": "室内", "action": "交谈", "cast": tc.cast, "product": false, "durationSec": 6, "dialogue": ""},
				},
			}
			payload, _ := json.Marshal(map[string]any{
				"script":    script,
				"existing":  tc.existing,
				"operation": "shot",
				"target":    "0",
			})
			e, job, p, _ := setupExecutor(t, "drama-studio", string(payload))
			if err := e.RunClaimed(context.Background(), job); err != nil {
				t.Fatalf("same-image reuse rejected: %v", err)
			}
			if len(p.calls) != 1 || p.calls[0].Step != "shot-0" {
				t.Fatalf("unexpected provider calls: %+v", p.calls)
			}
			assertStrings(t, "references", p.calls[0].References, tc.wantRefs)
			for _, marker := range tc.wantPrompt {
				if !strings.Contains(p.calls[0].Prompt, marker) {
					t.Fatalf("prompt missing %q: %s", marker, p.calls[0].Prompt)
				}
			}
		})
	}
}

func TestDramaShotReferenceLimitRejectsInsteadOfDropping(t *testing.T) {
	for _, tc := range []struct {
		name      string
		castCount int
		wantErr   bool
	}{
		{"nine references accepted", 4, false},
		{"ten references rejected", 5, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			characters := make([]any, 0, tc.castCount)
			existingCharacters := map[string]string{}
			cast := make([]string, 0, tc.castCount)
			wantRefs := []string{"product-1", "product-2", "product-3", "product-4"}
			for i := 0; i < tc.castCount; i++ {
				key := fmt.Sprintf("char_%d", i)
				characters = append(characters, map[string]any{"key": key, "name": fmt.Sprintf("角色%d", i+1)})
				existingCharacters[key] = "existing-" + key
				cast = append(cast, key)
				wantRefs = append(wantRefs, "existing-"+key)
			}
			wantRefs = append(wantRefs, "existing-scene")
			script := map[string]any{
				"characters": characters,
				"segments": []any{
					map[string]any{"scene": "广场", "action": "展示产品", "cast": cast, "product": true, "durationSec": 6, "dialogue": "看这里。"},
				},
			}
			payload, _ := json.Marshal(map[string]any{
				"script":      script,
				"productRefs": []string{"product-1", "product-2", "product-3", "product-4"},
				"existing":    DramaExisting{Characters: existingCharacters, Scene: "existing-scene"},
				"operation":   "shot",
				"target":      "0",
			})
			e, job, p, c := setupExecutor(t, "drama-studio", string(payload))
			err := e.RunClaimed(context.Background(), job)
			if tc.wantErr {
				if !errors.Is(err, ErrDefiniteFailure) {
					t.Fatalf("expected definite failure, got %v", err)
				}
				if len(p.calls) != 0 || c.reserved != 0 {
					t.Fatalf("over-limit shot was submitted or charged: calls=%d reserved=%d", len(p.calls), c.reserved)
				}
				saved, getErr := e.Queue.Get(context.Background(), "user-a", job.ID)
				if getErr != nil || saved.Status != "failed" {
					t.Fatalf("job state = %+v err=%v", saved, getErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(p.calls) != 1 {
				t.Fatalf("expected one shot call, got %d", len(p.calls))
			}
			assertStrings(t, "references", p.calls[0].References, wantRefs)
			if !strings.Contains(p.calls[0].Prompt, "@image9 is the scene/environment") {
				t.Fatalf("missing final reference marker: %s", p.calls[0].Prompt)
			}
		})
	}
}

func assertStrings(t *testing.T, label string, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", label, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
	}
}
