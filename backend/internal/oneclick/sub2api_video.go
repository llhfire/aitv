package oneclick

import (
	"encoding/json"
	"strconv"
	"strings"

	"infinite-canvas/backend/internal/protocol"
)

// sub2APIVideoShape describes the media shape of a video generation request
// without touching upstream URLs. It is shared by pre-submit validation and
// the provider payload builder so both paths enforce the same rules.
type sub2APIVideoShape struct {
	edit       bool
	reference  bool
	mode       string
	imageCount int
	videoCount int
	audioCount int
}

func classifySub2APIVideo(kind, step, stage string, input json.RawMessage, refCount int) sub2APIVideoShape {
	var parsed struct {
		ReferenceMode   string   `json:"referenceMode"`
		ReferenceVideo  string   `json:"referenceVideo"`
		ReferenceVideos []string `json:"referenceVideos"`
		AudioRefs       []string `json:"audioRefs"`
	}
	_ = json.Unmarshal(input, &parsed)
	edit := stage == "video_edit"
	reference := kind == "ad-reference" && (parsed.ReferenceMode == "reference" || parsed.ReferenceMode == "replica") && stage == "video_generate"
	videoCount := 0
	if reference {
		videoCount = len(parsed.ReferenceVideos)
		if parsed.ReferenceVideo != "" {
			videoCount++
		}
	}
	imageCount := refCount - videoCount
	audioCount := 0
	mode := ""
	switch {
	case edit:
		videoCount = 1
		audioCount = len(parsed.AudioRefs)
		imageCount = refCount - 1 - audioCount
		mode = "edit"
	case reference:
		mode = "reference"
	case kind == "drama-studio" && stage == "video_generate" && refCount > 0:
		// Pure-image drama shots must not send omni_reference_task_type; the
		// protocol helper removes it when no video/audio reference is present.
		mode = "reference"
	}
	if imageCount < 0 {
		imageCount = 0
	}
	return sub2APIVideoShape{
		edit:       edit,
		reference:  reference,
		mode:       mode,
		imageCount: imageCount,
		videoCount: videoCount,
		audioCount: audioCount,
	}
}

func sub2APIGenerateAudio() *bool {
	enabled := true
	return &enabled
}

// sub2APIVideoValidationError carries only a safe, non-arbitrary explanation
// for quote callers while remaining classifiable as ErrInvalid.
type sub2APIVideoValidationError struct {
	message string
}

func (e *sub2APIVideoValidationError) Error() string { return e.message }
func (e *sub2APIVideoValidationError) Unwrap() error { return ErrInvalid }

func safeSub2APIVideoApplyError(err error, hasVideoOrAudio bool) string {
	msg := err.Error()
	switch {
	case strings.HasPrefix(msg, "不支持的比例"):
		return "视频比例仅支持 16:9、9:16、1:1、4:3、3:4、21:9"
	case strings.HasPrefix(msg, "不支持的分辨率"):
		return "视频分辨率仅支持 720p、1080p、1k、2k、4k"
	case strings.HasPrefix(msg, "不支持的视频生成模式"):
		return "视频生成模式仅支持 reference 或 edit（普通生成留空）"
	case strings.HasPrefix(msg, "仅使用参考图片时最多支持 10 张"):
		return "仅使用参考图片时最多支持 10 张"
	case strings.HasPrefix(msg, "当前视频接口不支持关闭生成音频"):
		return msg
	case strings.HasPrefix(msg, "视频编辑模式需要且只能包含 1 段原视频"):
		return "视频编辑模式需要且只能包含 1 段原视频"
	case strings.HasPrefix(msg, "视频时长"):
		return msg
	default:
		if hasVideoOrAudio {
			return "带视频或音频参考时视频时长仅支持 4-30 秒整数或 -1（自动）"
		}
		return "视频时长仅支持 5-30 秒整数或 -1（自动）"
	}
}

