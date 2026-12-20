package oneclick

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestProtectEdit(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s unavailable", tool)
		}
	}
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	store := newLongComposeStore()
	c, err := NewTOSComposer(store, dir)
	if err != nil {
		t.Fatal(err)
	}
	fixture := func(id, video string, frames int) {
		path := filepath.Join(dir, id+".mp4")
		runFFmpegFixture(t, c.ffmpeg, "-f", "lavfi", "-i", video, "-frames:v", fmt.Sprint(frames),
			"-c:v", "libx264", "-pix_fmt", "yuv420p", "-crf", "0", "-preset", "ultrafast", path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		store.data[id] = longStored{data: data}
	}
	fixture("source", "color=red:s=160x96:r=30", 60)
	fixture("candidate", "color=blue:s=80x48:r=30", 45)
	fixture("tracked", "color=green:s=80x48:r=30,drawbox=0:0:iw:ih:yellow:t=fill:enable='gte(n,60)'", 90)
	fixture("mask", "color=black:s=80x48:r=30,drawbox=iw/2:0:iw/2:ih:white:t=fill:enable='gte(n,31)'", 83)
	fixture("short", "color=white:s=80x48:r=30", 25)

	protect := func(candidate, mask string, full bool) string {
		t.Helper()
		id, err := c.ProtectEdit(ctx, "user-a", "job", "source", candidate, mask, 1, 3, full)
		if err != nil {
			t.Fatalf("protect %s with %s: %v", candidate, mask, err)
		}
		return id
	}
	const w, h = 160, 96
	pixels := func(id string) func(int, int, [3]byte) {
		t.Helper()
		item := store.data[id]
		if item.width != w || item.height != h || item.durationMs != 2000 {
			t.Fatalf("unexpected stored dimensions or duration %dx%d %d", item.width, item.height, item.durationMs)
		}
		path := filepath.Join(dir, id+".mp4")
		if err := os.WriteFile(path, item.data, 0600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(c.ffmpeg, "-v", "error", "-i", path, "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
		if err != nil || len(out) != 60*w*h*3 {
			t.Fatalf("protected frame count: %v bytes %d", err, len(out))
		}
		return func(frame, x int, want [3]byte) {
			t.Helper()
			i := ((frame*h+h/2)*w + x) * 3
			got := [3]byte(out[i : i+3])
			for j, v := range want {
				d := int(v) - int(got[j])
				if d < -8 || d > 8 {
					t.Fatalf("frame %d x %d got %v want %v", frame, x, got, want)
				}
			}
		}
	}
	red, blue := [3]byte{255, 0, 0}, [3]byte{0, 0, 255}
	green, yellow := [3]byte{0, 128, 0}, [3]byte{255, 255, 0}
	clip := protect("candidate", "mask", false)
	if protect("candidate", "mask", false) != clip {
		t.Fatal("retry did not reuse protected resource")
	}
	check := pixels(clip)
	check(0, 120, red)
	check(1, 120, blue)
	check(1, 40, red)
	check(44, 120, blue)
	check(45, 120, red) // short candidate must never freeze
	tracked := protect("tracked", "mask", true)
	if tracked == clip {
		t.Fatal("protected resources collided")
	}
	check = pixels(tracked)
	check(29, 120, green)
	check(30, 120, yellow)
	check(30, 40, red)
	check(52, 120, yellow)
	check(53, 120, red) // after the mask ends, restore the original
	check(59, 120, red)
	pixels(protect("tracked", "short", true))(1, 120, red)
	pixels(protect("short", "mask", true))(1, 120, red)
	if _, err := c.ProtectEdit(ctx, "user-b", "job", "source", "candidate", "mask", 1, 3, false); err == nil {
		t.Fatal("accepted cross-owner resources")
	}
	if _, err := c.ProtectEdit(ctx, "user-a", "job", "source", "candidate", "mask", 3, 2, false); !errors.Is(err, ErrInvalid) {
		t.Fatal("accepted invalid range")
	}
}
