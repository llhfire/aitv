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
		{"reference-missing-source", "ad-reference", `{"productNote":"替换"}`, false},
		{"reference-too-many", "ad-reference", `{"referenceVideo":"v","avatarRef":"a","productRefs":["p1","p2","p3","p4"],"productNote":"替换"}`, false},
		{"reference-four", "ad-reference", `{"referenceVideo":"v","avatarRef":"a","productRefs":["p1","p2","p3"],"productNote":"替换"}`, true},
		{"voice-only", "ad-reference", `{"referenceVideo":"v","newVoice":true,"voiceText":"完整配音文本","productNote":"替换人物"}`, true},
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

type editValidatingAssets struct {
	testAssets
	err error
}

func (a editValidatingAssets) ValidateEditInput(context.Context, string, string, []string, []string) error {
	return a.err
}

func TestQuoteSurfacesEditValidationBeforeReserving(t *testing.T) {
	ctx := context.Background()
	_, q := budgetFixture(t, 100)
	input := json.RawMessage(`{"referenceVideo":"video","productNote":"删除桌上的红色杯子"}`)
	invalid := editValidatingAssets{err: &sub2APIVideoValidationError{message: "原视频时长需在 4 至 30 秒之间"}}
	budget, err := newBudgetService(q, invalid)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = budget.Quote(ctx, "user-a", "ad-reference", input); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "4 至 30 秒") {
		t.Fatalf("quote edit validation error = %v", err)
	}
	if balance(t, q) != 100 {
		t.Fatal("quote changed balance")
	}
	valid, err := newBudgetService(q, editValidatingAssets{})
	if err != nil {
		t.Fatal(err)
	}
	quote, lines, err := valid.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil || quote.Total != 10 || len(lines) != 1 || lines[0].Name != "reference-edit" || lines[0].Stage != "video_edit" {
		t.Fatalf("quote = %#v lines=%#v err=%v", quote, lines, err)
	}
}
