package oneclick

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"infinite-canvas/backend/internal/model"
)

type longMediaInfo struct {
	duration      float64
	video, audio  bool
	width, height int
}

func (c *TOSComposer) probeLong(ctx context.Context, path string) (longMediaInfo, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, c.ffprobe, "-v", "error", "-protocol_whitelist", "file,pipe", "-enable_drefs", "0", "-use_absolute_path", "0", "-f", "mov", "-show_entries", "format=duration:stream=codec_type,width,height:stream_side_data_list", "-of", "json", path)
	var output cappedProbeOutput
	cmd.Stdout = &output
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil || output.overflow {
		return longMediaInfo{}, errors.New("视频文件无法探测")
	}
	var parsed struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			CodecType string `json:"codec_type"`
			Width     int    `json:"width"`
			Height    int    `json:"height"`
			SideData  []struct {
				Rotation int `json:"rotation"`
			} `json:"side_data_list"`
		} `json:"streams"`
	}
	if json.Unmarshal(output.data.Bytes(), &parsed) != nil {
		return longMediaInfo{}, errors.New("视频文件无法探测")
	}
	duration, err := strconv.ParseFloat(parsed.Format.Duration, 64)
	if err != nil || math.IsNaN(duration) || math.IsInf(duration, 0) || duration <= 0 || duration > 900 {
		return longMediaInfo{}, errors.New("视频时长无效")
	}
	info := longMediaInfo{duration: duration}
	for _, stream := range parsed.Streams {
		switch stream.CodecType {
		case "audio":
			info.audio = true
		case "video":
			if info.video {
				continue
			}
			info.video = true
			info.width, info.height = stream.Width, stream.Height
			for _, side := range stream.SideData {
				rotation := ((side.Rotation % 360) + 360) % 360
				if rotation == 90 || rotation == 270 {
					info.width, info.height = info.height, info.width
				}
			}
		}
	}
	if !info.video || info.width <= 0 || info.height <= 0 || info.width > 6000 || info.height > 6000 {
		return longMediaInfo{}, errors.New("视频画面不可用")
	}
	return info, nil
}

func evenDim(value int) int {
	if value <= 0 {
		return 2
	}
	if value%2 != 0 {
		value--
	}
	if value < 2 {
		return 2
	}
	return value
}

func dimsForRatio(ratio string) (int, int, bool) {
	switch ratio {
	case "", "9:16":
		return 720, 1280, true
	case "16:9":
		return 1280, 720, true
	case "1:1":
		return 720, 720, true
	case "4:3":
		return 960, 720, true
	case "3:4":
		return 720, 960, true
	case "21:9":
		return 1680, 720, true
	default:
		return 0, 0, false
	}
}

func ratioNameForDims(width, height int, tolerance float64) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	target := float64(width) / float64(height)
	best := ""
	bestDiff := math.MaxFloat64
	for _, item := range []struct {
		name   string
		width  int
		height int
	}{{"16:9", 16, 9}, {"9:16", 9, 16}, {"1:1", 1, 1}, {"4:3", 4, 3}, {"3:4", 3, 4}, {"21:9", 21, 9}} {
		want := float64(item.width) / float64(item.height)
		diff := math.Abs(target-want) / want
		if diff < bestDiff {
			bestDiff = diff
			best = item.name
		}
	}
	if bestDiff <= tolerance {
		return best
	}
	return ""
}

func (c *TOSComposer) loadOwnerVideo(ctx context.Context, owner, id string, maxBytes int64, path string) (longMediaInfo, error) {
	res, body, size, err := c.store.OpenStream(ctx, owner, id, maxBytes)
	if err != nil || body == nil {
		if body != nil {
			body.Close()
		}
		return longMediaInfo{}, errors.New("视频素材不可用")
	}
	if res == nil || res.UserID != owner || res.Kind != "video" || res.Status != model.ResourceStatusReady || size <= 0 || size > maxBytes || res.Size != size {
		body.Close()
		return longMediaInfo{}, errors.New("视频素材不可用")
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		body.Close()
		return longMediaInfo{}, errors.New("无法保存临时视频")
	}
	n, copyErr := io.Copy(file, io.LimitReader(body, size+1))
	closeErr := file.Close()
	body.Close()
	if copyErr != nil || closeErr != nil || n != size {
		return longMediaInfo{}, errors.New("视频素材校验失败")
	}
	return c.probeLong(ctx, path)
}

