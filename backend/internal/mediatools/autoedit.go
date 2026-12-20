package mediatools

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"infinite-canvas/backend/internal/cut"
)

const (
	defaultAutoEditWidth      = 1080
	defaultAutoEditHeight     = 1920
	defaultAutoEditFPS        = 30
	defaultImageClipDuration  = int64(3000)
	maxAutoEditClips          = 40
	defaultSubtitleMaxRunes   = 15
	subtitleDefaultFontSize   = 64.0
	subtitleHighlightFontSize = 84.0
)

// AutoEditClip describes a single shot in a declarative one-click edit plan.
type AutoEditClip struct {
	SourceSubtitles []cut.Cue // 原片时间，探测实际素材长度后再换算
	Kind            string    // "live_clip", "ai_clip", "image_clip"
	SourcePath      string    // 本地绝对路径
	StartMs         int64     // live_clip / ai_clip 起始时间（ms）
	EndMs           int64     // 结束时间（ms，0 表示整段；image_clip 默认 3000ms）
	Speed           float64   // 0 或 1.0 为原速；支持 0.5–2.0（如 0.8 慢放特写）
	PipPath         string    // 可选：画中画图片/视频本地路径
	PipPosition     string    // "bottom_right"（默认）, "top_right", "top_left"
	OverlayText     string    // 可选：该镜头顶/中部卖点花字
}

// AutoEditSubtitle is a timed subtitle or highlighted selling-point overlay.
type AutoEditSubtitle = cut.Cue

// AutoEditPlan is the declarative input for RenderAutoEdit.
type AutoEditPlan struct {
	Width     int // 默认 1080
	Height    int // 默认 1920
	FPS       int // 默认 30
	Clips     []AutoEditClip
	Subtitles []AutoEditSubtitle
	Normalize bool // 音频响度归一化（loudnorm）
}

// AutoEditResult reports the rendered output media facts.
type AutoEditResult struct {
	OutputPath string
	Width      int
	Height     int
	DurationMs int64
	Bytes      int64
	BurnedSubs bool // 是否成功烧录了字幕/花字
}

type autoEditClipPlan struct {
	kind        string
	sourcePath  string
	pipPath     string
	pipPosition string
	pipIsImage  bool
	startMs     int64
	endMs       int64
	speed       float64
	outputDurMs int64
	hasAudio    bool
}

// BuildDouyinSafeASS renders a Douyin-safe ASS subtitle script (default
// PlayRes 1080x1920) with a bottom-safe Default style avoiding the right-side
// like bar and bottom caption area, plus a top-safe Highlight style for
// selling-point overlay text.
func BuildDouyinSafeASS(width, height int, subs []AutoEditSubtitle) string {
	if width <= 0 {
		width = defaultAutoEditWidth
	}
	if height <= 0 {
		height = defaultAutoEditHeight
	}
	scaleX := float64(width) / 1080.0
	scaleY := float64(height) / 1920.0
	defaultFont := max(12, int(math.Round(subtitleDefaultFontSize*scaleY)))
	highlightFont := max(16, int(math.Round(subtitleHighlightFontSize*scaleY)))
	marginL := max(4, int(math.Round(80*scaleX)))
	marginR := max(4, int(math.Round(170*scaleX)))
	marginV := max(4, int(math.Round(340*scaleY)))
	highlightMarginV := max(4, int(math.Round(240*scaleY)))
	highlightMarginLR := max(4, int(math.Round(80*scaleX)))
	defaultOutline := max(2, int(math.Round(5*scaleY)))
	defaultShadow := max(1, int(math.Round(2*scaleY)))
	highlightOutline := max(3, int(math.Round(8*scaleY)))
	highlightShadow := max(1, int(math.Round(3*scaleY)))

	var builder strings.Builder
	fmt.Fprintf(&builder,
		"[Script Info]\n"+
			"ScriptType: v4.00+\n"+
			"PlayResX: %d\n"+
			"PlayResY: %d\n"+
			"WrapStyle: 2\n"+
			"ScaledBorderAndShadow: yes\n"+
			"YCbCr Matrix: TV.709\n\n"+
			"[V4+ Styles]\n"+
			"Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n"+
			"Style: Default,Noto Sans CJK SC,%d,&H00FFFFFF,&H000000FF,&H00000000,&H80000000,-1,0,0,0,100,100,0,0,1,%d,%d,2,%d,%d,%d,1\n"+
			"Style: Highlight,Noto Sans CJK SC,%d,&H0000E5FF,&H000000FF,&H00000000,&H80000000,-1,0,0,0,100,100,0,0,1,%d,%d,8,%d,%d,%d,1\n\n"+
			"[Events]\n"+
			"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n",
		width, height,
		defaultFont, defaultOutline, defaultShadow, marginL, marginR, marginV,
		highlightFont, highlightOutline, highlightShadow, highlightMarginLR, highlightMarginLR, highlightMarginV,
	)
	for _, sub := range subs {
		text := strings.TrimSpace(sub.Text)
		if text == "" {
			continue
		}
		startMs := max(int64(0), sub.StartMs)
		endMs := sub.EndMs
		if endMs <= startMs {
			continue
		}
		lines := wrapSubtitleLines(text, defaultSubtitleMaxRunes)
		if len(lines) == 0 {
			continue
		}
		escaped := make([]string, 0, len(lines))
		for _, line := range lines {
			escaped = append(escaped, escapeASSText(line))
		}
		style := "Default"
		if sub.Highlight {
			style = "Highlight"
		}
		fmt.Fprintf(&builder, "Dialogue: 0,%s,%s,%s,,0,0,0,,%s\n",
			formatASSTimestamp(startMs), formatASSTimestamp(endMs), style, strings.Join(escaped, `\N`))
	}
	return builder.String()
}

