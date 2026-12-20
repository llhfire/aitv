package oneclick

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	_ "golang.org/x/image/webp"
	"gorm.io/gorm"
	"infinite-canvas/backend/internal/model"
)

func (c *TOSComposer) ReplicaSize(ctx context.Context, owner, sourceID string) (int, int, error) {
	if c == nil || ctx == nil || !identity.MatchString(owner) || !identity.MatchString(sourceID) {
		return 0, 0, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp(c.root, "replica-size-*")
	if err != nil {
		return 0, 0, errors.New("复刻素材临时目录不可用")
	}
	defer os.RemoveAll(dir)
	info, err := c.loadOwnerVideo(ctx, owner, sourceID, maxEditVideoBytes, filepath.Join(dir, "source.mp4"))
	if err != nil {
		return 0, 0, err
	}
	if ratioNameForDims(info.width, info.height, 0.02) == "" {
		return 0, 0, errors.New("原片比例不支持复刻")
	}
	return evenDim(info.width), evenDim(info.height), nil
}

// A previously encoded source part is immutable. Re-encoding the same cut
// can produce different bytes, which legitimately conflicts with StoreStream.
func (c *TOSComposer) previousReplicaPart(ctx context.Context, owner, input, kind, mime string, width, height, frames int) (string, error) {
	lookup, ok := c.store.(interface {
		LookupReadyByUploadKey(context.Context, string, string) (*model.Resource, error)
	})
	if !ok {
		return "", nil
	}
	key := mediaPartKey(input)
	r, err := lookup.LookupReadyByUploadKey(ctx, owner, key)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if r == nil || r.UploadKey == nil || *r.UploadKey != key || r.UserID != owner || !identity.MatchString(r.ID) || r.Status != model.ResourceStatusReady || r.Kind != kind || r.MimeType != mime || r.Width != width || r.Height != height || r.DurationMs != partDuration(frames) || r.Size <= 0 {
		return "", errors.New("既有镜头素材与计划不符")
	}
	return r.ID, nil
}

func mediaPartKey(input string) string {
	digest := sha256.Sum256([]byte(input))
	return hex.EncodeToString(digest[:])
}
func partDuration(frames int) int64 { return int64((frames*1000 + editFPS/2) / editFPS) }

// SplitReplicaWindows prepares one original shot per dynamic request. The
// first input frame is the first retained frame, even for fractional cuts.
// Only the last frame is cloned. No audio from the next shot enters padding.
func (c *TOSComposer) SplitReplicaWindows(ctx context.Context, owner, job, sourceID string, durations []int, windows [][]EditWindow) ([]string, error) {
	if c == nil || ctx == nil || !identity.MatchString(owner) || !identity.MatchString(job) || !identity.MatchString(sourceID) || len(windows) == 0 || len(windows) > maxLongSegments || len(windows) != len(durations) {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp(c.root, "replica-split-*")
	if err != nil {
		return nil, errors.New("复刻分段临时目录不可用")
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, "source.mp4")
	info, err := c.loadOwnerVideo(ctx, owner, sourceID, maxEditVideoBytes, source)
	if err != nil {
		return nil, err
	}
	if ratioNameForDims(info.width, info.height, 0.02) == "" {
		return nil, errors.New("原片比例不支持复刻")
	}
	cursor := 0
	for i, d := range durations {
		if len(windows[i]) != 1 {
			return nil, ErrInvalid
		}
		w := windows[i][0]
		n := w.EndFrame - w.StartFrame
		if w.StartFrame < cursor || n <= 0 || w.EndFrame > editFrameCount(info.videoDuration) || n > hitEditSegmentMaxSec*editFPS {
			return nil, ErrInvalid
		}
		if d != 0 && d != replicaVideoSeconds(n) {
			return nil, ErrInvalid
		}
		cursor = w.EndFrame
	}
	ids := make([]string, len(durations))
	width, height := evenDim(info.width), evenDim(info.height)
	for i, d := range durations {
		if d == 0 {
			continue
		}
		w := windows[i][0]
		pad := d*editFPS - (w.EndFrame - w.StartFrame)
		vf := fmt.Sprintf("setpts=PTS-STARTPTS,fps=%d,trim=start_frame=%d:end_frame=%d,setpts=PTS-STARTPTS,scale=%d:%d,setsar=1,format=yuv420p,tpad=stop_mode=clone:stop=%d", editFPS, w.StartFrame, w.EndFrame, width, height, pad)
		const samplesPerFrame = 44100 / editFPS
		af := fmt.Sprintf("aresample=44100:first_pts=0,apad,atrim=start_sample=%d:end_sample=%d,asetpts=N/SR/TB,apad", w.StartFrame*samplesPerFrame, w.EndFrame*samplesPerFrame)
		key := fmt.Sprintf("replica-clip:%s:%s:%d:%d:%d", job, sourceID, w.StartFrame, w.EndFrame, d)
		ids[i], err = c.previousReplicaPart(ctx, owner, key, "video", "video/mp4", width, height, d*editFPS)
		if err != nil {
			return nil, err
		}
		if ids[i] != "" {
			continue
		}
		path := filepath.Join(dir, fmt.Sprintf("input-%d.mp4", i))
		args := appendVideoInput([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-n"}, source)
		ids[i], err = c.encodeSourceSegment(ctx, owner, key, path, i, args, vf, af, width, height, d, info.audio)
		if err != nil {
			return nil, err
		}
	}
	return ids, nil
}

// ReplicaFrame uses the exact same 30 fps timeline as split and composition.
func (c *TOSComposer) ReplicaFrame(ctx context.Context, owner, job, sourceID string, frame int) (string, error) {
	return c.replicaFrame(ctx, owner, job, sourceID, frame, 0)
}

// ReplicaSceneFrame receives a dynamic shot cut and its retained frame count.
// Provider padding must never be considered as a candidate.
func (c *TOSComposer) ReplicaSceneFrame(ctx context.Context, owner, job, sourceID string, frames int) (string, error) {
	if frames <= 0 || frames > hitEditSegmentMaxSec*editFPS {
		return "", ErrInvalid
	}
	return c.replicaFrame(ctx, owner, job, sourceID, 0, frames)
}

func (c *TOSComposer) replicaFrame(ctx context.Context, owner, job, sourceID string, frame, sceneFrames int) (string, error) {
	if c == nil || ctx == nil || !identity.MatchString(owner) || !identity.MatchString(job) || !identity.MatchString(sourceID) || frame < 0 || frame >= maxLongVideoSec*editFPS {
		return "", ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp(c.root, "replica-frame-*")
	if err != nil {
		return "", errors.New("复刻抽帧目录不可用")
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, "source.mp4")
	info, err := c.loadOwnerVideo(ctx, owner, sourceID, maxEditVideoBytes, source)
	if err != nil {
		return "", err
	}
	if sceneFrames > 0 {
		if sceneFrames > editFrameCount(info.videoDuration) {
			return "", ErrInvalid
		}
		frame, err = c.selectReplicaFrame(ctx, source, dir, sceneFrames)
		if err != nil {
			return "", err
		}
	}
	if frame >= editFrameCount(info.videoDuration) {
		return "", ErrInvalid
	}
	args := appendVideoInput([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-n"}, source)
	vf := fmt.Sprintf("setpts=PTS-STARTPTS,fps=%d,trim=start_frame=%d:end_frame=%d,setpts=PTS-STARTPTS", editFPS, frame, frame+1)
	key := fmt.Sprintf("replica-frame:%s:%s:%d", job, sourceID, frame)
	if existing, err := c.previousReplicaPart(ctx, owner, key, "image", "image/jpeg", info.width, info.height, 0); err != nil || existing != "" {
		return existing, err
	}
	path := filepath.Join(dir, "source.jpg")
	args = append(args, "-map", "0:v:0", "-an", "-sn", "-vf", vf, "-frames:v", "1", "-threads", "2", "-q:v", "2", "-map_metadata", "-1", path)
	if c.runFFmpeg(ctx, args...) != nil {
		return "", errors.New("同场景底图抽帧失败")
	}

	return c.storeMediaPart(ctx, owner, key, path, "source.jpg", "image", "image/jpeg", info.width, info.height, 0)
}

func (c *TOSComposer) storeMediaPart(ctx context.Context, owner, keyInput, path, name, kind, mime string, width, height, frames int) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", errors.New("素材片段不可读取")
	}
	defer file.Close()
	st, err := file.Stat()
	maxSize := int64(maxClipBytes)
	if kind == "image" {
		maxSize = maxImageBytes
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxSize {
		return "", errors.New("素材片段大小无效")
	}
	key := mediaPartKey(keyInput)
	result, _, err := c.store.StoreStream(ctx, owner, kind, name, mime, st.Size(), width, height, partDuration(frames), file, &key)
	if err != nil || result == nil || !identity.MatchString(result.ID) || result.UserID != owner || result.Kind != kind || result.Status != model.ResourceStatusReady {
		return "", errors.New("素材片段保存失败")
	}
	return result.ID, nil
}

// Validate and pin the input decoder to the actual image format. Do not let
// ffmpeg discover a playlist, protocol, or sequence in a user-supplied file.
func (c *TOSComposer) replicaImage(ctx context.Context, owner, id, path string) (image.Config, string, error) {
	var invalid = image.Config{}
	res, body, size, err := c.store.OpenStream(ctx, owner, id, maxEditImageBytes)
	if body != nil {
		defer body.Close()
	}
	if err != nil || body == nil || res == nil || res.UserID != owner || res.Kind != "image" || res.Status != model.ResourceStatusReady || size <= 0 || size > maxEditImageBytes || res.Size != size {
		return invalid, "", errors.New("同场景图不可用")
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return invalid, "", errors.New("同场景图暂存失败")
	}
	defer f.Close()
	if n, err := io.Copy(f, io.LimitReader(body, size+1)); err != nil || n != size {
		return invalid, "", errors.New("同场景图内容不完整")
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return invalid, "", errors.New("同场景图无法读取")
	}
	cfg, format, err := image.DecodeConfig(f)
	demux := map[string]string{"png": "png_pipe", "jpeg": "jpeg_pipe", "webp": "webp_pipe"}[format]
	if err != nil || demux == "" || res.MimeType != "image/"+format || cfg.Width < 2 || cfg.Height < 2 || cfg.Width > 8192 || cfg.Height > 8192 {
		return invalid, "", errors.New("同场景图格式或尺寸无效")
	}
	return cfg, demux, nil
}

func (c *TOSComposer) ReplicaStill(ctx context.Context, owner, job, imageID string, frames, width, height int) (string, error) {
	if c == nil || ctx == nil || !identity.MatchString(owner) || !identity.MatchString(job) || !identity.MatchString(imageID) || frames <= 0 || frames > replicaMaxStillFrames {
		return "", ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp(c.root, "replica-still-*")
	if err != nil {
		return "", errors.New("复刻定帧目录不可用")
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "input")
	cfg, demux, err := c.replicaImage(ctx, owner, imageID, path)
	if err != nil {
		return "", err
	}
	ratio := ratioNameForDims(cfg.Width, cfg.Height, 0.02)
	if width == 0 && height == 0 {
		width, height, _ = dimsForRatio(ratio)
	}
	if width != evenDim(width) || height != evenDim(height) || width > 6000 || height > 6000 || ratio == "" || ratioNameForDims(width, height, 0.02) != ratio {
		return "", errors.New("同场景图和原片比例不一致")
	}
	key := fmt.Sprintf("replica-still:%s:%s:%d:%d:%d", job, imageID, frames, width, height)
	if existing, err := c.previousReplicaPart(ctx, owner, key, "video", "video/mp4", width, height, frames); err != nil || existing != "" {
		return existing, err
	}
	output := filepath.Join(dir, "still.mp4")
	vf := fmt.Sprintf("trim=end_frame=1,scale=%d:%d:flags=lanczos:out_color_matrix=bt709:out_range=tv,setsar=1,format=yuv420p,tpad=stop_mode=clone:stop=%d", width, height, frames-1)
	err = c.runFFmpeg(ctx, "-nostdin", "-loglevel", "error", "-n", "-protocol_whitelist", "file", "-f", demux, "-r", strconv.Itoa(editFPS), "-i", path, "-an", "-vf", vf, "-frames:v", strconv.Itoa(frames), "-threads", "2", "-c:v", "libx264", "-qp", "0", "-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-fflags", "+bitexact", "-map_metadata", "-1", "-movflags", "+faststart", output)
	if err != nil {
		return "", errors.New("定帧生成失败")
	}
	info, err := c.probeLong(ctx, output)
	if err != nil || info.videoFrames != frames || editFrameCount(info.videoDuration) != frames || info.width != width || info.height != height {
		return "", errors.New("定帧与制作计划不符")
	}

	return c.storeMediaPart(ctx, owner, key, output, "still.mp4", "video", "video/mp4", width, height, frames)
}
