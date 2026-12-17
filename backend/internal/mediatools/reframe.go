package mediatools

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	MinReframeDimension    = 240
	MaxReframeDimension    = 1920
	DefaultReframeLongSide = 1280
	reframeFitCrop         = "crop"
	reframeFitPadBlur      = "pad_blur"
	reframeFitPadBlack     = "pad_black"
	defaultBlurSigma       = 24
)

var reframeRatioPattern = regexp.MustCompile(`^([1-9][0-9]{0,2}):([1-9][0-9]{0,2})$`)

// ReframeOptions describes a validated aspect-ratio conversion request.
// Ratio uses "<w>:<h>" form (for example "9:16"); Width/Height optionally pin
// the output resolution and are clamped to safe even bounds [240, 1920].
type ReframeOptions struct {
	Ratio  string `json:"ratio"`
	Fit    string `json:"fit"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type reframePlan struct {
	fit    string
	width  int
	height int
}

func parseReframeRatio(raw string) (int, int, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, 0, false, nil
	}
	matches := reframeRatioPattern.FindStringSubmatch(trimmed)
	if matches == nil {
		return 0, 0, false, fmt.Errorf("%w：画面比例格式无效，应为 宽:高（如 9:16）", ErrInvalidMedia)
	}
	ratioW, errW := strconv.Atoi(matches[1])
	ratioH, errH := strconv.Atoi(matches[2])
	if errW != nil || errH != nil || ratioW <= 0 || ratioH <= 0 {
		return 0, 0, false, fmt.Errorf("%w：画面比例格式无效", ErrInvalidMedia)
	}
	return ratioW, ratioH, true, nil
}

func clampReframeDimension(value int) int {
	if value < MinReframeDimension {
		value = MinReframeDimension
	}
	if value > MaxReframeDimension {
		value = MaxReframeDimension
	}
	return evenDimension(value)
}

func planReframe(opts ReframeOptions) (reframePlan, error) {
	fit := strings.ToLower(strings.TrimSpace(opts.Fit))
	if fit == "" {
		fit = reframeFitCrop
	}
	switch fit {
	case reframeFitCrop, reframeFitPadBlur, reframeFitPadBlack:
	default:
		return reframePlan{}, fmt.Errorf("%w：不支持的画面适配方式", ErrInvalidMedia)
	}
	ratioW, ratioH, hasRatio, err := parseReframeRatio(opts.Ratio)
	if err != nil {
		return reframePlan{}, err
	}
	width, height := opts.Width, opts.Height
	switch {
	case width > 0 && height > 0:
		// Explicit target resolution wins; ratio is validated above when supplied.
	case width > 0:
		if !hasRatio {
			return reframePlan{}, fmt.Errorf("%w：仅指定宽度时必须同时提供画面比例", ErrInvalidMedia)
		}
		height = int(math.Round(float64(width) * float64(ratioH) / float64(ratioW)))
	case height > 0:
		if !hasRatio {
			return reframePlan{}, fmt.Errorf("%w：仅指定高度时必须同时提供画面比例", ErrInvalidMedia)
		}
		width = int(math.Round(float64(height) * float64(ratioW) / float64(ratioH)))
	default:
		if !hasRatio {
			return reframePlan{}, fmt.Errorf("%w：需要提供画面比例或目标尺寸", ErrInvalidMedia)
		}
		if ratioW <= ratioH {
			height = DefaultReframeLongSide
			width = int(math.Round(float64(height) * float64(ratioW) / float64(ratioH)))
		} else {
			width = DefaultReframeLongSide
			height = int(math.Round(float64(width) * float64(ratioH) / float64(ratioW)))
		}
	}
	width = clampReframeDimension(width)
	height = clampReframeDimension(height)
	return reframePlan{fit: fit, width: width, height: height}, nil
}

func buildReframeFilter(plan reframePlan) (filter string, complex bool) {
	switch plan.fit {
	case reframeFitPadBlur:
		filter = fmt.Sprintf(
			"[0:v]split=2[bg][fg];"+
				"[bg]scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,gblur=sigma=%d[bg];"+
				"[fg]scale=%d:%d:force_original_aspect_ratio=decrease[fg];"+
				"[bg][fg]overlay=(W-w)/2:(H-h)/2,setsar=1[v]",
			plan.width, plan.height, plan.width, plan.height, defaultBlurSigma,
			plan.width, plan.height,
		)
		return filter, true
	case reframeFitPadBlack:
		filter = fmt.Sprintf(
			"scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=black,setsar=1",
			plan.width, plan.height, plan.width, plan.height,
		)
		return filter, false
	default:
		filter = fmt.Sprintf(
			"scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,setsar=1",
			plan.width, plan.height, plan.width, plan.height,
		)
		return filter, false
	}
}

// ReframeVideo converts a local video to the requested aspect ratio and
// resolution with ffmpeg and returns the probed metadata of the output file.
func ReframeVideo(ctx context.Context, inputPath, outPath string, opts ReframeOptions) (VideoMeta, error) {
	var meta VideoMeta
	if err := ensureRegularFile(inputPath); err != nil {
		return meta, err
	}
	if strings.TrimSpace(outPath) == "" {
		return meta, fmt.Errorf("%w：缺少输出文件路径", ErrInvalidMedia)
	}
	if sameCleanPath(inputPath, outPath) {
		return meta, fmt.Errorf("%w：输出文件不能覆盖输入视频", ErrInvalidMedia)
	}
	plan, err := planReframe(opts)
	if err != nil {
		return meta, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return meta, err
	}
	srcMeta, err := ProbeVideo(ctx, inputPath)
	if err != nil {
		return meta, err
	}
	if !srcMeta.HasVideo || srcMeta.Width <= 0 || srcMeta.Height <= 0 {
		return meta, fmt.Errorf("%w：视频没有可用的画面轨道", ErrNoVideoTrack)
	}
	ffmpegBin, err := ResolveFFmpeg()
	if err != nil {
		return meta, err
	}
	if dir := filepath.Dir(outPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return meta, fmt.Errorf("%w：创建输出目录失败", ErrMediaProcessFailed)
		}
	}
	filter, complex := buildReframeFilter(plan)
	args := []string{"-i", inputPath}
	if complex {
		args = append(args, "-filter_complex", filter, "-map", "[v]")
	} else {
		args = append(args, "-vf", filter, "-map", "0:v:0")
	}
	args = append(args, "-map", "0:a?")
	args = append(args, PreferredH264VideoArgs(ffmpegBin, "veryfast", "23", "5M", "8M")...)
	args = append(args, "-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart", outPath)
	if err := runFFmpeg(ctx, ffmpegBin, args...); err != nil {
		if ctx.Err() != nil {
			return meta, ctx.Err()
		}
		return meta, err
	}
	info, err := os.Stat(outPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return meta, fmt.Errorf("%w：画面重构图输出为空", ErrMediaProcessFailed)
	}
	meta, err = ProbeVideo(ctx, outPath)
	if err != nil {
		return meta, err
	}
	if !meta.HasVideo || meta.Width <= 0 || meta.Height <= 0 {
		return meta, fmt.Errorf("%w：画面重构图输出无效", ErrMediaProcessFailed)
	}
	return meta, nil
}

func sameCleanPath(a, b string) bool {
	absA, errA := filepath.Abs(filepath.Clean(a))
	absB, errB := filepath.Abs(filepath.Clean(b))
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return absA == absB
}
