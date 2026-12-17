package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"infinite-canvas/backend/internal/mediatools"
)

const (
	defaultMediaHTTPAddr      = "127.0.0.1:8090"
	defaultMediaConcurrency   = 2
	maxMediaConcurrency       = 8
	maxMediaUploadBytes       = 50 << 20
	maxMultipartOverheadBytes = 1 << 20
	mediaMultipartMemory      = 8 << 20
	mediaHTTPShutdownTimeout  = 15 * time.Second
)

type mediaHTTPConfig struct {
	Token       string
	Addr        string
	Concurrency int
	WorkDir     string
}

type mediaHealthResponse struct {
	OK     bool `json:"ok"`
	FFmpeg bool `json:"ffmpeg"`
	LibASS bool `json:"libass"`
}

type mediaKeyframePayload struct {
	Index      int    `json:"index"`
	TimeMs     int64  `json:"timeMs"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Size       int64  `json:"size"`
	Mime       string `json:"mime"`
	DataBase64 string `json:"dataBase64"`
}

type mediaKeyframesResponse struct {
	Count  int                    `json:"count"`
	Frames []mediaKeyframePayload `json:"frames"`
}

type mediaErrorPayload struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type mediaHTTPError struct {
	status  int
	code    string
	message string
}

func (e *mediaHTTPError) Error() string { return e.message }

type mediaUpload struct {
	Dir      string
	Path     string
	FileName string
	form     *multipart.Form
}

func (u *mediaUpload) Cleanup() {
	if u == nil {
		return
	}
	if u.form != nil {
		_ = u.form.RemoveAll()
		u.form = nil
	}
	if u.Dir != "" {
		_ = os.RemoveAll(u.Dir)
		u.Dir = ""
	}
}

func loadMediaHTTPConfig(getenv func(string) string) mediaHTTPConfig {
	concurrency, err := strconv.Atoi(strings.TrimSpace(getenv("MEDIA_WORKER_CONCURRENCY")))
	if err != nil || concurrency <= 0 {
		concurrency = defaultMediaConcurrency
	}
	return mediaHTTPConfig{
		Token:       strings.TrimSpace(getenv("MEDIA_WORKER_TOKEN")),
		Addr:        strings.TrimSpace(getenv("MEDIA_WORKER_HTTP_ADDR")),
		Concurrency: concurrency,
		WorkDir:     strings.TrimSpace(getenv("MEDIA_WORKER_WORK_DIR")),
	}
}

// mediaHTTPModeRequested selects the internal media HTTP mode when explicitly
// requested, or when the process is configured solely as an isolated media
// container (token present, no queue database/TOS environment or queue flags).
func mediaHTTPModeRequested(args []string, getenv func(string) string) bool {
	for _, arg := range args {
		switch arg {
		case "-media-http", "--media-http", "-media-http=true", "--media-http=true":
			return true
		}
	}
	switch strings.ToLower(strings.TrimSpace(getenv("MEDIA_WORKER_MODE"))) {
	case "http", "media-http", "api":
		return true
	}
	if strings.TrimSpace(getenv("MEDIA_WORKER_HTTP_ADDR")) != "" {
		return true
	}
	if strings.TrimSpace(getenv("MEDIA_WORKER_TOKEN")) == "" || len(args) > 0 {
		return false
	}
	for _, key := range []string{
		"DATABASE_URL", "MEDIA_WORKER_ROOT", "CREATIVE_TOS_ENV_FILE",
		"TOS_BUCKET", "TOS_REGION", "TOS_ENDPOINT", "TOS_ACCESS_KEY_ID", "TOS_SECRET_ACCESS_KEY",
	} {
		if strings.TrimSpace(getenv(key)) != "" {
			return false
		}
	}
	return true
}

func normalizeMediaConcurrency(value int) int {
	if value <= 0 {
		return defaultMediaConcurrency
	}
	if value > maxMediaConcurrency {
		return maxMediaConcurrency
	}
	return value
}

func runMediaHTTP(ctx context.Context, cfg mediaHTTPConfig) error {
	if strings.TrimSpace(cfg.Token) == "" {
		return errors.New("MEDIA_WORKER_TOKEN 未配置，拒绝启动媒体 Worker HTTP 服务")
	}
	handler, err := newMediaHTTPHandler(cfg)
	if err != nil {
		return err
	}
	addr := strings.TrimSpace(cfg.Addr)
	if addr == "" {
		addr = defaultMediaHTTPAddr
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return errors.New("媒体 Worker 监听地址不可用")
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	log.Printf("media-worker HTTP 已启动：%s", listener.Addr().String())
	select {
	case <-ctx.Done():
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			_ = listener.Close()
			return errors.New("媒体 Worker HTTP 服务异常退出")
		}
		return nil
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), mediaHTTPShutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		_ = server.Close()
		return errors.New("媒体 Worker 优雅停止超时")
	}
	return nil
}

func newMediaHTTPHandler(cfg mediaHTTPConfig) (http.Handler, error) {
	token := strings.TrimSpace(cfg.Token)
	if token == "" {
		return nil, errors.New("MEDIA_WORKER_TOKEN 未配置，拒绝启动媒体 Worker HTTP 服务")
	}
	workDir := strings.TrimSpace(cfg.WorkDir)
	if workDir != "" {
		if err := os.MkdirAll(workDir, 0o700); err != nil {
			return nil, errors.New("媒体 Worker 工作目录不可用")
		}
	}
	handler := &mediaHTTPEndpoints{
		workDir:     workDir,
		sem:         make(chan struct{}, normalizeMediaConcurrency(cfg.Concurrency)),
		asrEndpoint: strings.TrimSpace(os.Getenv("MEDIA_WORKER_ASR_ENDPOINT")),
		asrAPIKey:   strings.TrimSpace(os.Getenv("MEDIA_WORKER_ASR_API_KEY")),
		asrModel:    strings.TrimSpace(os.Getenv("MEDIA_WORKER_ASR_MODEL")),
	}
	protected := http.NewServeMux()
	protected.HandleFunc("/v1/probe", handler.handleProbe)
	protected.HandleFunc("/v1/keyframes", handler.handleKeyframes)
	protected.HandleFunc("/v1/reframe", handler.handleReframe)
	protected.HandleFunc("/v1/transcribe", handler.handleTranscribe)
	protected.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeMediaJSONError(w, http.StatusNotFound, "not_found", "接口不存在")
	})
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", handleMediaHealthz)
	mux.Handle("/v1/", requireMediaToken(token, withMediaConcurrency(handler.sem, protected)))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeMediaJSONError(w, http.StatusNotFound, "not_found", "接口不存在")
	})
	return mux, nil
}

type mediaHTTPEndpoints struct {
	workDir     string
	sem         chan struct{}
	asrEndpoint string
	asrAPIKey   string
	asrModel    string
}

func requireMediaToken(expected string, next http.Handler) http.Handler {
	expectedHash := sha256.Sum256([]byte(expected))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		const prefix = "Bearer "
		if len(header) < len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
			writeMediaJSONError(w, http.StatusUnauthorized, "unauthorized", "缺少有效的媒体 Worker 凭据")
			return
		}
		provided := strings.TrimSpace(header[len(prefix):])
		providedHash := sha256.Sum256([]byte(provided))
		if subtle.ConstantTimeCompare(expectedHash[:], providedHash[:]) != 1 {
			writeMediaJSONError(w, http.StatusUnauthorized, "unauthorized", "缺少有效的媒体 Worker 凭据")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func withMediaConcurrency(sem chan struct{}, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		case <-r.Context().Done():
			writeMediaJSONError(w, http.StatusRequestTimeout, "request_canceled", "请求已取消")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func handleMediaHealthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeMediaJSONError(w, http.StatusMethodNotAllowed, "method_not_allowed", "仅支持 GET")
		return
	}
	ffmpegBin, err := mediatools.ResolveFFmpeg()
	ffmpegOK := err == nil && strings.TrimSpace(ffmpegBin) != ""
	if ffmpegOK {
		info, statErr := os.Stat(ffmpegBin)
		ffmpegOK = statErr == nil && info.Mode().IsRegular()
	}
	libass := ffmpegOK && mediatools.SupportsFFmpegFilter(ffmpegBin, "subtitles")
	writeMediaJSON(w, http.StatusOK, mediaHealthResponse{OK: true, FFmpeg: ffmpegOK, LibASS: libass})
}

func requireMediaPost(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", "POST")
	writeMediaJSONError(w, http.StatusMethodNotAllowed, "method_not_allowed", "仅支持 POST")
	return false
}

func (h *mediaHTTPEndpoints) handleProbe(w http.ResponseWriter, r *http.Request) {
	if !requireMediaPost(w, r) {
		return
	}
	upload, err := readMediaUpload(w, r, h.workDir, "video", "file")
	if err != nil {
		writeMediaHTTPError(w, err)
		return
	}
	defer upload.Cleanup()
	meta, err := mediatools.ProbeVideo(r.Context(), upload.Path)
	if err != nil {
		writeMediaToolError(w, err)
		return
	}
	writeMediaJSON(w, http.StatusOK, meta)
}

func (h *mediaHTTPEndpoints) handleKeyframes(w http.ResponseWriter, r *http.Request) {
	if !requireMediaPost(w, r) {
		return
	}
	upload, err := readMediaUpload(w, r, h.workDir, "video", "file")
	if err != nil {
		writeMediaHTTPError(w, err)
		return
	}
	defer upload.Cleanup()
	maxFrames, err := mediaFormInt(r, "maxFrames")
	if err != nil {
		writeMediaHTTPError(w, err)
		return
	}
	threshold, err := mediaFormFloat(r, firstMediaFormValue(r, "threshold", "sceneThreshold"))
	if err != nil {
		writeMediaHTTPError(w, err)
		return
	}
	interval, err := mediaFormFloat(r, firstMediaFormValue(r, "interval", "intervalSeconds"))
	if err != nil {
		writeMediaHTTPError(w, err)
		return
	}
	opts := mediatools.KeyframeOptions{
		Mode:            strings.TrimSpace(r.FormValue("mode")),
		MaxFrames:       maxFrames,
		SceneThreshold:  threshold,
		IntervalSeconds: interval,
	}
	frames, err := mediatools.ExtractKeyframes(r.Context(), upload.Path, filepath.Join(upload.Dir, "frames"), opts)
	if err != nil {
		writeMediaToolError(w, err)
		return
	}
	response := mediaKeyframesResponse{Count: len(frames), Frames: make([]mediaKeyframePayload, 0, len(frames))}
	for index, frame := range frames {
		data, readErr := os.ReadFile(frame.Path)
		if readErr != nil {
			writeMediaJSONError(w, http.StatusInternalServerError, "media_processing_failed", "关键帧读取失败")
			return
		}
		response.Frames = append(response.Frames, mediaKeyframePayload{
			Index:      index,
			TimeMs:     frame.TimeMs,
			Width:      frame.Width,
			Height:     frame.Height,
			Size:       frame.Size,
			Mime:       frame.Mime,
			DataBase64: base64.StdEncoding.EncodeToString(data),
		})
	}
	writeMediaJSON(w, http.StatusOK, response)
}

func (h *mediaHTTPEndpoints) handleReframe(w http.ResponseWriter, r *http.Request) {
	if !requireMediaPost(w, r) {
		return
	}
	upload, err := readMediaUpload(w, r, h.workDir, "video", "file")
	if err != nil {
		writeMediaHTTPError(w, err)
		return
	}
	defer upload.Cleanup()
	width, err := mediaFormInt(r, "width")
	if err != nil {
		writeMediaHTTPError(w, err)
		return
	}
	height, err := mediaFormInt(r, "height")
	if err != nil {
		writeMediaHTTPError(w, err)
		return
	}
	if width < 0 || height < 0 {
		writeMediaJSONError(w, http.StatusBadRequest, "invalid_parameter", "目标尺寸不能为负数")
		return
	}
	outPath := filepath.Join(upload.Dir, "reframed.mp4")
	meta, err := mediatools.ReframeVideo(r.Context(), upload.Path, outPath, mediatools.ReframeOptions{
		Ratio:  strings.TrimSpace(r.FormValue("ratio")),
		Fit:    strings.TrimSpace(r.FormValue("fit")),
		Width:  width,
		Height: height,
	})
	if err != nil {
		writeMediaToolError(w, err)
		return
	}
	file, err := os.Open(outPath)
	if err != nil {
		writeMediaJSONError(w, http.StatusInternalServerError, "media_processing_failed", "画面重构图读取失败")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() <= 0 {
		writeMediaJSONError(w, http.StatusInternalServerError, "media_processing_failed", "画面重构图为空")
		return
	}
	_ = meta
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Content-Disposition", `inline; filename="reframed.mp4"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "reframed.mp4", time.Time{}, file)
}

