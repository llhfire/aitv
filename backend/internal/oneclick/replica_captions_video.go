package oneclick

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"infinite-canvas/backend/internal/mediatools"
)

type captionSource struct {
	path                  string
	width, height, frames int
}

func (c *TOSComposer) readCaptionSource(ctx context.Context, owner, id, dir string, frames int) (captionSource, error) {
	var src captionSource
	if c == nil || !identity.MatchString(owner) || !identity.MatchString(id) || frames < 1 || frames > hitEditSegmentMaxSec*editFPS {
		return src, ErrInvalid
	}
	src.path = filepath.Join(dir, "source.mp4")
	info, err := c.loadOwnerVideo(ctx, owner, id, maxClipBytes, src.path)
	if err != nil {
		return src, err
	}
	src.width, src.height, src.frames = info.width, info.height, info.videoFrames
	if src.width%2 != 0 || src.height%2 != 0 || src.width*src.height > 4096*2160 || src.frames < frames || src.frames > editFPS*hitEditSegmentMaxSec || editFrameCount(info.videoDuration) != src.frames {
		return src, errors.New("原镜头字幕时轴或画幅不符")
	}
	return src, nil
}

// Decode as bounded raw video over a pipe. Never retain decoded full frames
// for the entire shot or materialize a full-resolution raw movie on disk.
func (c *TOSComposer) captionFrames(ctx context.Context, src captionSource, path string, n int, visit func(int, []byte) error) error {
	args := appendVideoInput([]string{"-nostdin", "-v", "error", "-xerror", "-threads", "2"}, path)
	vf := fmt.Sprintf("setpts=PTS-STARTPTS,fps=%d,scale=%d:%d,format=yuv420p", editFPS, src.width, src.height)
	args = append(args, "-vf", vf, "-map", "0:v:0", "-an", "-sn", "-dn", "-frames:v", strconv.Itoa(n), "-threads", "1", "-f", "rawvideo", "pipe:1")
	proc := exec.CommandContext(ctx, c.ffmpeg, args...)
	mediatools.HideConsole(proc)
	out, err := proc.StdoutPipe()
	if err != nil || proc.Start() != nil {
		return errors.New("字幕帧解码无法启动")
	}
	buf := make([]byte, src.width*src.height*3/2)
	for i := 0; i < n; i++ {
		if _, err = io.ReadFull(out, buf); err != nil {
			err = errors.New("字幕帧不足")
			break
		}
		if err = visit(i, buf); err != nil {
			break
		}
	}
	out.Close()
	waitErr := proc.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	if waitErr != nil {
		return errors.New("字幕帧解码失败")
	}
	return nil
}

func (c *TOSComposer) captionCues(ctx context.Context, src captionSource, frames int) ([]captionCue, error) {
	return c.scanCaptionSource(ctx, src, frames, nil)
}

func (c *TOSComposer) scanCaptionSource(ctx context.Context, src captionSource, frames int, bars *replicaLetterbox) ([]captionCue, error) {
	var cues, soft []captionCue
	checkSoft := src.width >= 480 && src.height > src.width && frames >= minShadowFrames*minShadowLines
	err := c.captionFrames(ctx, src, src.path, frames, func(i int, frame []byte) error {
		if bars != nil {
			bars.observe(i, frame, src.width, src.height)
		}
		g := detectCaption(frame, src.width, src.height)
		cues = appendCaption(cues, i, g)
		if checkSoft && len(cues) == 0 {
			if line := shadowLine(frame, src.width, src.height); line != nil {
				soft = appendCaption(soft, i, line)
				checkSoft = len(soft) <= maxShadowLines
			} else {
				checkSoft = false
			}
		}
		if len(cues) > 128 {
			return errors.New("字幕形态变化过多，请复核镜头")
		}
		return nil
	})
	if err == nil && checkSoft && len(cues) == 0 && len(soft) > 0 {
		soft[len(soft)-1].finish()
		if confirmedShadowLines(soft) {
			return soft, err
		}
	}
	if len(cues) > 0 {
		cues[len(cues)-1].finish()
	}
	return cues, err
}

