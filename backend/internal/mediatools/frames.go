package mediatools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultKeyframeMaxFrames    = 8
	MaxKeyframeFrames           = 24
	MinKeyframeFrames           = 1
	DefaultKeyframeThreshold    = 0.30
	MinKeyframeThreshold        = 0.05
	MaxKeyframeThreshold        = 0.95
	DefaultKeyframeIntervalSecs = 2.0
	MinKeyframeIntervalSecs     = 0.5
	MaxKeyframeIntervalSecs     = 60.0
	defaultFFprobeTimeout       = 12 * time.Second
)

// VideoMeta is the decoded container/stream summary returned by ProbeVideo.
type VideoMeta struct {
	Width           int     `json:"width"`
	Height          int     `json:"height"`
	DurationSeconds float64 `json:"durationSeconds"`
	DurationMs      int64   `json:"durationMs"`
	FPS             float64 `json:"fps"`
	VideoCodec      string  `json:"videoCodec,omitempty"`
	AudioCodec      string  `json:"audioCodec,omitempty"`
	FormatName      string  `json:"formatName,omitempty"`
	HasVideo        bool    `json:"hasVideo"`
	HasAudio        bool    `json:"hasAudio"`
	Rotation        int     `json:"rotation,omitempty"`
	SizeBytes       int64   `json:"sizeBytes,omitempty"`
}

// KeyframeOptions selects scene-change or uniform-interval keyframe extraction.
type KeyframeOptions struct {
	// Mode is "scene" (default) or "interval".
	Mode string `json:"mode"`
	// MaxFrames is clamped to [1, 24].
	MaxFrames int `json:"maxFrames"`
	// SceneThreshold is clamped to [0.05, 0.95] for scene mode.
	SceneThreshold float64 `json:"sceneThreshold"`
	// IntervalSeconds is clamped to [0.5, 60] for interval mode and fallback.
	IntervalSeconds float64 `json:"intervalSeconds"`
}

func normalizeKeyframeOptions(opts KeyframeOptions) (KeyframeOptions, error) {
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode == "" {
		mode = "scene"
	}
	if mode != "scene" && mode != "interval" {
		return KeyframeOptions{}, fmt.Errorf("%w：不支持的关键帧抽取模式", ErrInvalidMedia)
	}
	maxFrames := opts.MaxFrames
	if maxFrames == 0 {
		maxFrames = DefaultKeyframeMaxFrames
	}
	if maxFrames < MinKeyframeFrames {
		maxFrames = MinKeyframeFrames
	}
	if maxFrames > MaxKeyframeFrames {
		maxFrames = MaxKeyframeFrames
	}
	threshold := opts.SceneThreshold
	if math.IsNaN(threshold) || math.IsInf(threshold, 0) {
		threshold = DefaultKeyframeThreshold
	} else if threshold == 0 {
		threshold = DefaultKeyframeThreshold
	}
	threshold = math.Min(math.Max(threshold, MinKeyframeThreshold), MaxKeyframeThreshold)
	interval := opts.IntervalSeconds
	if math.IsNaN(interval) || math.IsInf(interval, 0) {
		interval = DefaultKeyframeIntervalSecs
	} else if interval == 0 {
		interval = DefaultKeyframeIntervalSecs
	}
	interval = math.Min(math.Max(interval, MinKeyframeIntervalSecs), MaxKeyframeIntervalSecs)
	return KeyframeOptions{
		Mode:            mode,
		MaxFrames:       maxFrames,
		SceneThreshold:  threshold,
		IntervalSeconds: interval,
	}, nil
}

type ffprobeMetadata struct {
	Streams []struct {
		CodecType    string `json:"codec_type"`
		CodecName    string `json:"codec_name"`
		Width        int    `json:"width"`
		Height       int    `json:"height"`
		AvgFrameRate string `json:"avg_frame_rate"`
		Duration     string `json:"duration"`
		SampleAspect string `json:"sample_aspect_ratio"`
		Tags         struct {
			Rotate string `json:"rotate"`
		} `json:"tags"`
		SideDataList []struct {
			Rotation float64 `json:"rotation"`
		} `json:"side_data_list"`
	} `json:"streams"`
	Format struct {
		FormatName string `json:"format_name"`
		Duration   string `json:"duration"`
		Size       string `json:"size"`
	} `json:"format"`
}

