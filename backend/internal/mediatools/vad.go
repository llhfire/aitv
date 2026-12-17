package mediatools

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	defaultVADNoiseDB      = -32.0
	defaultVADMinSilenceMs = int64(350)
	defaultVADPadMs        = int64(80)
	defaultVADMinSpeechMs  = int64(180)
)

// VADOptions configures FFmpeg silencedetect based speech activity detection.
// Zero (or non-negative NoiseDB) values fall back to the documented defaults.
type VADOptions struct {
	NoiseDB      float64 // 默认 -32.0
	MinSilenceMs int64   // 默认 350
	PadMs        int64   // 前后保留缓冲，默认 80
	MinSpeechMs  int64   // 过滤极短杂音，默认 180
}

// SpeechSegment is a contiguous speech interval in milliseconds.
type SpeechSegment struct {
	StartMs    int64 `json:"startMs"`
	EndMs      int64 `json:"endMs"`
	DurationMs int64 `json:"durationMs"`
}

var (
	silenceStartPattern = regexp.MustCompile(`silence_start:\s*(-?[0-9]+(?:\.[0-9]+)?)`)
	silenceEndPattern   = regexp.MustCompile(`silence_end:\s*(-?[0-9]+(?:\.[0-9]+)?)`)
)

func normalizeVADOptions(opts VADOptions) VADOptions {
	if math.IsNaN(opts.NoiseDB) || math.IsInf(opts.NoiseDB, 0) || opts.NoiseDB >= 0 {
		opts.NoiseDB = defaultVADNoiseDB
	}
	if opts.MinSilenceMs <= 0 {
		opts.MinSilenceMs = defaultVADMinSilenceMs
	}
	if opts.PadMs <= 0 {
		opts.PadMs = defaultVADPadMs
	}
	if opts.MinSpeechMs <= 0 {
		opts.MinSpeechMs = defaultVADMinSpeechMs
	}
	return opts
}

func wholeSpeechSegment(durationMs int64) []SpeechSegment {
	if durationMs <= 0 {
		return []SpeechSegment{}
	}
	return []SpeechSegment{{StartMs: 0, EndMs: durationMs, DurationMs: durationMs}}
}

// DetectSpeechSegments runs FFmpeg silencedetect on a local media file and returns
// the complement speech intervals (padded, merged, and filtered of short noise).
// It safely falls back to a single whole-duration segment when the media has no
// audio track, no detected silence, or no speech survives filtering.
func DetectSpeechSegments(ctx context.Context, mediaPath string, opts VADOptions) ([]SpeechSegment, int64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	opts = normalizeVADOptions(opts)
	facts, err := ProbeLocal(ctx, mediaPath)
	if err != nil {
		return nil, 0, err
	}
	durationMs := facts.DurationMs
	if durationMs <= 0 {
		durationMs = facts.VideoDurationMs
	}
	if !facts.HasAudio {
		return wholeSpeechSegment(durationMs), durationMs, nil
	}
	ffmpegBin, err := ResolveFFmpeg()
	if err != nil {
		return nil, durationMs, err
	}

	filter := fmt.Sprintf("silencedetect=noise=%.1fdB:d=%s", opts.NoiseDB, formatSeconds(float64(opts.MinSilenceMs)/1000.0))
	args := []string{
		"-nostdin", "-hide_banner", "-nostats", "-loglevel", "info",
		"-protocol_whitelist", "file,pipe",
		"-i", mediaPath,
		"-vn",
		"-af", filter,
		"-f", "null", "-",
	}
	cmd := exec.CommandContext(ctx, ffmpegBin, args...)
	HideConsole(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, durationMs, ctx.Err()
		}
		return nil, durationMs, classifyFFmpegFailure(stderr.String(), ffmpegBin, mediaPath)
	}
	if durationMs <= 0 {
		return nil, 0, nil
	}

	silences := parseSilenceRanges(stderr.String(), durationMs)
	if len(silences) == 0 {
		return wholeSpeechSegment(durationMs), durationMs, nil
	}

	// Complement of silence ranges within [0, durationMs].
	type msRange struct{ start, end int64 }
	speech := make([]msRange, 0, len(silences)+1)
	cursor := int64(0)
	for _, silence := range silences {
		if silence.start > cursor {
			speech = append(speech, msRange{cursor, silence.start})
		}
		if silence.end > cursor {
			cursor = silence.end
		}
	}
	if cursor < durationMs {
		speech = append(speech, msRange{cursor, durationMs})
	}
	if len(speech) == 0 {
		return wholeSpeechSegment(durationMs), durationMs, nil
	}

	// Pad each speech interval, merge overlaps, then drop tiny noise blips.
	padded := make([]msRange, 0, len(speech))
	for _, seg := range speech {
		start := max(int64(0), seg.start-opts.PadMs)
		end := min(durationMs, seg.end+opts.PadMs)
		if end > start {
			padded = append(padded, msRange{start, end})
		}
	}
	merged := make([]msRange, 0, len(padded))
	for _, seg := range padded {
		if n := len(merged); n > 0 && seg.start <= merged[n-1].end {
			if seg.end > merged[n-1].end {
				merged[n-1].end = seg.end
			}
			continue
		}
		merged = append(merged, seg)
	}
	segments := make([]SpeechSegment, 0, len(merged))
	for _, seg := range merged {
		duration := seg.end - seg.start
		if duration < opts.MinSpeechMs {
			continue
		}
		segments = append(segments, SpeechSegment{StartMs: seg.start, EndMs: seg.end, DurationMs: duration})
	}
	if len(segments) == 0 {
		return wholeSpeechSegment(durationMs), durationMs, nil
	}
	return segments, durationMs, nil
}

