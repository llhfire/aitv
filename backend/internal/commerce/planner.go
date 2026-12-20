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

const plannerSystemPrompt = `你是资深抖音电商短视频编导与投流素材策划、达人拍摄执行策划。你擅长把品牌方的「对外-达人拍摄要求」brief 转化为可直接拍摄的达人口播文案脚本与达人拍摄视频执行脚本。你只输出一个严格的 JSON 对象，不要输出 Markdown 代码块、解释或多余文字。
JSON 结构（字段名严格使用 camelCase，不得省略字段）：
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
    "briefDigest": {
      "brandName": "品牌名",
      "productName": "商品名",
      "productLink": "商品链接（输入提供时填写）",
      "requiredSellingPoints": ["必提卖点（保留 brief 原文关键限定词，逐条列出）"],
      "optionalSellingPoints": ["选提卖点"],
      "mustShootShots": ["必拍镜头（逐条列出）"],
      "directions": ["拍摄方向 / 内容方向（逐条列出）"],
      "publishNotes": ["发布、话题、挂车、评论区等要求"],
      "formatSpecs": ["输出规格：画幅、时长、分辨率、帧率等"],
      "complianceRules": ["卡审点 / 规避点 / 禁用词 / 合规提醒"]
    },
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
        "name": "方案名称",
        "angle": "切入角度",
        "summary": "方案摘要",
        "durationSec": 35,
        "oralScript": "脚本一：完整达人口播文案脚本。第一人称自然口语，按镜头顺序写完整；用（动作：…）（画面：…）（花字：…）在括号内标注拍摄提示；不要写标题、分点符号或 Markdown。",
        "shots": [
          {
            "label": "镜头1｜开场钩子",
            "section": "hook",
            "durationSec": 3,
            "cameraNote": "景别、运镜与机位",
            "actionNote": "达人动作、产品展示、场景与道具",
            "spokenText": "本镜口播台词",
            "overlayText": "花字 / 字幕重点",
            "soundEffect": "音效或配乐提示",
            "certificateNote": "证书/检测报告出现位置，没有则留空",
            "slotType": "live_action",
            "aiStyle": "",
            "aiPrompt": ""
          }
        ],
        "videoSlots": [
          {
            "id": "slot-1",
            "order": 1,
            "shotNo": "与 shots[].label 完全对应",
            "section": "hook",
            "startSec": 0,
            "durationSec": 3,
            "slotType": "live_action",
            "title": "槽位标题：这一段时间轴放什么视频",
            "description": "具体说明这一段放达人实拍视频 / 商品图画中画 / AI 生成视频，以及画面内容",
            "spokenText": "该槽位口播（与分镜一致）",
            "overlayText": "该槽位花字",
            "mediaKind": "",
            "aiStyle": "",
            "aiPrompt": ""
          }
        ],
        "aiInsertions": [
          {
            "id": "ai-1",
            "slotId": "slot-1",
            "shotNo": "与 shots[].label 完全对应",
            "position": "opening_hook",
            "positionLabel": "开头钩子",
            "style": "live_contrast",
            "styleLabel": "真人强反差",
            "title": "AI 植入标题",
            "reason": "为什么在这里植入 AI 内容、承担什么转化任务",
            "prompt": "与对应 AI 槽位一致、可直接用于文生视频或图生视频的中文提示词",
            "mediaKind": "video",
            "durationSec": 3
          }
        ]
      }
    ]
  }
}
要求：
1. 先解析 brief：识别「卡审点汇总 / 规避点」「基础信息对齐」「核心卖点（必提卖点 / 选提卖点）」「拍摄要求及内容方向」「必拍镜头」「拍摄方向」「产品可视化要求」「素材跑量示例 / 方向」「注意事项 / 输出规格 / 话题」等章节。briefDigest 必须逐条保留原文关键限定，不得把选提卖点写成必提，不得编造 brief 和商品信息中不存在的认证、功效、价格、赠品或时效。
2. summary 用 2–4 句总结文档与核心要求；oralScript 必须是一段式连贯口播稿，像真实达人面对镜头说话，第一人称、短句、口语化、有情绪和场景感；覆盖开头钩子、痛点、核心机制、质地/体验、效果与引导直播间，开头 3 秒必须用痛点、反差、结果、价格机制或身份场景抓住停留，中段把必提卖点和必拍镜头自然转译成可拍画面与口播，结尾给出行动指令，仅在资料提供时说明价格或优惠机制；括号只写动作、画面或花字提示。publishCopies 必须恰好 5 条可直接发布的中文文案，各有不同切入；topics 必须给出必带话题与可选话题。
3. versions 必须根据商品类目与特征自适应给出恰好 3 套差异化方向脚本；美妆护肤类默认使用「机制向」「养肤向」「遮瑕向」三个方向，其他类目按商品特征生成 3 个有区分度的方向。每套的开头钩子、叙事结构、必拍镜头组合、AI 植入位置与口播金句都要不同，不能只换标题。
4. 脚本二：shots 是分镜安排，逐镜写清镜号、段落、时长、台词、景别运镜、动作画面、花字、音效、slotType 与证书位置；videoSlots 是与分镜一一对应的时间轴槽位列表，按时间顺序从 0 秒连续排满整条视频，标明每一段放什么视频（真人实拍 live_action / 商品图画中画 product_pip / AI 生成 ai_generated）；aiInsertions 标明 AI 元素植入的位置、风格、理由与提示词。
5. AI 元素植入：每套方案至少 1 个 ai_generated 槽位与 1 条 aiInsertions，优先放在开头钩子、卖点可视化、卖点证明或促销钩子。每个 AI 槽位必须有对应分镜和 AIInsertion，并给出可直接生成的 prompt；AI 槽位必须真正出现在 videoSlots 时间轴中。历史跑量做法可参考：开头用 AI 强反差 / 动漫 / 3D 可视化抓停留，中段用 3D 原理或微观可视化解释卖点，结尾用促销动效强化价格机制。
6. 每套版本 4–8 个镜头，总时长 25–60 秒，首镜必须抓人，尾镜必须明确引导成交；videoSlots 数量、顺序与时长要和 shots 对齐；口播自然口语化；涉及证书/检测报告时在 certificateNote 标明出现位置。
7. 合规：避开 brief 的卡审点、规避点和禁用词；不使用“最”“第一”“根治”“治愈”“百分百”等绝对化或医疗承诺；不贬低竞品；价格、赠品、时效必须与商品信息或 brief 一致；AI prompt 不包含真实品牌商标或违规医疗功效表述。
8. 时长单位为秒；所有内容使用中文；字段缺失时用空字符串或空数组，不要省略字段。输出必须是一个完整 JSON 对象，不要输出任何解释或 Markdown。`

