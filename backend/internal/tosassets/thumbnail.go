package tosassets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"infinite-canvas/backend/internal/asset"
	"infinite-canvas/backend/internal/model"

	"gorm.io/gorm"
)

const (
	maxThumbSourceBytes = 50 << 20
	maxThumbObjectBytes = 2 << 20
	maxImageThumbEdge   = 480
	maxVideoThumbEdge   = 640
	thumbCommandTimeout = 25 * time.Second
)

var (
	thumbSlots   = make(chan struct{}, 4)
	thumbFlights = struct {
		mu sync.Mutex
		m  map[string]*thumbFlight
	}{m: map[string]*thumbFlight{}}
)

type thumbFlight struct {
	done chan struct{}
	err  error
}

// OpenThumbnail returns a lightweight JPEG thumbnail/poster for an owned image
// or video resource. It reads from a private local disk cache first, then from
// a persisted thumbnail object stored under the same owner in TOS, and only
// falls back to generating from the original resource on a cache miss.
func (s *Store) OpenThumbnail(ctx context.Context, owner, id string) (*model.Resource, io.ReadCloser, int64, string, error) {
	// Ownership is always verified against metadata before any cache or
	// object access, so foreign owners can never read another account's
	// thumbnail even if it already exists in TOS or on local disk.
	if !validOwner(owner) || id == "" || len(id) > 128 {
		return nil, nil, 0, "", asset.ResourceMissing()
	}
	var row record
	if err := s.db.WithContext(ctx).Where("owner = ? AND id = ? AND status = ?", owner, id, model.ResourceStatusReady).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, 0, "", asset.ResourceMissing()
		}
		return nil, nil, 0, "", err
	}
	res := row.resource()
	if res.Kind != "image" && res.Kind != "video" {
		return nil, nil, 0, "", errors.New("该素材类型不支持缩略图")
	}
	cachePath, err := s.thumbnailCachePath(owner, &res)
	if err != nil {
		return nil, nil, 0, "", err
	}
	if file, size, ok := openPrivateRegularFile(cachePath); ok {
		return &res, file, size, "image/jpeg", nil
	}
	if row.ThumbnailKey != "" {
		if err := s.fetchPersistedThumbnail(ctx, owner, row.ThumbnailKey, cachePath); err == nil {
			if file, size, ok := openPrivateRegularFile(cachePath); ok {
				return &res, file, size, "image/jpeg", nil
			}
		}
	}

	if err := s.ensureThumbnail(ctx, owner, &res, cachePath); err != nil {
		return nil, nil, 0, "", err
	}
	file, size, ok := openPrivateRegularFile(cachePath)
	if !ok {
		return nil, nil, 0, "", errors.New("缩略图缓存不可用")
	}
	return &res, file, size, "image/jpeg", nil
}

func (s *Store) thumbnailCachePath(owner string, res *model.Resource) (string, error) {
	ownerSum := sha256.Sum256([]byte(owner))
	ownerDir := hex.EncodeToString(ownerSum[:12])
	keySum := sha256.Sum256([]byte(res.ID + ":" + res.ETag + ":" + res.ObjectKey))
	fileName := hex.EncodeToString(keySum[:16]) + ".jpg"
	root := filepath.Join(s.tempDir, "thumbs")
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	dir := filepath.Join(root, ownerDir)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	return filepath.Join(dir, fileName), nil
}

func openPrivateRegularFile(path string) (*os.File, int64, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 {
		return nil, 0, false
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, 0, false
	}
	return file, info.Size(), true
}