func parseSilenceRanges(stderrText string, durationMs int64) []struct{ start, end int64 } {
	var ranges []struct{ start, end int64 }
	openStart := int64(-1)
	parseSecondsMs := func(raw string) (int64, bool) {
		value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			return 0, false
		}
		ms := int64(math.Round(value * 1000))
		if durationMs > 0 && ms > durationMs {
			ms = durationMs
		}
		return ms, true
	}
	for _, line := range strings.Split(stderrText, "\n") {
		if match := silenceStartPattern.FindStringSubmatch(line); match != nil {
			ms, ok := parseSecondsMs(match[1])
			if !ok {
				continue
			}
			if openStart >= 0 && ms > openStart {
				ranges = append(ranges, struct{ start, end int64 }{openStart, ms})
			}
			openStart = ms
			continue
		}
		if match := silenceEndPattern.FindStringSubmatch(line); match != nil {
			ms, ok := parseSecondsMs(match[1])
			if !ok {
				continue
			}
			if openStart >= 0 {
				if ms > openStart {
					ranges = append(ranges, struct{ start, end int64 }{openStart, ms})
				}
				openStart = -1
			} else if ms > 0 {
				ranges = append(ranges, struct{ start, end int64 }{0, ms})
			}
		}
	}
	if openStart >= 0 && durationMs > openStart {
		ranges = append(ranges, struct{ start, end int64 }{openStart, durationMs})
	}
	return ranges
}

// DistributeTranscriptToSpeech maps a plain-text transcript (without upstream
// word/segment timestamps) onto detected speech segments. Sentences are split
// at Chinese/English punctuation and assigned durations proportional to their
// character length across the total speech timeline, then mapped back onto the
// real media timestamps while skipping silence gaps.
func DistributeTranscriptToSpeech(fullText string, segments []SpeechSegment) []ASRSegment {
	sentences := splitTranscriptSentences(fullText)
	if len(sentences) == 0 {
		return []ASRSegment{}
	}

	type timedSegment struct {
		startCum int64
		dur      int64
		media    int64
	}
	valid := make([]SpeechSegment, 0, len(segments))
	for _, seg := range segments {
		start := max(int64(0), seg.StartMs)
		end := seg.EndMs
		if end <= start && seg.DurationMs > 0 {
			end = start + seg.DurationMs
		}
		if end <= start {
			continue
		}
		valid = append(valid, SpeechSegment{StartMs: start, EndMs: end, DurationMs: end - start})
	}
	weights := make([]int, len(sentences))
	totalWeight := 0
	for i, sentence := range sentences {
		weight := sentenceWeight(sentence)
		weights[i] = weight
		totalWeight += weight
	}
	if totalWeight <= 0 {
		totalWeight = len(sentences)
	}
	if len(valid) == 0 {
		estimated := int64(max(1000, totalWeight*220))
		valid = []SpeechSegment{{StartMs: 0, EndMs: estimated, DurationMs: estimated}}
	}
	cumulative := make([]timedSegment, 0, len(valid))
	var totalSpeech int64
	for _, seg := range valid {
		dur := seg.EndMs - seg.StartMs
		if dur <= 0 {
			continue
		}
		cumulative = append(cumulative, timedSegment{startCum: totalSpeech, dur: dur, media: seg.StartMs})
		totalSpeech += dur
	}
	if totalSpeech <= 0 || len(cumulative) == 0 {
		return []ASRSegment{}
	}
	mapStart := func(pos int64) int64 {
		if pos < 0 {
			pos = 0
		}
		for _, seg := range cumulative {
			if pos < seg.startCum+seg.dur {
				offset := max(int64(0), pos-seg.startCum)
				return seg.media + min(offset, seg.dur)
			}
		}
		last := cumulative[len(cumulative)-1]
		return last.media + last.dur
	}
	mapEnd := func(pos int64) int64 {
		if pos < 0 {
			pos = 0
		}
		for _, seg := range cumulative {
			if pos <= seg.startCum+seg.dur {
				offset := max(int64(0), pos-seg.startCum)
				return seg.media + min(offset, seg.dur)
			}
		}
		last := cumulative[len(cumulative)-1]
		return last.media + last.dur
	}
	lastMediaEnd := cumulative[len(cumulative)-1].media + cumulative[len(cumulative)-1].dur

	result := make([]ASRSegment, 0, len(sentences))
	cumWeight := 0
	for i, sentence := range sentences {
		t0 := int64(math.Round(float64(totalSpeech) * float64(cumWeight) / float64(totalWeight)))
		cumWeight += weights[i]
		t1 := int64(math.Round(float64(totalSpeech) * float64(cumWeight) / float64(totalWeight)))
		if t1 <= t0 {
			t1 = t0 + 1
		}
		if t1 > totalSpeech {
			t1 = totalSpeech
		}
		if t0 > totalSpeech {
			t0 = totalSpeech
		}
		startMs := mapStart(t0)
		endMs := mapEnd(t1)
		if endMs <= startMs {
			endMs = startMs + 1
		}
		if endMs > lastMediaEnd {
			endMs = lastMediaEnd
			if endMs <= startMs {
				startMs = max(int64(0), endMs-1)
			}
		}
		result = append(result, ASRSegment{
			Start: float64(startMs) / 1000.0,
			End:   float64(endMs) / 1000.0,
			Text:  sentence,
		})
	}
	return result
}