func wrapSubtitleLines(text string, maxRunes int) []string {
	if maxRunes <= 0 {
		maxRunes = defaultSubtitleMaxRunes
	}
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	var lines []string
	for _, rawLine := range strings.Split(normalized, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		lines = append(lines, wrapSubtitleLine([]rune(line), maxRunes)...)
	}
	return lines
}

func wrapSubtitleLine(runes []rune, maxRunes int) []string {
	var lines []string
	for len(runes) > 0 {
		for len(runes) > 0 && unicode.IsSpace(runes[0]) {
			runes = runes[1:]
		}
		if len(runes) == 0 {
			break
		}
		if len(runes) <= maxRunes {
			lines = append(lines, string(runes))
			break
		}
		cut := maxRunes
		best := -1
		for i := maxRunes; i >= max(1, maxRunes-6); i-- {
			r := runes[i-1]
			if r == ' ' || r == '\t' || isSubtitleBreakPunctuation(r) {
				best = i
				break
			}
		}
		if best > 0 {
			cut = best
		} else if isASCIIWordRune(runes[maxRunes-1]) && isASCIIWordRune(runes[maxRunes]) {
			for i := maxRunes - 1; i >= 1; i-- {
				if runes[i-1] == ' ' {
					cut = i
					break
				}
			}
		}
		for cut < len(runes) && isSubtitleClosingPunctuation(runes[cut]) {
			cut++
		}
		if cut <= 0 || cut > len(runes) {
			cut = min(maxRunes, len(runes))
		}
		if line := strings.TrimSpace(string(runes[:cut])); line != "" {
			lines = append(lines, line)
		}
		runes = runes[cut:]
	}
	return lines
}

func isSubtitleBreakPunctuation(r rune) bool {
	switch r {
	case '，', '。', '！', '？', '、', '；', '：', ',', '.', '!', '?', ';', ':', ' ':
		return true
	default:
		return false
	}
}

func isSubtitleClosingPunctuation(r rune) bool {
	switch r {
	case '，', '。', '！', '？', '、', '；', '：', ',', '.', '!', '?', ';', ':', '）', ')', '】', ']', '》', '」', '』', '”', '’':
		return true
	default:
		return false
	}
}

func isASCIIWordRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// RenderAutoEdit renders a declarative multi-shot vertical edit: normalizes each
// clip (image / live / AI) into uniform 1080x1920-style segments with optional
// picture-in-picture and speed changes, concatenates via the FFmpeg concat
// demuxer, burns Douyin-safe ASS subtitles when libass is available, optionally
// normalizes loudness, and writes a faststart H.264/AAC MP4.
func RenderAutoEdit(ctx context.Context, plan AutoEditPlan, workDir, outPath string) (AutoEditResult, error) {
	var result AutoEditResult
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if strings.TrimSpace(outPath) == "" {
		return result, fmt.Errorf("%w：缺少输出文件路径", ErrInvalidMedia)
	}
	width, height, fps := normalizeAutoEditDimensions(plan.Width, plan.Height, plan.FPS)
	clipPlans, overlays, totalDurMs, err := prepareAutoEditClips(ctx, plan.Clips)
	if err != nil {
		return result, err
	}
	absOut, err := filepath.Abs(outPath)
	if err != nil {
		return result, fmt.Errorf("%w：无法解析输出路径", ErrInvalidMedia)
	}
	if info, statErr := os.Stat(absOut); statErr == nil && info.IsDir() {
		return result, fmt.Errorf("%w：输出路径不能是目录", ErrInvalidMedia)
	}
	for _, clip := range clipPlans {
		if sameCleanPath(absOut, clip.sourcePath) || (clip.pipPath != "" && sameCleanPath(absOut, clip.pipPath)) {
			return result, fmt.Errorf("%w：输出文件不能覆盖输入素材", ErrInvalidMedia)
		}
	}
	ffmpegBin, err := ResolveFFmpeg()
	if err != nil {
		return result, err
	}
	if !SupportsH264Encode(ffmpegBin) {
		return result, fmt.Errorf("%w：本机媒体编码器缺少 H.264 视频编码支持", ErrMediaProcessFailed)
	}
	baseDir := strings.TrimSpace(workDir)
	if baseDir == "" {
		baseDir = os.TempDir()
	}
	if absBase, absErr := filepath.Abs(baseDir); absErr == nil {
		baseDir = absBase
	}
	if err := os.MkdirAll(baseDir, 0o750); err != nil {
		return result, fmt.Errorf("%w：创建临时目录失败", ErrMediaProcessFailed)
	}
	tmpDir, err := os.MkdirTemp(baseDir, "autoedit-")
	if err != nil {
		return result, fmt.Errorf("%w：创建临时目录失败", ErrMediaProcessFailed)
	}
	defer os.RemoveAll(tmpDir)
	if err := os.MkdirAll(filepath.Dir(absOut), 0o750); err != nil {
		return result, fmt.Errorf("%w：创建输出目录失败", ErrMediaProcessFailed)
	}

	var concat strings.Builder
	for index, clip := range clipPlans {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		name := fmt.Sprintf("clip-%02d.mp4", index+1)
		fragmentPath := filepath.Join(tmpDir, name)
		args := buildAutoEditClipArgs(ffmpegBin, clip, width, height, fps, fragmentPath)
		if err := runFFmpegInDir(ctx, tmpDir, ffmpegBin, args...); err != nil {
			return result, err
		}
		info, statErr := os.Stat(fragmentPath)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
			return result, fmt.Errorf("%w：第 %d 个镜头预处理失败", ErrMediaProcessFailed, index+1)
		}
		// Use the same offsets as the subtitle track. MP4 container padding
		// must not accumulate at each join. Only generated basenames enter the file.
		fmt.Fprintf(&concat, "file '%s'\nduration %s\n", name, formatSeconds(float64(clip.outputDurMs)/1000))
	}
	concatPath := filepath.Join(tmpDir, "concat.txt")
	if err := os.WriteFile(concatPath, []byte(concat.String()), 0o600); err != nil {
		return result, fmt.Errorf("%w：写入拼接清单失败", ErrMediaProcessFailed)
	}

	subtitles := normalizeAutoEditSubtitles(plan.Subtitles)
	subtitles = append(subtitles, overlays...)
	subtitleFilter := ""
	if len(subtitles) > 0 && supportsAutoEditSubtitles(ffmpegBin) {
		assContent := BuildDouyinSafeASS(width, height, subtitles)
		if err := os.WriteFile(filepath.Join(tmpDir, "subtitles.ass"), []byte(assContent), 0o600); err != nil {
			return result, fmt.Errorf("%w：写入字幕文件失败", ErrMediaProcessFailed)
		}
		subtitleFilter = "subtitles=filename=subtitles.ass"
		if !SupportsFFmpegFilter(ffmpegBin, "subtitles") {
			subtitleFilter = "ass=filename=subtitles.ass"
		}
	}
	burned, err := renderAutoEditFinal(ctx, ffmpegBin, tmpDir, concatPath, subtitleFilter, plan.Normalize, totalDurMs, absOut)
	if err != nil {
		return result, err
	}
	info, err := os.Stat(absOut)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return result, fmt.Errorf("%w：一键成片输出文件为空", ErrMediaProcessFailed)
	}
	facts, err := ProbeLocal(ctx, absOut)
	if err != nil {
		return result, err
	}
	if !facts.HasVideo {
		return result, fmt.Errorf("%w：一键成片输出缺少视频轨道", ErrInvalidMedia)
	}
	if !facts.HasAudio {
		return result, fmt.Errorf("%w：一键成片输出缺少音频轨道", ErrInvalidMedia)
	}
	outWidth, outHeight := displayDimensions(facts)
	if outWidth <= 0 || outHeight <= 0 {
		outWidth, outHeight = width, height
	}
	durationMs := facts.DurationMs
	if durationMs <= 0 {
		durationMs = facts.VideoDurationMs
	}
	if durationMs <= 0 {
		durationMs = totalDurMs
	}
	return AutoEditResult{
		OutputPath: outPath,
		Width:      outWidth,
		Height:     outHeight,
		DurationMs: durationMs,
		Bytes:      info.Size(),
		BurnedSubs: burned,
	}, nil
}

