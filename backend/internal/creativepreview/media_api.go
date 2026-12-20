package creativepreview

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"infinite-canvas/backend/internal/model"
)

type creativeMediaStore interface {
	ListResources(context.Context, string, int) ([]model.Resource, error)
	LookupResource(context.Context, string, string) (*model.Resource, error)
	StoreStream(context.Context, string, string, string, string, int64, int, int, int64, io.Reader, *string) (*model.Resource, bool, error)
	OpenRange(context.Context, string, string, string) (*model.Resource, io.ReadCloser, int, int64, string, error)
}

type thumbnailMediaStore interface {
	OpenThumbnail(context.Context, string, string) (*model.Resource, io.ReadCloser, int64, string, error)
}

const (
	defaultMaxConcurrentUploads = 4
	minMaxConcurrentUploads     = 1
	maxMaxConcurrentUploads     = 16
)

// maxConcurrentUploads reads CREATIVE_MAX_CONCURRENT_UPLOADS and falls back to
// the default for missing, malformed or out-of-range values.
func maxConcurrentUploads() int {
	raw, ok := os.LookupEnv("CREATIVE_MAX_CONCURRENT_UPLOADS")
	if !ok {
		return defaultMaxConcurrentUploads
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < minMaxConcurrentUploads || n > maxMaxConcurrentUploads {
		return defaultMaxConcurrentUploads
	}
	return n
}

var activeMediaUploads = make(chan struct{}, maxConcurrentUploads())

// ServeMediaAPI handles the restricted browser media API. The caller mounts it
// before the generic canvas router. A missing or incompatible backend fails closed.
func (s *Server) ServeMediaAPI(w http.ResponseWriter, r *http.Request) bool {
	p := strings.Split(r.URL.Path, "/")
	collection := r.URL.Path == "/api/resources"
	item := len(p) == 4 && p[1] == "api" && p[2] == "resources" && canvasID.MatchString(p[3])
	file := len(p) == 5 && p[1] == "api" && p[2] == "resources" && canvasID.MatchString(p[3]) && p[4] == "file"
	thumbnail := len(p) == 5 && p[1] == "api" && p[2] == "resources" && canvasID.MatchString(p[3]) && p[4] == "thumbnail"
	archive := len(p) == 5 && p[1] == "api" && p[2] == "tasks" && canvasID.MatchString(p[3]) && p[4] == "archive" && (r.Method == http.MethodGet || r.Method == http.MethodHead)
	if !collection && !item && !file && !thumbnail && !archive {
		return false
	}
	if s.legacy == nil {
		http.NotFound(w, r)
		return true
	}
	store, ok := s.legacy.signer.(creativeMediaStore)
	if !ok {
		http.NotFound(w, r)
		return true
	}
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		http.Error(w, "请求来源无效", http.StatusForbidden)
		return true
	}
	account, err := s.store.AuthenticateRequest(r)
	if err != nil {
		previewError(w, 401, "unauthenticated", "请先登录")
		return true
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Vary", "Sec-Fetch-Site")
	// Native downloads and media elements cannot attach a custom header.
	if archive {
		s.downloadTimelineArchive(w, r, account.ID, p[3])
		return true
	}
	// These reads still check the authenticated owner. Other calls also bind the browser tab.
	if !file && !thumbnail && r.Header.Get("X-Creative-Workspace-Id") != account.ID {
		previewError(w, 409, "workspace_session_changed", "账号会话已变化，请重新打开工作区")
		return true
	}
	if collection && r.Method == http.MethodGet {
		if values, present := r.URL.Query()["page"]; present {
			if len(values) != 1 {
				previewError(w, 400, "invalid_page", "页码无效")
				return true
			}
			page, parseErr := strconv.Atoi(values[0])
			if parseErr != nil || page < 1 || page > 1000001 {
				previewError(w, 400, "invalid_page", "页码无效")
				return true
			}
			paged, ok := store.(pagedMediaStore)
			if !ok {
				previewError(w, 503, "pagination_unavailable", "素材分页暂不可用")
				return true
			}
			items, err := paged.ListResourcesPage(r.Context(), account.ID, 61, (page-1)*60)
			if err != nil {
				previewError(w, 500, "resource_error", "素材读取失败")
				return true
			}
			hasNext := len(items) > 60
			if hasNext {
				items = items[:60]
			}
			mediaOK(w, map[string]any{"resources": items, "hasNext": hasNext})
			return true
		}
		items, err := store.ListResources(r.Context(), account.ID, 1000)
		if err != nil {
			previewError(w, 500, "resource_error", "素材读取失败")
			return true
		}
		mediaOK(w, map[string]any{"resources": items})
		return true
	}
	if item && r.Method == http.MethodGet {
		res, err := store.LookupResource(r.Context(), account.ID, p[3])
		if err != nil {
			http.NotFound(w, r)
			return true
		}
		mediaOK(w, map[string]any{"resource": res})
		return true
	}
	if thumbnail && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		thumbs, ok := store.(thumbnailMediaStore)
		if !ok {
			http.NotFound(w, r)
			return true
		}
		_, body, length, mime, err := thumbs.OpenThumbnail(r.Context(), account.ID, p[3])
		if err != nil {
			http.NotFound(w, r)
			return true
		}
		defer body.Close()
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = io.CopyN(w, body, length)
		}
		return true
	}
	if file && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		res, body, status, length, cr, err := store.OpenRange(r.Context(), account.ID, p[3], r.Header.Get("Range"))
		if err != nil {
			http.NotFound(w, r)
			return true
		}
		defer body.Close()
		mime := strings.ToLower(strings.TrimSpace(strings.Split(res.MimeType, ";")[0]))
		if !strings.HasPrefix(mime, "image/") && !strings.HasPrefix(mime, "video/") && !strings.HasPrefix(mime, "audio/") || mime == "image/svg+xml" {
			mime = "application/octet-stream"
			w.Header().Set("Content-Disposition", "attachment")
		} else if r.URL.Query().Get("download") == "1" {
			w.Header().Set("Content-Disposition", "attachment")
		}
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
		w.Header().Set("Accept-Ranges", "bytes")
		if cr != "" {
			w.Header().Set("Content-Range", cr)
		}
		w.WriteHeader(status)
		if r.Method == http.MethodGet {
			_, _ = io.CopyN(w, body, length)
		}
		return true
	}
	if collection && r.Method == http.MethodPost {
		if s.origin == "" || r.Header.Get("Origin") != s.origin {
			http.Error(w, "请求来源无效", http.StatusForbidden)
			return true
		}
		select {
		case activeMediaUploads <- struct{}{}:
			defer func() { <-activeMediaUploads }()
		default:
			previewError(w, http.StatusTooManyRequests, "upload_busy", "同时上传的素材过多，请稍后重试")
			return true
		}
		r.Body = http.MaxBytesReader(w, r.Body, 51<<20)
		if err = r.ParseMultipartForm(8 << 20); err != nil {
			previewError(w, 400, "invalid_media", "素材上传无效或超过 50 MB")
			return true
		}
		defer r.MultipartForm.RemoveAll()
		file, header, err := r.FormFile("file")
		if err != nil {
			previewError(w, 400, "invalid_media", "请选择素材")
			return true
		}
		defer file.Close()
		if header.Size <= 0 || header.Size > 50<<20 {
			previewError(w, 400, "invalid_media", "素材超过 50 MB")
			return true
		}
		sample := make([]byte, 512)
		n, _ := file.Read(sample)
		_, err = file.Seek(0, io.SeekStart)
		if err != nil {
			previewError(w, 400, "invalid_media", "素材不可读取")
			return true
		}
		mime := strings.Split(http.DetectContentType(sample[:n]), ";")[0]
		kind := r.FormValue("kind")
		// The standard sniffer reports ISO BMFF audio as video/mp4. Accept an
		// audio declaration only after verifying the MP4 container signature.
		declared := strings.ToLower(strings.TrimSpace(strings.Split(header.Header.Get("Content-Type"), ";")[0]))
		if kind == "audio" && (mime == "video/mp4" || mime == "application/octet-stream") && declared == "audio/mp4" && n >= 12 && string(sample[4:8]) == "ftyp" {
			mime = "audio/mp4"
		}
		valid := false
		switch kind {
		case "image":
			valid = mime == "image/png" || mime == "image/jpeg" || mime == "image/webp" || mime == "image/gif"
		case "video":
			valid = mime == "video/mp4" || mime == "video/webm" || mime == "video/quicktime"
		case "audio":
			valid = mime == "audio/mpeg" || mime == "audio/wave" || mime == "audio/wav" || mime == "audio/ogg" || mime == "audio/mp4"
		}
		if !valid {
			previewError(w, 400, "unsupported_media", "不支持的素材类型")
			return true
		}
		width, _ := strconv.Atoi(r.FormValue("width"))
		height, _ := strconv.Atoi(r.FormValue("height"))
		duration, _ := strconv.ParseInt(r.FormValue("durationMs"), 10, 64)
		rawKey := strings.TrimSpace(r.Header.Get("X-Idempotency-Key"))
		if len(rawKey) > 256 {
			previewError(w, 400, "invalid_key", "上传标识无效")
			return true
		}
		var key *string
		if rawKey != "" {
			sum := sha256.Sum256([]byte(rawKey))
			v := hex.EncodeToString(sum[:])
			key = &v
		}
		res, _, err := store.StoreStream(r.Context(), account.ID, kind, header.Filename, mime, header.Size, width, height, duration, file, key)
		if err != nil {
			previewError(w, 409, "upload_failed", "素材保存失败，请重试")
			return true
		}
		mediaOK(w, map[string]any{"resource": res})
		return true
	}
	http.Error(w, "请求方法不支持", http.StatusMethodNotAllowed)
	return true
}
func mediaOK(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "msg": "ok", "data": data})
}
