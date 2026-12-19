package commerce

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// TextCompleter is the narrow text-model boundary used by planning, hook
// suggestions and transcript alignment. The hosted server adapts its managed
// DeepSeek transport to this interface and tests inject fakes.
type TextCompleter interface {
	Complete(ctx context.Context, systemPrompt, userPrompt string) (string, error)
}

var (
	ErrLLMUnavailable = errors.New("llm_unavailable")
	ErrPlanGeneration = errors.New("plan_generation_failed")
	ErrHookGeneration = errors.New("hook_generation_failed")
	ErrShotNotFound   = errors.New("shot_not_found")
)

var hookStyleLabels = map[string]string{
	"anime":         "动漫风",
	"live_contrast": "真人强反差",
	"3d_visual":     "3D 成分可视化",
	"promo_hook":    "强促销钩子",
}

const plannerSystemPrompt = `你是资深抖音电商短视频编导与投流素材策划。你只输出一个严格的 JSON 对象，不要输出 Markdown 代码块、解释或多余文字。
JSON 必须包含 profile 与 scriptPlan 两个字段，字段名使用 camelCase：
{
  "profile": {
    "targetAudience": ["目标人群"],
    "coreSellingPoints": ["核心卖点"],
    "mustMentionMechanism": ["必提机制"],
    "mustMentionPrice": ["必提价格/优惠"],
    "creatorPersona": "达人人设",
    "forbiddenWords": ["禁用/敏感词"]
  },
  "scriptPlan": {
    "summary": "基于飞书/商品文档与卖点的简短文字总结",
    "oralScript": "一段式完整口播稿：开头钩子 → 痛点 → 核心机制 → 质地/体验 → 效果 → 引导直播间，自然连贯可直接照读",
    "strategySummary": "整体策略摘要",
    "shootPrep": {
      "scenes": ["拍摄场景"],
      "outfits": ["穿搭"],
      "lighting": ["灯光参数，含色温/补光位置/强度"],
      "phoneSettings": ["手机拍摄参数，含分辨率/帧率/焦段/曝光"],
      "audio": ["收音方案"],
      "props": ["道具清单"]
    },
    "complianceTips": ["投流合规提示，避免绝对化、医疗功效与虚假宣传"],
    "publishCopies": ["发布文案 1", "发布文案 2", "发布文案 3", "发布文案 4", "发布文案 5"],
    "topics": {
      "required": ["必带话题"],
      "optional": ["可选话题"]
    },
    "versions": [
      {
        "id": "v1",
        "name": "方向名称",
        "angle": "切入角度",
        "summary": "版本摘要",
        "durationSec": 35,
        "shots": [
          {
            "label": "镜头标签",
            "durationSec": 3,
            "cameraNote": "景别与运镜",
            "actionNote": "动作与画面",
            "spokenText": "口播文案",
            "overlayText": "花字/字幕重点",
            "soundEffect": "音效或配乐提示",
            "certificateNote": "证书/检测报告出现位置，没有则留空"
          }
        ]
      }
    ]
  }
}
要求：
1. versions 必须根据商品类目与特征自适应给出恰好 3 套差异化方向脚本；美妆护肤类默认使用「机制向」「养肤向」「遮瑕向」三个方向，其他类目按商品特征生成 3 个有区分度的方向，不能只换标题。
2. oralScript 必须是一段式连贯口播稿，覆盖开头钩子、痛点、核心机制、质地/体验、效果与引导直播间；publishCopies 必须恰好 5 条可直接发布的中文文案，各有不同切入；topics 必须给出必带话题与可选话题；summary 用 2–4 句总结文档与核心要求。
3. 每套版本 4–8 个镜头，首镜必须抓人，尾镜必须明确引导成交；口播自然口语化；涉及证书/检测报告时在 certificateNote 标明出现位置。
4. 严格遵守广告合规，不使用“最”“第一”“根治”“治愈”等绝对化或医疗承诺用语。
5. 所有内容使用中文，时长单位为秒。`