func (c *TOSComposer) runFFmpeg(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, c.ffmpeg, args...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	return cmd.Run()
}

func appendVideoInput(args []string, path string) []string {
	return append(args, "-protocol_whitelist", "file,pipe", "-enable_drefs", "0", "-use_absolute_path", "0", "-f", "mov", "-i", path)
}

// SplitEditSource deterministically splits the original video into whole-second
// segments stored as owner-scoped TOS video resources. Re-running the same job
// with the same durations yields the same resource IDs.
func (c *TOSComposer) SplitEditSource(ctx context.Context, owner, job, sourceID string, durations []int) ([]string, error) {
	if c == nil || !identity.MatchString(owner) || !identity.MatchString(job) || !identity.MatchString(sourceID) || len(durations) == 0 || len(durations) > maxLongSegments {
		return nil, ErrInvalid
	}
	ranges := make([]EditHitSpan, len(durations))
	start := 0
	for i, duration := range durations {
		if duration < segmentMinSec || duration > segmentMaxSec {
			return nil, ErrInvalid
		}
		ranges[i] = EditHitSpan{StartSec: start, EndSec: start + duration}
		start += duration
	}
	if start > maxLongVideoSec {
		return nil, ErrInvalid
	}
	return c.splitEditSourceRanges(ctx, owner, job, sourceID, ranges, true, true)
}

// SplitEditRanges deterministically cuts arbitrary whole-second ranges (for
// example Qwen4 hit spans) from the original video into owner-scoped resources.
func (c *TOSComposer) SplitEditRanges(ctx context.Context, owner, job, sourceID string, ranges []EditHitSpan) ([]string, error) {
	if c == nil || !identity.MatchString(owner) || !identity.MatchString(job) || !identity.MatchString(sourceID) || len(ranges) == 0 || len(ranges) > maxLongSegments {
		return nil, ErrInvalid
	}
	lastEnd := 0
	for i, span := range ranges {
		length := span.EndSec - span.StartSec
		if span.StartSec < 0 || span.EndSec > maxLongVideoSec || length < segmentMinSec || length > hitEditSegmentMaxSec {
			return nil, ErrInvalid
		}
		if i > 0 && span.StartSec < lastEnd {
			return nil, ErrInvalid
		}
		lastEnd = span.EndSec
	}
	return c.splitEditSourceRanges(ctx, owner, job, sourceID, ranges, false, false)
}