func sentenceWeight(sentence string) int {
	weight := 0
	for _, r := range sentence {
		if unicode.IsSpace(r) {
			continue
		}
		weight++
	}
	if weight <= 0 {
		return 1
	}
	return weight
}

func splitTranscriptSentences(text string) []string {
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	runes := []rune(normalized)
	var sentences []string
	var current []rune
	flush := func() {
		sentence := strings.TrimSpace(string(current))
		if sentence != "" {
			sentences = append(sentences, sentence)
		}
		current = current[:0]
	}
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\n' {
			flush()
			continue
		}
		current = append(current, r)
		if !isSentenceTerminator(runes, i) {
			continue
		}
		for i+1 < len(runes) && isClosingPunctuation(runes[i+1]) {
			i++
			current = append(current, runes[i])
		}
		flush()
	}
	flush()
	if len(sentences) == 0 {
		return nil
	}
	result := make([]string, 0, len(sentences))
	for _, sentence := range sentences {
		result = append(result, splitLongTranscriptSentence(sentence)...)
	}
	return result
}

func isSentenceTerminator(runes []rune, index int) bool {
	r := runes[index]
	switch r {
	case '。', '！', '？', '!', '?', '；', ';', '…':
		return true
	case '.':
		if index > 0 && unicode.IsDigit(runes[index-1]) && index+1 < len(runes) && unicode.IsDigit(runes[index+1]) {
			return false
		}
		if index+1 >= len(runes) {
			return true
		}
		next := runes[index+1]
		return unicode.IsSpace(next) || isClosingPunctuation(next) || next == '.'
	default:
		return false
	}
}

func isClosingPunctuation(r rune) bool {
	switch r {
	case '”', '’', '"', '\'', '）', ')', '】', ']', '》', '」', '』', '〕', '〉':
		return true
	default:
		return false
	}
}

func splitLongTranscriptSentence(sentence string) []string {
	runes := []rune(sentence)
	if utf8.RuneCountInString(sentence) <= 24 {
		return []string{sentence}
	}
	var parts []string
	start := 0
	for i, r := range runes {
		if !isClausePunctuation(r) || i-start+1 < 6 {
			continue
		}
		if part := strings.TrimSpace(string(runes[start : i+1])); part != "" {
			parts = append(parts, part)
		}
		start = i + 1
	}
	if start < len(runes) {
		if part := strings.TrimSpace(string(runes[start:])); part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return []string{sentence}
	}
	// Merge a very short trailing clause back into the previous part.
	if len(parts) > 1 && utf8.RuneCountInString(parts[len(parts)-1]) < 4 {
		parts[len(parts)-2] += parts[len(parts)-1]
		parts = parts[:len(parts)-1]
	}
	return parts
}

func isClausePunctuation(r rune) bool {
	switch r {
	case '，', ',', '、', '：', ':':
		return true
	default:
		return false
	}
}