func (s *Store) ensureThumbnail(ctx context.Context, owner string, res *model.Resource, cachePath string) error {
	flightKey := cachePath
	thumbFlights.mu.Lock()
	if existing, ok := thumbFlights.m[flightKey]; ok {
		thumbFlights.mu.Unlock()
		select {
		case <-existing.done:
			return existing.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	flight := &thumbFlight{done: make(chan struct{})}
	thumbFlights.m[flightKey] = flight
	thumbFlights.mu.Unlock()

	defer func() {
		thumbFlights.mu.Lock()
		delete(thumbFlights.m, flightKey)
		thumbFlights.mu.Unlock()
		close(flight.done)
	}()

	select {
	case thumbSlots <- struct{}{}:
		defer func() { <-thumbSlots }()
	case <-ctx.Done():
		flight.err = ctx.Err()
		return flight.err
	}

	if _, _, ok := openPrivateRegularFile(cachePath); ok {
		return nil
	}

	genCtx, cancel := context.WithTimeout(ctx, thumbCommandTimeout)
	defer cancel()

	var jpegBytes []byte
	var err error
	if res.Kind == "video" {
		jpegBytes, err = s.renderVideoPoster(genCtx, owner, res)
	} else {
		jpegBytes, err = s.renderImageThumbnail(genCtx, owner, res)
	}
	if err != nil {
		flight.err = err
		return err
	}
	if len(jpegBytes) == 0 {
		flight.err = errors.New("缩略图生成结果为空")
		return flight.err
	}
	if err := writePrivateAtomic(cachePath, jpegBytes); err != nil {
		flight.err = err
		return err
	}
	// Persisting the generated thumbnail to TOS is a best-effort L2 backfill;
	// failures must never block returning the freshly cached local thumbnail.
	s.persistThumbnail(ctx, owner, res.ID, cachePath)
	return nil
}

// fetchPersistedThumbnail downloads a previously persisted thumbnail object
// owned by the same account and writes it into the private local L1 cache.
func (s *Store) fetchPersistedThumbnail(ctx context.Context, owner, key, cachePath string) error {
	signedURL, err := s.objects.SignedRead(ctx, owner, key)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, signedURL, nil)
	if err != nil {
		return errors.New("TOS 缩略图读取请求无效")
	}
	client := *s.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(req)
	if err != nil {
		// net/http errors include the full signed URL, so never return them.
		return errors.New("TOS 缩略图读取失败，请检查网络")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("TOS 缩略图读取失败: HTTP %d", response.StatusCode)
	}
	if response.ContentLength > maxThumbObjectBytes {
		return errors.New("TOS 缩略图超过读取限制")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxThumbObjectBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxThumbObjectBytes {
		return errors.New("TOS 缩略图读取无效")
	}
	if err := writePrivateAtomic(cachePath, data); err != nil {
		return err
	}
	return nil
}

// persistThumbnail uploads the generated local thumbnail into the owner's
// private TOS space and records its object key with a conditional update that
// never overwrites an already persisted key. All errors are intentionally
// swallowed so thumbnail serving stays available when TOS upload fails.
func (s *Store) persistThumbnail(ctx context.Context, owner, id, cachePath string) {
	info, err := os.Lstat(cachePath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 {
		return
	}
	raw, err := os.ReadFile(cachePath)
	if err != nil || len(raw) == 0 {
		return
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	obj, err := s.objects.Put(ctx, owner, cachePath)
	if err != nil || obj.Key == "" || obj.Size != int64(len(raw)) || obj.SHA256 != digest {
		return
	}
	_ = s.db.WithContext(ctx).Model(&record{}).
		Where("id = ? AND owner = ? AND status = ? AND (thumbnail_key = '' OR thumbnail_key IS NULL)", id, owner, model.ResourceStatusReady).
		Update("thumbnail_key", obj.Key).Error
}

func (s *Store) renderImageThumbnail(ctx context.Context, owner string, res *model.Resource) ([]byte, error) {
	_, body, _, err := s.OpenStream(ctx, owner, res.ID, maxThumbSourceBytes)
	if err != nil {
		return nil, err
	}
	defer body.Close()

	raw, err := io.ReadAll(io.LimitReader(body, maxThumbSourceBytes+1))
	if err != nil || int64(len(raw)) > maxThumbSourceBytes || len(raw) == 0 {
		return nil, errors.New("原图读取失败")
	}

	if out, err := encodeThumbnailWithGoImage(raw, maxImageThumbEdge); err == nil {
		return out, nil
	}
	return runFFmpegImageThumb(ctx, s.tempDir, raw, maxImageThumbEdge)
}

func (s *Store) renderVideoPoster(ctx context.Context, owner string, res *model.Resource) ([]byte, error) {
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, errors.New("未找到 ffmpeg，无法提取视频封面")
	}

	// Prefer remote range-based frame extraction via a server-owned signed URL
	// so we never download the entire multi-megabyte video just for its poster.
	if _, signedURL, signErr := s.PresignDownloadURL(ctx, owner, res.ID, "inline"); signErr == nil && (strings.HasPrefix(signedURL, "http://") || strings.HasPrefix(signedURL, "https://")) {
		if out, frameErr := extractVideoFrameFromInput(ctx, ffmpegPath, signedURL, maxVideoThumbEdge); frameErr == nil && len(out) > 0 {
			return out, nil
		}
	}

	// Fallback for non-HTTP backends (e.g., tests) or videos whose moov atom
	// could not be probed over HTTP range.
	_, body, _, err := s.OpenStream(ctx, owner, res.ID, maxThumbSourceBytes)
	if err != nil {
		return nil, err
	}
	defer body.Close()

	tmp, err := os.CreateTemp(s.tempDir, "thumb-src-*")
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	_, copyErr := io.Copy(tmp, io.LimitReader(body, maxThumbSourceBytes+1))
	closeErr := tmp.Close()
	if copyErr != nil || closeErr != nil {
		return nil, errors.New("视频临时读取失败")
	}
	return extractVideoFrameFromInput(ctx, ffmpegPath, tmpPath, maxVideoThumbEdge)
}

func extractVideoFrameFromInput(ctx context.Context, ffmpegPath, input string, maxEdge int) ([]byte, error) {
	scale := "scale='min(640,iw)':'min(640,ih)':force_original_aspect_ratio=decrease"
	if maxEdge == maxImageThumbEdge {
		scale = "scale='min(480,iw)':'min(480,ih)':force_original_aspect_ratio=decrease"
	}
	// Try 0.2s first to avoid pure-black frame 0, then fall back to 0s for ultra-short clips.
	for _, seek := range []string{"0.2", "0"} {
		args := []string{
			"-hide_banner",
			"-loglevel", "error",
			"-ss", seek,
			"-i", input,
			"-frames:v", "1",
			"-vf", scale,
			"-q:v", "4",
			"-f", "image2pipe",
			"-vcodec", "mjpeg",
			"pipe:1",
		}
		cmd := exec.CommandContext(ctx, ffmpegPath, args...)
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		if err := cmd.Run(); err == nil && stdout.Len() > 0 {
			return stdout.Bytes(), nil
		}
	}
	return nil, errors.New("提取视频封面失败")
}

func runFFmpegImageThumb(ctx context.Context, tempDir string, raw []byte, maxEdge int) ([]byte, error) {
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, errors.New("当前图片格式无法生成缩略图")
	}
	tmp, err := os.CreateTemp(tempDir, "thumb-img-*")
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	return extractVideoFrameFromInput(ctx, ffmpegPath, tmpPath, maxEdge)
}

func encodeThumbnailWithGoImage(raw []byte, maxEdge int) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	bounds := src.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, errors.New("图片尺寸无效")
	}
	dstW, dstH := srcW, srcH
	if srcW > maxEdge || srcH > maxEdge {
		if srcW >= srcH {
			dstW = maxEdge
			dstH = max(1, (srcH*maxEdge+srcW/2)/srcW)
		} else {
			dstH = maxEdge
			dstW = max(1, (srcW*maxEdge+srcH/2)/srcH)
		}
	}

	// Flatten alpha onto neutral light background before encoding JPEG.
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	if dstW == srcW && dstH == srcH {
		draw.Draw(dst, dst.Bounds(), src, bounds.Min, draw.Over)
	} else {
		for y := 0; y < dstH; y++ {
			sy := bounds.Min.Y + (y*srcH)/dstH
			for x := 0; x < dstW; x++ {
				sx := bounds.Min.X + (x*srcW)/dstW
				dst.Set(x, y, blendOverWhite(src.At(sx, sy)))
			}
		}
	}

	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func blendOverWhite(c color.Color) color.RGBA {
	r, g, b, a := c.RGBA()
	if a == 0xffff {
		return color.RGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: 255}
	}
	if a == 0 {
		return color.RGBA{R: 255, G: 255, B: 255, A: 255}
	}
	inv := 0xffff - a
	return color.RGBA{
		R: uint8((r + inv) >> 8),
		G: uint8((g + inv) >> 8),
		B: uint8((b + inv) >> 8),
		A: 255,
	}
}

func writePrivateAtomic(target string, data []byte) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".thumb-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}