func normalizeAutoEditDimensions(width, height, fps int) (int, int, int) {
	if width <= 0 {
		width = defaultAutoEditWidth
	}
	if height <= 0 {
		height = defaultAutoEditHeight
	}
	width = evenDimension(max(16, min(3840, width)))
	height = evenDimension(max(16, min(3840, height)))
	if fps <= 0 || fps > 120 {
		fps = defaultAutoEditFPS
	}
	return width, height, fps
}

func prepareAutoEditClips(ctx context.Context, clips []AutoEditClip) ([]autoEditClipPlan, []AutoEditSubtitle, int64, error) {
	if len(clips) == 0 {
		return nil, nil, 0, fmt.Errorf("%w：一键成片至少需要一个镜头片段", ErrInvalidMedia)
	}
	if len(clips) > maxAutoEditClips {
		return nil, nil, 0, fmt.Errorf("%w：一键成片最多支持 %d 个镜头片段", ErrInvalidMedia, maxAutoEditClips)
	}
	plans := make([]autoEditClipPlan, 0, len(clips))
	overlays := make([]AutoEditSubtitle, 0, len(clips))
	var offsetMs int64
	for index, raw := range clips {
		if err := ctx.Err(); err != nil {
			return nil, nil, 0, err
		}
		kind := strings.ToLower(strings.TrimSpace(raw.Kind))
		switch kind {
		case "live_clip", "ai_clip", "image_clip":
		default:
			return nil, nil, 0, fmt.Errorf("%w：第 %d 个镜头类型无效", ErrInvalidMedia, index+1)
		}
		if strings.TrimSpace(raw.SourcePath) == "" {
			return nil, nil, 0, fmt.Errorf("%w：第 %d 个镜头缺少素材路径", ErrInvalidMedia, index+1)
		}
		sourcePath, err := filepath.Abs(raw.SourcePath)
		if err != nil {
			return nil, nil, 0, fmt.Errorf("%w：第 %d 个镜头素材路径无效", ErrInvalidMedia, index+1)
		}
		if err := ensureRegularFile(sourcePath); err != nil {
			return nil, nil, 0, err
		}
		facts, err := ProbeLocal(ctx, sourcePath)
		if err != nil {
			return nil, nil, 0, err
		}
		speed, err := NormalizeAutoEditSpeed(raw.Speed)
		if err != nil {
			return nil, nil, 0, err
		}
		if kind == "image_clip" {
			if facts.Width <= 0 || facts.Height <= 0 {
				return nil, nil, 0, fmt.Errorf("%w：第 %d 个图片镜头无法读取尺寸", ErrInvalidMedia, index+1)
			}
		} else if !facts.HasVideo || facts.Width <= 0 || facts.Height <= 0 {
			return nil, nil, 0, ErrNoVideoTrack
		}
		pipPosition, err := normalizeAutoEditPipPosition(raw.PipPosition)
		if err != nil {
			return nil, nil, 0, err
		}
		pipPath := ""
		pipIsImage := false
		if strings.TrimSpace(raw.PipPath) != "" {
			pipAbs, absErr := filepath.Abs(raw.PipPath)
			if absErr != nil {
				return nil, nil, 0, fmt.Errorf("%w：画中画素材路径无效", ErrInvalidMedia)
			}
			if err := ensureRegularFile(pipAbs); err != nil {
				return nil, nil, 0, err
			}
			pipFacts, probeErr := ProbeLocal(ctx, pipAbs)
			if probeErr != nil {
				return nil, nil, 0, probeErr
			}
			if !pipFacts.HasVideo || pipFacts.Width <= 0 || pipFacts.Height <= 0 {
				return nil, nil, 0, fmt.Errorf("%w：画中画素材缺少有效画面", ErrInvalidMedia)
			}
			pipPath = pipAbs
			pipIsImage = isAutoEditImage(pipAbs, pipFacts)
		}

		var startMs, endMs, outputDurMs int64
		if kind == "image_clip" {
			speed = 1
			outputDurMs = raw.EndMs
			if outputDurMs <= 0 {
				outputDurMs = defaultImageClipDuration
			}
		} else {
			srcDurationMs := facts.VideoDurationMs
			if srcDurationMs <= 0 {
				srcDurationMs = facts.DurationMs
			}
			if srcDurationMs <= 0 {
				return nil, nil, 0, fmt.Errorf("%w：无法读取第 %d 个镜头时长", ErrInvalidMedia, index+1)
			}
			startMs = max(int64(0), raw.StartMs)
			endMs = raw.EndMs
			if endMs <= 0 {
				endMs = srcDurationMs
			}
			if startMs >= srcDurationMs {
				return nil, nil, 0, fmt.Errorf("%w：第 %d 个镜头开始时间超过素材时长", ErrInvalidMedia, index+1)
			}
			if endMs > srcDurationMs {
				endMs = srcDurationMs
			}
			if endMs <= startMs {
				return nil, nil, 0, fmt.Errorf("%w：第 %d 个镜头结束时间必须晚于开始时间", ErrInvalidMedia, index+1)
			}
			outputDurMs = cut.PlaybackDuration(endMs-startMs, speed)
		}
		plans = append(plans, autoEditClipPlan{
			kind:        kind,
			sourcePath:  sourcePath,
			pipPath:     pipPath,
			pipPosition: pipPosition,
			pipIsImage:  pipIsImage,
			startMs:     startMs,
			endMs:       endMs,
			speed:       speed,
			outputDurMs: outputDurMs,
			hasAudio:    facts.HasAudio,
		})
		window := cut.Window{In: startMs, Out: endMs, Rate: speed, Offset: offsetMs}
		if kind == "image_clip" {
			window.Out, window.Rate = outputDurMs, 1
		}
		overlays = window.AppendCues(overlays, raw.SourceSubtitles)
		if text := strings.TrimSpace(raw.OverlayText); text != "" {
			overlays = append(overlays, AutoEditSubtitle{
				StartMs:   offsetMs,
				EndMs:     offsetMs + outputDurMs,
				Text:      text,
				Highlight: true,
			})
		}
		offsetMs += outputDurMs
	}
	return plans, overlays, offsetMs, nil
}

