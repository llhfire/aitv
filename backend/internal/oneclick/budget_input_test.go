package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestQuoteValidatesInputsBeforeReserving(t *testing.T) {
	tests := []struct {
		name, kind, input string
		valid             bool
	}{
		{"skit-no-video", "ad-skit", `{"plan":{"productImagePrompt":"产品"}}`, false},
		{"skit-no-image", "ad-skit", `{"plan":{"videoPrompt":"画面"}}`, false},
		{"skit-refs", "ad-skit", `{"productRefs":["p"],"plan":{"videoPrompt":"画面"}}`, true},
		{"skit-video-too-long", "ad-skit", `{"productRefs":["p"],"plan":{"videoPrompt":"` + strings.Repeat("x", 12001) + `"}}`, false},
		{"marketing-empty-video", "marketing-studio", `{"existingImage":"img","videoPrompt":" "}`, false},
		{"marketing-no-image-prompt", "marketing-studio", `{"videoPrompt":"视频"}`, false},
		{"marketing-existing", "marketing-studio", `{"existingImage":"img","videoPrompt":"视频"}`, true},
		{"marketing-new", "marketing-studio", `{"promptOverride":"首帧","videoPrompt":"视频"}`, true},
		{"reference-missing-note", "ad-reference", `{"referenceVideo":"v","avatarRef":"a","productNote":" "}`, false},
		{"reference-extra-note", "ad-reference", `{"referenceVideo":"v","avatarRef":"a","extraNote":"保留镜头"}`, true},
		{"reference-too-many", "ad-reference", `{"referenceVideo":"v","avatarRef":"a","productRefs":["p1","p2","p3","p4"],"productNote":"替换"}`, false},
		{"reference-four", "ad-reference", `{"referenceVideo":"v","avatarRef":"a","productRefs":["p1","p2","p3"],"productNote":"替换"}`, true},
		{"voice-only", "ad-reference", `{"referenceVideo":"v","newVoice":true,"voiceText":"完整配音文本"}`, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			budget, q := budgetFixture(t, 100)
			_, _, err := budget.Quote(context.Background(), "user-a", tc.kind, json.RawMessage(tc.input))
			if tc.valid && err != nil {
				t.Fatal("valid input rejected", err)
			}
			if !tc.valid && !errors.Is(err, ErrInvalid) {
				t.Fatal("invalid input accepted", err)
			}
			if balance(t, q) != 100 {
				t.Fatal("quote changed balance")
			}
			var jobs int64
			if err := q.db.Model(&Job{}).Count(&jobs).Error; err != nil || jobs != 0 {
				t.Fatal("quote created job", err)
			}
		})
	}
}