// plannerDirectionHint tells the model which adaptive directions to produce.
// Beauty/skincare goods use the confirmed mechanism/skincare/coverage trio;
// all other categories adapt from their own attributes.
func plannerDirectionHint(goods GoodsInfo) string {
	probe := strings.ToLower(strings.Join(append([]string{goods.Category, goods.Title, goods.ShortTitle, goods.VideoDesc}, goods.CommentTags...), " "))
	for _, keyword := range []string{"美妆", "护肤", "彩妆", "化妆品", "精华", "面霜", "乳液", "粉底", "遮瑕", "口红", "唇釉", "面膜", "防晒", "眼影", "腮红"} {
		if strings.Contains(probe, keyword) {
			return "美妆护肤类：默认按「机制向」「养肤向」「遮瑕向」三个方向生成差异化脚本。"
		}
	}
	return "非美妆类目：请根据商品类目与卖点自适应生成 3 个差异化方向（例如实用场景向、性价比/机制向、对比测评向等），不要套用美妆专属方向。"
}

func compactGoodsForPrompt(goods GoodsInfo) string {
	summary := map[string]any{
		"productId":     goods.ProductID,
		"title":         goods.Title,
		"shortTitle":    goods.ShortTitle,
		"category":      goods.Category,
		"salePrice":     goods.SalePrice,
		"originalPrice": goods.OriginalPrice,
		"sold":          goods.Sold,
		"shopName":      goods.ShopName,
		"shopScore":     goods.ShopScore,
		"commentCount":  goods.CommentCount,
		"commentTags":   goods.CommentTags,
		"skus":          goods.SKUs,
		"services":      goods.Services,
		"logistics":     goods.Logistics,
		"attributes":    goods.Attributes,
		"videoDesc":     goods.VideoDesc,
		"authorName":    goods.AuthorName,
		"partial":       goods.Partial,
	}
	encoded, err := json.Marshal(summary)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

// GenerateProjectPlan asks the text model for a structured brief profile and a
// multi-version script plan. The model response must be a complete JSON object
// with validated fields; malformed or incomplete output is rejected.
func GenerateProjectPlan(ctx context.Context, llm TextCompleter, goods GoodsInfo, briefText string, profile ProductBriefProfile) (ProductBriefProfile, ScriptPlan, error) {
	if llm == nil {
		return ProductBriefProfile{}, ScriptPlan{}, ErrLLMUnavailable
	}
	brief := NormalizeBriefText(briefText)
	if runes := []rune(brief); len(runes) > 6000 {
		brief = string(runes[:6000])
	}
	profileJSON, _ := json.Marshal(profile)
	userPrompt := strings.Join([]string{
		"请基于以下商品信息、创作简报与已有画像，输出完整的商品画像、简短文档总结、一段式口播稿、5 条发布文案与话题，以及 3 套差异化方向短视频脚本。",
		"方向要求：" + plannerDirectionHint(goods),
		"商品信息：" + compactGoodsForPrompt(goods),
		"创作简报：" + brief,
		"已有画像：" + string(profileJSON),
	}, "\n")
	raw, err := llm.Complete(ctx, plannerSystemPrompt, userPrompt)
	if err != nil {
		return ProductBriefProfile{}, ScriptPlan{}, fmt.Errorf("%w: %v", ErrPlanGeneration, err)
	}
	var payload struct {
		Profile    ProductBriefProfile `json:"profile"`
		ScriptPlan ScriptPlan          `json:"scriptPlan"`
	}
	if err := decodeLLMJSON(raw, &payload); err != nil {
		return ProductBriefProfile{}, ScriptPlan{}, fmt.Errorf("%w: %v", ErrPlanGeneration, err)
	}
	merged := mergeProfile(profile, payload.Profile)
	plan := payload.ScriptPlan
	normalizeScriptPlan(&plan)
	if err := validatePlan(merged, plan); err != nil {
		return ProductBriefProfile{}, ScriptPlan{}, fmt.Errorf("%w: %v", ErrPlanGeneration, err)
	}
	return merged, plan, nil
}

func mergeProfile(fallback, generated ProductBriefProfile) ProductBriefProfile {
	out := generated
	if strings.TrimSpace(out.ProductName) == "" {
		out.ProductName = strings.TrimSpace(fallback.ProductName)
	} else {
		out.ProductName = strings.TrimSpace(out.ProductName)
	}
	if strings.TrimSpace(out.PromoMechanism) == "" {
		out.PromoMechanism = strings.TrimSpace(fallback.PromoMechanism)
	} else {
		out.PromoMechanism = strings.TrimSpace(out.PromoMechanism)
	}
	if len(out.TargetAudience) == 0 {
		out.TargetAudience = append([]string(nil), fallback.TargetAudience...)
	}
	if len(out.CoreSellingPoints) == 0 {
		out.CoreSellingPoints = append([]string(nil), fallback.CoreSellingPoints...)
	}
	if len(out.MustMentionMechanism) == 0 {
		out.MustMentionMechanism = append([]string(nil), fallback.MustMentionMechanism...)
	}
	if len(out.MustMentionPrice) == 0 {
		out.MustMentionPrice = append([]string(nil), fallback.MustMentionPrice...)
	}
	if strings.TrimSpace(out.CreatorPersona) == "" {
		out.CreatorPersona = strings.TrimSpace(fallback.CreatorPersona)
	} else {
		out.CreatorPersona = strings.TrimSpace(out.CreatorPersona)
	}
	if len(out.ForbiddenWords) == 0 {
		out.ForbiddenWords = append([]string(nil), fallback.ForbiddenWords...)
	}
	out.TargetAudience = cleanStringList(out.TargetAudience)
	out.CoreSellingPoints = cleanStringList(out.CoreSellingPoints)
	out.MustMentionMechanism = cleanStringList(out.MustMentionMechanism)
	out.MustMentionPrice = cleanStringList(out.MustMentionPrice)
	out.ForbiddenWords = cleanStringList(out.ForbiddenWords)
	return out
}

func normalizeScriptPlan(plan *ScriptPlan) {
	plan.Summary = strings.TrimSpace(plan.Summary)
	plan.OralScript = strings.TrimSpace(plan.OralScript)
	plan.StrategySummary = strings.TrimSpace(plan.StrategySummary)
	plan.ComplianceTips = cleanStringList(plan.ComplianceTips)
	plan.PublishCopies = cleanStringList(plan.PublishCopies)
	plan.Topics.Required = cleanStringList(plan.Topics.Required)
	plan.Topics.Optional = cleanStringList(plan.Topics.Optional)
	for index := range plan.Versions {
		version := &plan.Versions[index]
		version.Name = strings.TrimSpace(version.Name)
		version.Angle = strings.TrimSpace(version.Angle)
		version.Summary = strings.TrimSpace(version.Summary)
		if strings.TrimSpace(version.ID) == "" {
			version.ID = fmt.Sprintf("version-%d", index+1)
		}
		total := 0
		for shotIndex := range version.Shots {
			shot := &version.Shots[shotIndex]
			shot.Label = strings.TrimSpace(shot.Label)
			shot.CameraNote = strings.TrimSpace(shot.CameraNote)
			shot.ActionNote = strings.TrimSpace(shot.ActionNote)
			shot.SpokenText = strings.TrimSpace(shot.SpokenText)
			shot.OverlayText = strings.TrimSpace(shot.OverlayText)
			shot.SoundEffect = strings.TrimSpace(shot.SoundEffect)
			shot.CertificateNote = strings.TrimSpace(shot.CertificateNote)
			if shot.Label == "" {
				shot.Label = fmt.Sprintf("镜头 %d", shotIndex+1)
			}
			total += shot.DurationSec
		}
		if version.DurationSec <= 0 {
			version.DurationSec = total
		}
	}
}

func validatePlan(profile ProductBriefProfile, plan ScriptPlan) error {
	if len(profile.TargetAudience) == 0 || len(profile.CoreSellingPoints) == 0 || strings.TrimSpace(profile.CreatorPersona) == "" {
		return errors.New("商品画像缺少目标人群、核心卖点或达人人设")
	}
	if strings.TrimSpace(plan.Summary) == "" {
		return errors.New("缺少文档总结")
	}
	if strings.TrimSpace(plan.OralScript) == "" {
		return errors.New("缺少一段式口播稿")
	}
	if strings.TrimSpace(plan.StrategySummary) == "" {
		return errors.New("缺少整体策略摘要")
	}
	if len(plan.ShootPrep.Scenes) == 0 && len(plan.ShootPrep.Outfits) == 0 && len(plan.ShootPrep.Lighting) == 0 &&
		len(plan.ShootPrep.PhoneSettings) == 0 && len(plan.ShootPrep.Audio) == 0 && len(plan.ShootPrep.Props) == 0 {
		return errors.New("缺少拍摄准备信息")
	}
	if len(plan.ComplianceTips) == 0 {
		return errors.New("缺少投流合规提示")
	}
	if len(plan.PublishCopies) != 5 {
		return errors.New("发布文案必须恰好 5 条")
	}
	if len(plan.Topics.Required) == 0 {
		return errors.New("缺少必带话题")
	}
	if len(plan.Versions) != 3 {
		return errors.New("必须生成 3 套差异化方向脚本")
	}
	for index, version := range plan.Versions {
		if version.Name == "" || version.Summary == "" {
			return fmt.Errorf("第 %d 套脚本缺少名称或摘要", index+1)
		}
		if version.DurationSec <= 0 || len(version.Shots) == 0 {
			return fmt.Errorf("第 %d 套脚本缺少时长或镜头", index+1)
		}
		for shotIndex, shot := range version.Shots {
			if shot.DurationSec <= 0 {
				return fmt.Errorf("第 %d 套脚本第 %d 镜缺少时长", index+1, shotIndex+1)
			}
			if shot.Label == "" || (shot.SpokenText == "" && shot.ActionNote == "") {
				return fmt.Errorf("第 %d 套脚本第 %d 镜缺少标签或内容", index+1, shotIndex+1)
			}
		}
	}
	return nil
}

func cleanStringList(values []string) []string {
	result := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		result = append(result, trimmed)
	}
	return result
}

