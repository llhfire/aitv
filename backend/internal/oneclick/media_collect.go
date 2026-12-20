package oneclick

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"

	"infinite-canvas/backend/internal/mediakit"
	"infinite-canvas/backend/internal/model"
)

const maxMediaJSON = 16 << 20

type mediaFile struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}
type collectedMedia struct {
	Data  map[string]any `json:"data"`
	Files []mediaFile    `json:"files"`
}
type mediaCollector struct {
	*MediaTools
	req    StageRequest
	seen   map[string]string
	result collectedMedia
}

func (m *MediaTools) collect(ctx context.Context, r StageRequest, data map[string]any) (string, error) {
	if len(data) == 0 {
		return "", ErrSubmissionUncertain
	}
	c := mediaCollector{m, r, map[string]string{}, collectedMedia{data, []mediaFile{}}}
	if link, ok := data["result_url"].(string); ok && link != "" {
		if r.Step != "semantic-segment" && r.Step != "drama-script" {
			return "", ErrSubmissionUncertain
		}
		document, err := m.document(ctx, link)
		if err != nil {
			return "", ErrSubmissionUncertain
		}
		delete(data, "result_url")
		data["document"] = document
	}
	if _, err := c.clean(ctx, data, "", 0); err != nil {
		return "", ErrSubmissionUncertain
	}
	if !c.validResult() {
		return "", ErrSubmissionUncertain
	}
	raw, err := json.Marshal(c.result)
	if err != nil || len(raw) > maxMediaJSON {
		return "", ErrSubmissionUncertain
	}
	return string(raw), nil
}

func (c *mediaCollector) validResult() bool {
	data := c.result.Data
	has := func(kind string) bool {
		return slices.ContainsFunc(c.result.Files, func(f mediaFile) bool { return f.Kind == kind })
	}
	array := func(key string) bool { _, ok := data[key].([]any); return ok }
	switch c.req.Step {
	case "semantic-segment", "drama-script":
		return data["document"] != nil
	case "video-ocr", "asr-subtitles":
		return array("subtitles")
	case "video-understand-router":
		contents, _ := data["contents"].([]any)
		return slices.ContainsFunc(contents, func(v any) bool { s, _ := v.(string); return strings.TrimSpace(s) != "" })
	case "assess-video-quality":
		return data["vq_score"] != nil
	case "probe-video-metadata":
		return data["format_meta"] != nil || data["video_stream_meta"] != nil || data["audio_stream_meta"] != nil
	case "extract-video-invisible-watermark":
		return array("watermark_contents")
	case "analyze-video-highlights":
		return array("highlight_info")
	case "analyze-video-storyline":
		return array("storyline_clips") || array("storyline_highlights")
	case "extract-frames":
		return has("image")
	case "segment-scenes", "generate-highlights-microdrama", "generate-highlights-minigame", "generate-highlights-movie":
		in, _, err := mediakit.Parse(c.req.Input)
		if err != nil {
			return false
		}
		if in.Values["enable_generate_video"] == "true" || in.Values["return_segment_videos"] == "true" {
			return has("video")
		}
		return array("segments") || array("mixvideo_info") || array("result_cuts_info") || array("storyboard_info") || has("video")
	default:
		return has("video")
	}
}