func (c *TOSComposer) splitEditSourceRanges(ctx context.Context, owner, job, sourceID string, ranges []EditHitSpan, fullSource, legacyKey bool) ([]string, error) {
	total := ranges[len(ranges)-1].EndSec
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp(c.root, "split-*")
	if err != nil {
		return nil, errors.New("分段临时目录不可用")
	}
	defer os.RemoveAll(dir)
	sourcePath := filepath.Join(dir, "source.mp4")
	info, err := c.loadOwnerVideo(ctx, owner, sourceID, maxEditVideoBytes, sourcePath)
	if err != nil {
		return nil, err
	}
	if fullSource {
		if math.Abs(info.duration-float64(total)) > 1.5 {
			return nil, errors.New("原视频实际时长与分段计划不一致")
		}
	} else if float64(total) > info.duration+0.05 {
		return nil, errors.New("原视频实际时长与命中片段计划不一致")
	}
	if ratioNameForDims(info.width, info.height, 0.02) == "" {
		return nil, errors.New("原视频画幅不支持分段")
	}
	width, height := evenDim(info.width), evenDim(info.height)
	ids := make([]string, len(ranges))
	for i, span := range ranges {
		duration := span.EndSec - span.StartSec
		outPath := filepath.Join(dir, fmt.Sprintf("segment-%02d.mp4", i))
		args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-n", "-protocol_whitelist", "file,pipe", "-enable_drefs", "0", "-use_absolute_path", "0", "-f", "mov", "-ss", fmt.Sprintf("%.3f", float64(span.StartSec)), "-i", sourcePath, "-t", strconv.Itoa(duration), "-map", "0:v:0"}
		if info.audio {
			args = append(args, "-map", "0:a:0", "-af", "apad")
		}
		args = append(args, "-vf", fmt.Sprintf("scale=%d:%d,setsar=1,fps=30", width, height),
			"-c:v", "libx264", "-preset", "veryfast", "-threads", "2", "-pix_fmt", "yuv420p", "-b:v", "4M", "-maxrate", "4M", "-bufsize", "8M",
			"-flags:v", "+bitexact", "-fflags", "+bitexact", "-map_metadata", "-1")
		if info.audio {
			args = append(args, "-c:a", "aac", "-ar", "44100", "-ac", "2", "-b:a", "128k", "-flags:a", "+bitexact")
		} else {
			args = append(args, "-an")
		}
		args = append(args, "-movflags", "+faststart", outPath)
		if err = c.runFFmpeg(ctx, args...); err != nil {
			return nil, errors.New("原视频分段处理失败")
		}
		segInfo, probeErr := c.probeLong(ctx, outPath)
		if probeErr != nil || !segInfo.video || math.Abs(segInfo.duration-float64(duration)) > 0.75 {
			return nil, errors.New("原视频分段结果无效")
		}
		file, openErr := os.Open(outPath)
		if openErr != nil {
			return nil, errors.New("原视频分段结果不可用")
		}
		stat, statErr := file.Stat()
		if statErr != nil || !stat.Mode().IsRegular() || stat.Size() <= 0 || stat.Size() > maxClipBytes {
			file.Close()
			return nil, errors.New("原视频分段大小无效")
		}
		keyInput := fmt.Sprintf("editsegrange:%s:%d:%d", job, span.StartSec, span.EndSec)
		if legacyKey {
			keyInput = fmt.Sprintf("editseg:%s:%d:%d", job, i, duration)
		}
		sum := sha256.Sum256([]byte(keyInput))
		key := hex.EncodeToString(sum[:])
		result, _, storeErr := c.store.StoreStream(ctx, owner, "video", fmt.Sprintf("edit-segment-%02d.mp4", i+1), "video/mp4", stat.Size(), width, height, int64(duration)*1000, file, &key)
		file.Close()
		if storeErr != nil || result == nil || result.UserID != owner || result.Status != model.ResourceStatusReady {
			return nil, errors.New("原视频分段保存失败")
		}
		ids[i] = result.ID
	}
	return ids, nil
}