// ProbeVideo inspects a local video file with ffprobe and returns its decoded
// stream/container metadata. Only local regular files are accepted so playlist
// protocols cannot cause network reads during probing.
func ProbeVideo(ctx context.Context, inputPath string) (VideoMeta, error) {
	var meta VideoMeta
	if err := ensureRegularFile(inputPath); err != nil {
		return meta, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return meta, err
	}
	bin, err := ResolveFFprobe()
	if err != nil {
		return meta, err
	}
	probeCtx := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		probeCtx, cancel = context.WithTimeout(ctx, defaultFFprobeTimeout)
		defer cancel()
	}
	cmd := exec.CommandContext(probeCtx, bin,
		"-v", "error",
		"-protocol_whitelist", "file,pipe",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		inputPath,
	)
	HideConsole(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &limitedBuffer{buf: &stdout, limit: 4 << 20}
	cmd.Stderr = &limitedBuffer{buf: &stderr, limit: 1 << 20}
	if err := cmd.Run(); err != nil {
		if probeCtx.Err() != nil {
			return meta, probeCtx.Err()
		}
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
			return meta, fmt.Errorf("%w：视频处理工具不可用，请重新安装应用", ErrToolUnavailable)
		}
		return meta, fmt.Errorf("%w：无法读取视频信息", ErrInvalidMedia)
	}
	var parsed ffprobeMetadata
	if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil {
		return meta, fmt.Errorf("%w：无法解析视频信息", ErrMediaProcessFailed)
	}
	meta.FormatName = strings.ToLower(strings.TrimSpace(parsed.Format.FormatName))
	meta.DurationMs = probeDuration(parsed.Format.Duration)
	if size, parseErr := strconv.ParseInt(strings.TrimSpace(parsed.Format.Size), 10, 64); parseErr == nil && size > 0 {
		meta.SizeBytes = size
	}
	for _, stream := range parsed.Streams {
		codecType := strings.ToLower(strings.TrimSpace(stream.CodecType))
		codecName := strings.ToLower(strings.TrimSpace(stream.CodecName))
		switch codecType {
		case "video":
			if meta.HasVideo {
				continue
			}
			meta.HasVideo = true
			meta.VideoCodec = codecName
			meta.Width = stream.Width
			meta.Height = stream.Height
			meta.FPS = probeFrameRate(stream.AvgFrameRate)
			meta.Rotation = probeRotation(stream.SideDataList, stream.Tags.Rotate)
			if meta.DurationMs == 0 {
				meta.DurationMs = probeDuration(stream.Duration)
			}
		case "audio":
			if meta.HasAudio {
				continue
			}
			meta.HasAudio = true
			meta.AudioCodec = codecName
			if meta.DurationMs == 0 {
				meta.DurationMs = probeDuration(stream.Duration)
			}
		}
	}
	if meta.DurationMs > 0 {
		meta.DurationSeconds = float64(meta.DurationMs) / 1000.0
	}
	return meta, nil
}

func probeRotation(sideData []struct {
	Rotation float64 `json:"rotation"`
}, rotateTag string) int {
	for _, item := range sideData {
		if item.Rotation == 0 || math.IsNaN(item.Rotation) || math.IsInf(item.Rotation, 0) {
			continue
		}
		return int(math.Round(item.Rotation))
	}
	if raw := strings.TrimSpace(rotateTag); raw != "" {
		if value, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(value) && !math.IsInf(value, 0) {
			return int(math.Round(value))
		}
	}
	return 0
}

// ExtractKeyframes extracts up to opts.MaxFrames JPEG keyframes from a local
// video into outDir. Scene mode falls back to uniform-interval extraction when
// a short/static clip produces no scene cuts.
func ExtractKeyframes(ctx context.Context, inputPath, outDir string, opts KeyframeOptions) ([]ExtractedFrame, error) {
	normalized, err := normalizeKeyframeOptions(opts)
	if err != nil {
		return nil, err
	}
	if err := ensureRegularFile(inputPath); err != nil {
		return nil, err
	}
	if strings.TrimSpace(outDir) == "" {
		return nil, fmt.Errorf("%w：缺少关键帧输出目录", ErrInvalidMedia)
	}
	if err := ensureOutputDirectory(outDir); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	meta, err := ProbeVideo(ctx, inputPath)
	if err != nil {
		return nil, err
	}
	if !meta.HasVideo || meta.Width <= 0 || meta.Height <= 0 {
		return nil, fmt.Errorf("%w：视频没有可用的画面轨道", ErrNoVideoTrack)
	}
	ffmpegBin, err := ResolveFFmpeg()
	if err != nil {
		return nil, err
	}
	if normalized.Mode == "scene" {
		filter := fmt.Sprintf("select='gt(scene,%s)',showinfo,scale='min(960,iw)':-2",
			strconv.FormatFloat(normalized.SceneThreshold, 'f', 4, 64))
		frames, runErr := runKeyframeFFmpeg(ctx, ffmpegBin, inputPath, outDir, "keyframe", filter, normalized.MaxFrames, true, normalized.IntervalSeconds, meta.DurationMs)
		if len(frames) > 0 {
			return frames, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if runErr != nil && errors.Is(runErr, ErrToolUnavailable) {
			return nil, runErr
		}
		// Short/static clips often have zero scene cuts; fall through to interval mode.
		normalized.Mode = "interval"
	}
	filter := fmt.Sprintf("fps=1/%s,scale='min(960,iw)':-2",
		strconv.FormatFloat(normalized.IntervalSeconds, 'f', 3, 64))
	frames, err := runKeyframeFFmpeg(ctx, ffmpegBin, inputPath, outDir, "keyframe", filter, normalized.MaxFrames, false, normalized.IntervalSeconds, meta.DurationMs)
	if err != nil {
		return nil, err
	}
	if len(frames) == 0 {
		return nil, fmt.Errorf("%w：未能从视频抽取关键帧", ErrMediaProcessFailed)
	}
	return frames, nil
}

func ensureOutputDirectory(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("%w：创建输出目录失败", ErrMediaProcessFailed)
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("%w：输出目录不可用", ErrMediaProcessFailed)
	}
	return nil
}

