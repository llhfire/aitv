package oneclick

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func riskTestComposer(t *testing.T, path string) *TOSComposer {
	t.Helper()
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	store := newLongComposeStore()
	store.data["clip"] = longStored{data: payload}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	c, err := NewTOSComposer(store, dir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestReplicaRiskFrames(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	path := filepath.Join(t.TempDir(), "clip.mp4")
	// A patch on the edge turns, disappears, and reappears. Ignore all
	// action after the last retained frame.
	runFFmpegFixture(t, ffmpeg, "-f", "lavfi", "-i", "color=gray:s=160x160:r=30:d=4",
		"-vf", "drawbox=x=0:y=120:w=32:h=40:color=red:t=fill:enable='between(n,0,2)',drawbox=x=0:y=120:w=32:h=40:color=blue:t=fill:enable='between(n,3,25)+gte(n,58)',drawgrid=w=8:h=8:t=2:c=black:enable='gte(n,90)'", "-c:v", "libx264", path)
	c := riskTestComposer(t, path)
	got, err := c.ReplicaRiskFrames(t.Context(), "user-a", "job", "clip", 90, 5)
	if err != nil || !slices.Equal(got, []int{0, 3, 26, 58, 89}) {
		t.Fatalf("frames=%v err=%v", got, err)
	}
	got, err = c.ReplicaRiskFrames(t.Context(), "user-a", "job", "clip", 3, 6)
	if err != nil || !slices.Equal(got, []int{0, 1, 2}) {
		t.Fatalf("short frames=%v err=%v", got, err)
	}
	for _, tc := range []struct {
		owner    string
		n, limit int
	}{{"other", 90, 5}, {"user-a", 121, 5}, {"user-a", 90, 1}, {"user-a", 90, 7}, {"user-a", 1, 2}} {
		if _, err := c.ReplicaRiskFrames(t.Context(), tc.owner, "job", "clip", tc.n, tc.limit); err == nil {
			t.Fatalf("accepted %+v", tc)
		}
	}
}

func TestReplicaRiskFramesQuietAndFlash(t *testing.T) {
	raw := make([]byte, 81*riskBytes)
	if got := chooseRiskFrames(raw, 5); !slices.Equal(got, []int{0, 20, 40, 60, 80}) {
		t.Fatalf("quiet clip %v", got)
	}
	for i := 0; i < riskBytes; i += 3 {
		raw[37*riskBytes+i] = 128
	}
	if got := chooseRiskFrames(raw, 3); !slices.Equal(got, []int{0, 37, 80}) {
		t.Fatalf("one-frame color change %v", got)
	}
}

func TestReplicaRiskFramesLocalClips(t *testing.T) {
	dir := os.Getenv("REPLICA_RISK_SAMPLE_DIR")
	if dir == "" {
		t.Skip("set REPLICA_RISK_SAMPLE_DIR to the local source clips")
	}
	requireFFmpeg(t)
	for _, tc := range []struct {
		name  string
		w     EditWindow
		event EditWindow
	}{
		{"01b", EditWindow{49, 126}, EditWindow{1, 4}},  // turning the case
		{"08b", EditWindow{0, 132}, EditWindow{66, 80}}, // puff on cheek
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := riskTestComposer(t, filepath.Join(dir, tc.name, "原片测试段.mp4"))
			n := tc.w.EndFrame - tc.w.StartFrame
			ids, err := c.SplitReplicaWindows(t.Context(), "user-a", "job", "clip", []int{replicaVideoSeconds(n)}, [][]EditWindow{{tc.w}})
			if err != nil {
				t.Fatal(err)
			}
			id, _, err := c.CleanReplicaCaptions(t.Context(), "user-a", "job", ids[0], n)
			if err != nil {
				t.Fatal(err)
			}
			got, err := c.ReplicaRiskFrames(t.Context(), "user-a", "job", id, n, 6)
			if err != nil || len(got) != 6 || got[0] != 0 || got[5] != n-1 || !slices.IsSorted(got) || len(slices.Compact(got)) != 6 {
				t.Fatalf("frames=%v err=%v", got, err)
			}
			t.Logf("risk frames %v", got)
			if !slices.ContainsFunc(got, func(i int) bool {
				return tc.event.StartFrame <= i && i < tc.event.EndFrame
			}) {
				t.Fatalf("no sample from %v", tc.event)
			}
		})
	}
}
