package creativepreview

import (
	"fmt"
	"strings"
	"time"

	"infinite-canvas/backend/internal/commerce"
)

// The DTO layer below is the only place that translates the persisted
// commerce models into the JSON contract consumed by
// web/src/services/api/creative-commerce.ts. Internal list fields serialise as
// empty arrays instead of null, and profile/shoot-prep/script fields mirror the
// flat editing contract of the workbench.

type commerceGoodsDTO struct {
	ProductID                string              `json:"productId"`
	PromotionID              string              `json:"promotionId"`
	ShopID                   string              `json:"shopId"`
	Title                    string              `json:"title"`
	ShortTitle               string              `json:"shortTitle"`
	Category                 string              `json:"category"`
	Price                    float64             `json:"price"`
	OriginalPrice            float64             `json:"originalPrice"`
	Sold                     int64               `json:"sold"`
	AnchorSuffix             string              `json:"anchorSuffix"`
	ShopName                 string              `json:"shopName"`
	ShopScore                float64             `json:"shopScore"`
	CommentCount             int64               `json:"commentCount"`
	CommentTags              []string            `json:"commentTags"`
	Services                 []string            `json:"services"`
	Logistics                []string            `json:"logistics"`
	Attributes               map[string][]string `json:"attributes"`
	SKUs                     []commerce.GoodsSKU `json:"skus"`
	Images                   []string            `json:"images"`
	DetailImages             []string            `json:"detailImages"`
	ImportedImageResourceIDs []string            `json:"importedImageResourceIds"`
	VideoDesc                string              `json:"videoDesc"`
	AuthorName               string              `json:"authorName"`
	Partial                  bool                `json:"partial"`
	Notice                   string              `json:"notice"`
}

type commerceBriefProfileDTO struct {
	ProductName       string   `json:"productName"`
	TargetAudience    string   `json:"targetAudience"`
	CoreSellingPoints []string `json:"coreSellingPoints"`
	PromoMechanism    string   `json:"promoMechanism"`
	CreatorPersona    string   `json:"creatorPersona"`
	AvoidWords        []string `json:"avoidWords"`
}

type commerceShootPrepDTO struct {
	Scene        string   `json:"scene"`
	Outfit       string   `json:"outfit"`
	Lighting     string   `json:"lighting"`
	CameraParams string   `json:"cameraParams"`
	AudioNote    string   `json:"audioNote"`
	Props        []string `json:"props"`
}

type commerceScriptShotDTO struct {
	ShotNo          string `json:"shotNo"`
	TimeRange       string `json:"timeRange"`
	DurationSec     int    `json:"durationSec"`
	Camera          string `json:"camera"`
	Action          string `json:"action"`
	SpokenText      string `json:"spokenText"`
	OverlayHint     string `json:"overlayHint"`
	SoundEffect     string `json:"soundEffect"`
	CertificateNote string `json:"certificateNote"`
}

type commerceScriptVersionDTO struct {
	ID          string                  `json:"id"`
	Name        string                  `json:"name"`
	Angle       string                  `json:"angle"`
	Summary     string                  `json:"summary"`
	DurationSec int                     `json:"durationSec"`
	Shots       []commerceScriptShotDTO `json:"shots"`
}

type commerceScriptTopicsDTO struct {
	Required []string `json:"required"`
	Optional []string `json:"optional"`
}

type commerceScriptPlanDTO struct {
	Summary         string                     `json:"summary"`
	OralScript      string                     `json:"oralScript"`
	StrategySummary string                     `json:"strategySummary"`
	ShootPrep       commerceShootPrepDTO       `json:"shootPrep"`
	ComplianceTips  []string                   `json:"complianceTips"`
	PublishCopies   []string                   `json:"publishCopies"`
	Topics          commerceScriptTopicsDTO    `json:"topics"`
	Versions        []commerceScriptVersionDTO `json:"versions"`
}

type commerceEDLPayload struct {
	AspectRatio     string                       `json:"aspectRatio"`
	TargetFPS       int                          `json:"targetFps"`
	RemovedSegments []commerce.EDLRemovedSegment `json:"removedSegments"`
	Items           []commerce.EDLItem           `json:"items"`
	Subtitles       []commerce.EDLSubtitle       `json:"subtitles"`
	UpdatedAt       string                       `json:"updatedAt"`
}

