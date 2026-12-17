package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/mediatools"
)

const testMediaWorkerToken = "unit-test-worker-token"

func requireWorkerFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
}

func synthesizeWorkerVideo(t *testing.T) []byte {
	t.Helper()
	requireWorkerFFmpeg(t)
	out := filepath.Join(t.TempDir(), "worker-input.mp4")
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=duration=2:size=320x180:rate=10",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		out,
	}
	if output, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("synthesize worker video failed: %v: %s", err, output)
	}
	data, err := os.ReadFile(out)
	if err != nil || len(data) == 0 {
		t.Fatalf("read synthesized video: %v", err)
	}
	return data
}

func doMediaMultipart(t *testing.T, endpoint, token string, fields map[string]string, fileField, fileName string, fileData []byte) *http.Response {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if fileField != "" {
		part, err := writer.CreateFormFile(fileField, fileName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(fileData); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestMediaHTTPHealthzAndAuthRejection(t *testing.T) {
	if _, err := newMediaHTTPHandler(mediaHTTPConfig{Token: ""}); err == nil {
		t.Fatal("empty token must fail closed")
	}
	handler, err := newMediaHTTPHandler(mediaHTTPConfig{
		Token:       testMediaWorkerToken,
		Concurrency: 99,
		WorkDir:     t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	resp, err := http.Get(server.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz status = %d", resp.StatusCode)
	}
	var health mediaHealthResponse
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		t.Fatalf("decode healthz: %v", err)
	}
	if !health.OK {
		t.Fatalf("healthz ok=false: %+v", health)
	}
	if _, err := exec.LookPath("ffmpeg"); err == nil && !health.FFmpeg {
		t.Fatalf("expected ffmpeg=true on host with ffmpeg: %+v", health)
	}

	resp = doMediaMultipart(t, server.URL+"/v1/probe", "", nil, "video", "input.mp4", []byte("x"))
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token status = %d, want 401", resp.StatusCode)
	}

	resp = doMediaMultipart(t, server.URL+"/v1/probe", "wrong-token", nil, "video", "input.mp4", []byte("x"))
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %d, want 401", resp.StatusCode)
	}
}

func TestMediaHTTPModeDetection(t *testing.T) {
	lookup := func(values map[string]string) func(string) string {
		return func(key string) string { return values[key] }
	}
	if !mediaHTTPModeRequested([]string{"-media-http"}, lookup(nil)) {
		t.Fatal("expected -media-http flag to enable HTTP mode")
	}
	if !mediaHTTPModeRequested(nil, lookup(map[string]string{"MEDIA_WORKER_TOKEN": "tok"})) {
		t.Fatal("expected isolated token-only environment to enable HTTP mode")
	}
	if mediaHTTPModeRequested(nil, lookup(map[string]string{"MEDIA_WORKER_TOKEN": "tok", "DATABASE_URL": "postgres://db"})) {
		t.Fatal("queue environment with database must not switch to HTTP mode")
	}
	if !mediaHTTPModeRequested(nil, lookup(map[string]string{"MEDIA_WORKER_MODE": "http"})) {
		t.Fatal("expected MEDIA_WORKER_MODE=http to enable HTTP mode")
	}
	if normalizeMediaConcurrency(0) != defaultMediaConcurrency || normalizeMediaConcurrency(99) != maxMediaConcurrency {
		t.Fatal("unexpected concurrency clamping")
	}
}

func TestMediaHTTPProbeKeyframesAndReframeRoundtrip(t *testing.T) {
	video := synthesizeWorkerVideo(t)
	handler, err := newMediaHTTPHandler(mediaHTTPConfig{
		Token:       testMediaWorkerToken,
		Concurrency: 2,
		WorkDir:     t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	resp := doMediaMultipart(t, server.URL+"/v1/probe", testMediaWorkerToken, nil, "video", "input.mp4", video)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("probe status = %d body=%s", resp.StatusCode, body)
	}
	var meta mediatools.VideoMeta
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		t.Fatalf("decode probe: %v", err)
	}
	if !meta.HasVideo || meta.Width != 320 || meta.Height != 180 {
		t.Fatalf("unexpected probe metadata: %+v", meta)
	}

	resp = doMediaMultipart(t, server.URL+"/v1/keyframes", testMediaWorkerToken, map[string]string{
		"mode":      "interval",
		"maxFrames": "2",
		"interval":  "0.5",
	}, "video", "input.mp4", video)
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("keyframes status = %d body=%s", resp.StatusCode, body)
	}
	var keyframes mediaKeyframesResponse
	if err := json.NewDecoder(resp.Body).Decode(&keyframes); err != nil {
		resp.Body.Close()
		t.Fatalf("decode keyframes: %v", err)
	}
	resp.Body.Close()
	if keyframes.Count == 0 || keyframes.Count > 2 || len(keyframes.Frames) != keyframes.Count {
		t.Fatalf("unexpected keyframes response: count=%d frames=%d", keyframes.Count, len(keyframes.Frames))
	}
	firstBytes, err := base64.StdEncoding.DecodeString(keyframes.Frames[0].DataBase64)
	if err != nil || len(firstBytes) == 0 || len(firstBytes) != int(keyframes.Frames[0].Size) {
		t.Fatalf("invalid keyframe payload: len=%d size=%d err=%v", len(firstBytes), keyframes.Frames[0].Size, err)
	}
	if !bytes.HasPrefix(firstBytes, []byte{0xff, 0xd8}) {
		t.Fatal("expected JPEG keyframe payload")
	}

	resp = doMediaMultipart(t, server.URL+"/v1/reframe", testMediaWorkerToken, map[string]string{
		"ratio": "9:16",
		"fit":   "crop",
		"width": "240",
	}, "video", "input.mp4", video)
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("reframe status = %d body=%s", resp.StatusCode, body)
	}
	if contentType := resp.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "video/mp4") {
		resp.Body.Close()
		t.Fatalf("reframe content-type = %q", contentType)
	}
	reframed, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || len(reframed) == 0 {
		t.Fatalf("read reframed video: len=%d err=%v", len(reframed), err)
	}
	outPath := filepath.Join(t.TempDir(), "reframed.mp4")
	if err := os.WriteFile(outPath, reframed, 0o600); err != nil {
		t.Fatal(err)
	}
	outMeta, err := mediatools.ProbeVideo(context.Background(), outPath)
	if err != nil {
		t.Fatalf("probe reframed output: %v", err)
	}
	if !outMeta.HasVideo || outMeta.Width >= outMeta.Height {
		t.Fatalf("expected portrait reframed output, got %+v", outMeta)
	}

	resp = doMediaMultipart(t, server.URL+"/v1/reframe", testMediaWorkerToken, map[string]string{
		"ratio": "not-a-ratio",
		"fit":   "crop",
	}, "video", "input.mp4", video)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid ratio status = %d, want 400", resp.StatusCode)
	}
}
