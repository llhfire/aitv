package mediatools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func requireFFmpegTools(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
}

func synthesizeTestVideo(t *testing.T, sourceFilter string) string {
	t.Helper()
	requireFFmpegTools(t)
	out := filepath.Join(t.TempDir(), "input.mp4")
	baseArgs := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", sourceFilter,
	}
	attempts := [][]string{
		append(append([]string{}, baseArgs...), "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", out),
		append(append([]string{}, baseArgs...), "-c:v", "mpeg4", "-q:v", "5", out),
	}
	var lastErr error
	for _, args := range attempts {
		cmd := exec.Command("ffmpeg", args...)
		if output, err := cmd.CombinedOutput(); err != nil {
			lastErr = &ffmpegCommandError{output: string(output), err: err}
			continue
		}
		lastErr = nil
		break
	}
	if lastErr != nil {
		t.Fatalf("synthesize test video failed: %v", lastErr)
	}
	info, err := os.Stat(out)
	if err != nil || info.Size() <= 0 {
		t.Fatalf("synthesized video missing or empty: %v", err)
	}
	return out
}

type ffmpegCommandError struct {
	output string
	err    error
}

func (e *ffmpegCommandError) Error() string {
	return e.err.Error() + ": " + strings.TrimSpace(e.output)
}

func TestProbeVideoReadsSynthesizedMP4(t *testing.T) {
	video := synthesizeTestVideo(t, "testsrc=duration=2:size=320x180:rate=10")
	meta, err := ProbeVideo(context.Background(), video)
	if err != nil {
		t.Fatalf("ProbeVideo failed: %v", err)
	}
	if !meta.HasVideo || meta.Width != 320 || meta.Height != 180 {
		t.Fatalf("unexpected video dimensions: %+v", meta)
	}
	if meta.DurationSeconds < 1.5 || meta.DurationSeconds > 2.5 {
		t.Fatalf("unexpected duration: %+v", meta)
	}
	if meta.HasAudio {
		t.Fatalf("testsrc video should not have audio: %+v", meta)
	}
}

func TestExtractKeyframesIntervalAndSceneFallback(t *testing.T) {
	video := synthesizeTestVideo(t, "testsrc=duration=2:size=320x180:rate=10")
	intervalDir := t.TempDir()
	frames, err := ExtractKeyframes(context.Background(), video, intervalDir, KeyframeOptions{
		Mode:            "interval",
		MaxFrames:       4,
		IntervalSeconds: 0.5,
	})
	if err != nil {
		t.Fatalf("ExtractKeyframes(interval) failed: %v", err)
	}
	if len(frames) == 0 || len(frames) > 4 {
		t.Fatalf("expected 1..4 interval frames, got %d", len(frames))
	}
	for _, frame := range frames {
		if frame.Width != 320 || frame.Height != 180 || frame.Size <= 0 || frame.Mime != "image/jpeg" {
			t.Fatalf("unexpected frame metadata: %+v", frame)
		}
		if info, statErr := os.Stat(frame.Path); statErr != nil || info.Size() != frame.Size {
			t.Fatalf("frame file missing or size mismatch: %s (%v)", frame.Path, statErr)
		}
	}

	staticVideo := synthesizeTestVideo(t, "color=c=black:s=320x180:d=2:r=10")
	sceneDir := t.TempDir()
	sceneFrames, err := ExtractKeyframes(context.Background(), staticVideo, sceneDir, KeyframeOptions{
		Mode:            "scene",
		MaxFrames:       3,
		SceneThreshold:  0.2,
		IntervalSeconds: 0.5,
	})
	if err != nil {
		t.Fatalf("ExtractKeyframes(scene fallback) failed: %v", err)
	}
	if len(sceneFrames) == 0 || len(sceneFrames) > 3 {
		t.Fatalf("expected fallback interval frames, got %d", len(sceneFrames))
	}
	for _, frame := range sceneFrames {
		if frame.Width <= 0 || frame.Height <= 0 || frame.Size <= 0 {
			t.Fatalf("invalid fallback frame: %+v", frame)
		}
	}
}