func validateSub2APIVideoOptions(opts protocol.Sub2APIVideoOptions) error {
	if opts.GenerateAudio == nil {
		opts.GenerateAudio = sub2APIGenerateAudio()
	}
	hasVideoOrAudio := opts.VideoCount > 0 || opts.AudioCount > 0
	if strings.TrimSpace(opts.Mode) == "edit" {
		if opts.ImageCount > maxEditImageRefs {
			return &sub2APIVideoValidationError{message: "视频编辑最多支持 4 张参考图"}
		}
	} else {
		duration := opts.Duration
		if duration == 0 {
			duration = 5
		}
		if err := protocol.ValidateSub2APIVideoDuration(duration, hasVideoOrAudio); err != nil {
			return &sub2APIVideoValidationError{message: err.Error()}
		}
	}
	if err := protocol.ApplySub2APIVideoOptions(map[string]any{}, opts); err != nil {
		return &sub2APIVideoValidationError{message: safeSub2APIVideoApplyError(err, hasVideoOrAudio)}
	}
	return nil
}

// prepareVideoStage normalizes legacy non-sub2api durations exactly as before
// and validates sub2api durations/resolution/ratio before any budget line or
// provider submission is created.
func prepareVideoStage(r *StageRequest) error {
	if r == nil || (r.Model.Stage != "video_generate" && r.Model.Stage != "video_edit") {
		return nil
	}
	if r.Model.VideoProtocol != protocol.Sub2APIVideoProtocol {
		if r.Kind == "marketing-studio" && r.Step == "video" && (r.Duration < 4 || r.Duration > 15) {
			r.Duration = 8
		}
		if r.Kind == "drama-studio" && strings.HasPrefix(r.Step, "shot-") && (r.Duration < 4 || r.Duration > 15) {
			r.Duration = 8
		}
		return nil
	}
	shape := classifySub2APIVideo(r.Kind, r.Step, r.Model.Stage, r.Input, len(r.References))
	opts := protocol.Sub2APIVideoOptions{
		Mode:          shape.mode,
		ImageCount:    shape.imageCount,
		VideoCount:    shape.videoCount,
		AudioCount:    shape.audioCount,
		Duration:      r.Duration,
		Ratio:         r.Ratio,
		Resolution:    r.Resolution,
		GenerateAudio: sub2APIGenerateAudio(),
	}
	if shape.edit {
		opts.Duration = -1
	} else if opts.Duration == 0 {
		opts.Duration = 5
	}
	if err := validateSub2APIVideoOptions(opts); err != nil {
		return ErrDefiniteFailure
	}
	r.Duration = opts.Duration
	return nil
}