// ReplicaCaptionWindows returns half-open ranges relative to this shot.
// Short text changes on either side of a cut are kept. Padding is omitted.
func (c *TOSComposer) ReplicaCaptionWindows(ctx context.Context, owner, clip string, frames int) ([]EditWindow, error) {
	if c == nil || ctx == nil {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp(c.root, "cue-*")
	if err != nil {
		return nil, errors.New("字幕分析临时目录不可用")
	}
	defer os.RemoveAll(dir)
	src, err := c.readCaptionSource(ctx, owner, clip, dir, frames)
	if err != nil {
		return nil, err
	}
	cues, err := c.captionCues(ctx, src, frames)
	if err != nil {
		return nil, err
	}
	var windows []EditWindow
	for _, cue := range cues {
		windows = append(windows, cue.EditWindow)
	}
	return windows, nil
}

// CleanReplicaCaptions keeps the source ID when there is no caption.
// The second result requests a border-only pass before candidate review.
// With captions, that same restoration pass handles both changes.
func (c *TOSComposer) CleanReplicaCaptions(ctx context.Context, owner, job, clip string, frames int) (string, bool, error) {
	var bars replicaLetterbox
	id, err := c.processReplicaCaptions(ctx, owner, job, clip, "", frames, &bars)
	return id, id == clip && bars.rows > 0, err
}

func (c *TOSComposer) RestoreReplicaCaptions(ctx context.Context, owner, job, source, candidate string, frames int) (string, error) {
	if !identity.MatchString(candidate) || candidate == source {
		return "", ErrInvalid
	}
	return c.processReplicaCaptions(ctx, owner, job, source, candidate, frames, &replicaLetterbox{})
}

func (c *TOSComposer) processReplicaCaptions(ctx context.Context, owner, job, source, candidate string, frames int, bars *replicaLetterbox) (string, error) {
	if c == nil || ctx == nil || !identity.MatchString(job) {
		return "", ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp(c.root, "caption-*")
	if err != nil {
		return "", errors.New("字幕处理临时目录不可用")
	}
	defer os.RemoveAll(dir)
	src, err := c.readCaptionSource(ctx, owner, source, dir, frames)
	if err != nil {
		return "", err
	}
	version := "replica-caption-v1"
	if candidate != "" {
		version = "replica-caption-v3"
	}
	key := fmt.Sprintf("%s:%s:%s:%s:%d", version, job, source, candidate, frames)
	if id, err := c.previousReplicaPart(ctx, owner, key, "video", "video/mp4", src.width, src.height, src.frames); err != nil || id != "" {
		return id, err
	}
	path := src.path
	if candidate != "" {
		path = filepath.Join(dir, "candidate.mp4")
		info, err := c.loadOwnerVideo(ctx, owner, candidate, maxClipBytes, path)
		if err != nil {
			return "", err
		}
		if editFrameCount(info.videoDuration) < frames || info.duration > float64(src.frames)/editFPS+0.2 || ratioNameForDims(info.width, info.height, 0.02) != ratioNameForDims(src.width, src.height, 0.02) {
			return "", errors.New("候选画幅或有效时长与原镜头不符")
		}
	}
	cues, err := c.scanCaptionSource(ctx, src, frames, bars)
	if err != nil {
		return "", err
	}
	if len(cues) == 0 && (candidate == "" || bars.rows == 0) {
		if candidate != "" {
			return candidate, nil
		}
		return source, nil
	}
	output := filepath.Join(dir, "captions.mp4")
	idx := 0
	err = c.transformReplicaInput(ctx, src, path, output, frames, func(i int, frame []byte) {
		for idx < len(cues) && i >= cues[idx].EndFrame {
			idx++
		}
		var glyph *captionGlyph
		if idx < len(cues) && i >= cues[idx].StartFrame {
			glyph = cues[idx].glyph
		}
		if candidate != "" {
			// A shadow-only title is confirmed across the source timeline.
			// Never expand that decision to different marks on the new product.
			if len(cues) > 0 && (glyph == nil || glyph.shadow == 0) {
				if old := detectCaption(frame, src.width, src.height); old != nil {
					old.erase(frame, src.width, src.height)
				}
			}
			if glyph != nil {
				glyph.paint(frame, src.width, src.height)
			}
			bars.restore(frame, src.width, src.height)
		} else if glyph != nil {
			glyph.erase(frame, src.width, src.height)
		}
	})
	if err != nil {
		return "", err
	}
	return c.storeMediaPart(ctx, owner, key, output, "captions.mp4", "video", "video/mp4", src.width, src.height, src.frames)
}

// Encode only the retained interval. Clone its transformed last frame for
// provider padding and copy audio from the same immutable source shot.
func (c *TOSComposer) transformReplicaInput(ctx context.Context, src captionSource, path, output string, frames int, transform func(int, []byte)) error {
	args := []string{"-nostdin", "-v", "error", "-n", "-f", "rawvideo", "-pix_fmt", "yuv420p", "-s", fmt.Sprintf("%dx%d", src.width, src.height), "-r", strconv.Itoa(editFPS), "-i", "pipe:0"}
	args = appendVideoInput(args, src.path)
	args = append(args, "-map", "0:v:0", "-map", "1:a:0?", "-vf", fmt.Sprintf("tpad=stop_mode=clone:stop=%d", src.frames-frames), "-c:v", "libx264", "-crf", "15", "-maxrate", "12M", "-bufsize", "24M", "-preset", "veryfast", "-threads", "2", "-pix_fmt", "yuv420p", "-c:a", "copy", "-map_metadata", "-1", "-fflags", "+bitexact", "-movflags", "+faststart", output)
	proc := exec.CommandContext(ctx, c.ffmpeg, args...)
	mediatools.HideConsole(proc)
	in, err := proc.StdinPipe()
	if err != nil || proc.Start() != nil {
		return errors.New("镜头编码器不可用")
	}
	err = c.captionFrames(ctx, src, path, frames, func(i int, frame []byte) error {
		transform(i, frame)
		if _, err := in.Write(frame); err != nil {
			return errors.New("镜头帧写入失败")
		}
		return nil
	})
	in.Close()
	waitErr := proc.Wait()
	if err != nil {
		return err
	}
	if waitErr != nil {
		return errors.New("镜头编码失败")
	}
	info, err := c.probeLong(ctx, output)
	if err != nil || info.width != src.width || info.height != src.height || info.videoFrames != src.frames || editFrameCount(info.videoDuration) != src.frames {
		return errors.New("镜头输出与原片帧范围不符")
	}
	return nil
}
