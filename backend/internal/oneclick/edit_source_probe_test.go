package oneclick

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/model"
)

type probeFixture struct {
	resource *model.Resource
	data     []byte
}

type probeStore struct {
	fixtures map[string]probeFixture
}

func (s *probeStore) LookupResource(_ context.Context, owner, id string) (*model.Resource, error) {
	f, ok := s.fixtures[id]
	if !ok || f.resource.UserID != owner {
		return nil, errors.New("not found")
	}
	copy := *f.resource
	return &copy, nil
}

func (s *probeStore) OpenStream(_ context.Context, owner, id string, max int64) (*model.Resource, io.ReadCloser, int64, error) {
	f, ok := s.fixtures[id]
	if !ok || f.resource.UserID != owner || int64(len(f.data)) > max {
		return nil, nil, 0, errors.New("not found")
	}
	copy := *f.resource
	return &copy, io.NopCloser(bytes.NewReader(f.data)), int64(len(f.data)), nil
}

func (s *probeStore) PresignDownloadURL(context.Context, string, string, string) (*model.Resource, string, error) {
	return nil, "", errors.New("unused")
}

func (s *probeStore) StoreStream(context.Context, string, string, string, string, int64, int, int, int64, io.Reader, *string) (*model.Resource, bool, error) {
	return nil, false, errors.New("unused")
}

func requireFFmpeg(t *testing.T) (string, string) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe unavailable")
	}
	return ffmpeg, ffprobe
}