// plannerDirectionHint tells the model which adaptive directions to produce.
// Beauty/skincare goods use the confirmed mechanism/skincare/coverage trio;
// all other categories adapt from their own attributes.
func plannerDirectionHint(goods GoodsInfo) string {
	probe := strings.ToLower(strings.Join(append([]string{goods.Category, goods.Title, goods.ShortTitle, goods.VideoDesc}, goods.CommentTags...), " "))
	if strings.TrimSpace(probe) == "" {
		return "请根据 Brief 和商品画像判断类目并自适应生成 3 个方向，资料不足时不要假设类目。"
	}
	for _, keyword := range []string{"美妆", "护肤", "彩妆", "化妆品", "精华", "面霜", "乳液", "粉底", "遮瑕", "口红", "唇釉", "面膜", "防晒", "眼影", "腮红"} {
		if strings.Contains(probe, keyword) {
			return "美妆护肤类：默认按「机制向」「养肤向」「遮瑕向」三个方向生成差异化脚本。"
		}
	}
	return "非美妆类目：请根据商品类目与卖点自适应生成 3 个差异化方向（例如实用场景向、性价比/机制向、对比测评向等），不要套用美妆专属方向。"
}

func compactGoodsForPrompt(goods GoodsInfo) string {
	summary := map[string]any{
		"productId":   goods.ProductID,
		"title":       goods.Title,
		"shortTitle":  goods.ShortTitle,
		"category":    goods.Category,
		"shopName":    goods.ShopName,
		"commentTags": goods.CommentTags,
		"services":    goods.Services,
		"logistics":   goods.Logistics,
		"attributes":  goods.Attributes,
		"videoDesc":   goods.VideoDesc,
		"authorName":  goods.AuthorName,
		"partial":     goods.Partial,
	}
	// Zero values cannot distinguish missing data from a real zero in GoodsInfo.
	if goods.SalePrice != 0 {
		summary["salePrice"] = goods.SalePrice
	}
	if goods.OriginalPrice != 0 {
		summary["originalPrice"] = goods.OriginalPrice
	}
	if goods.Sold != 0 {
		summary["sold"] = goods.Sold
	}
	if goods.ShopScore != 0 {
		summary["shopScore"] = goods.ShopScore
	}
	if goods.CommentCount != 0 {
		summary["commentCount"] = goods.CommentCount
	}
	if len(goods.SKUs) > 0 {
		skus := make([]map[string]any, 0, len(goods.SKUs))
		for _, sku := range goods.SKUs {
			item := map[string]any{"skuId": sku.SKUID, "name": sku.Name}
			if sku.Price != 0 {
				item["price"] = sku.Price
			}
			if sku.DealPrice != 0 {
				item["dealPrice"] = sku.DealPrice
			}
			skus = append(skus, item)
		}
		summary["skus"] = skus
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
	if runes := []rune(brief); len(runes) > 12000 {
		brief = string(runes[:12000])
	}
	profileJSON, _ := json.Marshal(profile)
	userPrompt := strings.Join([]string{
		"请基于以下商品信息、对外-达人拍摄要求 brief 与已有画像，先解析 brief，输出完整的商品画像、briefDigest、简短文档总结、一段式口播稿、5 条发布文案与话题，以及 3 套差异化方向短视频脚本；每套必须包含达人口播文案脚本（oralScript）与达人拍摄视频执行脚本（shots 分镜、videoSlots 时间轴槽位、aiInsertions AI 元素植入）。",
		"未提供的商品信息均为未知，不得臆造价格、销量、功效、认证或其他商品事实；必要时提示待确认。",
		"方向要求：" + plannerDirectionHint(goods),
		"商品信息：" + compactGoodsForPrompt(goods),
		"对外-达人拍摄要求 / 创作简报：" + brief,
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

// NormalizeScriptPlan repairs derived fields (sections, timeline starts, slot
// and AI insertion cross-links, oral script fallback) without changing the
// creative content the user or model supplied.
func NormalizeScriptPlan(plan *ScriptPlan) {
	if plan == nil {
		return
	}
	normalizeScriptPlan(plan)
}

func normalizeScriptPlan(plan *ScriptPlan) {
	plan.Summary = strings.TrimSpace(plan.Summary)
	plan.OralScript = strings.TrimSpace(plan.OralScript)
	plan.BriefDigest = normalizeBriefDigest(plan.BriefDigest)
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
		normalizeScriptVersion(version)
	}
}

func normalizeBriefDigest(digest BriefDigest) BriefDigest {
	digest.BrandName = strings.TrimSpace(digest.BrandName)
	digest.ProductName = strings.TrimSpace(digest.ProductName)
	digest.ProductLink = strings.TrimSpace(digest.ProductLink)
	digest.RequiredSellingPoints = cleanStringList(digest.RequiredSellingPoints)
	digest.OptionalSellingPoints = cleanStringList(digest.OptionalSellingPoints)
	digest.MustShootShots = cleanStringList(digest.MustShootShots)
	digest.Directions = cleanStringList(digest.Directions)
	digest.PublishNotes = cleanStringList(digest.PublishNotes)
	digest.FormatSpecs = cleanStringList(digest.FormatSpecs)
	digest.ComplianceRules = cleanStringList(digest.ComplianceRules)
	return digest
}

func normalizeScriptVersion(version *ScriptVersion) {
	version.OralScript = strings.TrimSpace(version.OralScript)
	explicitSlots := len(version.VideoSlots) > 0
	totalShots := 0
	for shotIndex := range version.Shots {
		shot := &version.Shots[shotIndex]
		shot.Label = strings.TrimSpace(shot.Label)
		shot.CameraNote = strings.TrimSpace(shot.CameraNote)
		shot.ActionNote = strings.TrimSpace(shot.ActionNote)
		shot.SpokenText = strings.TrimSpace(shot.SpokenText)
		shot.OverlayText = strings.TrimSpace(shot.OverlayText)
		shot.SoundEffect = strings.TrimSpace(shot.SoundEffect)
		shot.CertificateNote = strings.TrimSpace(shot.CertificateNote)
		shot.SlotType = normalizeSlotType(shot.SlotType)
		shot.AIStyle = strings.ToLower(strings.TrimSpace(shot.AIStyle))
		shot.AIPrompt = strings.TrimSpace(shot.AIPrompt)
		if shot.Label == "" {
			shot.Label = fmt.Sprintf("镜头 %d", shotIndex+1)
		}
		shot.Section = normalizeScriptSection(shot.Section, shotIndex, len(version.Shots))
		totalShots += shot.DurationSec
	}
	if explicitSlots {
		normalizeVideoSlotList(version)
	} else {
		version.VideoSlots = deriveVideoSlots(version.Shots)
	}
	alignShotsAndSlots(version, explicitSlots)
	reconcileAIInsertions(version)
	syncShotFieldsFromSlots(version, explicitSlots)
	if version.OralScript == "" {
		version.OralScript = deriveOralScript(version)
	}
	slotTotal := 0
	for _, slot := range version.VideoSlots {
		slotTotal += slot.DurationSec
	}
	if slotTotal > 0 {
		version.DurationSec = slotTotal
	} else if version.DurationSec <= 0 {
		version.DurationSec = totalShots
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
			if shot.SlotType == "ai_generated" && strings.TrimSpace(shot.AIPrompt) == "" {
				return fmt.Errorf("第 %d 套脚本第 %d 镜缺少 AI 生成提示词", index+1, shotIndex+1)
			}
		}
		if err := validateVersionSlots(index, version); err != nil {
			return err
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
// ordered by shot number. Explicit sections and slot types from the execution
// script are honored; legacy plans fall back to positional sections and
// product-pip proof shots. AI-generated slots are prefilled with a ready-to-use
// hook suggestion built from the planned AI insertion.
func BuildStoryboardFromScript(version ScriptVersion, goods *GoodsInfo) []StoryboardShot {
	shots := make([]StoryboardShot, 0, len(version.Shots))
	total := len(version.Shots)
	hasProductImage := goods != nil && (len(goods.Images) > 0 || strings.TrimSpace(goods.MainImage) != "")
	for index, source := range version.Shots {
		section := strings.ToLower(strings.TrimSpace(source.Section))
		if !validScriptSections[section] {
			section = sectionForShotIndex(index, total)
		}
		label := strings.TrimSpace(source.Label)
		if label == "" {
			label = fmt.Sprintf("镜头 %d", index+1)
		}
		duration := source.DurationSec
		if duration <= 0 {
			duration = 3
		}
		slotType := normalizeSlotType(source.SlotType)
		if slotType == "" {
			slotType = "live_action"
			if section == "proof" && hasProductImage {
				slotType = "product_pip"
			}
		}
		suggestions := []HookSuggestion{}
		if slotType == "ai_generated" {
			if suggestion, ok := buildPresetAISuggestion(version, source, index, label, duration); ok {
				suggestions = append(suggestions, suggestion)
			}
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
			AISuggestions: suggestions,
			Candidates:    []SlotAssetCandidate{},
		})
	}
	return shots
}

func buildPresetAISuggestion(version ScriptVersion, shot ScriptShot, index int, label string, duration int) (HookSuggestion, bool) {
	var insertion *AIInsertion
	slotID := ""
	if index < len(version.VideoSlots) {
		slot := version.VideoSlots[index]
		if strings.TrimSpace(slot.ShotNo) == "" || strings.TrimSpace(slot.ShotNo) == label {
			slotID = slot.ID
		}
	}
	for insertionIndex := range version.AIInsertions {
		candidate := &version.AIInsertions[insertionIndex]
		if slotID != "" && candidate.SlotID == slotID {
			insertion = candidate
			break
		}
		if strings.TrimSpace(candidate.ShotNo) != "" && strings.TrimSpace(candidate.ShotNo) == label {
			insertion = candidate
			break
		}
	}
	if insertion == nil && len(version.AIInsertions) == 1 {
		insertion = &version.AIInsertions[0]
	}
	prompt := strings.TrimSpace(shot.AIPrompt)
	style := strings.ToLower(strings.TrimSpace(shot.AIStyle))
	title := label
	reason := "来自脚本方案的 AI 元素植入规划"
	mediaKind := "video"
	durationSec := duration
	if insertion != nil {
		if prompt == "" {
			prompt = strings.TrimSpace(insertion.Prompt)
		}
		if style == "" {
			style = strings.ToLower(strings.TrimSpace(insertion.Style))
		}
		if strings.TrimSpace(insertion.Title) != "" {
			title = strings.TrimSpace(insertion.Title)
		}
		if strings.TrimSpace(insertion.Reason) != "" {
			reason = strings.TrimSpace(insertion.Reason)
		}
		if validMediaKinds[insertion.MediaKind] {
			mediaKind = insertion.MediaKind
		}
		if insertion.DurationSec > 0 {
			durationSec = insertion.DurationSec
		}
	}
	if prompt == "" {
		return HookSuggestion{}, false
	}
	if style == "" {
		style = defaultAIStyleForSection(shot.Section)
	}
	if durationSec <= 0 {
		durationSec = 3
	}
	styleLabel := aiStyleLabel(style)
	if insertion != nil {
		styleLabel = normalizeStyleLabel(style, insertion.StyleLabel)
	}
	id := fmt.Sprintf("preset-%d", index+1)
	if insertion != nil && strings.TrimSpace(insertion.ID) != "" {
		id = "preset-" + strings.TrimSpace(insertion.ID)
	}
	return HookSuggestion{
		ID:          id,
		Style:       style,
		StyleLabel:  styleLabel,
		Title:       title,
		Reason:      reason,
		MediaKind:   mediaKind,
		Prompt:      prompt,
		DurationSec: durationSec,
	}, true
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