func (h *mediaHTTPEndpoints) handleTranscribe(w http.ResponseWriter, r *http.Request) {
	if !requireMediaPost(w, r) {
		return
	}
	upload, err := readMediaUpload(w, r, h.workDir, "audio", "file")
	if err != nil {
		writeMediaHTTPError(w, err)
		return
	}
	defer upload.Cleanup()
	endpoint := strings.TrimSpace(r.FormValue("endpoint"))
	if endpoint == "" {
		endpoint = h.asrEndpoint
	}
	apiKey := strings.TrimSpace(r.FormValue("apiKey"))
	if apiKey == "" {
		apiKey = h.asrAPIKey
	}
	model := strings.TrimSpace(r.FormValue("model"))
	if model == "" {
		model = h.asrModel
	}
	file, err := os.Open(upload.Path)
	if err != nil {
		writeMediaJSONError(w, http.StatusInternalServerError, "media_processing_failed", "音频文件读取失败")
		return
	}
	defer file.Close()
	result, err := mediatools.TranscribeAudio(r.Context(), nil, mediatools.ASRConfig{
		Endpoint:       endpoint,
		APIKey:         apiKey,
		Model:          model,
		ResponseFormat: strings.TrimSpace(r.FormValue("responseFormat")),
		Language:       strings.TrimSpace(r.FormValue("language")),
		Prompt:         strings.TrimSpace(r.FormValue("prompt")),
	}, upload.FileName, file)
	if err != nil {
		writeMediaToolError(w, err)
		return
	}
	writeMediaJSON(w, http.StatusOK, result)
}