func makeVideoFixture(t *testing.T, ffmpeg, dir, name, size, duration string) []byte {
	t.Helper()
	path := filepath.Join(dir, name+".mp4")
	out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=size="+size+":rate=10:color=black", "-t", duration, "-c:v", "mpeg4", "-pix_fmt", "yuv420p", "-y", path).CombinedOutput()
	if err != nil {
		t.Fatalf("video fixture %s: %v %s", name, err, out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func makeAudioFixture(t *testing.T, ffmpeg, dir, name, duration string) []byte {
	t.Helper()
	path := filepath.Join(dir, name+".wav")
	out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=16000:duration="+duration, "-c:a", "pcm_s16le", "-y", path).CombinedOutput()
	if err != nil {
		t.Fatalf("audio fixture %s: %v %s", name, err, out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func addProbeResource(store *probeStore, owner, id, kind, mime string, data []byte) {
	size := int64(len(data))
	if kind == "image" {
		size = 123
		data = nil
	}
	store.fixtures[id] = probeFixture{
		resource: &model.Resource{ID: id, UserID: owner, Kind: kind, Status: model.ResourceStatusReady, MimeType: mime, Size: size},
		data:     data,
	}
}

func TestEditInputProbesDurationRatioAndOptionalReferences(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	dir := t.TempDir()
	store := &probeStore{fixtures: map[string]probeFixture{}}
	addProbeResource(store, "user-a", "video-4", "video", "video/mp4", makeVideoFixture(t, ffmpeg, dir, "v4", "160x90", "4"))
	addProbeResource(store, "user-a", "video-4-5", "video", "video/mp4", makeVideoFixture(t, ffmpeg, dir, "v45", "160x90", "4.5"))
	addProbeResource(store, "user-a", "video-16", "video", "video/mp4", makeVideoFixture(t, ffmpeg, dir, "v16", "160x90", "16"))
	addProbeResource(store, "user-a", "video-16-5", "video", "video/mp4", makeVideoFixture(t, ffmpeg, dir, "v165", "160x90", "16.5"))
	addProbeResource(store, "user-a", "video-3", "video", "video/mp4", makeVideoFixture(t, ffmpeg, dir, "v3", "160x90", "3"))
	addProbeResource(store, "user-a", "video-31", "video", "video/mp4", makeVideoFixture(t, ffmpeg, dir, "v31", "160x90", "31"))
	addProbeResource(store, "user-a", "video-181", "video", "video/mp4", makeVideoFixture(t, ffmpeg, dir, "v181", "160x90", "181"))
	addProbeResource(store, "user-a", "video-bad-ratio", "video", "video/mp4", makeVideoFixture(t, ffmpeg, dir, "vbad", "160x100", "4"))
	addProbeResource(store, "user-a", "image-1", "image", "image/png", []byte{1})
	addProbeResource(store, "user-a", "audio-10", "audio", "audio/wav", makeAudioFixture(t, ffmpeg, dir, "a10", "10"))
	addProbeResource(store, "user-a", "audio-6", "audio", "audio/wav", makeAudioFixture(t, ffmpeg, dir, "a6", "6"))
	addProbeResource(store, "user-a", "audio-4", "audio", "audio/wav", makeAudioFixture(t, ffmpeg, dir, "a4", "4"))
	assets := TOSVideoAssets{Store: store}
	ctx := context.Background()

	cases := []struct {
		name      string
		source    string
		images    []string
		audios    []string
		wantError string
	}{
		{name: "source only whole", source: "video-4"},
		{name: "source only fractional in video_edit range", source: "video-4-5"},
		{name: "source only long whole", source: "video-16"},
		{name: "fractional with image rejected", source: "video-4-5", images: []string{"image-1"}, wantError: "整秒"},
		{name: "fractional with audio rejected", source: "video-4-5", audios: []string{"audio-4"}, wantError: "整秒"},
		{name: "long fractional rejected", source: "video-16-5", wantError: "整秒"},
		{name: "too short rejected", source: "video-3", wantError: "4 至 180 秒"},
		{name: "long whole source accepted", source: "video-31"},
		{name: "too long rejected", source: "video-181", wantError: "4 至 180 秒"},
		{name: "unsupported ratio rejected", source: "video-bad-ratio", wantError: "画幅"},
		{name: "audio total at limit allowed", source: "video-4", audios: []string{"audio-10", "audio-4"}},
		{name: "audio total over limit rejected", source: "video-4", audios: []string{"audio-10", "audio-6"}, wantError: "15 秒"},
		{name: "whole source with image and audio allowed", source: "video-4", images: []string{"image-1"}, audios: []string{"audio-4"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := assets.ValidateEditInput(ctx, "user-a", tc.source, tc.images, tc.audios)
			if tc.wantError == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("err = %v, want substring %q", err, tc.wantError)
			}
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("edit validation must classify as ErrInvalid: %v", err)
			}
		})
	}
	if duration, err := assets.ValidateEditWithDuration(ctx, "user-a", "video-16-5", []string{"image-1"}, nil); err != nil || duration != 16.5 {
		t.Fatalf("hit planner requires the unrounded video duration: %v, %v", duration, err)
	}
	if err := assets.ValidateEditInput(ctx, "user-b", "video-4", nil, nil); err == nil {
		t.Fatal("foreign owner accepted")
	}
	if err := assets.ValidateEditInput(ctx, "user-a", "video-4", []string{"missing-image"}, nil); err == nil {
		t.Fatal("missing image accepted")
	}
}

func TestReferenceSourceRejectsUnsupportedRotation(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	dir := t.TempDir()
	original, rotated := filepath.Join(dir, "source.mp4"), filepath.Join(dir, "rotated.mp4")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=size=160x90:rate=24:color=black", "-t", "4", "-c:v", "mpeg4", "-y", original).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, out)
	}
	if out, err := exec.Command(ffmpeg, "-v", "error", "-i", original, "-c", "copy", "-metadata:s:v:0", "rotate=45", "-y", rotated).CombinedOutput(); err != nil {
		t.Fatalf("rotation fixture: %v %s", err, out)
	}
	probe, err := exec.Command("ffprobe", "-v", "error", "-show_streams", "-of", "json", rotated).Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(probe), `"rotation"`) {
		t.Skip("ffmpeg did not write the rotation fixture")
	}
	data, err := os.ReadFile(rotated)
	if err != nil {
		t.Fatal(err)
	}
	store := &probeStore{fixtures: map[string]probeFixture{
		"video-a": {resource: &model.Resource{ID: "video-a", UserID: "user-a", Kind: "video", Status: model.ResourceStatusReady, MimeType: "video/mp4", Size: int64(len(data))}, data: data},
	}}
	assets := TOSVideoAssets{Store: store}
	if err := assets.ValidateReferenceSource(context.Background(), "user-a", "video-a"); err == nil || err.Error() != "视频旋转角度不支持" {
		t.Fatalf("expected unsupported rotation error, got %v", err)
	}
}