type commerceProjectDTO struct {
	ID                string                       `json:"id"`
	Title             string                       `json:"title"`
	Status            string                       `json:"status"`
	ShareText         string                       `json:"shareText"`
	ProductID         string                       `json:"productId"`
	Goods             *commerceGoodsDTO            `json:"goods"`
	FeishuURL         string                       `json:"feishuUrl"`
	BriefText         string                       `json:"briefText"`
	Profile           *commerceBriefProfileDTO     `json:"profile"`
	ScriptPlan        *commerceScriptPlanDTO       `json:"scriptPlan"`
	SelectedVersionID string                       `json:"selectedVersionId"`
	Storyboard        []commerce.StoryboardShot    `json:"storyboard"`
	RawVideoIDs       []string                     `json:"rawVideoIds"`
	EDL               *commerce.CommerceEDL        `json:"edl"`
	Outputs           []commerce.OutputVideoRecord `json:"outputs"`
	CreatedAt         time.Time                    `json:"createdAt"`
	UpdatedAt         time.Time                    `json:"updatedAt"`
}

type commerceProjectSummaryDTO struct {
	ID              string    `json:"id"`
	Title           string    `json:"title"`
	Status          string    `json:"status"`
	ProductTitle    string    `json:"productTitle"`
	CoverResourceID string    `json:"coverResourceId"`
	OutputCount     int       `json:"outputCount"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

type commerceCapabilitiesDTO struct {
	TikHubConfigured     bool   `json:"tikhubConfigured"`
	JustOneConfigured    bool   `json:"justoneConfigured"`
	ASRConfigured        bool   `json:"asrConfigured"`
	ASRModel             string `json:"asrModel"`
	FFmpeg               bool   `json:"ffmpeg"`
	VisionConfigured     bool   `json:"visionConfigured"`
	VideoModelConfigured bool   `json:"videoModelConfigured"`
	ImageModelConfigured bool   `json:"imageModelConfigured"`
}

func commerceGoodsPresent(g commerce.GoodsInfo) bool {
	return strings.TrimSpace(g.ProductID) != "" || strings.TrimSpace(g.PromotionID) != "" ||
		strings.TrimSpace(g.ShopID) != "" || strings.TrimSpace(g.Title) != "" ||
		strings.TrimSpace(g.ShortTitle) != "" || strings.TrimSpace(g.Category) != "" ||
		g.SalePrice != 0 || g.OriginalPrice != 0 || g.Sold != 0 || g.CommentCount != 0 ||
		strings.TrimSpace(g.MainImage) != "" || strings.TrimSpace(g.VideoDesc) != "" ||
		strings.TrimSpace(g.AuthorName) != "" || len(g.Images) > 0 || len(g.DetailImages) > 0 ||
		len(g.ImportedImageResourceIDs) > 0 || len(g.SKUs) > 0 || len(g.CommentTags) > 0 ||
		len(g.Services) > 0 || len(g.Logistics) > 0 || len(g.Attributes) > 0
}

func commerceProfilePresent(p commerce.ProductBriefProfile) bool {
	return strings.TrimSpace(p.ProductName) != "" || len(p.TargetAudience) > 0 ||
		len(p.CoreSellingPoints) > 0 || len(p.MustMentionMechanism) > 0 ||
		len(p.MustMentionPrice) > 0 || strings.TrimSpace(p.PromoMechanism) != "" ||
		strings.TrimSpace(p.CreatorPersona) != "" || len(p.ForbiddenWords) > 0
}

func commerceShootPrepPresent(p commerce.ShootPrep) bool {
	return len(p.Scenes) > 0 || len(p.Outfits) > 0 || len(p.Lighting) > 0 ||
		len(p.PhoneSettings) > 0 || len(p.Audio) > 0 || len(p.Props) > 0
}

func commercePlanPresent(p commerce.ScriptPlan) bool {
	return strings.TrimSpace(p.Summary) != "" || strings.TrimSpace(p.OralScript) != "" ||
		strings.TrimSpace(p.StrategySummary) != "" || len(p.Versions) > 0 ||
		len(p.ComplianceTips) > 0 || len(p.PublishCopies) > 0 ||
		len(p.Topics.Required) > 0 || len(p.Topics.Optional) > 0 || commerceShootPrepPresent(p.ShootPrep)
}

func commerceEDLPresent(e commerce.CommerceEDL) bool {
	return !e.UpdatedAt.IsZero() || len(e.Items) > 0 || len(e.Subtitles) > 0 || len(e.RemovedSegments) > 0
}

func commerceStringSlice(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func commerceRawStringSlice(values []string) []string {
	out := make([]string, 0, len(values))
	out = append(out, values...)
	return out
}

func commerceLinesToSlice(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return commerceStringSlice(strings.Split(text, "\n"))
}

func commerceJoinLines(values []string) string {
	return strings.Join(commerceStringSlice(values), "\n")
}

func commerceGoodsToDTO(g commerce.GoodsInfo) *commerceGoodsDTO {
	attributes := make(map[string][]string, len(g.Attributes))
	for key, values := range g.Attributes {
		attributes[key] = commerceRawStringSlice(values)
	}
	skus := make([]commerce.GoodsSKU, 0, len(g.SKUs))
	skus = append(skus, g.SKUs...)
	return &commerceGoodsDTO{
		ProductID:                g.ProductID,
		PromotionID:              g.PromotionID,
		ShopID:                   g.ShopID,
		Title:                    g.Title,
		ShortTitle:               g.ShortTitle,
		Category:                 g.Category,
		Price:                    g.SalePrice,
		OriginalPrice:            g.OriginalPrice,
		Sold:                     g.Sold,
		AnchorSuffix:             g.AnchorSuffix,
		ShopName:                 g.ShopName,
		ShopScore:                g.ShopScore,
		CommentCount:             g.CommentCount,
		CommentTags:              commerceRawStringSlice(g.CommentTags),
		Services:                 commerceRawStringSlice(g.Services),
		Logistics:                commerceRawStringSlice(g.Logistics),
		Attributes:               attributes,
		SKUs:                     skus,
		Images:                   commerceRawStringSlice(g.Images),
		DetailImages:             commerceRawStringSlice(g.DetailImages),
		ImportedImageResourceIDs: commerceRawStringSlice(g.ImportedImageResourceIDs),
		VideoDesc:                g.VideoDesc,
		AuthorName:               g.AuthorName,
		Partial:                  g.Partial,
		Notice:                   g.Notice,
	}
}

func commerceGoodsFromDTO(d commerceGoodsDTO) commerce.GoodsInfo {
	attributes := make(map[string][]string, len(d.Attributes))
	for key, values := range d.Attributes {
		attributes[key] = commerceStringSlice(values)
	}
	skus := make([]commerce.GoodsSKU, 0, len(d.SKUs))
	for _, sku := range d.SKUs {
		sku.SKUID = strings.TrimSpace(sku.SKUID)
		sku.Name = strings.TrimSpace(sku.Name)
		skus = append(skus, sku)
	}
	return commerce.GoodsInfo{
		ProductID:                strings.TrimSpace(d.ProductID),
		PromotionID:              strings.TrimSpace(d.PromotionID),
		ShopID:                   strings.TrimSpace(d.ShopID),
		Title:                    strings.TrimSpace(d.Title),
		ShortTitle:               strings.TrimSpace(d.ShortTitle),
		Category:                 strings.TrimSpace(d.Category),
		SalePrice:                d.Price,
		OriginalPrice:            d.OriginalPrice,
		Sold:                     d.Sold,
		CommentCount:             d.CommentCount,
		ShopName:                 strings.TrimSpace(d.ShopName),
		ShopScore:                d.ShopScore,
		MainImage:                firstCommerceString(d.Images, d.DetailImages),
		Images:                   commerceStringSlice(d.Images),
		DetailImages:             commerceStringSlice(d.DetailImages),
		ImportedImageResourceIDs: commerceStringSlice(d.ImportedImageResourceIDs),
		SKUs:                     skus,
		Services:                 commerceStringSlice(d.Services),
		Logistics:                commerceStringSlice(d.Logistics),
		Attributes:               attributes,
		CommentTags:              commerceStringSlice(d.CommentTags),
		VideoDesc:                strings.TrimSpace(d.VideoDesc),
		AuthorName:               strings.TrimSpace(d.AuthorName),
		AnchorSuffix:             strings.TrimSpace(d.AnchorSuffix),
		Partial:                  d.Partial,
		Notice:                   strings.TrimSpace(d.Notice),
	}
}

func firstCommerceString(lists ...[]string) string {
	for _, list := range lists {
		for _, value := range list {
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

func commerceProfileToDTO(p commerce.ProductBriefProfile, goodsTitle string) *commerceBriefProfileDTO {
	productName := strings.TrimSpace(p.ProductName)
	if productName == "" {
		productName = strings.TrimSpace(goodsTitle)
	}
	promoMechanism := strings.TrimSpace(p.PromoMechanism)
	if promoMechanism == "" {
		lines := make([]string, 0, len(p.MustMentionMechanism)+len(p.MustMentionPrice))
		lines = append(lines, p.MustMentionMechanism...)
		lines = append(lines, p.MustMentionPrice...)
		promoMechanism = commerceJoinLines(lines)
	}
	return &commerceBriefProfileDTO{
		ProductName:       productName,
		TargetAudience:    commerceJoinLines(p.TargetAudience),
		CoreSellingPoints: commerceRawStringSlice(p.CoreSellingPoints),
		PromoMechanism:    promoMechanism,
		CreatorPersona:    p.CreatorPersona,
		AvoidWords:        commerceRawStringSlice(p.ForbiddenWords),
	}
}

func commerceProfileFromDTO(d commerceBriefProfileDTO) commerce.ProductBriefProfile {
	promo := strings.TrimSpace(d.PromoMechanism)
	return commerce.ProductBriefProfile{
		ProductName:          strings.TrimSpace(d.ProductName),
		TargetAudience:       commerceLinesToSlice(d.TargetAudience),
		CoreSellingPoints:    commerceStringSlice(d.CoreSellingPoints),
		MustMentionMechanism: commerceLinesToSlice(promo),
		MustMentionPrice:     []string{},
		PromoMechanism:       promo,
		CreatorPersona:       strings.TrimSpace(d.CreatorPersona),
		ForbiddenWords:       commerceStringSlice(d.AvoidWords),
	}
}

func commerceShootPrepToDTO(p commerce.ShootPrep) commerceShootPrepDTO {
	return commerceShootPrepDTO{
		Scene:        commerceJoinLines(p.Scenes),
		Outfit:       commerceJoinLines(p.Outfits),
		Lighting:     commerceJoinLines(p.Lighting),
		CameraParams: commerceJoinLines(p.PhoneSettings),
		AudioNote:    commerceJoinLines(p.Audio),
		Props:        commerceRawStringSlice(p.Props),
	}
}

func commerceShootPrepFromDTO(d commerceShootPrepDTO) commerce.ShootPrep {
	return commerce.ShootPrep{
		Scenes:        commerceLinesToSlice(d.Scene),
		Outfits:       commerceLinesToSlice(d.Outfit),
		Lighting:      commerceLinesToSlice(d.Lighting),
		PhoneSettings: commerceLinesToSlice(d.CameraParams),
		Audio:         commerceLinesToSlice(d.AudioNote),
		Props:         commerceStringSlice(d.Props),
	}
}

func commerceTimeRange(startSec, durationSec int) string {
	if durationSec < 0 {
		durationSec = 0
	}
	endSec := startSec + durationSec
	return fmt.Sprintf("%02d:%02d-%02d:%02d", startSec/60, startSec%60, endSec/60, endSec%60)
}

func commerceScriptPlanToDTO(p commerce.ScriptPlan) *commerceScriptPlanDTO {
	versions := make([]commerceScriptVersionDTO, 0, len(p.Versions))
	for versionIndex, version := range p.Versions {
		id := strings.TrimSpace(version.ID)
		if id == "" {
			id = fmt.Sprintf("version-%d", versionIndex+1)
		}
		shots := make([]commerceScriptShotDTO, 0, len(version.Shots))
		elapsed := 0
		for shotIndex, shot := range version.Shots {
			duration := shot.DurationSec
			if duration < 0 {
				duration = 0
			}
			shotNo := strings.TrimSpace(shot.Label)
			if shotNo == "" {
				shotNo = fmt.Sprintf("镜头 %d", shotIndex+1)
			}
			shots = append(shots, commerceScriptShotDTO{
				ShotNo:          shotNo,
				TimeRange:       commerceTimeRange(elapsed, duration),
				DurationSec:     duration,
				Camera:          shot.CameraNote,
				Action:          shot.ActionNote,
				SpokenText:      shot.SpokenText,
				OverlayHint:     shot.OverlayText,
				SoundEffect:     shot.SoundEffect,
				CertificateNote: shot.CertificateNote,
			})
			elapsed += duration
		}
		durationSec := version.DurationSec
		if durationSec <= 0 {
			durationSec = elapsed
		}
		versions = append(versions, commerceScriptVersionDTO{
			ID:          id,
			Name:        version.Name,
			Angle:       version.Angle,
			Summary:     version.Summary,
			DurationSec: durationSec,
			Shots:       shots,
		})
	}
	return &commerceScriptPlanDTO{
		Summary:         p.Summary,
		OralScript:      p.OralScript,
		StrategySummary: p.StrategySummary,
		ShootPrep:       commerceShootPrepToDTO(p.ShootPrep),
		ComplianceTips:  commerceRawStringSlice(p.ComplianceTips),
		PublishCopies:   commerceRawStringSlice(p.PublishCopies),
		Topics: commerceScriptTopicsDTO{
			Required: commerceRawStringSlice(p.Topics.Required),
			Optional: commerceRawStringSlice(p.Topics.Optional),
		},
		Versions: versions,
	}
}

func commerceScriptPlanFromDTO(d commerceScriptPlanDTO) commerce.ScriptPlan {
	versions := make([]commerce.ScriptVersion, 0, len(d.Versions))
	for versionIndex, version := range d.Versions {
		id := strings.TrimSpace(version.ID)
		if id == "" {
			id = fmt.Sprintf("version-%d", versionIndex+1)
		}
		shots := make([]commerce.ScriptShot, 0, len(version.Shots))
		total := 0
		for shotIndex, shot := range version.Shots {
			label := strings.TrimSpace(shot.ShotNo)
			if label == "" {
				label = fmt.Sprintf("镜头 %d", shotIndex+1)
			}
			shots = append(shots, commerce.ScriptShot{
				Label:           label,
				DurationSec:     shot.DurationSec,
				CameraNote:      strings.TrimSpace(shot.Camera),
				ActionNote:      strings.TrimSpace(shot.Action),
				SpokenText:      strings.TrimSpace(shot.SpokenText),
				OverlayText:     strings.TrimSpace(shot.OverlayHint),
				SoundEffect:     strings.TrimSpace(shot.SoundEffect),
				CertificateNote: strings.TrimSpace(shot.CertificateNote),
			})
			if shot.DurationSec > 0 {
				total += shot.DurationSec
			}
		}
		durationSec := version.DurationSec
		if durationSec <= 0 {
			durationSec = total
		}
		versions = append(versions, commerce.ScriptVersion{
			ID:          id,
			Name:        strings.TrimSpace(version.Name),
			Angle:       strings.TrimSpace(version.Angle),
			Summary:     strings.TrimSpace(version.Summary),
			DurationSec: durationSec,
			Shots:       shots,
		})
	}
	return commerce.ScriptPlan{
		Summary:         strings.TrimSpace(d.Summary),
		OralScript:      strings.TrimSpace(d.OralScript),
		StrategySummary: strings.TrimSpace(d.StrategySummary),
		ShootPrep:       commerceShootPrepFromDTO(d.ShootPrep),
		ComplianceTips:  commerceStringSlice(d.ComplianceTips),
		PublishCopies:   commerceStringSlice(d.PublishCopies),
		Topics: commerce.ScriptTopics{
			Required: commerceStringSlice(d.Topics.Required),
			Optional: commerceStringSlice(d.Topics.Optional),
		},
		Versions: versions,
	}
}

func normalizeCommerceEDL(edl commerce.CommerceEDL, touch bool) commerce.CommerceEDL {
	edl.AspectRatio = strings.TrimSpace(edl.AspectRatio)
	if edl.AspectRatio == "" {
		edl.AspectRatio = "9:16"
	}
	if edl.TargetFPS <= 0 {
		edl.TargetFPS = 30
	}
	if edl.TargetFPS > 120 {
		edl.TargetFPS = 120
	}
	removed := make([]commerce.EDLRemovedSegment, 0, len(edl.RemovedSegments))
	removed = append(removed, edl.RemovedSegments...)
	items := make([]commerce.EDLItem, 0, len(edl.Items))
	items = append(items, edl.Items...)
	subtitles := make([]commerce.EDLSubtitle, 0, len(edl.Subtitles))
	subtitles = append(subtitles, edl.Subtitles...)
	edl.RemovedSegments = removed
	edl.Items = items
	edl.Subtitles = subtitles
	if touch {
		edl.UpdatedAt = time.Now().UTC()
	}
	return edl
}

func commerceEDLFromPayload(p commerceEDLPayload, touch bool) commerce.CommerceEDL {
	edl := commerce.CommerceEDL{
		AspectRatio:     p.AspectRatio,
		TargetFPS:       p.TargetFPS,
		RemovedSegments: p.RemovedSegments,
		Items:           p.Items,
		Subtitles:       p.Subtitles,
	}
	if raw := strings.TrimSpace(p.UpdatedAt); raw != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			edl.UpdatedAt = parsed
		}
	}
	return normalizeCommerceEDL(edl, touch)
}

func commerceEDLToDTO(edl commerce.CommerceEDL) *commerce.CommerceEDL {
	normalized := normalizeCommerceEDL(edl, false)
	return &normalized
}

func normalizeCommerceStoryboard(shots []commerce.StoryboardShot) []commerce.StoryboardShot {
	out := make([]commerce.StoryboardShot, 0, len(shots))
	for index, shot := range shots {
		if strings.TrimSpace(shot.ID) == "" {
			shot.ID = fmt.Sprintf("shot-%d", index+1)
		}
		if shot.Order <= 0 {
			shot.Order = index + 1
		}
		suggestions := make([]commerce.HookSuggestion, 0, len(shot.AISuggestions))
		suggestions = append(suggestions, shot.AISuggestions...)
		shot.AISuggestions = suggestions
		candidates := make([]commerce.SlotAssetCandidate, 0, len(shot.Candidates))
		for _, candidate := range shot.Candidates {
			if candidate.Status == "" {
				candidate.Status = "queued"
			}
			candidates = append(candidates, candidate)
		}
		shot.Candidates = candidates
		out = append(out, shot)
	}
	return out
}

func normalizeCommerceOutputs(outputs []commerce.OutputVideoRecord) []commerce.OutputVideoRecord {
	out := make([]commerce.OutputVideoRecord, 0, len(outputs))
	out = append(out, outputs...)
	return out
}

func commerceProjectToDTO(p commerce.CommerceProject) commerceProjectDTO {
	dto := commerceProjectDTO{
		ID:                p.ID,
		Title:             p.Name,
		Status:            p.Status,
		ShareText:         p.ShareText,
		ProductID:         p.ProductID,
		FeishuURL:         p.FeishuURL,
		BriefText:         p.BriefText,
		SelectedVersionID: p.SelectedVersionID,
		Storyboard:        normalizeCommerceStoryboard(p.Storyboard),
		RawVideoIDs:       commerceRawStringSlice(p.RawVideoIDs),
		Outputs:           normalizeCommerceOutputs(p.Outputs),
		CreatedAt:         p.CreatedAt,
		UpdatedAt:         p.UpdatedAt,
	}
	if commerceGoodsPresent(p.Goods) {
		dto.Goods = commerceGoodsToDTO(p.Goods)
	}
	if commerceProfilePresent(p.Profile) {
		dto.Profile = commerceProfileToDTO(p.Profile, p.Goods.Title)
	}
	if commercePlanPresent(p.ScriptPlan) {
		dto.ScriptPlan = commerceScriptPlanToDTO(p.ScriptPlan)
	}
	if commerceEDLPresent(p.EDL) {
		dto.EDL = commerceEDLToDTO(p.EDL)
	}
	return dto
}

func commerceProjectSummaryToDTO(p commerce.CommerceProject) commerceProjectSummaryDTO {
	productTitle := strings.TrimSpace(p.Goods.Title)
	if productTitle == "" {
		productTitle = strings.TrimSpace(p.Goods.ShortTitle)
	}
	cover := ""
	if len(p.Goods.ImportedImageResourceIDs) > 0 {
		cover = strings.TrimSpace(p.Goods.ImportedImageResourceIDs[0])
	}
	if cover == "" && len(p.Outputs) > 0 {
		cover = strings.TrimSpace(p.Outputs[0].ResourceID)
	}
	return commerceProjectSummaryDTO{
		ID:              p.ID,
		Title:           p.Name,
		Status:          p.Status,
		ProductTitle:    productTitle,
		CoverResourceID: cover,
		OutputCount:     len(p.Outputs),
		UpdatedAt:       p.UpdatedAt,
	}
}

func commerceCloneEDL(edl commerce.CommerceEDL) commerce.CommerceEDL {
	clone := normalizeCommerceEDL(edl, false)
	clone.RemovedSegments = append([]commerce.EDLRemovedSegment{}, edl.RemovedSegments...)
	clone.Items = append([]commerce.EDLItem{}, edl.Items...)
	clone.Subtitles = append([]commerce.EDLSubtitle{}, edl.Subtitles...)
	return clone
}