func firstMediaFormValue(r *http.Request, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(r.FormValue(key)); value != "" {
			return key
		}
	}
	return ""
}

func mediaFormInt(r *http.Request, key string) (int, error) {
	if key == "" {
		return 0, nil
	}
	raw := strings.TrimSpace(r.FormValue(key))
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, &mediaHTTPError{status: http.StatusBadRequest, code: "invalid_parameter", message: key + " 参数无效"}
	}
	return value, nil
}

func mediaFormFloat(r *http.Request, key string) (float64, error) {
	if key == "" {
		return 0, nil
	}
	raw := strings.TrimSpace(r.FormValue(key))
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, &mediaHTTPError{status: http.StatusBadRequest, code: "invalid_parameter", message: key + " 参数无效"}
	}
	return value, nil
}

func readMediaUpload(w http.ResponseWriter, r *http.Request, workDir string, fieldNames ...string) (*mediaUpload, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxMediaUploadBytes+maxMultipartOverheadBytes)
	if err := r.ParseMultipartForm(mediaMultipartMemory); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, &mediaHTTPError{status: http.StatusRequestEntityTooLarge, code: "payload_too_large", message: "上传内容超过 50MB 限制"}
		}
		return nil, &mediaHTTPError{status: http.StatusBadRequest, code: "invalid_multipart", message: "请求必须是有效的 multipart/form-data"}
	}
	form := r.MultipartForm
	fail := func(err error) (*mediaUpload, error) {
		if form != nil {
			_ = form.RemoveAll()
		}
		return nil, err
	}
	var header *multipart.FileHeader
	for _, field := range fieldNames {
		if files := form.File[field]; len(files) > 0 {
			header = files[0]
			break
		}
	}
	if header == nil {
		keys := make([]string, 0, len(form.File))
		for key := range form.File {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if files := form.File[key]; len(files) > 0 {
				header = files[0]
				break
			}
		}
	}
	if header == nil {
		return fail(&mediaHTTPError{status: http.StatusBadRequest, code: "missing_file", message: "缺少媒体文件"})
	}
	source, err := header.Open()
	if err != nil {
		return fail(&mediaHTTPError{status: http.StatusBadRequest, code: "invalid_multipart", message: "媒体文件读取失败"})
	}
	defer source.Close()
	if workDir == "" {
		workDir = os.TempDir()
	}
	dir, err := os.MkdirTemp(workDir, "media-req-*")
	if err != nil {
		return fail(&mediaHTTPError{status: http.StatusInternalServerError, code: "workdir_unavailable", message: "媒体工作目录不可用"})
	}
	upload := &mediaUpload{Dir: dir, FileName: header.Filename, form: form}
	path := filepath.Join(dir, "input"+mediaUploadExt(header.Filename))
	dst, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		upload.Cleanup()
		return nil, &mediaHTTPError{status: http.StatusInternalServerError, code: "workdir_unavailable", message: "媒体工作目录不可用"}
	}
	written, copyErr := io.Copy(dst, io.LimitReader(source, maxMediaUploadBytes+1))
	closeErr := dst.Close()
	if copyErr != nil || closeErr != nil {
		upload.Cleanup()
		return nil, &mediaHTTPError{status: http.StatusBadRequest, code: "upload_failed", message: "媒体文件上传失败"}
	}
	if written <= 0 {
		upload.Cleanup()
		return nil, &mediaHTTPError{status: http.StatusBadRequest, code: "empty_file", message: "媒体文件为空"}
	}
	if written > maxMediaUploadBytes {
		upload.Cleanup()
		return nil, &mediaHTTPError{status: http.StatusRequestEntityTooLarge, code: "payload_too_large", message: "上传内容超过 50MB 限制"}
	}
	upload.Path = path
	return upload, nil
}

