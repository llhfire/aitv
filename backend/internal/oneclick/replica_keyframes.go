package oneclick

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ReplicaKeyframes returns zero-based indices relative to the retained clip.
// Decode a bounded set once. No thumbnail may come from provider tail padding.
func (c *TOSComposer) ReplicaKeyframes(ctx context.Context, owner, job, clip string, frames, count int) ([]int, error) {
	if count < 2 || count > 3 || frames < count {
		return nil, ErrInvalid
	}
	n := min(frames, 41)
	indices := make([]int, n)
	for i := range n {
		indices[i] = (i*(frames-1) + (n-1)/2) / (n - 1)
	}
	data, err := c.replicaKeySamples(ctx, owner, job, clip, frames, indices)
	if err != nil {
		return nil, err
	}
	return chooseReplicaKeyframes(data, indices, count), nil
}

// A nil selection requests every retained frame at low resolution, in color.
func (c *TOSComposer) replicaKeySamples(ctx context.Context, owner, job, clip string, frames int, indices []int) ([]byte, error) {
	if c == nil || ctx == nil || !identity.MatchString(owner) || !identity.MatchString(job) || !identity.MatchString(clip) ||
		frames < 2 || frames > hitEditSegmentMaxSec*editFPS {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp(c.root, "replica-keyframes-*")
	if err != nil {
		return nil, errors.New("关键帧临时目录不可用")
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "source.mp4")
	info, err := c.loadOwnerVideo(ctx, owner, clip, maxEditVideoBytes, path)
	if err != nil {
		return nil, err
	}
	if frames > editFrameCount(info.videoDuration) {
		return nil, ErrInvalid
	}
	n, side, format, bytes := frames, riskSide, "rgb24", riskBytes
	vf := fmt.Sprintf("setpts=PTS-STARTPTS,fps=%d,trim=end_frame=%d", editFPS, frames)
	if indices != nil {
		n, side, format, bytes = len(indices), replicaThumb, "gray", replicaThumb*replicaThumb
		selection := make([]string, n)
		for i, at := range indices {
			selection[i] = fmt.Sprintf("eq(n,%d)", at)
		}
		vf += ",select='" + strings.Join(selection, "+") + "'"
	}
	args := appendVideoInput([]string{"-nostdin", "-loglevel", "error", "-n"}, path)
	vf += fmt.Sprintf(",scale=%d:%d:flags=area,format=%s", side, side, format)
	output := filepath.Join(dir, "samples.raw")
	if err := c.runFFmpeg(ctx, append(args, "-map", "0:v:0", "-an", "-sn", "-vf", vf, "-vsync", "0", "-frames:v", fmt.Sprint(n), "-threads", "1", "-f", "rawvideo", output)...); err != nil {
		return nil, errors.New("关键帧提取失败")
	}
	data, err := os.ReadFile(output)
	if err != nil || len(data) != n*bytes {
		return nil, errors.New("关键帧采样不完整")
	}
	return data, nil
}

// Establish the opening view and closing pose first, then select the
// intervening action distinct from both. Score within separate time bands
// so a sharp close-up cannot crowd out an early wide shot.
func chooseReplicaKeyframes(data []byte, indices []int, count int) []int {
	const pixels = replicaThumb * replicaThumb
	thumb := func(i int) []byte { return data[i*pixels : (i+1)*pixels] }
	selected := make([]int, 0, count)
	span := len(indices) - 1
	pick := func(lo, hi int, anchor float64) {
		best := lo
		score := -1.0
		var peak float64
		focus := make([]float64, hi-lo+1)
		for i := lo; i <= hi; i++ {
			focus[i-lo] = replicaFocus(thumb(i), indices[i], indices[span]+1)
			peak = max(peak, focus[i-lo])
		}
		for i := lo; i <= hi; i++ {
			distinct := 1.0
			for _, prior := range selected {
				a, b := thumb(i), thumb(prior)
				var diff, samples int
				for y := replicaThumb / 10; y < replicaThumb*9/10; y += 4 {
					for x := replicaThumb / 10; x < replicaThumb*9/10; x += 4 {
						p := y*replicaThumb + x
						d := int(a[p]) - int(b[p])
						diff += min(64, max(d, -d))
						samples++
					}
				}
				distinct = min(distinct, float64(diff)/float64(32*samples))
			}
			distance := math.Abs(float64(i)/float64(span) - anchor)
			value := focus[i-lo]/peak + 0.55*distinct - 2.5*distance
			if value > score {
				best, score = i, value
			}
		}
		selected = append(selected, best)
	}
	pick(0, span/7, 0.06)
	pick(span-span/5, span, 0.9)
	if count == 3 {
		pick(max(1, (span*3+4)/8), min(span-1, (span*5+4)/8), 0.46)
	}
	slices.Sort(selected)
	for i, index := range selected {
		selected[i] = indices[index]
	}
	return selected
}