// BuildStoryboardFromScript converts one script version into storyboard shots
// ordered by shot number and assigns hook/intro/proof/cta sections by position.
func BuildStoryboardFromScript(version ScriptVersion, goods *GoodsInfo) []StoryboardShot {
	shots := make([]StoryboardShot, 0, len(version.Shots))
	total := len(version.Shots)
	hasProductImage := goods != nil && (len(goods.Images) > 0 || strings.TrimSpace(goods.MainImage) != "")
	for index, source := range version.Shots {
		section := sectionForShotIndex(index, total)
		label := strings.TrimSpace(source.Label)
		if label == "" {
			label = fmt.Sprintf("镜头 %d", index+1)
		}
		duration := source.DurationSec
		if duration <= 0 {
			duration = 3
		}
		slotType := "live_action"
		if section == "proof" && hasProductImage {
			slotType = "product_pip"
		}
		shots = append(shots, StoryboardShot{
			ID:            fmt.Sprintf("shot-%d", index+1),
			Order:         index + 1,
			Section:       section,
			Label:         label,
			DurationSec:   duration,
			CameraNote:    strings.TrimSpace(source.CameraNote),
			ActionNote:    strings.TrimSpace(source.ActionNote),
			SpokenText:    strings.TrimSpace(source.SpokenText),
			OverlayText:   strings.TrimSpace(source.OverlayText),
			SoundEffect:   strings.TrimSpace(source.SoundEffect),
			SlotType:      slotType,
			AISuggestions: []HookSuggestion{},
			Candidates:    []SlotAssetCandidate{},
		})
	}
	return shots
}