func runKeyframeFFmpeg(ctx context.Context, ffmpegBin, inputPath, outDir, prefix, vf string, maxFrames int, parseInfo bool, intervalSeconds float64, durationMs int64) ([]ExtractedFrame, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pattern := filepath.Join(outDir, prefix+"-%03d.jpg")
	if stale, err := filepath.Glob(filepath.Join(outDir, prefix+"-*.jpg")); err == nil {
		for _, path := range stale {
			_ = os.Remove(path)
		}
	}
	loglevel := "error"
	if parseInfo {
		loglevel = "info"
	}
	args := []string{
		"-nostdin", "-hide_banner", "-y",
		"-loglevel", loglevel,
		"-nostats",
		"-i", inputPath,
		"-an", "-sn", "-dn",
		"-vf", vf,
	}
	// The interval filter already sets a constant output rate. Only sparse
	// scene cuts need VFR. FFmpeg 4.4 supports -vsync but not -fps_mode.
	if parseInfo {
		args = append(args, "-vsync", "vfr")
	}
	args = append(args,
		"-frames:v", strconv.Itoa(maxFrames),
		"-q:v", "3",
		pattern,
	)
	cmd := exec.CommandContext(ctx, ffmpegBin, args...)
	HideConsole(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &limitedBuffer{buf: &stderr, limit: 4 << 20}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("%w：视频处理工具不可用，请重新安装应用", ErrToolUnavailable)
		}
		// Scene extraction can exit non-zero when zero frames match; let the
		// caller inspect generated files and decide on interval fallback.
		if !parseInfo {
			return nil, fmt.Errorf("%w：关键帧抽取失败", ErrMediaProcessFailed)
		}
	}
	paths, err := filepath.Glob(filepath.Join(outDir, prefix+"-*.jpg"))
	if err != nil {
		return nil, fmt.Errorf("%w：无法读取关键帧输出", ErrMediaProcessFailed)
	}
	slices.Sort(paths)
	if len(paths) > maxFrames {
		paths = paths[:maxFrames]
	}
	var timestamps []int64
	if parseInfo {
		timestamps = parseShowInfoTimestampsMs(stderr.String())
	}
	frames := make([]ExtractedFrame, 0, len(paths))
	for index, path := range paths {
		width, height, size, decodeErr := inspectJPEGFile(path)
		if decodeErr != nil {
			continue
		}
		timeMs := int64(0)
		if index < len(timestamps) {
			timeMs = timestamps[index]
		} else if intervalSeconds > 0 {
			timeMs = int64(math.Round(float64(index) * intervalSeconds * 1000))
		}
		if durationMs > 0 && timeMs > durationMs {
			timeMs = durationMs
		}
		frames = append(frames, ExtractedFrame{
			TimeMs: timeMs,
			Path:   path,
			Mime:   "image/jpeg",
			Size:   size,
			Width:  width,
			Height: height,
		})
	}
	return frames, nil
}

func parseShowInfoTimestampsMs(logText string) []int64 {
	matches := showInfoPTSTimePattern.FindAllStringSubmatch(logText, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]int64, 0, len(matches))
	for _, match := range matches {
		seconds, err := strconv.ParseFloat(match[1], 64)
		if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
			continue
		}
		out = append(out, int64(math.Round(seconds*1000)))
	}
	return out
}

func inspectJPEGFile(path string) (width int, height int, size int64, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, 0, 0, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 {
		return 0, 0, 0, fmt.Errorf("空图片文件")
	}
	file, err := os.Open(path)
	if err != nil {
		return 0, 0, 0, err
	}
	defer file.Close()
	cfg, _, err := image.DecodeConfig(file)
	if err != nil {
		return 0, 0, 0, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, 0, fmt.Errorf("图片尺寸无效")
	}
	return cfg.Width, cfg.Height, info.Size(), nil
}
