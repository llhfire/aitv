package oneclick

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// Each input is already one shot. Exclude its cut boundaries and sample
// uniformly no matter how long the model's required tail padding is.
func replicaCandidates(frames int) []int {
	if frames <= 0 {
		return nil
	}
	guard := min((frames-1)/2, max(1, frames/10))
	first, last := guard, frames-guard-1
	n := min(17, last-first+1)
	out := make([]int, n)
	for i := range n {
		out[i] = first + (i*(last-first)+(n-1)/2)/max(1, n-1)
	}
	return out
}

const replicaThumb = 256

// Estimate sharpness on identically scaled luma samples via the energy of
// the discrete Laplacian. Cap outlying edges so high-contrast text is less
// likely to beat an in-focus foreground. Prefer the middle for close scores.
func replicaFocus(gray []byte, frame, frames int) float64 {
	const w = replicaThumb
	var energy int64
	for y := w / 10; y < w-w/10; y++ {
		for x := w / 10; x < w-w/10; x++ {
			p := y*w + x
			lap := 4*int(gray[p]) - int(gray[p-w]) - int(gray[p+w]) - int(gray[p-1]) - int(gray[p+1])
			energy += int64(min(lap*lap, 80*80))
		}
	}
	center := 1 - math.Abs(float64(2*frame+1-frames))/float64(frames)
	return (1 + float64(energy)) * (1 + 0.08*center)
}

func (c *TOSComposer) selectReplicaFrame(ctx context.Context, source, dir string, frames int) (int, error) {
	candidates := replicaCandidates(frames)
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	selection := make([]string, len(candidates))
	for i, n := range candidates {
		selection[i] = fmt.Sprintf("eq(n,%d)", n)
	}
	path := filepath.Join(dir, "frames.gray")
	args := appendVideoInput([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-n"}, source)
	vf := fmt.Sprintf("setpts=PTS-STARTPTS,fps=%d,trim=end_frame=%d,select='%s',scale=%d:%d:flags=area,format=gray", editFPS, frames, strings.Join(selection, "+"), replicaThumb, replicaThumb)
	args = append(args, "-map", "0:v:0", "-an", "-sn", "-vf", vf, "-vsync", "0", "-frames:v", fmt.Sprint(len(candidates)), "-threads", "1", "-f", "rawvideo", path)
	if err := c.runFFmpeg(ctx, args...); err != nil {
		return 0, errors.New("同场景候选帧提取失败")
	}
	const pixels = replicaThumb * replicaThumb
	data, err := os.ReadFile(path)
	if err != nil || len(data) != pixels*len(candidates) {
		return 0, errors.New("同场景候选帧不完整")
	}
	best, score := 0, -1.0
	for i, n := range candidates {
		value := replicaFocus(data[i*pixels:(i+1)*pixels], n, frames)
		if value > score {
			best, score = n, value
		}
	}
	return best, nil
}
