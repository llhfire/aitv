package mediatools

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runTestFFmpeg(t *testing.T, args ...string) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	full := append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...)
	cmd := exec.Command(ffmpeg, full...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg failed: %v\n%s", err, strings.TrimSpace(string(output)))
	}
}

func synthesizeVADVideo(t *testing.T) string {
	t.Helper()
	requireFFmpegTools(t)
	out := filepath.Join(t.TempDir(), "vad.mp4")
	runTestFFmpeg(t,
		"-f", "lavfi", "-i", "color=c=blue:s=160x90:r=10:d=6",
		"-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo:d=1",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=1.5",
		"-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo:d=2",
		"-f", "lavfi", "-i", "sine=frequency=660:sample_rate=44100:duration=1.5",
		"-filter_complex", "[1:a][2:a][3:a][4:a]concat=n=4:v=0:a=1[a]",
		"-map", "0:v", "-map", "[a]",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "128k", "-t", "6", out,
	)
	return out
}

func assertNearMs(t *testing.T, label string, got, want, tolerance int64) {
	t.Helper()
	diff := got - want
	if diff < 0 {
		diff = -diff
	}
	if diff > tolerance {
		t.Fatalf("%s: got %dms, want %dms (±%dms)", label, got, want, tolerance)
	}
}

func TestDetectSpeechSegmentsSplitsSpeechAndSilence(t *testing.T) {
	video := synthesizeVADVideo(t)
	segments, durationMs, err := DetectSpeechSegments(context.Background(), video, VADOptions{})
	if err != nil {
		t.Fatalf("DetectSpeechSegments failed: %v", err)
	}
	assertNearMs(t, "durationMs", durationMs, 6000, 250)
	if len(segments) != 2 {
		t.Fatalf("expected 2 speech segments, got %+v", segments)
	}
	// Speech intervals are [1000, 2500] and [4500, 6000] with 80ms padding.
	assertNearMs(t, "segment[0].StartMs", segments[0].StartMs, 920, 200)
	assertNearMs(t, "segment[0].EndMs", segments[0].EndMs, 2580, 200)
	assertNearMs(t, "segment[1].StartMs", segments[1].StartMs, 4420, 200)
	assertNearMs(t, "segment[1].EndMs", segments[1].EndMs, 6000, 200)
	if segments[1].StartMs-segments[0].EndMs < 1500 {
		t.Fatalf("middle silence was not removed: %+v", segments)
	}
	if segments[0].StartMs < 500 {
		t.Fatalf("leading silence was not removed: %+v", segments[0])
	}
	for _, seg := range segments {
		if seg.DurationMs != seg.EndMs-seg.StartMs || seg.DurationMs <= 0 {
			t.Fatalf("invalid segment duration: %+v", seg)
		}
	}
}

func TestDetectSpeechSegmentsFallsBackToWholeDuration(t *testing.T) {
	requireFFmpegTools(t)
	ctx := context.Background()

	noAudio := synthesizeTestVideo(t, "testsrc=duration=2:size=160x90:rate=10")
	segments, durationMs, err := DetectSpeechSegments(ctx, noAudio, VADOptions{})
	if err != nil {
		t.Fatalf("DetectSpeechSegments(no audio) failed: %v", err)
	}
	if durationMs <= 0 || len(segments) != 1 || segments[0].StartMs != 0 || segments[0].EndMs != durationMs {
		t.Fatalf("expected whole-duration fallback without audio, got duration=%d segments=%+v", durationMs, segments)
	}

	silent := filepath.Join(t.TempDir(), "silent.mp4")
	runTestFFmpeg(t,
		"-f", "lavfi", "-i", "color=c=black:s=160x90:r=10:d=2",
		"-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo:d=2",
		"-map", "0:v", "-map", "1:a",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-t", "2", silent,
	)
	segments, durationMs, err = DetectSpeechSegments(ctx, silent, VADOptions{})
	if err != nil {
		t.Fatalf("DetectSpeechSegments(all silence) failed: %v", err)
	}
	if durationMs <= 0 || len(segments) != 1 || segments[0].StartMs != 0 || segments[0].EndMs != durationMs {
		t.Fatalf("expected whole-duration fallback for all-silence audio, got duration=%d segments=%+v", durationMs, segments)
	}
}