func NormalizeAutoEditSpeed(raw float64) (float64, error) {
	if math.IsNaN(raw) || math.IsInf(raw, 0) {
		return 0, fmt.Errorf("%w：片段速度无效", ErrInvalidMedia)
	}
	if raw == 0 {
		return 1, nil
	}
	if raw < 0.5 || raw > 2.0 {
		return 0, fmt.Errorf("%w：片段速度仅支持 0.5–2.0 倍", ErrInvalidMedia)
	}
	if math.Abs(raw-1) < 1e-6 {
		return 1, nil
	}
	return raw, nil
}

func normalizeAutoEditPipPosition(raw string) (string, error) {
	position := strings.ToLower(strings.TrimSpace(raw))
	if position == "" {
		return "bottom_right", nil
	}
	switch position {
	case "bottom_right", "bottom_left", "top_right", "top_left":
		return position, nil
	default:
		return "", fmt.Errorf("%w：画中画位置仅支持 bottom_right、top_right、top_left 或 bottom_left", ErrInvalidMedia)
	}
}

func isAutoEditImage(path string, facts MediaMetadata) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".bmp", ".tif", ".tiff", ".gif", ".heic", ".avif":
		return true
	}
	format := strings.ToLower(facts.FormatName)
	return strings.Contains(format, "image") || strings.HasSuffix(format, "_pipe")
}

