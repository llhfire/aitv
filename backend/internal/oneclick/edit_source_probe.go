package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"infinite-canvas/backend/internal/model"
)

// Download and inspect the actual owner-scoped object, never dimensions or
// duration sent by a browser. Limits protect memory, disk, process count, and
// network time. Missing ffprobe or ambiguous facts cause a closed failure.
var editProbeSlots = make(chan struct{}, 2)

type editSourceReader interface {
	OpenStream(context.Context, string, string, int64) (*model.Resource, io.ReadCloser, int64, error)
}

func (a TOSVideoAssets) ValidateEditSource(ctx context.Context, owner, id string) error {
	return a.validateVideoSource(ctx, owner, id, true)
}

// Reference generation permits fractional source durations; it still requires
// a real, owner-scoped and probeable video under the source size limit.
func (a TOSVideoAssets) ValidateReferenceSource(ctx context.Context, owner, id string) error {
	return a.validateVideoSource(ctx, owner, id, false)
}

func (a TOSVideoAssets) validateVideoSource(ctx context.Context, owner, id string, edit bool) error {
	reader, ok := a.Store.(editSourceReader)
	if !ok || !identity.MatchString(owner) || !identity.MatchString(id) {
		return errors.New("视频预检不可用")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	select {
	case editProbeSlots <- struct{}{}:
		defer func() { <-editProbeSlots }()
	case <-ctx.Done():
		return errors.New("视频预检超时")
	}
	tool, err := exec.LookPath("ffprobe")
	if err != nil {
		return errors.New("视频探测组件不可用")
	}
	res, body, size, err := reader.OpenStream(ctx, owner, id, 200<<20)
	if err != nil || body == nil {
		if body != nil {
			body.Close()
		}
		return errors.New("视频素材不可读取")
	}
	defer body.Close()
	if res == nil || res.UserID != owner || res.Kind != "video" || res.Status != model.ResourceStatusReady || (res.MimeType != "video/mp4" && res.MimeType != "video/quicktime") || size <= 0 || size > 200<<20 || res.Size != size {
		return errors.New("视频素材不可读取")
	}
	dir, err := os.MkdirTemp("", "creative-edit-probe-*")
	if err != nil {
		return errors.New("视频预检不可用")
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "input.mp4")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("视频预检不可用")
	}
	n, copyErr := io.Copy(file, io.LimitReader(body, size+1))
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil || n != size || ctx.Err() != nil {
		return errors.New("视频素材校验失败")
	}
	probeCtx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	cmd := exec.CommandContext(probeCtx, tool, "-v", "error", "-protocol_whitelist", "file,pipe", "-enable_drefs", "0", "-use_absolute_path", "0", "-f", "mov", "-show_entries", "format=duration:stream=codec_type,width,height,duration:stream_side_data=rotation", "-of", "json", path)
	var output cappedProbeOutput
	cmd.Stdout = &output
	cmd.Stderr = io.Discard
	if cmd.Run() != nil || output.overflow {
		return errors.New("视频无法探测")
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
		return errors.New("视频无法探测")
	}
	duration, err := strconv.ParseFloat(parsed.Format.Duration, 64)
	if err != nil || math.IsNaN(duration) || math.IsInf(duration, 0) || duration <= 0 {
		return errors.New("视频实际时长不明确")
	}
	if edit && (duration < 4 || duration > 30 || math.Abs(duration-math.Round(duration)) > 0.000001) {
		return errors.New("参考图编辑要求视频时长为 4 至 30 整秒")
	}
	var width, height, videos int
	for _, stream := range parsed.Streams {
		if stream.CodecType != "video" {
			continue
		}
		videos++
		width, height = stream.Width, stream.Height
		videoDuration, err := strconv.ParseFloat(stream.Duration, 64)
		if edit && (err != nil || math.IsNaN(videoDuration) || math.IsInf(videoDuration, 0) || math.Abs(videoDuration-duration) > 0.000001) {
			return errors.New("视频实际时长不明确")
		}
		for _, side := range stream.SideData {
			rotation := ((side.Rotation % 360) + 360) % 360
			if rotation == 90 || rotation == 270 {
				width, height = height, width
			} else if rotation != 0 {
				return errors.New("视频旋转角度不支持")
			}
		}
	}
	if videos != 1 || width <= 0 || height <= 0 || width > 6000 || height > 6000 {
		return errors.New("视频画面不可用")
	}
	if !edit {
		return nil
	}
	valid := false
	for _, ratio := range [][2]int{{16, 9}, {9, 16}, {1, 1}, {4, 3}, {3, 4}, {21, 9}} {
		if int64(width)*int64(ratio[1]) == int64(height)*int64(ratio[0]) {
			valid = true
			break
		}
	}
	if !valid {
		return errors.New("视频画幅不支持")
	}
	return nil
}