func sectionForShotIndex(index, total int) string {
	if total <= 1 || index == 0 {
		return "hook"
	}
	if index == total-1 {
		return "cta"
	}
	if total >= 4 && index == 1 {
		return "intro"
	}
	return "proof"
}

// GenerateHookSuggestions asks the text model for stylized visual hook
// alternatives (anime, live-action contrast, 3D visualization, promo hook) for
// one storyboard shot, each with a prompt usable by Seedance / GPT-Image.
func GenerateHookSuggestions(ctx context.Context, llm TextCompleter, project CommerceProject, shotID string) ([]HookSuggestion, error) {
	if llm == nil {
		return nil, ErrLLMUnavailable
	}
	shot, found := findStoryboardShot(project.Storyboard, shotID)
	if !found {
		return nil, ErrShotNotFound
	}
	profileJSON, _ := json.Marshal(project.Profile)
	shotJSON, _ := json.Marshal(shot)
	systemPrompt := `你是抖音电商短视频的视觉钩子导演。只输出一个严格的 JSON 数组，不要输出 Markdown 代码块或解释。
数组包含 3–4 个对象，每个对象字段：
{"id":"","style":"anime|live_contrast|3d_visual|promo_hook","styleLabel":"风格中文名","title":"方案标题","reason":"适用原因","mediaKind":"image|video","prompt":"可直接用于 Seedance 或 GPT-Image 的中文视觉生成提示词","durationSec":3}
风格必须覆盖：anime（动漫风）、live_contrast（真人强反差）、3d_visual（3D 成分可视化）、promo_hook（强促销钩子）中的 3–4 种。
prompt 要写清主体、动作、场景、镜头语言、光线、画幅（竖屏 9:16）与画面文字元素，不要包含真实品牌商标或违规医疗功效表述。`
	userPrompt := strings.Join([]string{
		"商品信息：" + compactGoodsForPrompt(project.Goods),
		"商品画像：" + string(profileJSON),
		"目标镜头：" + string(shotJSON),
		"请为目标镜头生成 3–4 种风格化视觉钩子建议。",
	}, "\n")
	raw, err := llm.Complete(ctx, systemPrompt, userPrompt)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrHookGeneration, err)
	}
	payload, err := extractLLMJSONPayload(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrHookGeneration, err)
	}
	var suggestions []HookSuggestion
	if err := json.Unmarshal([]byte(payload), &suggestions); err != nil {
		var wrapper struct {
			Suggestions []HookSuggestion `json:"suggestions"`
		}
		if wrapperErr := json.Unmarshal([]byte(payload), &wrapper); wrapperErr != nil || len(wrapper.Suggestions) == 0 {
			return nil, fmt.Errorf("%w: 建议 JSON 无法解析", ErrHookGeneration)
		}
		suggestions = wrapper.Suggestions
	}
	if len(suggestions) == 0 {
		return nil, fmt.Errorf("%w: 未返回视觉钩子建议", ErrHookGeneration)
	}
	if len(suggestions) > 8 {
		suggestions = suggestions[:8]
	}
	result := make([]HookSuggestion, 0, len(suggestions))
	for index := range suggestions {
		item := suggestions[index]
		item.Style = strings.TrimSpace(item.Style)
		item.StyleLabel = strings.TrimSpace(item.StyleLabel)
		item.Title = strings.TrimSpace(item.Title)
		item.Reason = strings.TrimSpace(item.Reason)
		item.MediaKind = strings.ToLower(strings.TrimSpace(item.MediaKind))
		item.Prompt = strings.TrimSpace(item.Prompt)
		item.ID = strings.TrimSpace(item.ID)
		if item.Style == "" || item.Title == "" || item.Prompt == "" {
			return nil, fmt.Errorf("%w: 第 %d 条建议缺少风格、标题或提示词", ErrHookGeneration, index+1)
		}
		if item.StyleLabel == "" {
			if label, ok := hookStyleLabels[item.Style]; ok {
				item.StyleLabel = label
			} else {
				item.StyleLabel = item.Style
			}
		}
		if item.MediaKind == "" {
			item.MediaKind = "video"
		}
		if item.MediaKind != "image" && item.MediaKind != "video" {
			return nil, fmt.Errorf("%w: 第 %d 条建议媒体类型无效", ErrHookGeneration, index+1)
		}
		if item.DurationSec <= 0 {
			item.DurationSec = shot.DurationSec
		}
		if item.DurationSec <= 0 {
			item.DurationSec = 3
		}
		if item.DurationSec > 15 {
			item.DurationSec = 15
		}
		if item.ID == "" {
			item.ID = fmt.Sprintf("hook-%s-%d", item.Style, index+1)
		}
		result = append(result, item)
	}
	return result, nil
}