func TestDistributeTranscriptToSpeechMapsProportionally(t *testing.T) {
	segments := []SpeechSegment{
		{StartMs: 0, EndMs: 2000, DurationMs: 2000},
		{StartMs: 4000, EndMs: 6000, DurationMs: 2000},
	}
	subs := DistributeTranscriptToSpeech("第一句。第二句。第三句。第四句。", segments)
	if len(subs) != 4 {
		t.Fatalf("expected 4 subtitle segments, got %d: %+v", len(subs), subs)
	}
	wantTexts := []string{"第一句。", "第二句。", "第三句。", "第四句。"}
	wantRanges := [][2]float64{{0, 1}, {1, 2}, {4, 5}, {5, 6}}
	for i, sub := range subs {
		if sub.Text != wantTexts[i] {
			t.Fatalf("sub[%d].Text = %q, want %q", i, sub.Text, wantTexts[i])
		}
		if math.Abs(sub.Start-wantRanges[i][0]) > 0.01 || math.Abs(sub.End-wantRanges[i][1]) > 0.01 {
			t.Fatalf("sub[%d] range = [%.3f, %.3f], want %v", i, sub.Start, sub.End, wantRanges[i])
		}
	}

	english := DistributeTranscriptToSpeech("Hello world. This is a test! Really?", segments)
	if len(english) != 3 {
		t.Fatalf("expected 3 English sentences, got %d: %+v", len(english), english)
	}
	if english[0].Text != "Hello world." || english[1].Text != "This is a test!" || english[2].Text != "Really?" {
		t.Fatalf("unexpected English split: %+v", english)
	}
	for i, sub := range english {
		if sub.Start >= sub.End {
			t.Fatalf("sub[%d] has invalid range: %+v", i, sub)
		}
		if i > 0 && sub.Start < english[i-1].Start {
			t.Fatalf("timestamps not monotonic: %+v", english)
		}
	}

	if empty := DistributeTranscriptToSpeech("   \n  ", segments); len(empty) != 0 {
		t.Fatalf("expected no segments for empty text, got %+v", empty)
	}

	fallback := DistributeTranscriptToSpeech("没有时间戳时也要切句。第二句在这里。", nil)
	if len(fallback) != 2 || fallback[0].Start >= fallback[1].Start || fallback[1].End <= fallback[0].End {
		t.Fatalf("unexpected fallback distribution: %+v", fallback)
	}
}

func parseASSStyles(t *testing.T, content string) map[string]map[string]string {
	t.Helper()
	var styleFields []string
	styles := map[string]map[string]string{}
	inStyles := false
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "[") {
			inStyles = line == "[V4+ Styles]"
			continue
		}
		if !inStyles {
			continue
		}
		if strings.HasPrefix(line, "Format:") {
			for _, field := range strings.Split(strings.TrimPrefix(line, "Format:"), ",") {
				styleFields = append(styleFields, strings.TrimSpace(field))
			}
			continue
		}
		if !strings.HasPrefix(line, "Style:") || len(styleFields) == 0 {
			continue
		}
		values := strings.Split(strings.TrimSpace(strings.TrimPrefix(line, "Style:")), ",")
		if len(values) != len(styleFields) {
			t.Fatalf("style field count mismatch: %q", line)
		}
		style := map[string]string{}
		for i, field := range styleFields {
			style[field] = strings.TrimSpace(values[i])
		}
		styles[style["Name"]] = style
	}
	return styles
}

