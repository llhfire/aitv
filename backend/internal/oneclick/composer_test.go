package oneclick

import (
	"bytes"
	"context"
	"errors"
	"infinite-canvas/backend/internal/model"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

type composeFake struct {
	inputs map[string][]byte
	output []byte
	key    string
}

func (f *composeFake) OpenStream(_ context.Context, owner, id string, max int64) (*model.Resource, io.ReadCloser, int64, error) {
	b, ok := f.inputs[id]
	if !ok || owner != "user-a" || int64(len(b)) > max {
		return nil, nil, 0, errors.New("not found")
	}
	return &model.Resource{ID: id, UserID: owner, Kind: "video", Status: model.ResourceStatusReady, Size: int64(len(b))}, io.NopCloser(bytes.NewReader(b)), int64(len(b)), nil
}
func (f *composeFake) StoreStream(_ context.Context, owner, kind, name, mime string, size int64, _, _ int, _ int64, body io.Reader, key *string) (*model.Resource, bool, error) {
	if owner != "user-a" || kind != "video" || mime != "video/mp4" {
		return nil, false, errors.New("invalid")
	}
	f.output, _ = io.ReadAll(body)
	f.key = *key
	if int64(len(f.output)) != size {
		return nil, false, errors.New("bad size")
	}
	return &model.Resource{ID: "result-video", UserID: owner, Kind: kind, Status: model.ResourceStatusReady, Size: size}, true, nil
}
func TestTOSComposerUsesOwnedInputsAndRealFFmpeg(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err = exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
	temp := t.TempDir()
	if err = os.Chmod(temp, 0700); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(temp, "fixture.mp4")
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-f", "lavfi", "-i", "color=c=red:s=64x64:r=10", "-t", "0.4", "-c:v", "libx264", "-pix_fmt", "yuv420p", fixture)
	if err = cmd.Run(); err != nil {
		t.Skip("ffmpeg encoding unavailable")
	}
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	store := &composeFake{inputs: map[string][]byte{"clip-a": data, "clip-b": data}}
	composer, err := NewTOSComposer(store, temp)
	if err != nil {
		t.Fatal(err)
	}
	id, err := composer.Compose(context.Background(), "user-a", "job-one", []string{"clip-a", "clip-b"}, "1:1")
	if err != nil {
		t.Fatal(err)
	}
	if id != "result-video" || len(store.output) < 12 || string(store.output[4:8]) != "ftyp" || len(store.key) != 64 {
		t.Fatal("invalid output")
	}
	if _, err = composer.Compose(context.Background(), "user-b", "job-two", []string{"clip-a"}, "1:1"); err == nil {
		t.Fatal("foreign input allowed")
	}
	if _, err = composer.Compose(context.Background(), "user-a", "job-three", []string{"../clip-a"}, "1:1"); err == nil {
		t.Fatal("path input allowed")
	}
}