func (m *MediaTools) open(ctx context.Context, link string) (io.ReadCloser, error) {
	if m.validate(ctx, link) != nil {
		return nil, ErrInvalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, ErrInvalid
	}
	res, err := m.download.Do(req)
	if err != nil {
		return nil, ErrSubmissionUncertain
	}
	if res.StatusCode != 200 || res.ContentLength > 512<<20 {
		res.Body.Close()
		return nil, ErrInvalid
	}
	return res.Body, nil
}
func (m *MediaTools) document(ctx context.Context, link string) (any, error) {
	body, err := m.open(ctx, link)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	b := bufio.NewReader(io.LimitReader(body, maxMediaJSON+1))
	var reader io.Reader = b
	if head, _ := b.Peek(2); bytes.Equal(head, []byte{0x1f, 0x8b}) {
		z, err := gzip.NewReader(b)
		if err != nil {
			return nil, err
		}
		defer z.Close()
		reader = z
	}
	raw, err := io.ReadAll(io.LimitReader(reader, maxMediaJSON+1))
	if err != nil || len(raw) > maxMediaJSON || !json.Valid(raw) {
		return nil, ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	err = dec.Decode(&v)
	return v, err
}

var privateMediaText = regexp.MustCompile("(?i)://|bearer +|(?:api[_-]?key|token|cookie|authorization)\\s*[:=]")

// Replace expiring URLs with workspace IDs, retaining source indices and cue times.
// Stable traversal keeps upload keys identical when resuming a partially saved job.
func (c *mediaCollector) clean(ctx context.Context, value any, key string, depth int) (any, error) {
	if depth > 48 {
		return nil, ErrInvalid
	}
	switch v := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			x := v[k]
			switch strings.ToLower(k) {
			case "video_url", "video_urls", "segment_video_url", "image_url", "poster_url", "clip_snapshot_url":
				if depth > 0 && key == "source_video_info" {
					delete(v, k)
					continue
				}
			case "secret", "access_token", "client_token", "apikey", "api-key", "authorization_header", "request_id", "error", "message", "task_id", "authorization", "cookie", "api_key", "token", "source", "source_url", "source_video_url":
				delete(v, k)
				continue
			default:
				if strings.HasSuffix(strings.ToLower(k), "_url") || privateMediaText.MatchString(k) {
					delete(v, k)
					continue
				}
			}
			cleaned, err := c.clean(ctx, x, k, depth+1)
			if err != nil {
				return nil, err
			}
			v[k] = cleaned
		}
	case []any:
		for i, x := range v {
			cleaned, err := c.clean(ctx, x, key, depth+1)
			if err != nil {
				return nil, err
			}
			v[i] = cleaned
		}
	case json.Number:
		if key == "watermark_contents" || key=="watermark_content" {
			return v.String(), nil
		}
	case string:
		if strings.HasPrefix(v, "https://") {
			switch key {
			case "video_url", "video_urls", "segment_video_url", "image_url", "poster_url", "clip_snapshot_url":
				return c.store(ctx, v)
			}
		}
		if privateMediaText.MatchString(v) || c.req.Model.Secret != "" && strings.Contains(v, c.req.Model.Secret) {
			return "", nil
		}
	}
	return value, nil
}
func mediaFormat(head []byte) (string, string, string) {
	switch {
	case len(head) >= 12 && string(head[4:8]) == "ftyp":
		if string(head[8:12]) == "qt  " {
			return "video", "mov", "video/quicktime"
		}
		return "video", "mp4", "video/mp4"
	case bytes.HasPrefix(head, []byte{0x1a, 0x45, 0xdf, 0xa3}):
		return "video", "webm", "video/webm"
	case bytes.HasPrefix(head, []byte("FLV")):
		return "video", "flv", "video/x-flv"
	case len(head) > 188 && head[0] == 0x47 && head[188] == 0x47:
		return "video", "ts", "video/mp2t"
	}
	mime := http.DetectContentType(head)
	switch mime {
	case "image/jpeg", "image/png", "image/webp":
		return "image", strings.TrimPrefix(mime, "image/"), mime
	}
	return "", "", ""
}
func (c *mediaCollector) store(ctx context.Context, link string) (string, error) {
	if id, ok := c.seen[link]; ok {
		return id, nil
	}
	if len(c.seen) >= 2000 {
		return "", ErrInvalid
	}
	key := sha256.Sum256([]byte(fmt.Sprintf("media:%s:%d", c.req.IdempotencyKey, len(c.seen))))
	uploadKey := hex.EncodeToString(key[:])
	if store, ok := c.assets.Store.(interface {
		LookupReadyByUploadKey(context.Context, string, string) (*model.Resource, error)
	}); ok {
		if res, err := store.LookupReadyByUploadKey(ctx, c.req.Owner, uploadKey); err == nil && res != nil && res.UserID == c.req.Owner && identity.MatchString(res.ID) && res.Status == model.ResourceStatusReady && (res.Kind == "image" || res.Kind == "video") {
			c.seen[link] = res.ID
			c.result.Files = append(c.result.Files, mediaFile{res.ID, res.Kind})
			return res.ID, nil
		}
	}
	stream, err := c.open(ctx, link)
	if err != nil {
		return "", err
	}
	defer stream.Close()
	f, err := os.CreateTemp("", "beeftv-media-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	reader := bufio.NewReader(stream)
	head, _ := reader.Peek(512)
	kind, ext, mime := mediaFormat(head)
	if kind == "" {
		return "", ErrInvalid
	}
	const limit = 512 << 20
	n, err := io.Copy(f, io.LimitReader(reader, limit+1))
	if err != nil || n < 12 || n > limit {
		return "", ErrInvalid
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	res, _, err := c.assets.Store.StoreStream(ctx, c.req.Owner, kind, c.req.Step+"."+ext, mime, n, 0, 0, 0, f, &uploadKey)
	if err != nil || res == nil || res.UserID != c.req.Owner || !identity.MatchString(res.ID) || res.Status != model.ResourceStatusReady {
		return "", ErrSubmissionUncertain
	}
	c.seen[link] = res.ID
	c.result.Files = append(c.result.Files, mediaFile{res.ID, kind})
	return res.ID, nil
}
