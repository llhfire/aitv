package oneclick

import (
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestReplicaCutsKeepIsolatedChangesAndRejectShake(t *testing.T) {
	got := mergeReplicaCuts([]int64{100, 2100, 2180, 3960}, []int64{100, 250, 933, 2100, 2180, 2360, 3000, 3170, 3960}, 4000)
	if !slices.Equal(got, []int64{100, 933, 2100, 2180, 3960}) {
		t.Fatal(got)
	}
}

func TestReplicaLowContrastCutFromVideo(t *testing.T) {
	ffmpeg, err := resolveEditHitFFmpeg()
	if err != nil {
		t.Skip(err)
	}
	path := filepath.Join(t.TempDir(), "contrast.mp4")
	// Two shots with a 25-level luminance change, below the usual score of 0.30.
	out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=black:s=160x160:r=30:d=2", "-vf", "lutyuv=y=100,drawbox=c=0x808080:t=fill:enable='gte(n,30)'", "-pix_fmt", "yuv420p", "-c:v", "libx264", path).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for _, enhanced := range []bool{false, true} {
		cuts, err := detectSourceCuts(context.Background(), path, 2, enhanced)
		if err != nil || enhanced && !slices.Equal(cuts, []int{30}) || !enhanced && len(cuts) != 0 {
			t.Fatalf("enhanced=%t cuts=%v err=%v", enhanced, cuts, err)
		}
	}
}