func TestExtractKeyframesPreservesSparseCuts(t *testing.T) {
	video := synthesizeTestVideo(t, "color=black:s=320x180:r=10:d=4,drawbox=w=iw:h=ih:color=white:t=fill:enable='between(t,1,2.99)'")
	frames, err := ExtractKeyframes(context.Background(), video, t.TempDir(), KeyframeOptions{
		Mode: "scene", MaxFrames: 8, SceneThreshold: 0.2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2 || frames[0].TimeMs != 1000 || frames[1].TimeMs != 3000 {
		t.Fatalf("expected only the two scene changes at 1 s and 3 s, got %+v", frames)
	}
}

func TestNormalizeKeyframeOptionsClampsRanges(t *testing.T) {
	opts, err := normalizeKeyframeOptions(KeyframeOptions{
		Mode:            "scene",
		MaxFrames:       100,
		SceneThreshold:  9,
		IntervalSeconds: 0.01,
	})
	if err != nil {
		t.Fatal(err)
	}
	if opts.MaxFrames != 24 || opts.SceneThreshold != 0.95 || opts.IntervalSeconds != 0.5 {
		t.Fatalf("unexpected upper/lower clamp: %+v", opts)
	}
	opts, err = normalizeKeyframeOptions(KeyframeOptions{
		Mode:            "interval",
		MaxFrames:       -5,
		SceneThreshold:  0.001,
		IntervalSeconds: 999,
	})
	if err != nil {
		t.Fatal(err)
	}
	if opts.MaxFrames != 1 || opts.SceneThreshold != 0.05 || opts.IntervalSeconds != 60 {
		t.Fatalf("unexpected clamp: %+v", opts)
	}
	if _, err := normalizeKeyframeOptions(KeyframeOptions{Mode: "bogus"}); err == nil {
		t.Fatal("expected invalid mode to fail")
	}
}

func TestReframeVideoPortraitCropAndPadBlur(t *testing.T) {
	video := synthesizeTestVideo(t, "testsrc=duration=2:size=320x180:rate=10")
	cropOut := filepath.Join(t.TempDir(), "crop.mp4")
	cropMeta, err := ReframeVideo(context.Background(), video, cropOut, ReframeOptions{
		Ratio: "9:16",
		Fit:   "crop",
		Width: 360,
	})
	if err != nil {
		t.Fatalf("ReframeVideo(crop) failed: %v", err)
	}
	if !cropMeta.HasVideo || cropMeta.Width >= cropMeta.Height {
		t.Fatalf("expected portrait crop output, got %+v", cropMeta)
	}
	if cropMeta.Width != 360 || cropMeta.Height != 640 {
		t.Fatalf("unexpected crop dimensions: %+v", cropMeta)
	}

	blurOut := filepath.Join(t.TempDir(), "pad-blur.mp4")
	blurMeta, err := ReframeVideo(context.Background(), video, blurOut, ReframeOptions{
		Ratio: "9:16",
		Fit:   "pad_blur",
	})
	if err != nil {
		t.Fatalf("ReframeVideo(pad_blur) failed: %v", err)
	}
	if !blurMeta.HasVideo || blurMeta.Width >= blurMeta.Height {
		t.Fatalf("expected portrait pad_blur output, got %+v", blurMeta)
	}
	if blurMeta.Width%2 != 0 || blurMeta.Height%2 != 0 {
		t.Fatalf("expected even dimensions, got %+v", blurMeta)
	}
}

func TestTranscribeAudioMultipartVerboseJSONAndSRT(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/audio/transcriptions" {
			http.Error(w, "unexpected route", http.StatusNotFound)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			http.Error(w, "bad auth", http.StatusUnauthorized)
			return
		}
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			http.Error(w, "bad multipart", http.StatusBadRequest)
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "missing file", http.StatusBadRequest)
			return
		}
		defer file.Close()
		if header.Filename != "clip.wav" {
			http.Error(w, "bad filename", http.StatusBadRequest)
			return
		}
		data, _ := io.ReadAll(file)
		if string(data) != "fake-audio-bytes" {
			http.Error(w, "bad file content", http.StatusBadRequest)
			return
		}
		if r.FormValue("model") != "whisper-large-v3" || r.FormValue("response_format") != "verbose_json" || r.FormValue("language") != "zh" {
			http.Error(w, "bad fields", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"text":"你好世界","language":"zh","duration":1.5,"segments":[{"id":0,"start":0,"end":0.75,"text":"你好"},{"id":1,"start":0.75,"end":1.5,"text":"世界"}]}`))
	}))
	defer server.Close()

	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "1")
	result, err := TranscribeAudio(context.Background(), server.Client(), ASRConfig{
		Endpoint:       server.URL + "/v1/audio/transcriptions",
		APIKey:         "test" + "-key",
		Model:          "whisper-large-v3",
		ResponseFormat: "verbose_json",
		Language:       "zh",
	}, "clip.wav", strings.NewReader("fake-audio-bytes"))
	if err != nil {
		t.Fatalf("TranscribeAudio failed: %v", err)
	}
	if result.Text != "你好世界" || result.Language != "zh" || result.DurationSeconds != 1.5 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if len(result.Segments) != 2 || result.Segments[0].Text != "你好" || result.Segments[1].End != 1.5 {
		t.Fatalf("unexpected segments: %+v", result.Segments)
	}
	for _, want := range []string{"1\n00:00:00,000 --> 00:00:00,750\n你好", "2\n00:00:00,750 --> 00:00:01,500\n世界"} {
		if !strings.Contains(result.SRT, want) {
			t.Fatalf("SRT missing %q:\n%s", want, result.SRT)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("expected one upstream hit, got %d", hits.Load())
	}
}

func TestTranscribeAudioRejectsLoopbackWhenNotAllowed(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("should not be called"))
	}))
	defer server.Close()

	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "")
	secretKey := "sk-secret-should-not-leak"
	_, err := TranscribeAudio(context.Background(), server.Client(), ASRConfig{
		Endpoint: server.URL + "/v1/audio/transcriptions",
		APIKey:   secretKey,
	}, "clip.wav", strings.NewReader("fake-audio-bytes"))
	if err == nil {
		t.Fatal("expected loopback endpoint to be refused")
	}
	if hits.Load() != 0 {
		t.Fatalf("upstream should not be contacted, hits=%d", hits.Load())
	}
	if strings.Contains(err.Error(), server.URL) || strings.Contains(err.Error(), secretKey) || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("error leaked endpoint or key: %v", err)
	}
}

func TestTranscribeAudioQwenCompatibleChatCompletions(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/compatible-mode/v1/chat/completions" {
			http.Error(w, "unexpected route", http.StatusNotFound)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer qwen-asr-key" {
			http.Error(w, "bad auth", http.StatusUnauthorized)
			return
		}
		if got := r.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
			http.Error(w, "bad content type", http.StatusBadRequest)
			return
		}
		var payload struct {
			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Messages []struct {
				Role    string `json:"role"`
				Content []struct {
					Type       string `json:"type"`
					InputAudio struct {
						Data string `json:"data"`
					} `json:"input_audio"`
				} `json:"content"`
			} `json:"messages"`
			ExtraBody struct {
				ASROptions map[string]any `json:"asr_options"`
			} `json:"extra_body"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		if payload.Model != "qwen3-asr-flash" || payload.Stream ||
			len(payload.Messages) != 1 || payload.Messages[0].Role != "user" ||
			len(payload.Messages[0].Content) != 1 || payload.Messages[0].Content[0].Type != "input_audio" {
			http.Error(w, "bad payload shape", http.StatusBadRequest)
			return
		}
		wantAudio := "data:audio/wav;base64," + base64.StdEncoding.EncodeToString([]byte("fake-audio-bytes"))
		if payload.Messages[0].Content[0].InputAudio.Data != wantAudio {
			http.Error(w, "bad audio data url", http.StatusBadRequest)
			return
		}
		options := payload.ExtraBody.ASROptions
		if options["enable_itn"] != false || options["language"] != "zh" {
			http.Error(w, "bad asr options", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"你好，世界。"}}]}`))
	}))
	defer server.Close()

	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "1")
	result, err := TranscribeAudio(context.Background(), server.Client(), ASRConfig{
		Endpoint: server.URL + "/compatible-mode/v1",
		APIKey:   "qwen-asr-key",
		Model:    "qwen3-asr-flash",
		Language: "zh",
	}, "clip.wav", strings.NewReader("fake-audio-bytes"))
	if err != nil {
		t.Fatalf("TranscribeAudio(Qwen) failed: %v", err)
	}
	if result.Text != "你好，世界。" || result.Language != "zh" || len(result.Segments) != 1 || result.Segments[0].Text != "你好，世界。" {
		t.Fatalf("unexpected Qwen result: %+v", result)
	}
	if !strings.Contains(result.SRT, "1\n00:00:00,000 --> 00:00:01,000\n你好，世界。") {
		t.Fatalf("unexpected Qwen SRT: %q", result.SRT)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected one upstream hit, got %d", hits.Load())
	}
}

func TestQwenASRURLModelAndMIMEHelpers(t *testing.T) {
	parse := func(raw string) string {
		t.Helper()
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return resolveQwenASRChatURL(u)
	}
	for _, tc := range []struct{ raw, want string }{
		{"https://dashscope.example.test/compatible-mode/v1", "https://dashscope.example.test/compatible-mode/v1/chat/completions"},
		{"https://dashscope.example.test/v1/", "https://dashscope.example.test/v1/chat/completions"},
		{"https://dashscope.example.test/compatible-mode", "https://dashscope.example.test/compatible-mode/v1/chat/completions"},
		{"https://dashscope.example.test/v1/chat/completions", "https://dashscope.example.test/v1/chat/completions"},
		{"https://dashscope.example.test", "https://dashscope.example.test/v1/chat/completions"},
	} {
		if got := parse(tc.raw); got != tc.want {
			t.Fatalf("resolveQwenASRChatURL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	for model, want := range map[string]bool{
		"qwen3-asr-flash":         true,
		"Qwen-Audio-ASR":          true,
		"qwen3-tts-flash":         false,
		"whisper-1":               false,
		"fun-asr-flash-2026-06":   false,
		"qwen-audio-asr-realtime": true,
	} {
		if got := isQwenASRModel(model); got != want {
			t.Fatalf("isQwenASRModel(%q) = %v, want %v", model, got, want)
		}
	}
	for name, want := range map[string]string{
		"audio.wav":  "audio/wav",
		"audio.mp3":  "audio/mpeg",
		"audio.m4a":  "audio/mp4",
		"audio.ogg":  "audio/ogg",
		"audio.webm": "audio/wav",
	} {
		if got := qwenASRAudioMIME(name); got != want {
			t.Fatalf("qwenASRAudioMIME(%q) = %q, want %q", name, got, want)
		}
	}
}