// ComposeGenerated concatenates generated segments (supporting the full
// reference ratio set) with local ffmpeg and saves the result idempotently.
func (c *TOSComposer) ComposeGenerated(ctx context.Context, owner, job string, ids []string, ratio string) (string, error) {
	if c == nil || !identity.MatchString(owner) || !identity.MatchString(job) || len(ids) == 0 || len(ids) > 24 {
		return "", ErrInvalid
	}
	width, height, ok := dimsForRatio(ratio)
	if ratio == "adaptive" {
		ok = true
	} else if !ok {
		return "", ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp(c.root, "composition-*")
	if err != nil {
		return "", errors.New("拼接临时目录不可用")
	}
	defer os.RemoveAll(dir)
	type clip struct {
		path     string
		duration float64
		audio    bool
	}
	clips := make([]clip, 0, len(ids))
	var total int64
	var totalDuration float64
	for i, id := range ids {
		if !identity.MatchString(id) {
			return "", ErrInvalid
		}
		res, body, size, err := c.store.OpenStream(ctx, owner, id, maxClipBytes)
		if err != nil || body == nil {
			return "", errors.New("视频素材不可用")
		}
		if res == nil || res.UserID != owner || res.Kind != "video" || res.Status != model.ResourceStatusReady || size <= 0 || size > maxClipBytes || res.Size != size || total+size > maxComposeBytes {
			body.Close()
			return "", errors.New("视频素材不可用")
		}
		path := filepath.Join(dir, fmt.Sprintf("clip-%02d.mp4", i))
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			body.Close()
			return "", errors.New("无法保存临时视频")
		}
		n, copyErr := io.Copy(file, io.LimitReader(body, size+1))
		closeErr := file.Close()
		body.Close()
		if copyErr != nil || closeErr != nil || n != size {
			return "", errors.New("视频素材校验失败")
		}
		total += size
		info, err := c.probeLong(ctx, path)
		if err != nil || info.duration > 120 {
			return "", errors.New("视频片段无法读取")
		}
		if i == 0 && ratio == "adaptive" {
			name := ratioNameForDims(info.width, info.height, 0.03)
			if name == "" {
				name = "9:16"
			}
			width, height, _ = dimsForRatio(name)
		}
		totalDuration += info.duration
		if totalDuration > 300 {
			return "", errors.New("视频总时长超出限制")
		}
		clips = append(clips, clip{path, info.duration, info.audio})
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-n"}
	videoIndex := make([]int, len(clips))
	audioIndex := make([]int, len(clips))
	next := 0
	for i, clip := range clips {
		videoIndex[i] = next
		args = appendVideoInput(args, clip.path)
		next++
		if clip.audio {
			audioIndex[i] = videoIndex[i]
		} else {
			audioIndex[i] = next
			args = append(args, "-f", "lavfi", "-t", strconv.FormatFloat(clip.duration, 'f', 3, 64), "-i", "anullsrc=r=44100:cl=stereo")
			next++
		}
	}
	var filters []string
	var concat strings.Builder
	for i := range clips {
		filters = append(filters, fmt.Sprintf("[%d:v:0]scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,fps=30[v%d]", videoIndex[i], width, height, width, height, i))
		filters = append(filters, fmt.Sprintf("[%d:a:0]aresample=44100,aformat=sample_fmts=fltp:channel_layouts=stereo[a%d]", audioIndex[i], i))
		fmt.Fprintf(&concat, "[v%d][a%d]", i, i)
	}
	filters = append(filters, fmt.Sprintf("%sconcat=n=%d:v=1:a=1[v][a]", concat.String(), len(clips)))
	output := filepath.Join(dir, "result.mp4")
	args = append(args, "-filter_complex", strings.Join(filters, ";"), "-map", "[v]", "-map", "[a]",
		"-c:v", "libx264", "-preset", "veryfast", "-threads", "2", "-pix_fmt", "yuv420p", "-b:v", "4M", "-maxrate", "4M", "-bufsize", "8M",
		"-flags:v", "+bitexact", "-fflags", "+bitexact", "-map_metadata", "-1",
		"-c:a", "aac", "-b:a", "128k", "-flags:a", "+bitexact", "-movflags", "+faststart", output)
	if err = c.runFFmpeg(ctx, args...); err != nil {
		return "", errors.New("视频拼接失败")
	}
	return c.saveComposed(ctx, owner, job, output, width, height, totalDuration, 1.5)
}

func (c *TOSComposer) saveComposed(ctx context.Context, owner, job, output string, width, height int, expectedDuration, tolerance float64) (string, error) {
	file, err := os.Open(output)
	if err != nil {
		return "", errors.New("拼接结果不可用")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxComposeBytes {
		return "", errors.New("拼接结果大小无效")
	}
	probe, err := c.probeLong(ctx, output)
	if err != nil || !probe.video || !probe.audio || math.Abs(probe.duration-expectedDuration) > tolerance {
		return "", errors.New("拼接结果校验失败")
	}
	sum := sha256.Sum256([]byte("composition:" + job))
	key := hex.EncodeToString(sum[:])
	durationMs := int64(math.Round(probe.duration * 1000))
	result, _, err := c.store.StoreStream(ctx, owner, "video", "composition.mp4", "video/mp4", info.Size(), width, height, durationMs, file, &key)
	if err != nil || result == nil || result.UserID != owner || result.Status != model.ResourceStatusReady {
		return "", errors.New("拼接结果保存失败")
	}
	return result.ID, nil
}

// ComposeEdited concatenates edited segments while restoring the original
// soundtrack (or silence when the source has no audio).
func (c *TOSComposer) ComposeEdited(ctx context.Context, owner, job, sourceID string, ids []string) (string, error) {
	if c == nil || !identity.MatchString(owner) || !identity.MatchString(job) || !identity.MatchString(sourceID) || len(ids) == 0 || len(ids) > maxLongSegments {
		return "", ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp(c.root, "merged-*")
	if err != nil {
		return "", errors.New("合成临时目录不可用")
	}
	defer os.RemoveAll(dir)
	sourcePath := filepath.Join(dir, "source.mp4")
	sourceInfo, err := c.loadOwnerVideo(ctx, owner, sourceID, maxEditVideoBytes, sourcePath)
	if err != nil {
		return "", errors.New("原视频不可用")
	}
	ratio := ratioNameForDims(sourceInfo.width, sourceInfo.height, 0.02)
	if ratio == "" {
		return "", errors.New("原视频画幅不支持合成")
	}
	width, height, _ := dimsForRatio(ratio)
	if width == 0 {
		width, height = evenDim(sourceInfo.width), evenDim(sourceInfo.height)
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-n"}
	clipPaths := make([]string, 0, len(ids))
	var totalBytes int64
	var totalDuration float64
	for i, id := range ids {
		if !identity.MatchString(id) {
			return "", ErrInvalid
		}
		res, body, size, err := c.store.OpenStream(ctx, owner, id, maxClipBytes)
		if err != nil || body == nil {
			return "", errors.New("视频素材不可用")
		}
		if res == nil || res.UserID != owner || res.Kind != "video" || res.Status != model.ResourceStatusReady || size <= 0 || size > maxClipBytes || res.Size != size || totalBytes+size > maxComposeBytes {
			body.Close()
			return "", errors.New("视频素材不可用")
		}
		path := filepath.Join(dir, fmt.Sprintf("clip-%02d.mp4", i))
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			body.Close()
			return "", errors.New("无法保存临时视频")
		}
		n, copyErr := io.Copy(file, io.LimitReader(body, size+1))
		closeErr := file.Close()
		body.Close()
		if copyErr != nil || closeErr != nil || n != size {
			return "", errors.New("视频素材校验失败")
		}
		totalBytes += size
		info, err := c.probeLong(ctx, path)
		if err != nil || info.duration > 31 {
			return "", errors.New("视频片段无法读取")
		}
		totalDuration += info.duration
		if totalDuration > float64(maxLongVideoSec)+2 {
			return "", errors.New("视频总时长超出限制")
		}
		clipPaths = append(clipPaths, path)
	}
	total := totalDuration
	if math.Abs(total-sourceInfo.duration) <= 2.0 {
		total = sourceInfo.duration
	}
	next := 0
	for _, path := range clipPaths {
		args = appendVideoInput(args, path)
		next++
	}
	audioIdx := next
	if sourceInfo.audio {
		args = appendVideoInput(args, sourcePath)
		next++
	} else {
		args = append(args, "-f", "lavfi", "-t", strconv.FormatFloat(total, 'f', 3, 64), "-i", "anullsrc=r=44100:cl=stereo")
		next++
	}
	totalText := strconv.FormatFloat(total, 'f', 3, 64)
	var filters []string
	var concat strings.Builder
	for i := range clipPaths {
		filters = append(filters, fmt.Sprintf("[%d:v:0]scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,fps=30[v%d]", i, width, height, width, height, i))
		fmt.Fprintf(&concat, "[v%d]", i)
	}
	filters = append(filters, fmt.Sprintf("%sconcat=n=%d:v=1:a=0[vcat]", concat.String(), len(clipPaths)))
	filters = append(filters, fmt.Sprintf("[vcat]tpad=stop_mode=clone:stop_duration=2,trim=duration=%s,setpts=PTS-STARTPTS[v]", totalText))
	if sourceInfo.audio {
		filters = append(filters, fmt.Sprintf("[%d:a:0]aresample=44100,aformat=sample_fmts=fltp:channel_layouts=stereo,apad,atrim=0:%s,asetpts=N/SR/TB[a]", audioIdx, totalText))
	} else {
		filters = append(filters, fmt.Sprintf("[%d:a:0]atrim=0:%s,asetpts=N/SR/TB[a]", audioIdx, totalText))
	}
	output := filepath.Join(dir, "result.mp4")
	args = append(args, "-filter_complex", strings.Join(filters, ";"), "-map", "[v]", "-map", "[a]", "-t", totalText,
		"-c:v", "libx264", "-preset", "veryfast", "-threads", "2", "-pix_fmt", "yuv420p", "-b:v", "4M", "-maxrate", "4M", "-bufsize", "8M",
		"-flags:v", "+bitexact", "-fflags", "+bitexact", "-map_metadata", "-1",
		"-c:a", "aac", "-b:a", "128k", "-flags:a", "+bitexact", "-movflags", "+faststart", output)
	if err = c.runFFmpeg(ctx, args...); err != nil {
		return "", errors.New("视频拼接失败")
	}
	return c.saveComposed(ctx, owner, job, output, width, height, total, 2.0)
}

// ComposeEditedTimeline rebuilds the complete original timeline at exact
// whole-second boundaries: ranges outside edited clips come from the original
// source frames, edited clips fill their original slots, and the original
// soundtrack is restored across the full duration.
func (c *TOSComposer) ComposeEditedTimeline(ctx context.Context, owner, job, sourceID string, totalSec int, clips []EditedTimelineClip) (string, error) {
	if c == nil || !identity.MatchString(owner) || !identity.MatchString(job) || !identity.MatchString(sourceID) || totalSec < segmentMinSec || totalSec > maxLongVideoSec || len(clips) == 0 || len(clips) > maxLongSegments {
		return "", ErrInvalid
	}
	lastEnd := 0
	for i, clip := range clips {
		length := clip.EndSec - clip.StartSec
		if !identity.MatchString(clip.ResourceID) || clip.StartSec < 0 || clip.EndSec > totalSec || length < segmentMinSec || length > hitEditSegmentMaxSec {
			return "", ErrInvalid
		}
		if i > 0 && clip.StartSec < lastEnd {
			return "", ErrInvalid
		}
		lastEnd = clip.EndSec
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp(c.root, "timeline-*")
	if err != nil {
		return "", errors.New("合成临时目录不可用")
	}
	defer os.RemoveAll(dir)
	sourcePath := filepath.Join(dir, "source.mp4")
	sourceInfo, err := c.loadOwnerVideo(ctx, owner, sourceID, maxEditVideoBytes, sourcePath)
	if err != nil {
		return "", errors.New("原视频不可用")
	}
	if math.Abs(sourceInfo.duration-float64(totalSec)) > 1.0 {
		return "", errors.New("原视频实际时长与编辑计划不一致")
	}
	ratio := ratioNameForDims(sourceInfo.width, sourceInfo.height, 0.02)
	if ratio == "" {
		return "", errors.New("原视频画幅不支持合成")
	}
	width, height, _ := dimsForRatio(ratio)
	if width == 0 {
		width, height = evenDim(sourceInfo.width), evenDim(sourceInfo.height)
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-n"}
	args = appendVideoInput(args, sourcePath)
	clipPaths := make([]string, len(clips))
	var totalBytes int64
	for i, clip := range clips {
		res, body, size, err := c.store.OpenStream(ctx, owner, clip.ResourceID, maxClipBytes)
		if err != nil || body == nil {
			return "", errors.New("视频素材不可用")
		}
		if res == nil || res.UserID != owner || res.Kind != "video" || res.Status != model.ResourceStatusReady || size <= 0 || size > maxClipBytes || res.Size != size || totalBytes+size > maxComposeBytes {
			body.Close()
			return "", errors.New("视频素材不可用")
		}
		path := filepath.Join(dir, fmt.Sprintf("clip-%02d.mp4", i))
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			body.Close()
			return "", errors.New("无法保存临时视频")
		}
		n, copyErr := io.Copy(file, io.LimitReader(body, size+1))
		closeErr := file.Close()
		body.Close()
		if copyErr != nil || closeErr != nil || n != size {
			return "", errors.New("视频素材校验失败")
		}
		totalBytes += size
		info, err := c.probeLong(ctx, path)
		if err != nil || !info.video || info.duration > 31 {
			return "", errors.New("视频片段无法读取")
		}
		if math.Abs(info.duration-float64(clip.EndSec-clip.StartSec)) > 2.0 {
			return "", errors.New("编辑片段时长与原片不一致")
		}
		clipPaths[i] = path
		args = appendVideoInput(args, path)
	}
	audioInput := 0
	if !sourceInfo.audio {
		audioInput = len(clips) + 1
		args = append(args, "-f", "lavfi", "-t", strconv.Itoa(totalSec), "-i", "anullsrc=r=44100:cl=stereo")
	}
	type timelineItem struct {
		original  bool
		startSec  int
		endSec    int
		clipIndex int
	}
	var items []timelineItem
	originalCount := 0
	cursor := 0
	for i, clip := range clips {
		if cursor < clip.StartSec {
			items = append(items, timelineItem{original: true, startSec: cursor, endSec: clip.StartSec})
			originalCount++
		}
		items = append(items, timelineItem{original: false, startSec: clip.StartSec, endSec: clip.EndSec, clipIndex: i})
		cursor = clip.EndSec
	}
	if cursor < totalSec {
		items = append(items, timelineItem{original: true, startSec: cursor, endSec: totalSec})
		originalCount++
	}
	var filters []string
	if originalCount > 1 {
		var labels strings.Builder
		for i := 0; i < originalCount; i++ {
			fmt.Fprintf(&labels, "[src%d]", i)
		}
		filters = append(filters, fmt.Sprintf("[0:v:0]split=%d%s", originalCount, labels.String()))
	}
	srcBranch := 0
	var concat strings.Builder
	for i, item := range items {
		if item.original {
			input := "[0:v:0]"
			if originalCount > 1 {
				input = fmt.Sprintf("[src%d]", srcBranch)
			}
			srcBranch++
			filters = append(filters, fmt.Sprintf("%strim=start=%d:end=%d,setpts=PTS-STARTPTS,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,fps=30,format=yuv420p[v%d]", input, item.startSec, item.endSec, width, height, width, height, i))
		} else {
			duration := item.endSec - item.startSec
			filters = append(filters, fmt.Sprintf("[%d:v:0]trim=duration=%d,setpts=PTS-STARTPTS,tpad=stop_mode=clone:stop_duration=5,trim=duration=%d,setpts=PTS-STARTPTS,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,fps=30,format=yuv420p[v%d]", item.clipIndex+1, duration, duration, width, height, width, height, i))
		}
		fmt.Fprintf(&concat, "[v%d]", i)
	}
	totalText := strconv.Itoa(totalSec)
	filters = append(filters, fmt.Sprintf("%sconcat=n=%d:v=1:a=0[vcat]", concat.String(), len(items)))
	filters = append(filters, fmt.Sprintf("[vcat]trim=duration=%s,setpts=PTS-STARTPTS[v]", totalText))
	if sourceInfo.audio {
		filters = append(filters, fmt.Sprintf("[0:a:0]aresample=44100,aformat=sample_fmts=fltp:channel_layouts=stereo,apad,atrim=0:%s,asetpts=N/SR/TB[a]", totalText))
	} else {
		filters = append(filters, fmt.Sprintf("[%d:a:0]atrim=0:%s,asetpts=N/SR/TB[a]", audioInput, totalText))
	}
	output := filepath.Join(dir, "result.mp4")
	args = append(args, "-filter_complex", strings.Join(filters, ";"), "-map", "[v]", "-map", "[a]", "-t", totalText,
		"-c:v", "libx264", "-preset", "veryfast", "-threads", "2", "-pix_fmt", "yuv420p", "-b:v", "4M", "-maxrate", "4M", "-bufsize", "8M",
		"-flags:v", "+bitexact", "-fflags", "+bitexact", "-map_metadata", "-1",
		"-c:a", "aac", "-b:a", "128k", "-flags:a", "+bitexact", "-movflags", "+faststart", output)
	if err = c.runFFmpeg(ctx, args...); err != nil {
		return "", errors.New("视频拼接失败")
	}
	return c.saveComposed(ctx, owner, job, output, width, height, float64(totalSec), 0.75)
}

var (
	_ ReferenceComposer = (*TOSComposer)(nil)
	_ EditRangeSplitter = (*TOSComposer)(nil)
	_ TimelineComposer  = (*TOSComposer)(nil)
)