func normalizeAutoEditSubtitles(raw []AutoEditSubtitle) []AutoEditSubtitle {
	subs := make([]AutoEditSubtitle, 0, len(raw))
	for _, sub := range raw {
		text := strings.TrimSpace(sub.Text)
		if text == "" {
			continue
		}
		start := max(int64(0), sub.StartMs)
		if sub.EndMs <= start {
			continue
		}
		subs = append(subs, AutoEditSubtitle{
			StartMs:   start,
			EndMs:     sub.EndMs,
			Text:      text,
			Highlight: sub.Highlight,
		})
	}
	return subs
}

func supportsAutoEditSubtitles(ffmpegBin string) bool {
	return SupportsFFmpegFilter(ffmpegBin, "subtitles") || SupportsFFmpegFilter(ffmpegBin, "ass")
}

func buildAutoEditClipArgs(ffmpegBin string, clip autoEditClipPlan, width, height, fps int, outPath string) []string {
	var args []string
	var parts []string
	speed := clip.speed
	outDurSec := formatSeconds(float64(clip.outputDurMs) / 1000.0)
	if clip.kind == "image_clip" {
		args = append(args, "-protocol_whitelist", "file,pipe",
			"-loop", "1", "-framerate", fmt.Sprintf("%d", fps), "-i", clip.sourcePath)
		blurSigma := max(8, min(40, width/24))
		parts = append(parts, fmt.Sprintf(
			"[0:v:0]split=2[srcBg][srcFg];"+
				"[srcBg]scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,gblur=sigma=%d[bg];"+
				"[srcFg]scale=%d:%d:force_original_aspect_ratio=decrease[fg];"+
				"[bg][fg]overlay=(W-w)/2:(H-h)/2,setsar=1,fps=%d,format=yuv420p[vbase]",
			width, height, width, height, blurSigma,
			width, height, fps,
		))
	} else {
		startSec := formatSeconds(float64(clip.startMs) / 1000.0)
		srcDurSec := formatSeconds(float64(clip.endMs-clip.startMs) / 1000.0)
		args = append(args, "-protocol_whitelist", "file,pipe", "-ss", startSec, "-t", srcDurSec, "-i", clip.sourcePath)
		setpts := "setpts=" + VideoPTS(speed)
		parts = append(parts, fmt.Sprintf(
			"[0:v:0]%s,fps=%d,scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,setsar=1,format=yuv420p[vbase]",
			setpts, fps, width, height, width, height,
		))
	}
	videoLabel := "vbase"
	if clip.pipPath != "" {
		if clip.pipIsImage {
			args = append(args, "-protocol_whitelist", "file,pipe",
				"-loop", "1", "-framerate", fmt.Sprintf("%d", fps), "-i", clip.pipPath)
		} else {
			args = append(args, "-protocol_whitelist", "file,pipe", "-stream_loop", "-1", "-i", clip.pipPath)
		}
		pipWidth := evenDimension(int(math.Round(float64(width) * 0.30)))
		pipMaxHeight := evenDimension(int(math.Round(float64(height) * 0.40)))
		parts = append(parts, fmt.Sprintf(
			"[1:v:0]setpts=PTS-STARTPTS,fps=%d,scale=w=%d:h=%d:force_original_aspect_ratio=decrease:force_divisible_by=2,"+
				"pad=iw+8:ih+8:4:4:color=white,setsar=1[pip]",
			fps, pipWidth, pipMaxHeight,
		))
		parts = append(parts, fmt.Sprintf("[vbase][pip]%s[v]", autoEditPipOverlayFilter(clip.pipPosition, width, height)))
		videoLabel = "v"
	}
	if clip.kind == "image_clip" || !clip.hasAudio {
		parts = append(parts, fmt.Sprintf("anullsrc=r=48000:cl=stereo:d=%s[a]", outDurSec))
	} else {
		audioChain := "[0:a:0]aformat=sample_fmts=fltp:sample_rates=48000:channel_layouts=stereo,asetpts=PTS-STARTPTS"
		audioChain += AudioTempoFilters(speed)
		audioChain += ",apad[a]"
		parts = append(parts, audioChain)
	}
	args = append(args, "-filter_complex", strings.Join(parts, ";"), "-map", "["+videoLabel+"]", "-map", "[a]")
	args = append(args, PreferredH264VideoArgs(ffmpegBin, "veryfast", "20", "6M", "10M")...)
	args = append(args, "-c:a", "aac", "-b:a", "192k", "-ar", "48000", "-ac", "2")
	args = append(args, "-t", outDurSec, "-movflags", "+faststart", outPath)
	return args
}

