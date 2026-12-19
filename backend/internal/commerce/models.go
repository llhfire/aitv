// Package commerce implements the hosted commerce creative workflow: Douyin
// goods lookup, public Feishu document import, AI script planning, storyboard
// hook suggestions and transcript-to-EDL alignment. It never imports
// internal/app and depends only on narrow interfaces for external services.
package commerce

import "time"

// GoodsSKU is a purchasable specification extracted from JustOneAPI. Prices
// are normalized to yuan.
type GoodsSKU struct {
	SKUID     string  `json:"skuId"`
	Name      string  `json:"name"`
	Price     float64 `json:"price"`
	DealPrice float64 `json:"dealPrice"`
}

// GoodsInfo is the normalized product record shared between the Douyin lookup,
// cached goods views and the script/storyboard planner.
type GoodsInfo struct {
	ProductID                string              `json:"productId"`
	PromotionID              string              `json:"promotionId,omitempty"`
	ShopID                   string              `json:"shopId,omitempty"`
	AwemeID                  string              `json:"awemeId,omitempty"`
	Title                    string              `json:"title"`
	ShortTitle               string              `json:"shortTitle,omitempty"`
	Category                 string              `json:"category,omitempty"`
	SalePrice                float64             `json:"salePrice"`
	OriginalPrice            float64             `json:"originalPrice"`
	Sold                     int64               `json:"sold"`
	CommentCount             int64               `json:"commentCount"`
	ShopName                 string              `json:"shopName,omitempty"`
	ShopScore                float64             `json:"shopScore,omitempty"`
	MainImage                string              `json:"mainImage,omitempty"`
	Images                   []string            `json:"images"`
	DetailImages             []string            `json:"detailImages"`
	ImportedImageResourceIDs []string            `json:"importedImageResourceIds,omitempty"`
	SKUs                     []GoodsSKU          `json:"skus"`
	Services                 []string            `json:"services"`
	Logistics                []string            `json:"logistics"`
	Attributes               map[string][]string `json:"attributes"`
	CommentTags              []string            `json:"commentTags"`
	VideoDesc                string              `json:"videoDesc"`
	AuthorName               string              `json:"authorName"`
	AnchorSuffix             string              `json:"anchorSuffix,omitempty"`
	ShipText                 string              `json:"shipText,omitempty"`
	Partial                  bool                `json:"partial,omitempty"`
	Notice                   string              `json:"notice,omitempty"`
}

// ProductBriefProfile captures the brief constraints the AI plan must obey.
type ProductBriefProfile struct {
	ProductName          string   `json:"productName,omitempty"`
	TargetAudience       []string `json:"targetAudience"`
	CoreSellingPoints    []string `json:"coreSellingPoints"`
	MustMentionMechanism []string `json:"mustMentionMechanism"`
	MustMentionPrice     []string `json:"mustMentionPrice"`
	PromoMechanism       string   `json:"promoMechanism,omitempty"`
	CreatorPersona       string   `json:"creatorPersona"`
	ForbiddenWords       []string `json:"forbiddenWords"`
}

// ShootPrep is the production checklist generated alongside the script.
type ShootPrep struct {
	Scenes        []string `json:"scenes"`
	Outfits       []string `json:"outfits"`
	Lighting      []string `json:"lighting"`
	PhoneSettings []string `json:"phoneSettings"`
	Audio         []string `json:"audio"`
	Props         []string `json:"props"`
}

// ScriptShot is one shot line of a script version.
type ScriptShot struct {
	Label           string `json:"label"`
	DurationSec     int    `json:"durationSec"`
	CameraNote      string `json:"cameraNote"`
	ActionNote      string `json:"actionNote"`
	SpokenText      string `json:"spokenText"`
	OverlayText     string `json:"overlayText"`
	SoundEffect     string `json:"soundEffect"`
	CertificateNote string `json:"certificateNote,omitempty"`
}

// ScriptVersion is one complete strategy variant in the plan matrix.
type ScriptVersion struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Angle       string       `json:"angle"`
	Summary     string       `json:"summary"`
	DurationSec int          `json:"durationSec"`
	Shots       []ScriptShot `json:"shots"`
}

// ScriptTopics separates mandatory and optional publish hashtags.
type ScriptTopics struct {
	Required []string `json:"required"`
	Optional []string `json:"optional"`
}

// ScriptPlan is the structured creative plan returned by the planner. Older
// plans persisted before oral scripts and publish copies were introduced carry
// zero values for the new fields and stay readable.
type ScriptPlan struct {
	Summary         string          `json:"summary"`
	OralScript      string          `json:"oralScript"`
	StrategySummary string          `json:"strategySummary"`
	ShootPrep       ShootPrep       `json:"shootPrep"`
	ComplianceTips  []string        `json:"complianceTips"`
	PublishCopies   []string        `json:"publishCopies"`
	Topics          ScriptTopics    `json:"topics"`
	Versions        []ScriptVersion `json:"versions"`
}

// HookSuggestion is an AI-generated visual alternative for a storyboard slot.
type HookSuggestion struct {
	ID          string `json:"id"`
	Style       string `json:"style"`
	StyleLabel  string `json:"styleLabel"`
	Title       string `json:"title"`
	Reason      string `json:"reason"`
	MediaKind   string `json:"mediaKind"`
	Prompt      string `json:"prompt"`
	DurationSec int    `json:"durationSec"`
}

