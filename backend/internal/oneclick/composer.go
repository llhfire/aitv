package oneclick

import (
	"bytes"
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

	"infinite-canvas/backend/internal/mediatools"
	"infinite-canvas/backend/internal/model"
)

const maxClipBytes int64 = 128 << 20
const maxComposeBytes int64 = 512 << 20

type ComposeStore interface {
	OpenStream(context.Context, string, string, int64) (*model.Resource, io.ReadCloser, int64, error)
	StoreStream(context.Context, string, string, string, string, int64, int, int, int64, io.Reader, *string) (*model.Resource, bool, error)
}
type TOSComposer struct {
	store                 ComposeStore
	root, ffmpeg, ffprobe string
}

func NewTOSComposer(store ComposeStore, root string) (*TOSComposer, error) {
	info, err := os.Lstat(root)
	if store == nil || !filepath.IsAbs(root) || err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return nil, ErrInvalid
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, errors.New("视频拼接组件不可用")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		return nil, errors.New("视频探测组件不可用")
	}
	return &TOSComposer{store: store, root: root, ffmpeg: ffmpeg, ffprobe: ffprobe}, nil
}

type clipProbe struct {
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
	Streams []struct {
		CodecType string `json:"codec_type"`
	} `json:"streams"`
}

type cappedProbeOutput struct {
	data     bytes.Buffer
	overflow bool
}

func (o *cappedProbeOutput) Write(p []byte) (int, error) {
	n := len(p)
	room := (1 << 20) - o.data.Len()
	if room < len(p) {
		o.overflow = true
	}
	if room > 0 {
		if room > len(p) {
			room = len(p)
		}
		_, _ = o.data.Write(p[:room])
	}
	return n, nil
}

func (c *TOSComposer) probe(ctx context.Context, path string) (float64, bool, error) {
	cmd := exec.CommandContext(ctx, c.ffprobe, "-v", "error", "-protocol_whitelist", "file,pipe", "-enable_drefs", "0", "-use_absolute_path", "0", "-f", "mov", "-show_entries", "format=duration:stream=codec_type", "-of", "json", path)
	var output cappedProbeOutput
	cmd.Stdout = &output
	cmd.Stderr = io.Discard
	err := cmd.Run()
	if err != nil || output.overflow {
		return 0, false, errors.New("视频片段无法读取")
	}
	var info clipProbe
	if json.Unmarshal(output.data.Bytes(), &info) != nil {
		return 0, false, errors.New("视频片段无法读取")
	}
	duration, err := strconv.ParseFloat(info.Format.Duration, 64)
	if err != nil || math.IsNaN(duration) || math.IsInf(duration, 0) || duration <= 0 || duration > 120 {
		return 0, false, errors.New("视频片段时长无效")
	}
	hasVideo, hasAudio := false, false
	for _, s := range info.Streams {
		hasVideo = hasVideo || s.CodecType == "video"
		hasAudio = hasAudio || s.CodecType == "audio"
	}
	if !hasVideo {
		return 0, false, errors.New("视频片段缺少画面")
	}
	return duration, hasAudio, nil
}
func (c *TOSComposer) Compose(ctx context.Context, owner, job string, ids []string, ratio string) (string, error) {
	if c == nil || !identity.MatchString(owner) || !identity.MatchString(job) || len(ids) == 0 || len(ids) > 24 {
		return "", ErrInvalid
	}
	width, height := 720, 1280
	switch ratio {
	case "", "9:16":
	case "16:9":
		width, height = 1280, 720
	case "1:1":
		width, height = 720, 720
	default:
		return "", ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp(c.root, "composition-*")
	if err != nil {
		return "", errors.New("拼接临时目录不可用")
	}
	defer os.RemoveAll(dir)
	clips := make([]compositionClip, 0, len(ids))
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
		duration, audio, err := c.probe(ctx, path)
		if err != nil {
			return "", err
		}
		totalDuration += duration
		if totalDuration > 300 {
			return "", errors.New("视频总时长超出限制")
		}
		clips = append(clips, compositionClip{path, duration, audio})
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-n"}
	args = appendCompositionInputs(args, clips, width, height)
	output := filepath.Join(dir, "result.mp4")
	args = append(args, "-c:v", "libx264", "-preset", "veryfast", "-threads", "2", "-pix_fmt", "yuv420p", "-b:v", "4M", "-maxrate", "4M", "-bufsize", "8M", "-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart", output)
	cmd := exec.CommandContext(ctx, c.ffmpeg, args...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err = cmd.Run(); err != nil {
		return "", errors.New("视频拼接失败")
	}
	file, err := os.Open(output)
	if err != nil {
		return "", errors.New("拼接结果不可用")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxComposeBytes {
		return "", errors.New("拼接结果大小无效")
	}
	sum := sha256.Sum256([]byte("composition:" + job))
	key := hex.EncodeToString(sum[:])
	result, _, err := c.store.StoreStream(ctx, owner, "video", "composition.mp4", "video/mp4", info.Size(), width, height, int64(totalDuration*1000), file, &key)
	if err != nil || result == nil || result.UserID != owner || result.Status != model.ResourceStatusReady {
		return "", errors.New("拼接结果保存失败")
	}
	return result.ID, nil
}

var _ CompositionPort = (*TOSComposer)(nil)

type compositionClip struct {
	path     string
	duration float64
	audio    bool
}

// Both short and long compositions normalize video and synthesize missing audio here.
func appendCompositionInputs(args []string, clips []compositionClip, width, height int) []string {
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
		filters = append(filters, fmt.Sprintf("[%d:v:0]%s,fps=30[v%d]", videoIndex[i], mediatools.FitVideo(width, height), i))
		filters = append(filters, fmt.Sprintf("[%d:a:0]aresample=44100,aformat=sample_fmts=fltp:channel_layouts=stereo[a%d]", audioIndex[i], i))
		fmt.Fprintf(&concat, "[v%d][a%d]", i, i)
	}
	filters = append(filters, fmt.Sprintf("%sconcat=n=%d:v=1:a=1[v][a]", concat.String(), len(clips)))
	return append(args, "-filter_complex", strings.Join(filters, ";"), "-map", "[v]", "-map", "[a]")
}

func appendVideoInput(args []string, path string) []string {
	return append(args, "-protocol_whitelist", "file,pipe", "-enable_drefs", "0", "-use_absolute_path", "0", "-f", "mov", "-i", path)
}