// validateSub2APIVideoQuote mirrors the provider constraints at quote and
// confirmation time. It only applies when the resolved video model opts into
// the sub2api protocol, leaving other channels untouched.
func validateSub2APIVideoQuote(kind string, raw json.RawMessage, videoProtocol, lineName, stage string) error {
	if stage != "video_generate" && stage != "video_edit" {
		return nil
	}
	if index, ok := segmentIndexFromLine(lineName, "replica-video-"); ok {
		if kind != "ad-reference" || (stage == "video_edit" && videoProtocol != protocol.Sub2APIVideoProtocol) {
			return ErrInvalid
		}
		if videoProtocol == protocol.Sub2APIVideoProtocol {
			return validateReplicaVideoQuote(raw, index, stage)
		}
		return nil
	}
	if kind == "ad-reference" && isReferenceEditLine(lineName) && stage == "video_edit" && videoProtocol != protocol.Sub2APIVideoProtocol {
		return &sub2APIVideoValidationError{message: "编辑原视频仅支持绑定 Sub2API 视频协议的模型"}
	}
	if videoProtocol != protocol.Sub2APIVideoProtocol {
		return nil
	}
	fail := func(err error) error {
		return err
	}
	switch kind {
	case "marketing-studio":
		if lineName != "video" {
			return nil
		}
		var in struct {
			Duration    int    `json:"duration"`
			Resolution  string `json:"resolution"`
			ProductRefs []string
			AvatarRef   string `json:"avatarRef"`
			Existing    string `json:"existingImage"`
			Plan        struct {
				Ratio string `json:"ratio"`
			} `json:"plan"`
		}
		if json.Unmarshal(raw, &in) != nil {
			return ErrInvalid
		}
		duration := in.Duration
		images := len(in.ProductRefs)
		if in.AvatarRef != "" {
			images++
		}
		if in.Existing != "" {
			images = 1
		}
		opts := protocol.Sub2APIVideoOptions{
			Mode:          "",
			ImageCount:    images,
			Duration:      duration,
			Ratio:         in.Plan.Ratio,
			Resolution:    in.Resolution,
			GenerateAudio: sub2APIGenerateAudio(),
		}
		if err := validateSub2APIVideoOptions(opts); err != nil {
			return fail(err)
		}
	case "ad-skit":
		if lineName != "video" {
			return nil
		}
		var in struct {
			ProductRefs []string `json:"productRefs"`
		}
		_ = json.Unmarshal(raw, &in)
		opts := protocol.Sub2APIVideoOptions{
			Mode:          "",
			ImageCount:    len(in.ProductRefs) + 1,
			Duration:      15,
			GenerateAudio: sub2APIGenerateAudio(),
		}
		if err := validateSub2APIVideoOptions(opts); err != nil {
			return fail(err)
		}
	case "drama-studio":
		if !strings.HasPrefix(lineName, "shot-") {
			return nil
		}
		index, err := strconv.Atoi(strings.TrimPrefix(lineName, "shot-"))
		if err != nil || index < 0 {
			return ErrInvalid
		}
		var in struct {
			Script      DramaScript `json:"script"`
			Resolution  string      `json:"resolution"`
			Ratio       string      `json:"ratio"`
			ProductRefs []string    `json:"productRefs"`
		}
		if json.Unmarshal(raw, &in) != nil || index >= len(in.Script.Segments) {
			return ErrInvalid
		}
		segment := in.Script.Segments[index]
		duration := segment.Duration
		images := 1 // scene
		if segment.Product {
			images += len(in.ProductRefs)
		}
		images += len(segment.Cast)
		opts := protocol.Sub2APIVideoOptions{
			Mode:          "reference",
			ImageCount:    images,
			Duration:      duration,
			Ratio:         in.Ratio,
			Resolution:    in.Resolution,
			GenerateAudio: sub2APIGenerateAudio(),
		}
		if err := validateSub2APIVideoOptions(opts); err != nil {
			return fail(err)
		}
	case "ad-reference":
		var in struct {
			ReferenceVideo  string   `json:"referenceVideo"`
			ReferenceVideos []string `json:"referenceVideos"`
			ProductRefs     []string `json:"productRefs"`
			AvatarRef       string   `json:"avatarRef"`
			AudioRefs       []string `json:"audioRefs"`
			Duration        int      `json:"duration"`
			Ratio           string   `json:"ratio"`
		}
		if isReferenceNewLine(lineName) && stage == "video_generate" {
			if json.Unmarshal(raw, &in) != nil {
				return ErrInvalid
			}
			videos := len(in.ReferenceVideos)
			if in.ReferenceVideo != "" {
				videos++
			}
			images := len(in.ProductRefs)
			if in.AvatarRef != "" {
				images++
			}
			segmentDuration := in.Duration
			if lineName != "reference-new" {
				index, ok := segmentIndexFromLine(lineName, "reference-new-")
				if !ok || !isLongVideoDuration(in.Duration) {
					return ErrInvalid
				}
				segments := splitVideoSegments(in.Duration)
				if index >= len(segments) {
					return ErrInvalid
				}
				segmentDuration = segments[index]
			}
			opts := protocol.Sub2APIVideoOptions{
				Mode:          "reference",
				ImageCount:    images,
				VideoCount:    videos,
				Duration:      segmentDuration,
				Ratio:         in.Ratio,
				Resolution:    "720p",
				GenerateAudio: sub2APIGenerateAudio(),
			}
			if err := validateSub2APIVideoOptions(opts); err != nil {
				return fail(err)
			}
		} else if isReferenceEditLine(lineName) && stage == "video_edit" {
			if json.Unmarshal(raw, &in) != nil {
				return ErrInvalid
			}
			images := len(in.ProductRefs)
			if in.AvatarRef != "" {
				images++
			}
			opts := protocol.Sub2APIVideoOptions{
				Mode:          "edit",
				ImageCount:    images,
				VideoCount:    1,
				AudioCount:    len(in.AudioRefs),
				Duration:      -1,
				Ratio:         "adaptive",
				Resolution:    "720p",
				GenerateAudio: sub2APIGenerateAudio(),
			}
			if err := validateSub2APIVideoOptions(opts); err != nil {
				return fail(err)
			}
		}
	}
	return nil
}