// SlotAssetCandidate is one generated asset attached to a storyboard slot.
type SlotAssetCandidate struct {
	ID         string `json:"id"`
	TaskID     string `json:"taskId"`
	ResourceID string `json:"resourceId"`
	MediaKind  string `json:"mediaKind"`
	Style      string `json:"style"`
	Label      string `json:"label"`
	Status     string `json:"status"`
	Selected   bool   `json:"selected"`
	Error      string `json:"error,omitempty"`
}

// StoryboardShot is one editable row of the four-stage storyboard.
type StoryboardShot struct {
	ID                     string               `json:"id"`
	Order                  int                  `json:"order"`
	Section                string               `json:"section"`
	Label                  string               `json:"label"`
	DurationSec            int                  `json:"durationSec"`
	CameraNote             string               `json:"cameraNote"`
	ActionNote             string               `json:"actionNote"`
	SpokenText             string               `json:"spokenText"`
	OverlayText            string               `json:"overlayText"`
	SoundEffect            string               `json:"soundEffect"`
	SlotType               string               `json:"slotType"`
	AISuggestions          []HookSuggestion     `json:"aiSuggestions"`
	Candidates             []SlotAssetCandidate `json:"candidates"`
	SelectedAssetID        string               `json:"selectedAssetId"`
	ProductImageResourceID string               `json:"productImageResourceId"`
}

// EDLRemovedSegment records a cut taken out of a raw take (silence, NG retake).
type EDLRemovedSegment struct {
	SourceResourceID string `json:"sourceResourceId"`
	StartMs          int64  `json:"startMs"`
	EndMs            int64  `json:"endMs"`
	Reason           string `json:"reason"`
	Text             string `json:"text"`
}

// EDLItem is one clip in final playback order.
type EDLItem struct {
	ID               string  `json:"id"`
	ShotID           string  `json:"shotId"`
	Section          string  `json:"section"`
	Kind             string  `json:"kind"`
	SourceResourceID string  `json:"sourceResourceId"`
	StartMs          int64   `json:"startMs"`
	EndMs            int64   `json:"endMs"`
	Speed            float64 `json:"speed"`
	Enabled          bool    `json:"enabled"`
	SpokenText       string  `json:"spokenText"`
	OverlayText      string  `json:"overlayText"`
	PipResourceID    string  `json:"pipResourceId"`
	PipPosition      string  `json:"pipPosition"`
}

// EDLSubtitle is one subtitle cue in the edit decision list.
type EDLSubtitle struct {
	StartMs   int64  `json:"startMs"`
	EndMs     int64  `json:"endMs"`
	Text      string `json:"text"`
	Highlight bool   `json:"highlight"`
}

// CommerceEDL is the reviewable edit decision list produced by alignment.
type CommerceEDL struct {
	AspectRatio     string              `json:"aspectRatio"`
	TargetFPS       int                 `json:"targetFps"`
	RemovedSegments []EDLRemovedSegment `json:"removedSegments"`
	Items           []EDLItem           `json:"items"`
	Subtitles       []EDLSubtitle       `json:"subtitles"`
	UpdatedAt       time.Time           `json:"updatedAt"`
}

// OutputVideoRecord is one rendered final cut variant.
type OutputVideoRecord struct {
	ID              string    `json:"id"`
	VariantLabel    string    `json:"variantLabel"`
	HookCandidateID string    `json:"hookCandidateId"`
	ResourceID      string    `json:"resourceId"`
	DurationMs      int64     `json:"durationMs"`
	Width           int       `json:"width"`
	Height          int       `json:"height"`
	BurnedSubs      bool      `json:"burnedSubs"`
	CreatedAt       time.Time `json:"createdAt"`
}

// CommerceProject is the owner-scoped persisted commerce project.
type CommerceProject struct {
	ID                string              `gorm:"primaryKey;size:64" json:"id"`
	OwnerID           string              `gorm:"not null;index;size:64" json:"ownerId"`
	Name              string              `gorm:"not null;size:200" json:"name"`
	ShareText         string              `gorm:"type:text" json:"shareText"`
	ProductID         string              `gorm:"size:64" json:"productId"`
	Goods             GoodsInfo           `gorm:"type:text;serializer:json" json:"goods"`
	FeishuURL         string              `gorm:"type:text" json:"feishuUrl"`
	BriefText         string              `gorm:"type:text" json:"briefText"`
	Profile           ProductBriefProfile `gorm:"type:text;serializer:json" json:"profile"`
	ScriptPlan        ScriptPlan          `gorm:"type:text;serializer:json" json:"scriptPlan"`
	SelectedVersionID string              `gorm:"size:128" json:"selectedVersionId"`
	Storyboard        []StoryboardShot    `gorm:"type:text;serializer:json" json:"storyboard"`
	RawVideoIDs       []string            `gorm:"type:text;serializer:json" json:"rawVideoIds"`
	EDL               CommerceEDL         `gorm:"type:text;serializer:json" json:"edl"`
	Outputs           []OutputVideoRecord `gorm:"type:text;serializer:json" json:"outputs"`
	Status            string              `gorm:"not null;size:32" json:"status"`
	Version           int64               `gorm:"not null" json:"version"`
	CreatedAt         time.Time           `json:"createdAt"`
	UpdatedAt         time.Time           `json:"updatedAt"`
}

func (CommerceProject) TableName() string { return "commerce_projects" }

// GoodsCache is the 24h persistent cache of resolved goods records.
type GoodsCache struct {
	Key       string    `gorm:"primaryKey;size:128"`
	Goods     GoodsInfo `gorm:"type:text;serializer:json"`
	ExpiresAt time.Time `gorm:"index;not null"`
	UpdatedAt time.Time
}

func (GoodsCache) TableName() string { return "commerce_goods_cache" }
