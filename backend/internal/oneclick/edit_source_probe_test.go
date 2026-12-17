package oneclick

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"infinite-canvas/backend/internal/model"
)

type probeTOS struct {
	fakeTOS
	data  []byte
	owner string
}

func (s *probeTOS) OpenStream(_ context.Context, owner, id string, max int64) (*model.Resource, io.ReadCloser, int64, error) {
	if owner != s.owner || id != "video-a" || int64(len(s.data)) > max {
		return nil, nil, 0, errors.New("not found")
	}
	// Lying client metadata must not influence validation.
	res := &model.Resource{ID: id, UserID: owner, Kind: "video", Status: model.ResourceStatusReady, MimeType: "video/mp4", Size: int64(len(s.data)), Width: 1920, Height: 1080, DurationMs: 4000}
	return res, io.NopCloser(bytes.NewReader(s.data)), int64(len(s.data)), nil
}
func TestEditSourceProbesActualOwnerScopedBytes(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe unavailable")
	}
	for _, tc := range []struct {
		name, size, duration string
		valid                bool
	}{
		{"valid", "160x90", "4", true},
		{"fractional", "160x90", "4.5", false},
		{"unsupported ratio", "160x100", "4", false},
		{"too short", "160x90", "3", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "test.mp4")
			cmd := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=size="+tc.size+":rate=24:color=black", "-t", tc.duration, "-c:v", "mpeg4", "-y", path)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("fixture: %v %s", err, out)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			assets := TOSVideoAssets{Store: &probeTOS{data: data, owner: "user-a"}}
			err = assets.ValidateEditSource(context.Background(), "user-a", "video-a")
			if (err == nil) != tc.valid {
				t.Fatalf("expected valid %v, err %v", tc.valid, err)
			}
			if err := assets.ValidateEditSource(context.Background(), "user-b", "video-a"); err == nil {
				t.Fatal("foreign video accepted")
			}
			if err := assets.ValidateReferenceSource(context.Background(), "user-a", "video-a"); err != nil {
				t.Fatal("valid reference source rejected", err)
			}
			if err := assets.ValidateReferenceSource(context.Background(), "user-b", "video-a"); err == nil {
				t.Fatal("foreign reference accepted")
			}
		})
	}
}
