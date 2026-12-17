package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"infinite-canvas/backend/internal/mediatools"
)

const (
	runtimeProbeTimeout = 10 * time.Second
	maxFilterOutput     = 4 << 20
)

type runtimeStatus struct {
	FFmpegPath         string
	FFprobePath        string
	SubtitlesAvailable bool
	RequireSubtitles   bool
}

func (s runtimeStatus) summary() string {
	if s.RequireSubtitles {
		return fmt.Sprintf("媒体运行环境检查通过：ffmpeg=%s，ffprobe=%s，subtitles 滤镜可用", s.FFmpegPath, s.FFprobePath)
	}
	return fmt.Sprintf("媒体运行环境检查通过：ffmpeg=%s，ffprobe=%s", s.FFmpegPath, s.FFprobePath)
}

// checkRuntime verifies ffmpeg and ffprobe are executable and, when requested,
// that ffmpeg advertises the libass-backed subtitles filter.
func checkRuntime(ctx context.Context, requireSubtitles bool) (runtimeStatus, error) {
	ffmpegBin, err := mediatools.ResolveFFmpeg()
	if err != nil || strings.TrimSpace(ffmpegBin) == "" {
		return runtimeStatus{}, errors.New("未找到 ffmpeg 可执行文件")
	}
	ffprobeBin, err := mediatools.ResolveFFprobe()
	if err != nil || strings.TrimSpace(ffprobeBin) == "" {
		return runtimeStatus{}, errors.New("未找到 ffprobe 可执行文件")
	}
	if _, err := runToolOutput(ctx, ffmpegBin, "-version"); err != nil {
		return runtimeStatus{}, fmt.Errorf("ffmpeg 不可执行：%s", sanitizeMessage(err.Error()))
	}
	if _, err := runToolOutput(ctx, ffprobeBin, "-version"); err != nil {
		return runtimeStatus{}, fmt.Errorf("ffprobe 不可执行：%s", sanitizeMessage(err.Error()))
	}
	status := runtimeStatus{FFmpegPath: ffmpegBin, FFprobePath: ffprobeBin, RequireSubtitles: requireSubtitles}
	if !requireSubtitles {
		return status, nil
	}
	filters, err := runToolOutput(ctx, ffmpegBin, "-hide_banner", "-filters")
	if err != nil {
		return runtimeStatus{}, fmt.Errorf("无法读取 ffmpeg 滤镜列表：%s", sanitizeMessage(err.Error()))
	}
	if !parseSubtitlesFilter(filters) {
		return runtimeStatus{}, errors.New("ffmpeg 缺少 subtitles 滤镜（需要 libass 支持）")
	}
	status.SubtitlesAvailable = true
	return status, nil
}

// parseSubtitlesFilter recognizes a filter-table row whose filter name is
// exactly "subtitles" followed by its input/output signature (for example
// "V->V"), avoiding false matches on descriptions that mention subtitles.
func parseSubtitlesFilter(output string) bool {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		for i, field := range fields {
			if field != "subtitles" {
				continue
			}
			if i+1 < len(fields) && strings.Contains(fields[i+1], "->") {
				return true
			}
		}
	}
	return false
}

type cappedBuffer struct {
	buf      bytes.Buffer
	overflow bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	room := maxFilterOutput - c.buf.Len()
	if room < len(p) {
		c.overflow = true
	}
	if room > 0 {
		if room > len(p) {
			room = len(p)
		}
		_, _ = c.buf.Write(p[:room])
	}
	return len(p), nil
}

func runToolOutput(ctx context.Context, bin string, args ...string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, runtimeProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, bin, args...)
	mediatools.HideConsole(cmd)
	var out cappedBuffer
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		if probeCtx.Err() != nil {
			return "", probeCtx.Err()
		}
		return "", err
	}
	if out.overflow {
		return "", errors.New("工具输出超出限制")
	}
	return out.buf.String(), nil
}
