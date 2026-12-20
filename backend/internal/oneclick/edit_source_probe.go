package oneclick

import (
	"context"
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

// Download and inspect the actual owner-scoped object, never dimensions or
// duration sent by a browser. Limits protect memory, disk, process count, and
// network time. Missing ffprobe or ambiguous facts cause a closed failure.
var editProbeSlots = make(chan struct{}, 2)

const (
	maxEditVideoBytes = 200 << 20
	maxEditImageBytes = 20 << 20
	// The one-click edit provider accepts a source clip plus up to four images.
	maxEditImageRefs    = 4
	maxEditAudioBytes   = 10 << 20
	maxEditDurationSec  = 180.0
	minEditDurationSec  = 4.0
	maxEditAudioTotal   = 15.0
	editDurationEpsilon = 0.000001
)

type editSourceReader interface {
	OpenStream(context.Context, string, string, int64) (*model.Resource, io.ReadCloser, int64, error)
}

// Reference generation permits fractional source durations; it still requires
// a real, owner-scoped and probeable video under the source size limit.
func (a TOSVideoAssets) ValidateReferenceSource(ctx context.Context, owner, id string) error {
	reader, ok := a.Store.(editSourceReader)
	if !ok || !identity.MatchString(owner) || !identity.MatchString(id) {
		return errors.New("视频预检不可用")
	}
	_, err := a.probeVideoSource(ctx, reader, owner, id, false, false)
	return err
}

// ValidateEditWithDuration probes the single source video and optional
// image/audio references for the documented edit contract. The returned
// duration is the server-probed source length used to plan long-video splits.
func (a TOSVideoAssets) ValidateEditWithDuration(ctx context.Context, owner, sourceID string, imageIDs, audioIDs []string) (float64, error) {
	return a.validateEditInput(ctx, owner, sourceID, imageIDs, audioIDs, false)
}

// ValidateEditInput keeps the original error-only signature for callers that
// only need validation.
func (a TOSVideoAssets) ValidateEditInput(ctx context.Context, owner, sourceID string, imageIDs, audioIDs []string) error {
	duration, err := a.validateEditInput(ctx, owner, sourceID, imageIDs, audioIDs, false)
	if err != nil {
		return err
	}
	return validateDirectEditDuration(duration, len(imageIDs)+len(audioIDs) > 0)
}

// Whole seconds are a provider requirement, not a restriction on source files
// whose individual requests will be prepared by the hit-based range splitter.
func validateDirectEditDuration(duration float64, hasRefs bool) error {
	if (hasRefs || duration > 15) && math.Abs(duration-math.Round(duration)) > editDurationEpsilon {
		return &sub2APIVideoValidationError{message: "直接提交超过 15 秒或带参考素材的视频时，时长必须为整秒"}
	}
	return nil
}

// ValidateEditSegmentInput validates an internally split source segment before
// it is sent to the synchronous edit provider.
func (a TOSVideoAssets) ValidateEditSegmentInput(ctx context.Context, owner, sourceID string, imageIDs, audioIDs []string) error {
	_, err := a.validateEditInput(ctx, owner, sourceID, imageIDs, audioIDs, true)
	return err
}

func (a TOSVideoAssets) validateEditInput(ctx context.Context, owner, sourceID string, imageIDs, audioIDs []string, segment bool) (float64, error) {
	fail := func(msg string) error {
		return &sub2APIVideoValidationError{message: msg}
	}
	if len(imageIDs) > maxEditImageRefs || len(audioIDs) > 4 {
		return 0, fail("参考图片与参考音频分别最多 4 个")
	}
	if !identity.MatchString(owner) || !identity.MatchString(sourceID) {
		return 0, fail("原视频素材无效")
	}
	for i, id := range imageIDs {
		if !identity.MatchString(id) {
			return 0, fail(fmt.Sprintf("第 %d 张参考图无效", i+1))
		}
	}
	for i, id := range audioIDs {
		if !identity.MatchString(id) {
			return 0, fail(fmt.Sprintf("第 %d 段参考音频无效", i+1))
		}
	}
	reader, ok := a.Store.(editSourceReader)
	if !ok {
		return 0, fail("视频预检不可用")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	select {
	case editProbeSlots <- struct{}{}:
		defer func() { <-editProbeSlots }()
	case <-ctx.Done():
		return 0, fail("视频预检超时")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		return 0, fail("视频探测组件不可用")
	}
	if a.Store == nil {
		return 0, fail("素材存储不可用")
	}
	for i, id := range imageIDs {
		res, err := a.Store.LookupResource(ctx, owner, id)
		if err != nil || res == nil || res.UserID != owner || res.Status != model.ResourceStatusReady || res.Kind != "image" || res.Size <= 0 || res.Size > maxEditImageBytes || (res.MimeType != "image/png" && res.MimeType != "image/jpeg" && res.MimeType != "image/webp") {
			return 0, fail(fmt.Sprintf("第 %d 张参考图不可用，仅支持 20 MiB 以内的 PNG、JPEG 或 WebP 图片", i+1))
		}
	}
	info, err := a.probeVideoSource(ctx, reader, owner, sourceID, !segment, true)
	if err != nil {
		return 0, fail(err.Error())
	}
	if segment {
		if info.duration < 3.5 || info.duration > 30.5 {
			return 0, fail("原视频分段时长无效")
		}
		if !supportedEditRatioTolerant(info.width, info.height) {
			return 0, fail("原视频分段画幅不支持")
		}
	} else {
		if info.duration < minEditDurationSec || info.duration > maxEditDurationSec {
			return 0, fail("原视频时长需在 4 至 180 秒之间")
		}
		if !supportedEditRatio(info.width, info.height) {
			return 0, fail("原视频画幅不支持，仅支持 16:9、9:16、1:1、4:3、3:4、21:9")
		}
	}
	totalAudio := 0.0
	for i, id := range audioIDs {
		duration, err := a.probeAudioDuration(ctx, reader, owner, id)
		if err != nil {
			return 0, fail(fmt.Sprintf("第 %d 段参考音频不可用或无法解析时长（仅支持 10 MiB 以内的常见音频格式）", i+1))
		}
		totalAudio += duration
	}
	if totalAudio > maxEditAudioTotal+editDurationEpsilon {
		return 0, fail(fmt.Sprintf("参考音频总时长不能超过 15 秒（当前 %.1f 秒）", totalAudio))
	}
	return info.duration, nil
}

type videoSourceInfo struct {
	duration      float64
	width, height int
}

func supportedEditRatio(width, height int) bool {
	for _, ratio := range [][2]int{{16, 9}, {9, 16}, {1, 1}, {4, 3}, {3, 4}, {21, 9}} {
		if int64(width)*int64(ratio[1]) == int64(height)*int64(ratio[0]) {
			return true
		}
	}
	return false
}

// supportedEditRatioTolerant accepts the tiny aspect drift introduced by
// rounding odd source dimensions to even encoder dimensions.
func supportedEditRatioTolerant(width, height int) bool {
	if supportedEditRatio(width, height) {
		return true
	}
	if width <= 0 || height <= 0 {
		return false
	}
	target := float64(width) / float64(height)
	for _, ratio := range [][2]int{{16, 9}, {9, 16}, {1, 1}, {4, 3}, {3, 4}, {21, 9}} {
		want := float64(ratio[0]) / float64(ratio[1])
		if math.Abs(target-want)/want <= 0.02 {
			return true
		}
	}
	return false
}

// probeVideoSource validates the actual bytes. Callers that already hold an
// editProbeSlots permit pass preLocked=true.
func (a TOSVideoAssets) probeVideoSource(ctx context.Context, reader editSourceReader, owner, id string, strictDuration, preLocked bool) (videoSourceInfo, error) {
	if !identity.MatchString(owner) || !identity.MatchString(id) {
		return videoSourceInfo{}, errors.New("视频预检不可用")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if !preLocked {
		select {
		case editProbeSlots <- struct{}{}:
			defer func() { <-editProbeSlots }()
		case <-ctx.Done():
			return videoSourceInfo{}, errors.New("视频预检超时")
		}
	}
	tool, err := exec.LookPath("ffprobe")
	if err != nil {
		return videoSourceInfo{}, errors.New("视频探测组件不可用")
	}
	res, body, size, err := reader.OpenStream(ctx, owner, id, maxEditVideoBytes)
	if err != nil || body == nil {
		if body != nil {
			body.Close()
		}
		return videoSourceInfo{}, errors.New("视频素材不可读取")
	}
	defer body.Close()
	if res == nil || res.UserID != owner || res.Kind != "video" || res.Status != model.ResourceStatusReady || (res.MimeType != "video/mp4" && res.MimeType != "video/quicktime") || size <= 0 || size > maxEditVideoBytes || res.Size != size {
		return videoSourceInfo{}, errors.New("视频素材不可读取")
	}
	path, cleanup, err := writeProbeTemp(ctx, body, size)
	if err != nil {
		return videoSourceInfo{}, err
	}
	defer cleanup()
	probeCtx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	cmd := exec.CommandContext(probeCtx, tool, "-v", "error", "-protocol_whitelist", "file,pipe", "-enable_drefs", "0", "-use_absolute_path", "0", "-f", "mov", "-show_entries", "format=duration:stream=codec_type,width,height,duration:stream_side_data_list", "-of", "json", path)
	var output cappedProbeOutput
	cmd.Stdout = &output
	cmd.Stderr = io.Discard
	if cmd.Run() != nil || output.overflow {
		return videoSourceInfo{}, errors.New("视频无法探测")
	}
	var parsed struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			CodecType string `json:"codec_type"`
			Width     int    `json:"width"`
			Height    int    `json:"height"`
			Duration  string `json:"duration"`
			SideData  []struct {
				Rotation int `json:"rotation"`
			} `json:"side_data_list"`
		} `json:"streams"`
	}
	if json.Unmarshal(output.data.Bytes(), &parsed) != nil {
		return videoSourceInfo{}, errors.New("视频无法探测")
	}
	duration, err := strconv.ParseFloat(parsed.Format.Duration, 64)
	if err != nil || math.IsNaN(duration) || math.IsInf(duration, 0) || duration <= 0 {
		return videoSourceInfo{}, errors.New("视频实际时长不明确")
	}
	var width, height, videos int
	for _, stream := range parsed.Streams {
		if stream.CodecType != "video" {
			continue
		}
		videos++
		width, height = stream.Width, stream.Height
		videoDuration, err := strconv.ParseFloat(stream.Duration, 64)
		// MP4 movie timescales can round the container duration to milliseconds
		// even when the video stream records individual frames precisely.
		if strictDuration && (err != nil || math.IsNaN(videoDuration) || math.IsInf(videoDuration, 0) || math.Abs(videoDuration-duration) > 0.001+editDurationEpsilon) {
			return videoSourceInfo{}, errors.New("视频实际时长不明确")
		}
		for _, side := range stream.SideData {
			rotation := ((side.Rotation % 360) + 360) % 360
			if rotation == 90 || rotation == 270 {
				width, height = height, width
			} else if rotation != 0 {
				return videoSourceInfo{}, errors.New("视频旋转角度不支持")
			}
		}
	}
	if videos != 1 || width <= 0 || height <= 0 || width > 6000 || height > 6000 {
		return videoSourceInfo{}, errors.New("视频画面不可用")
	}
	return videoSourceInfo{duration: duration, width: width, height: height}, nil
}

func (a TOSVideoAssets) probeAudioDuration(ctx context.Context, reader editSourceReader, owner, id string) (float64, error) {
	res, body, size, err := reader.OpenStream(ctx, owner, id, maxEditAudioBytes)
	if err != nil || body == nil {
		if body != nil {
			body.Close()
		}
		return 0, errors.New("音频不可读取")
	}
	defer body.Close()
	if res == nil || res.UserID != owner || res.Status != model.ResourceStatusReady || res.Kind != "audio" || !strings.HasPrefix(res.MimeType, "audio/") || size <= 0 || size > maxEditAudioBytes || res.Size != size {
		return 0, errors.New("音频不可读取")
	}
	path, cleanup, err := writeProbeTemp(ctx, body, size)
	if err != nil {
		return 0, err
	}
	defer cleanup()
	tool, err := exec.LookPath("ffprobe")
	if err != nil {
		return 0, err
	}
	probeCtx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	cmd := exec.CommandContext(probeCtx, tool, "-v", "error", "-protocol_whitelist", "file,pipe", "-enable_drefs", "0", "-use_absolute_path", "0", "-show_entries", "format=duration", "-of", "json", path)
	var output cappedProbeOutput
	cmd.Stdout = &output
	cmd.Stderr = io.Discard
	if cmd.Run() != nil || output.overflow {
		return 0, errors.New("音频无法探测")
	}
	var parsed struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if json.Unmarshal(output.data.Bytes(), &parsed) != nil {
		return 0, errors.New("音频无法探测")
	}
	duration, err := strconv.ParseFloat(parsed.Format.Duration, 64)
	if err != nil || math.IsNaN(duration) || math.IsInf(duration, 0) || duration <= 0 {
		return 0, errors.New("音频时长不明确")
	}
	return duration, nil
}

func writeProbeTemp(ctx context.Context, body io.Reader, size int64) (string, func(), error) {
	dir, err := os.MkdirTemp("", "creative-edit-probe-*")
	if err != nil {
		return "", nil, errors.New("视频预检不可用")
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	path := filepath.Join(dir, "input.bin")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		cleanup()
		return "", nil, errors.New("视频预检不可用")
	}
	n, copyErr := io.Copy(file, io.LimitReader(body, size+1))
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil || n != size || ctx.Err() != nil {
		cleanup()
		return "", nil, errors.New("素材校验失败")
	}
	return path, cleanup, nil
}

// Image editing accepts less than the ordinary video-reference endpoint.
func (a TOSVideoAssets) ValidateReplicaProduct(ctx context.Context, owner, id string) error {
	if a.Store == nil || !identity.MatchString(owner) || !identity.MatchString(id) {
		return ErrInvalid
	}
	res, err := a.Store.LookupResource(ctx, owner, id)
	if err != nil || res == nil || res.UserID != owner || res.Kind != "image" || res.Status != model.ResourceStatusReady || res.Size <= 0 || res.Size > maxImageBytes {
		return &sub2APIVideoValidationError{message: fmt.Sprintf("复刻商品图不可用，参考图编辑最多支持 %d MiB", maxImageBytes>>20)}
	}
	return nil
}
