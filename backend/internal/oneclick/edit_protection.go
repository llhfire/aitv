package oneclick

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"infinite-canvas/backend/internal/model"
)

// ProtectEdit keeps the source clip's timeline and replaces only pixels where
// the full-length mask is white. The final timeline supplies the original audio.
func (c *TOSComposer) ProtectEdit(ctx context.Context, owner, jobID, sourceClipID, candidateID, fullMaskID string, startSec, endSec int, fullCandidate bool) (string, error) {
	if c == nil || c.store == nil || ctx == nil || startSec < 0 || endSec <= startSec ||
		endSec > maxLongVideoSec || endSec-startSec > hitEditSegmentMaxSec {
		return "", ErrInvalid
	}
	for _, id := range []string{owner, jobID, sourceClipID, candidateID, fullMaskID} {
		if !identity.MatchString(id) {
			return "", ErrInvalid
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(c.root, "protect-*")
	if err != nil {
		return "", errors.New("保护合成临时目录不可用")
	}
	defer os.RemoveAll(dir)

	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-n", "-filter_complex_threads", "2"}
	var source longMediaInfo
	for i, id := range []string{sourceClipID, candidateID, fullMaskID} {
		path := filepath.Join(dir, fmt.Sprintf("input-%d.mp4", i))
		limit := int64(maxEditVideoBytes)
		if i == 0 || (i == 1 && !fullCandidate) {
			limit = maxClipBytes
		}
		info, err := c.loadOwnerVideo(ctx, owner, id, limit, path)
		if err != nil {
			return "", err
		}
		if i == 0 {
			source = info
		}
		args = appendVideoInput(args, path)
	}
	duration := float64(endSec - startSec)
	if math.Abs(source.duration-duration) > 0.05 || source.width%2 != 0 || source.height%2 != 0 {
		return "", errors.New("原片片段时长或尺寸不符合保护合成要求")
	}
	out := filepath.Join(dir, "protected.mp4")
	args = append(args, "-filter_complex", protectionFilters(source.width, source.height, startSec, endSec, fullCandidate),
		"-map", "[protected]", "-an", "-sn", "-dn", "-map_metadata", "-1",
		"-c:v", "libx264", "-threads", "2", "-preset", "veryfast", "-crf", "16", "-pix_fmt", "yuv420p",
		"-flags:v", "+bitexact", "-fflags", "+bitexact", "-movflags", "+faststart", out)
	if err := c.runFFmpeg(ctx, args...); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("遮罩保护合成失败")
	}
	probe, err := c.probeLong(ctx, out)
	if err != nil || probe.audio || probe.width != source.width || probe.height != source.height ||
		editFrameCount(probe.duration) != editFrameCount(duration) {
		return "", errors.New("保护合成结果与原片片段不一致")
	}
	file, err := os.Open(out)
	if err != nil {
		return "", errors.New("保护合成结果不可用")
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() <= 0 || stat.Size() > maxClipBytes {
		return "", errors.New("保护合成结果大小无效")
	}
	inputs := fmt.Sprintf("protected:v1:%s:%s:%s:%s:%s:%d:%d:%t", owner, jobID, sourceClipID, candidateID, fullMaskID, startSec, endSec, fullCandidate)
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(inputs)))
	res, _, err := c.store.StoreStream(ctx, owner, "video", "protected.mp4", "video/mp4", stat.Size(),
		source.width, source.height, int64(endSec-startSec)*1000, file, &key)
	if err != nil || res == nil || res.UserID != owner || res.Status != model.ResourceStatusReady || res.Kind != "video" || !identity.MatchString(res.ID) {
		return "", errors.New("保护合成结果保存失败")
	}
	return res.ID, nil
}

func protectionFilters(width, height, startSec, endSec int, fullCandidate bool) string {
	start, end := startSec*editFPS, endSec*editFPS
	candidateStart := 0
	if fullCandidate {
		candidateStart = start
	}
	normalize := fmt.Sprintf("setpts=PTS-STARTPTS,fps=%d", editFPS)
	trim := func(from int) string {
		return fmt.Sprintf("trim=start_frame=%d:end_frame=%d,settb=1/%d,setpts=N,setsar=1", from, from+end-start, editFPS)
	}
	// Pad the mask with black before trimming, even if its last frame
	// precedes this entire segment. Expand video luma to full-range alpha
	// so black protects every channel and white replaces both luma and chroma.
	return strings.Join([]string{
		fmt.Sprintf("[0:v:0]%s,%s,format=yuv420p[base]", normalize, trim(0)),
		fmt.Sprintf("[1:v:0]%s,%s,scale=%d:%d,format=yuva420p[candidate]", normalize, trim(candidateStart), width, height),
		fmt.Sprintf("[2:v:0]%s,tpad=stop_mode=add:stop=%d:color=black,%s,scale=%d:%d:out_range=full,format=gray[mask]", normalize, end, trim(start), width, height),
		"[candidate][mask]alphamerge=shortest=1:repeatlast=0[layer]",
		"[base][layer]overlay=eof_action=pass:repeatlast=0[protected]",
	}, ";")
}