func TestBuildDouyinSafeASSFormatAndSafeMargins(t *testing.T) {
	subs := []AutoEditSubtitle{
		{StartMs: 0, EndMs: 1500, Text: "这是一句普通的口播主字幕内容需要自动换行"},
		{StartMs: 1500, EndMs: 3000, Text: "核心卖点{限时}优惠\\抢购", Highlight: true},
	}
	content := BuildDouyinSafeASS(1080, 1920, subs)
	for _, want := range []string{
		"PlayResX: 1080",
		"PlayResY: 1920",
		"&H0000E5FF",
		"Dialogue: 0,0:00:00.00,0:00:01.50,Default,,0,0,0,,",
		"Dialogue: 0,0:00:01.50,0:00:03.00,Highlight,,0,0,0,,",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("ASS missing %q:\n%s", want, content)
		}
	}
	styles := parseASSStyles(t, content)
	def, ok := styles["Default"]
	if !ok {
		t.Fatalf("missing Default style: %v", styles)
	}
	if def["Alignment"] != "2" || def["MarginL"] != "80" || def["MarginR"] != "170" || def["MarginV"] != "340" {
		t.Fatalf("Default style safe margins mismatch: %+v", def)
	}
	if def["Bold"] != "-1" || def["PrimaryColour"] != "&H00FFFFFF" {
		t.Fatalf("Default style typography mismatch: %+v", def)
	}
	hl, ok := styles["Highlight"]
	if !ok {
		t.Fatalf("missing Highlight style: %v", styles)
	}
	if hl["Alignment"] != "8" || hl["MarginV"] != "240" || hl["PrimaryColour"] != "&H0000E5FF" || hl["Bold"] != "-1" {
		t.Fatalf("Highlight style mismatch: %+v", hl)
	}
	if len(hl["Fontsize"]) == 0 || len(def["Fontsize"]) == 0 || hl["Fontsize"] <= def["Fontsize"] {
		t.Fatalf("Highlight font should be larger than Default: default=%s highlight=%s", def["Fontsize"], hl["Fontsize"])
	}

	lines := strings.Split(strings.TrimSpace(content), "\n")
	var dialogues []string
	for _, line := range lines {
		if strings.HasPrefix(line, "Dialogue:") {
			dialogues = append(dialogues, line)
		}
	}
	if len(dialogues) != 2 {
		t.Fatalf("expected 2 dialogue lines, got %d", len(dialogues))
	}
	defaultText := dialogues[0][strings.LastIndex(dialogues[0], ",,")+2:]
	if !strings.Contains(defaultText, `\N`) {
		t.Fatalf("expected long Chinese subtitle to wrap with \\N: %q", defaultText)
	}
	for _, wrappedLine := range strings.Split(defaultText, `\N`) {
		if runeCount := len([]rune(wrappedLine)); runeCount > 16 {
			t.Fatalf("wrapped subtitle line too long (%d runes): %q", runeCount, wrappedLine)
		}
	}
	highlightText := dialogues[1][strings.LastIndex(dialogues[1], ",,")+2:]
	if strings.ContainsAny(highlightText, "{}") {
		t.Fatalf("ASS special braces were not escaped: %q", highlightText)
	}
	if strings.Contains(highlightText, `\抢`) {
		t.Fatalf("ASS backslash was not escaped: %q", highlightText)
	}
}

func synthesizeAutoEditAssets(t *testing.T) (landscape, verticalNoAudio, image, pipImage string) {
	t.Helper()
	requireFFmpegTools(t)
	dir := t.TempDir()
	landscape = filepath.Join(dir, "landscape.mp4")
	runTestFFmpeg(t,
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24:duration=2",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=2",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-shortest", landscape,
	)
	verticalNoAudio = filepath.Join(dir, "vertical-silent.mp4")
	runTestFFmpeg(t,
		"-f", "lavfi", "-i", "color=c=green:s=360x640:r=24:d=1.5",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", verticalNoAudio,
	)
	image = filepath.Join(dir, "still.png")
	runTestFFmpeg(t,
		"-f", "lavfi", "-i", "color=c=orange:s=400x400:d=0.1",
		"-frames:v", "1", image,
	)
	pipImage = filepath.Join(dir, "pip.png")
	runTestFFmpeg(t,
		"-f", "lavfi", "-i", "color=c=red:s=200x200:d=0.1",
		"-frames:v", "1", pipImage,
	)
	return landscape, verticalNoAudio, image, pipImage
}

