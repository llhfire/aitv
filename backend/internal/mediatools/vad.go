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

// DistributeTranscriptToSpeech puts the nearest sentence boundary at each
// detected pause, then apportions the sentences within each speech interval.
// When a sentence spans multiple intervals, retain its full source extent
// for text matching; the edit pass cuts the gaps after the match.
func DistributeTranscriptToSpeech(fullText string, segments []SpeechSegment) []ASRSegment {
	sentences := splitTranscriptSentences(fullText)
	if len(sentences) == 0 {
		return []ASRSegment{}
	}
	weights := make([]int64, len(sentences)+1)
	for i, text := range sentences {
		weights[i+1] = weights[i] + int64(sentenceWeight(text))
	}
	total := weights[len(sentences)]
	var valid []SpeechSegment
	var duration int64
	for _, seg := range segments {
		start, end := max(int64(0), seg.StartMs), seg.EndMs
		if end <= start {
			end = start + seg.DurationMs
		}
		if end > start {
			valid = append(valid, SpeechSegment{start, end, end - start})
			duration += end - start
		}
	}
	if len(valid) == 0 {
		duration = max(1000, total*220)
		valid = []SpeechSegment{{0, duration, duration}}
	}
	// If the transcript has fewer sentences than speech islands, assign
	// consecutive islands to the same sentence without discarding audio.
	result := make([]ASRSegment, 0, len(sentences))
	first, from := 0, valid[0].StartMs
	var elapsed int64
	for i, seg := range valid {
		elapsed += seg.DurationMs
		remaining := len(valid) - i - 1
		last := len(sentences)
		if remaining > 0 {
			target := float64(elapsed) * float64(total) / float64(duration)
			last = first
			for last < len(sentences) && float64(weights[last]+weights[last+1])/2 <= target {
				last++
			}
			if len(sentences) >= len(valid) {
				last = max(first+1, min(last, len(sentences)-remaining))
			} else {
				last = max(len(sentences)-remaining, min(last, first+1, len(sentences)-1))
			}
		}
		if last == first {
			continue
		}
		start := from
		for j := first; j < last; j++ {
			fraction := float64(weights[j+1]-weights[first]) / float64(weights[last]-weights[first])
			end := from + int64(math.Round(float64(seg.EndMs-from)*fraction))
			if end > start {
				result = append(result, ASRSegment{Start: float64(start) / 1000, End: float64(end) / 1000, Text: sentences[j]})
			}
			start = end
		}
		first = last
		if remaining > 0 {
			from = valid[i+1].StartMs
		}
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
