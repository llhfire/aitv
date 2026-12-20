package oneclick

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type replicaStillDetector interface {
	DetectReplicaStills(context.Context, string, string, []EditWindow) ([]bool, error)
}

// Only inspect whole source shots. Neither a partial hit nor half of a
// provider-length split is sufficient evidence for freezing a longer shot.
func verifiedReplicaStills(ctx context.Context, assets AssetGuard, owner, source string, windows []EditWindow, cuts []int, frames int) (map[EditWindow]bool, error) {
	d, ok := assets.(replicaStillDetector)
	if !ok || len(windows) > maxLongSegments {
		return nil, nil
	}
	edges := map[int]bool{0: true, frames: true}
	for _, cut := range cuts {
		edges[cut] = true
	}
	var candidates []EditWindow
	for _, w := range windows {
		length := w.EndFrame - w.StartFrame
		if length > replicaStillFrames && length <= replicaMaxStillFrames && edges[w.StartFrame] && edges[w.EndFrame] {
			candidates = append(candidates, w)
		}
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	confirmed, err := d.DetectReplicaStills(ctx, owner, source, candidates)
	if err != nil || len(confirmed) != len(candidates) {
		return nil, err
	}
	stills := make(map[EditWindow]bool)
	for i, yes := range confirmed {
		if yes {
			stills[candidates[i]] = true
		}
	}
	return stills, nil
}

// Inspect native frames before frame-rate conversion. A subtitle flash that
// appears on just one 60 fps frame must survive this test. FFmpeg emits a
// small fingerprint of the entire decoded frame, including its color planes.
func (a TOSVideoAssets) DetectReplicaStills(ctx context.Context, owner, source string, windows []EditWindow) ([]bool, error) {
	if ctx == nil || !identity.MatchString(owner) || !identity.MatchString(source) || len(windows) > maxLongSegments {
		return nil, ErrInvalid
	}
	reader, ok := a.Store.(editSourceReader)
	ffmpeg, err := resolveEditHitFFmpeg()
	if !ok || err != nil || len(windows) == 0 {
		return nil, nil
	}
	runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	select {
	case editProbeSlots <- struct{}{}:
		defer func() { <-editProbeSlots }()
	case <-runCtx.Done():
		return nil, runCtx.Err()
	}
	dir, err := os.MkdirTemp("", "replica-stills-*")
	if err != nil {
		return nil, nil
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "source.mp4")
	detector := QwenEditHitDetector{Store: reader}
	if err := detector.downloadSource(runCtx, EditHitRequest{Owner: owner, SourceVideo: source}, path); err != nil {
		return nil, err
	}
	args := appendVideoInput([]string{"-nostdin", "-loglevel", "error", "-xerror", "-threads", "2"}, path)
	args = append(args, "-map", "0:v:0", "-vf", "setpts=PTS-STARTPTS", "-fps_mode", "passthrough", "-enc_time_base", "1:90000",
		"-frames:v", strconv.Itoa(maxNativeFrames+1), "-threads", "1", "-f", "framehash", "-hash", "murmur3", "pipe:1")
	out, err := exec.CommandContext(runCtx, ffmpeg, args...).Output()
	if err != nil {
		// This is an optional optimization. A decoder without the required
		// muxer cannot prove a freeze. Keep video pricing in the preview.
		return nil, ctx.Err()
	}
	return stillsFromNativeFrames(string(out), windows), nil
}

const maxNativeFrames = int(maxEditDurationSec * 120)

func stillsFromNativeFrames(output string, windows []EditWindow) []bool {
	const ticksPerFrame = 90000 / editFPS
	if !strings.Contains(output, "#tb 0: 1/90000\n") {
		return nil
	}
	type nativeFrame struct {
		start, end int
		hash       string
	}
	var frames []nativeFrame
	for line := range strings.SplitSeq(output, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ",")
		if len(fields) != 6 || len(frames) >= maxNativeFrames {
			return nil
		}
		start, e1 := strconv.Atoi(strings.TrimSpace(fields[2]))
		duration, e2 := strconv.Atoi(strings.TrimSpace(fields[3]))
		hash := strings.TrimSpace(fields[5])
		if e1 != nil || e2 != nil || start < 0 || duration < 1 || len(hash) != 32 ||
			(len(frames) > 0 && start <= frames[len(frames)-1].start) {
			return nil
		}
		frames = append(frames, nativeFrame{start, start + duration, hash})
	}
	result := make([]bool, len(windows))
	for i, w := range windows {
		start, end := w.StartFrame*ticksPerFrame, w.EndFrame*ticksPerFrame
		first := ""
		covered := start
		count := 0
		for _, f := range frames {
			if f.end <= start {
				continue
			}
			if f.start >= end {
				break
			}
			if first == "" {
				first = f.hash
			}
			if first != f.hash || f.start > covered+1 {
				count = 0
				break
			}
			count++
			covered = f.end
		}
		result[i] = count >= 2 && covered >= end
	}
	return result
}
