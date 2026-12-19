package protocol

import (
	"fmt"
	"strings"
)

// Sub2APIVideoProtocol is the protocol identifier used by the sub2api video
// generation endpoint. It is kept here so callers share a single constant.
const Sub2APIVideoProtocol = "sub2api"

// Sub2APIVideoOptions describes the caller intent and normalized media counts
// for a sub2api video generation request.
type Sub2APIVideoOptions struct {
	Mode          string
	ImageCount    int
	VideoCount    int
	AudioCount    int
	Duration      int
	Ratio         string
	Resolution    string
	GenerateAudio *bool
}

var sub2APIVideoRatios = map[string]bool{
	"16:9": true,
	"9:16": true,
	"1:1":  true,
	"4:3":  true,
	"3:4":  true,
	"21:9": true,
}

var sub2APIVideoResolutions = map[string]bool{
	"720p":  true,
	"1080p": true,
	"1k":    true,
	"2k":    true,
	"4k":    true,
}

// ValidateSub2APIVideoDuration validates a requested video duration without
// performing any network access. A duration of 0 means "use the default"
// (5 seconds), and -1 means "let the model choose". Duration limits depend on
// whether video or audio reference material is present.
func ValidateSub2APIVideoDuration(duration int, hasVideoOrAudio bool) error {
	if duration == 0 || duration == -1 {
		return nil
	}
	if duration < 0 {
		return fmt.Errorf("视频时长仅支持整数秒或 -1（自动），%s", sub2APIDurationRangeText(hasVideoOrAudio))
	}
	if hasVideoOrAudio {
		if duration < 4 || duration > 30 {
			return fmt.Errorf("带视频或音频参考时视频时长仅支持 4-30 秒整数或 -1（自动），当前为 %d 秒", duration)
		}
		return nil
	}
	if duration < 5 || duration > 30 {
		return fmt.Errorf("视频时长仅支持 5-30 秒整数或 -1（自动），当前为 %d 秒", duration)
	}
	return nil
}

func sub2APIDurationRangeText(hasVideoOrAudio bool) string {
	if hasVideoOrAudio {
		return "带视频或音频参考时仅支持 4-30 秒整数"
	}
	return "仅支持 5-30 秒整数"
}

// ApplySub2APIVideoOptions mutates only the protocol-owned fields of payload
// based on opts. It never modifies caller-built text/content entries.
func ApplySub2APIVideoOptions(payload map[string]any, opts Sub2APIVideoOptions) error {
	if payload == nil {
		return fmt.Errorf("视频请求参数为空")
	}

	mode := strings.TrimSpace(opts.Mode)
	if mode != "" && mode != "reference" && mode != "edit" {
		return fmt.Errorf("不支持的视频生成模式 %q", opts.Mode)
	}

	hasVideoOrAudio := opts.VideoCount > 0 || opts.AudioCount > 0

	if opts.GenerateAudio != nil && !*opts.GenerateAudio {
		return fmt.Errorf("当前视频接口不支持关闭生成音频，请移除 generate_audio=false 设置")
	}

	if mode == "edit" {
		if opts.VideoCount != 1 {
			return fmt.Errorf("视频编辑模式需要且只能包含 1 段原视频，当前为 %d 段", opts.VideoCount)
		}
		payload["omni_reference_task_type"] = "edit"
		payload["duration"] = -1
		payload["ratio"] = "adaptive"
		payload["resolution"] = "720p"
		payload["watermark"] = false
		if opts.GenerateAudio != nil {
			payload["generate_audio"] = true
		} else {
			delete(payload, "generate_audio")
		}
		return nil
	}

	if !hasVideoOrAudio && opts.ImageCount > 10 {
		return fmt.Errorf("仅使用参考图片时最多支持 10 张，当前为 %d 张", opts.ImageCount)
	}

	duration := opts.Duration
	if duration == 0 {
		duration = 5
	}
	if err := ValidateSub2APIVideoDuration(duration, hasVideoOrAudio); err != nil {
		return err
	}

	ratio := strings.TrimSpace(opts.Ratio)
	if ratio != "" && ratio != "adaptive" && !sub2APIVideoRatios[ratio] {
		return fmt.Errorf("不支持的比例 %q，仅支持 16:9、9:16、1:1、4:3、3:4、21:9", opts.Ratio)
	}

	resolution := strings.ToLower(strings.TrimSpace(opts.Resolution))
	if resolution == "" {
		resolution = "720p"
	}
	if !sub2APIVideoResolutions[resolution] {
		return fmt.Errorf("不支持的分辨率 %q，仅支持 720p、1080p、1k、2k、4k", opts.Resolution)
	}

	if mode == "reference" && hasVideoOrAudio {
		payload["omni_reference_task_type"] = "reference"
	} else {
		delete(payload, "omni_reference_task_type")
	}

	payload["duration"] = duration

	if ratio == "" || ratio == "adaptive" {
		// Normal generation omits adaptive; the upstream removes it anyway.
		delete(payload, "ratio")
	} else {
		payload["ratio"] = ratio
	}

	payload["resolution"] = resolution

	payload["watermark"] = false

	if opts.GenerateAudio != nil && *opts.GenerateAudio {
		payload["generate_audio"] = true
	} else {
		delete(payload, "generate_audio")
	}
	return nil
}