func TestRenderAutoEditProducesPlayableVerticalMP4(t *testing.T) {
	landscape, verticalNoAudio, image, pipImage := synthesizeAutoEditAssets(t)
	workDir := t.TempDir()
	outDir := t.TempDir()
	outPath := filepath.Join(outDir, "autoedit.mp4")
	plan := AutoEditPlan{
		Width:     360,
		Height:    640,
		FPS:       24,
		Normalize: true,
		Clips: []AutoEditClip{
			{Kind: "live_clip", SourcePath: landscape, StartMs: 200, EndMs: 1700, Speed: 1.0, PipPath: pipImage, PipPosition: "bottom_right", OverlayText: "限时特惠"},
			{Kind: "ai_clip", SourcePath: verticalNoAudio, StartMs: 0, EndMs: 1500, Speed: 0.8, PipPath: landscape, PipPosition: "top_left"},
			{Kind: "image_clip", SourcePath: image, EndMs: 800, PipPath: pipImage, PipPosition: "top_right"},
		},
		Subtitles: []AutoEditSubtitle{
			{StartMs: 0, EndMs: 1200, Text: "这是主字幕内容测试自动换行和烧录"},
			{StartMs: 1200, EndMs: 2400, Text: "核心卖点", Highlight: true},
		},
	}
	result, err := RenderAutoEdit(context.Background(), plan, workDir, outPath)
	if err != nil {
		t.Fatalf("RenderAutoEdit failed: %v", err)
	}
	if result.OutputPath != outPath {
		t.Fatalf("OutputPath = %q, want %q", result.OutputPath, outPath)
	}
	if result.Width != 360 || result.Height != 640 {
		t.Fatalf("result dimensions = %dx%d, want 360x640", result.Width, result.Height)
	}
	if result.Bytes <= 0 {
		t.Fatalf("result bytes should be positive: %+v", result)
	}
	// 1500ms + 1500/0.8=1875ms + 800ms = 4175ms.
	if result.DurationMs < 3700 || result.DurationMs > 4700 {
		t.Fatalf("unexpected output duration: %dms", result.DurationMs)
	}
	info, err := os.Stat(outPath)
	if err != nil || info.Size() != result.Bytes {
		t.Fatalf("output file size mismatch: stat=%v result=%d err=%v", info, result.Bytes, err)
	}
	facts, err := ProbeLocal(context.Background(), outPath)
	if err != nil {
		t.Fatalf("ProbeLocal failed: %v", err)
	}
	if !facts.HasVideo || !facts.HasAudio {
		t.Fatalf("output must have both video and audio tracks: %+v", facts)
	}
	w, h := displayDimensions(facts)
	if w != 360 || h != 640 {
		t.Fatalf("probed output dimensions = %dx%d, want 360x640", w, h)
	}
	if facts.DurationMs < 3700 || facts.DurationMs > 4700 {
		t.Fatalf("probed duration = %dms, want ~4175ms", facts.DurationMs)
	}
	ffmpegBin, err := ResolveFFmpeg()
	if err != nil {
		t.Fatalf("ResolveFFmpeg failed: %v", err)
	}
	wantBurned := supportsAutoEditSubtitles(ffmpegBin)
	if result.BurnedSubs != wantBurned {
		t.Fatalf("BurnedSubs = %v, want %v (libass support=%v)", result.BurnedSubs, wantBurned, wantBurned)
	}
	entries, err := os.ReadDir(workDir)
	if err != nil {
		t.Fatalf("ReadDir(workDir) failed: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("temporary fragments were not cleaned up: %v", entries)
	}
}

func TestRenderAutoEditDefaultsTo1080x1920(t *testing.T) {
	_, _, image, _ := synthesizeAutoEditAssets(t)
	outPath := filepath.Join(t.TempDir(), "default.mp4")
	plan := AutoEditPlan{
		Clips: []AutoEditClip{{Kind: "image_clip", SourcePath: image, EndMs: 700}},
		Subtitles: []AutoEditSubtitle{
			{StartMs: 0, EndMs: 700, Text: "默认竖屏字幕"},
		},
	}
	result, err := RenderAutoEdit(context.Background(), plan, t.TempDir(), outPath)
	if err != nil {
		t.Fatalf("RenderAutoEdit failed: %v", err)
	}
	if result.Width != 1080 || result.Height != 1920 {
		t.Fatalf("default dimensions = %dx%d, want 1080x1920", result.Width, result.Height)
	}
	if result.DurationMs < 400 || result.DurationMs > 1100 {
		t.Fatalf("unexpected duration for 700ms image clip: %dms", result.DurationMs)
	}
	facts, err := ProbeLocal(context.Background(), outPath)
	if err != nil {
		t.Fatalf("ProbeLocal failed: %v", err)
	}
	if !facts.HasVideo || !facts.HasAudio {
		t.Fatalf("output must have video and audio tracks: %+v", facts)
	}
}

func TestRenderAutoEditRejectsInvalidInputs(t *testing.T) {
	requireFFmpegTools(t)
	_, _, image, _ := synthesizeAutoEditAssets(t)
	ctx := context.Background()

	tooMany := make([]AutoEditClip, 0, maxAutoEditClips+1)
	for i := 0; i < maxAutoEditClips+1; i++ {
		tooMany = append(tooMany, AutoEditClip{Kind: "image_clip", SourcePath: image, EndMs: 500})
	}
	cases := []struct {
		name string
		plan AutoEditPlan
	}{
		{"no clips", AutoEditPlan{}},
		{"too many clips", AutoEditPlan{Clips: tooMany}},
		{"missing source", AutoEditPlan{Clips: []AutoEditClip{{Kind: "live_clip", SourcePath: filepath.Join(t.TempDir(), "missing.mp4")}}}},
		{"invalid kind", AutoEditPlan{Clips: []AutoEditClip{{Kind: "unknown", SourcePath: image}}}},
		{"invalid speed", AutoEditPlan{Clips: []AutoEditClip{{Kind: "image_clip", SourcePath: image, Speed: 3.0}}}},
		{"invalid pip position", AutoEditPlan{Clips: []AutoEditClip{{Kind: "image_clip", SourcePath: image, PipPath: image, PipPosition: "middle"}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			outPath := filepath.Join(t.TempDir(), "out.mp4")
			if _, err := RenderAutoEdit(ctx, tc.plan, t.TempDir(), outPath); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
	t.Run("output cannot overwrite input", func(t *testing.T) {
		plan := AutoEditPlan{Clips: []AutoEditClip{{Kind: "image_clip", SourcePath: image, EndMs: 500}}}
		if _, err := RenderAutoEdit(ctx, plan, t.TempDir(), image); err == nil {
			t.Fatalf("expected error when output path equals source path")
		}
	})
}

func TestCaptionPlacementUsesProbedEnd(t *testing.T) {
	video := synthesizeTestVideo(t, "testsrc=duration=2:size=160x90:rate=10")
	clips, subs, duration, err := prepareAutoEditClips(context.Background(), []AutoEditClip{
		{Kind: "live_clip", SourcePath: video, EndMs: 8000, Speed: 2, SourceSubtitles: []AutoEditSubtitle{{StartMs: 1500, EndMs: 8000, Text: "cut"}}},
		{Kind: "live_clip", SourcePath: video, StartMs: 500, EndMs: 1500, SourceSubtitles: []AutoEditSubtitle{{StartMs: 500, EndMs: 1200, Text: "next"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(clips) != 2 || len(subs) != 2 || duration != 2000 || subs[0].StartMs != 750 || subs[0].EndMs != 1000 || subs[1].StartMs != 1000 || subs[1].EndMs != 1700 {
		t.Fatalf("duration=%d, subtitles=%+v", duration, subs)
	}
}

func TestUnevenTranscriptDoesNotBridgePauses(t *testing.T) {
	lines := DistributeTranscriptToSpeech("第一句。第二句。第三句。", []SpeechSegment{{StartMs: 0, EndMs: 2085}, {StartMs: 2928, EndMs: 6000}})
	if len(lines) != 3 || lines[0].End != 2.085 || lines[1].Start != 2.928 || lines[2].End != 6 {
		t.Fatalf("lines: %+v", lines)
	}
}