func findStoryboardShot(shots []StoryboardShot, shotID string) (StoryboardShot, bool) {
	if shotID == "" {
		for _, shot := range shots {
			if shot.Section == "hook" {
				return shot, true
			}
		}
		if len(shots) > 0 {
			return shots[0], true
		}
		return StoryboardShot{}, false
	}
	for _, shot := range shots {
		if shot.ID == shotID {
			return shot, true
		}
	}
	return StoryboardShot{}, false
}

func extractLLMJSONPayload(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", errors.New("空响应")
	}
	// Strip Markdown code fences if the model wrapped the JSON.
	if strings.HasPrefix(text, "```") {
		if newline := strings.IndexByte(text, '\n'); newline >= 0 {
			text = text[newline+1:]
		}
		if closing := strings.LastIndex(text, "```"); closing >= 0 {
			text = text[:closing]
		}
		text = strings.TrimSpace(text)
	}
	start := strings.IndexAny(text, "{[")
	if start < 0 {
		return "", errors.New("响应中没有 JSON")
	}
	opener := text[start]
	closer := byte('}')
	if opener == '[' {
		closer = ']'
	}
	depth := 0
	inString := false
	escaped := false
	for index := start; index < len(text); index++ {
		ch := text[index]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inString = false
			}
			continue
		}
		if ch == '"' {
			inString = true
			continue
		}
		if ch == opener {
			depth++
		} else if ch == closer {
			depth--
			if depth == 0 {
				return text[start : index+1], nil
			}
		}
	}
	return "", errors.New("JSON 块未闭合")
}

func decodeLLMJSON(raw string, out any) error {
	payload, err := extractLLMJSONPayload(raw)
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(payload), out); err != nil {
		return fmt.Errorf("JSON 解析失败: %w", err)
	}
	return nil
}
