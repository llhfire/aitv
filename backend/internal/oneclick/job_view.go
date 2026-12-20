package oneclick

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

type jobMeta struct {
	Title       string
	Summary     string
	Mode        string
	Ratio       string
	DurationSec int
}

func snippet(value string, limit int) string {
	value = strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
	if limit <= 0 {
		return ""
	}
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return string(runes[:limit]) + "…"
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// deriveJobMeta produces owner-facing list metadata without exposing the raw
// input JSON. It is stored on the job row so SQL search/pagination stays cheap.
func deriveJobMeta(kind, raw string) jobMeta {
	var in struct {
		Mode           string `json:"mode"`
		Text           string `json:"text"`
		Style          string `json:"style"`
		Duration       int    `json:"duration"`
		Ratio          string `json:"ratio"`
		Resolution     string `json:"resolution"`
		ReferenceMode  string `json:"referenceMode"`
		ReferenceVideo string `json:"referenceVideo"`
		ProductNote    string `json:"productNote"`
		ExtraNote      string `json:"extraNote"`
		VideoPrompt    string `json:"videoPrompt"`
		PromptOverride string `json:"promptOverride"`
		ExistingImage  string `json:"existingImage"`
		Plan           struct {
			Idea               string `json:"idea"`
			VideoPrompt        string `json:"videoPrompt"`
			ProductImagePrompt string `json:"productImagePrompt"`
			Ratio              string `json:"ratio"`
		} `json:"plan"`
		Script struct {
			Title   string `json:"title"`
			Setting string `json:"setting"`
		} `json:"script"`
		Operation string `json:"operation"`
	}
	meta := jobMeta{}
	if json.Unmarshal([]byte(raw), &in) != nil {
		return meta
	}
	switch kind {
	case "marketing-studio":
		meta.Title = snippet(firstNonEmpty(in.VideoPrompt, in.PromptOverride, "未命名产品口播广告"), 46)
		meta.Summary = snippet(firstNonEmpty(in.VideoPrompt, in.PromptOverride, in.Plan.Idea), 120)
		if in.ExistingImage != "" {
			meta.Mode = "existing-first-frame"
		} else {
			meta.Mode = "auto-first-frame"
		}
		meta.Ratio = in.Ratio
		meta.DurationSec = in.Duration
	case "drama-studio":
		if in.Mode == "script" {
			meta.Mode = "script"
			meta.Title = snippet(firstNonEmpty(in.Text, "未命名短剧脚本"), 46)
			meta.Summary = snippet(in.Text, 120)
			meta.Ratio = in.Plan.Ratio
		} else {
			meta.Mode = in.Operation
			meta.Title = snippet(firstNonEmpty(in.Script.Title, "未命名短剧"), 46)
			meta.Summary = snippet(firstNonEmpty(in.Script.Setting, in.Script.Title), 120)
			meta.Ratio = in.Ratio
		}
	case "ad-skit":
		if in.Mode == "script" {
			meta.Mode = "script"
			meta.Title = snippet(firstNonEmpty(in.Text, "未命名搞笑小剧场脚本"), 46)
			meta.Summary = snippet(in.Text, 120)
		} else {
			meta.Title = snippet(firstNonEmpty(in.Plan.Idea, in.Plan.VideoPrompt, "未命名搞笑带货小剧场"), 46)
			meta.Summary = snippet(firstNonEmpty(in.Plan.ProductImagePrompt, in.Plan.VideoPrompt), 120)
			meta.DurationSec = 15
		}
	case "ad-reference":
		if in.ReferenceMode == "replica" {
			meta.Mode = "replica"
			meta.Title = "整片复刻 · " + snippet(firstNonEmpty(in.ProductNote, in.ExtraNote, "原片复刻"), 40)
			meta.Summary = snippet(strings.TrimSpace(in.ProductNote+" "+in.ExtraNote), 120)
		} else if in.ReferenceMode == "reference" {
			meta.Mode = "reference"
			meta.Title = "参考新片 · " + snippet(firstNonEmpty(in.ProductNote, in.ExtraNote, "参考生成新片"), 40)
			meta.Summary = snippet(strings.TrimSpace(in.ProductNote+" "+in.ExtraNote), 120)
			meta.Ratio = in.Ratio
			if in.Duration > 0 {
				meta.DurationSec = in.Duration
			}
		} else {
			meta.Mode = "edit"
			meta.Title = "编辑原片 · " + snippet(firstNonEmpty(in.ProductNote, in.ExtraNote, "编辑原视频"), 40)
			meta.Summary = snippet(strings.TrimSpace(in.ProductNote+" "+in.ExtraNote), 120)
		}
	case "voice-only":
		meta.Title = snippet(firstNonEmpty(in.Text, "未命名配音"), 46)
		meta.Summary = snippet(in.Text, 120)
	default:
		meta.Title = "制作任务"
	}
	return meta
}

// JobView augments a persisted job with owner-scoped derived presentation
// fields. Raw input JSON is never included in list responses.
type JobView struct {
	Job
	CreditTotal     int64  `json:"creditTotal"`
	CoverResourceID string `json:"coverResourceId,omitempty"`
}

func coverResourceOf(job *Job) string {
	if job.Status != "completed" || job.Output == "" {
		return ""
	}
	var parsed struct {
		VideoResourceID string `json:"videoResourceId"`
		AudioResourceID string `json:"audioResourceId"`
	}
	if json.Unmarshal([]byte(job.Output), &parsed) != nil {
		return ""
	}
	if parsed.VideoResourceID != "" {
		return parsed.VideoResourceID
	}
	return parsed.AudioResourceID
}

// InputSummary is a safe parameter digest for the owner's detail page and
// "copy parameters to new task" affordance. It never contains credentials,
// signed URLs or arbitrary nested input.
type InputSummary struct {
	Mode                string `json:"mode,omitempty"`
	Ratio               string `json:"ratio,omitempty"`
	Duration            int    `json:"duration,omitempty"`
	Resolution          string `json:"resolution,omitempty"`
	ProductNote         string `json:"productNote,omitempty"`
	ExtraNote           string `json:"extraNote,omitempty"`
	VideoPrompt         string `json:"videoPrompt,omitempty"`
	PromptOverride      string `json:"promptOverride,omitempty"`
	ProductImagePrompt  string `json:"productImagePrompt,omitempty"`
	PlanIdea            string `json:"planIdea,omitempty"`
	Text                string `json:"text,omitempty"`
	Style               string `json:"style,omitempty"`
	VoiceText           string `json:"voiceText,omitempty"`
	NewVoice            bool   `json:"newVoice,omitempty"`
	ScriptTitle         string `json:"scriptTitle,omitempty"`
	Operation           string `json:"operation,omitempty"`
	Target              string `json:"target,omitempty"`
	ProductRefCount     int    `json:"productRefCount"`
	AvatarRefCount      int    `json:"avatarRefCount"`
	ReferenceVideoCount int    `json:"referenceVideoCount"`
	AudioRefCount       int    `json:"audioRefCount"`
	EditImageCount      int    `json:"editImageCount,omitempty"`
	HasEditVideo        bool   `json:"hasEditVideo,omitempty"`
}

func safeInputSummary(kind, raw string) InputSummary {
	summary := InputSummary{}
	var in struct {
		Mode            string   `json:"mode"`
		Text            string   `json:"text"`
		Style           string   `json:"style"`
		Duration        int      `json:"duration"`
		Ratio           string   `json:"ratio"`
		Resolution      string   `json:"resolution"`
		ReferenceMode   string   `json:"referenceMode"`
		ReferenceVideo  string   `json:"referenceVideo"`
		ReferenceVideos []string `json:"referenceVideos"`
		ProductRefs     []string `json:"productRefs"`
		AvatarRef       string   `json:"avatarRef"`
		AudioRefs       []string `json:"audioRefs"`
		ProductNote     string   `json:"productNote"`
		ExtraNote       string   `json:"extraNote"`
		VideoPrompt     string   `json:"videoPrompt"`
		PromptOverride  string   `json:"promptOverride"`
		NewVoice        bool     `json:"newVoice"`
		VoiceText       string   `json:"voiceText"`
		Operation       string   `json:"operation"`
		Target          string   `json:"target"`
		Plan            struct {
			Idea               string `json:"idea"`
			VideoPrompt        string `json:"videoPrompt"`
			ProductImagePrompt string `json:"productImagePrompt"`
			Ratio              string `json:"ratio"`
		} `json:"plan"`
		Script struct {
			Title string `json:"title"`
		} `json:"script"`
	}
	if json.Unmarshal([]byte(raw), &in) != nil {
		return summary
	}
	summary.Mode = firstNonEmpty(in.Mode, in.ReferenceMode)
	summary.Ratio = firstNonEmpty(in.Ratio, in.Plan.Ratio)
	summary.Duration = in.Duration
	summary.Resolution = in.Resolution
	summary.ProductNote = in.ProductNote
	summary.ExtraNote = in.ExtraNote
	summary.VideoPrompt = firstNonEmpty(in.VideoPrompt, in.Plan.VideoPrompt)
	summary.PromptOverride = in.PromptOverride
	summary.ProductImagePrompt = in.Plan.ProductImagePrompt
	summary.PlanIdea = in.Plan.Idea
	summary.Text = in.Text
	summary.Style = in.Style
	summary.VoiceText = in.VoiceText
	summary.NewVoice = in.NewVoice
	summary.ScriptTitle = in.Script.Title
	summary.Operation = in.Operation
	summary.Target = in.Target
	summary.ProductRefCount = len(in.ProductRefs)
	if in.AvatarRef != "" {
		summary.AvatarRefCount = 1
	}
	summary.ReferenceVideoCount = len(in.ReferenceVideos)
	if in.ReferenceVideo != "" && (in.ReferenceMode == "reference" || in.ReferenceMode == "replica") {
		summary.ReferenceVideoCount++
	}
	summary.AudioRefCount = len(in.AudioRefs)
	if kind == "ad-reference" && in.ReferenceMode != "reference" && in.ReferenceMode != "replica" {
		summary.HasEditVideo = in.ReferenceVideo != ""
		summary.EditImageCount = len(in.ProductRefs)
		if in.AvatarRef != "" {
			summary.EditImageCount++
		}
		summary.ReferenceVideoCount = 0
	}
	return summary
}