func autoEditPipOverlayFilter(position string, width, height int) string {
	marginX := max(8, int(math.Round(float64(width)*0.05)))
	marginY := max(8, int(math.Round(float64(height)*0.10)))
	rightSafe := max(marginX, int(math.Round(float64(width)*0.12)))
	bottomSafe := max(marginY, int(math.Round(float64(height)*0.16)))
	switch position {
	case "top_right":
		return fmt.Sprintf("overlay=x=W-w-%d:y=%d", rightSafe, marginY)
	case "top_left":
		return fmt.Sprintf("overlay=x=%d:y=%d", marginX, marginY)
	case "bottom_left":
		return fmt.Sprintf("overlay=x=%d:y=H-h-%d", marginX, bottomSafe)
	default:
		return fmt.Sprintf("overlay=x=W-w-%d:y=H-h-%d", rightSafe, bottomSafe)
	}
}

type autoEditAttempt struct {
	burnSubs bool
	loudnorm bool
}

func renderAutoEditFinal(ctx context.Context, ffmpegBin, tmpDir, concatPath, subtitleFilter string, normalize bool, totalDurMs int64, outPath string) (bool, error) {
	burnChoices := []bool{false}
	if subtitleFilter != "" {
		burnChoices = []bool{true, false}
	}
	loudChoices := []bool{false}
	if normalize {
		loudChoices = []bool{true, false}
	}
	attempts := make([]autoEditAttempt, 0, len(burnChoices)*len(loudChoices))
	for _, burn := range burnChoices {
		for _, loud := range loudChoices {
			attempts = append(attempts, autoEditAttempt{burnSubs: burn, loudnorm: loud})
		}
	}
	var lastErr error
	for _, attempt := range attempts {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		args := []string{
			"-protocol_whitelist", "file,pipe",
			"-f", "concat", "-safe", "0",
			"-i", concatPath, "-t", formatSeconds(float64(totalDurMs) / 1000),
		}
		if attempt.burnSubs && subtitleFilter != "" {
			args = append(args, "-vf", subtitleFilter)
		}
		if attempt.loudnorm {
			args = append(args, "-af", "loudnorm=I=-16:TP=-1.5:LRA=11")
		}
		args = append(args, "-map", "0:v:0", "-map", "0:a:0")
		args = append(args, PreferredH264VideoArgs(ffmpegBin, "veryfast", "20", "6M", "10M")...)
		args = append(args, "-c:a", "aac", "-b:a", "192k", "-ar", "48000", "-ac", "2",
			"-movflags", "+faststart", outPath)
		err := runFFmpegInDir(ctx, tmpDir, ffmpegBin, args...)
		if err == nil {
			return attempt.burnSubs && subtitleFilter != "", nil
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if errors.Is(err, ErrToolUnavailable) {
			return false, err
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("%w：一键成片渲染失败", ErrMediaProcessFailed)
	}
	return false, lastErr
}