func mediaUploadExt(name string) string {
	ext := strings.ToLower(filepath.Ext(filepath.Base(name)))
	if len(ext) < 2 || len(ext) > 9 {
		return ".bin"
	}
	for _, r := range ext[1:] {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return ".bin"
		}
	}
	return ext
}

func writeMediaJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeMediaJSONError(w http.ResponseWriter, status int, code, message string) {
	writeMediaJSON(w, status, mediaErrorPayload{Code: code, Message: message})
}

func writeMediaHTTPError(w http.ResponseWriter, err error) {
	var httpErr *mediaHTTPError
	if errors.As(err, &httpErr) {
		writeMediaJSONError(w, httpErr.status, httpErr.code, httpErr.message)
		return
	}
	writeMediaJSONError(w, http.StatusInternalServerError, "internal_error", "媒体 Worker 内部错误")
}

func writeMediaToolError(w http.ResponseWriter, err error) {
	switch {
	case err == nil:
		writeMediaJSONError(w, http.StatusInternalServerError, "internal_error", "媒体 Worker 内部错误")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeMediaJSONError(w, http.StatusRequestTimeout, "request_canceled", "媒体处理已取消或超时")
	case errors.Is(err, mediatools.ErrInvalidMedia), errors.Is(err, mediatools.ErrNoVideoTrack), errors.Is(err, mediatools.ErrNoAudioTrack):
		writeMediaJSONError(w, http.StatusBadRequest, "invalid_media", "媒体文件或参数无效")
	default:
		writeMediaJSONError(w, http.StatusInternalServerError, "media_processing_failed", "媒体处理失败")
	}
}
