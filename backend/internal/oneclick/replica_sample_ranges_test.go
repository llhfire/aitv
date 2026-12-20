package oneclick

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestShortReplicaSamplingBounds(t *testing.T) {
	for count := 4 * editFPS; count <= 12*editFPS; count++ {
		frames, _ := speechSamples(float64(count)/editFPS, editFPS, (count+editFPS-1)/editFPS)
		if len(frames) > editHitMaxFrames || len(frames) < count/10 || frames[0] > 4 || frames[len(frames)-1] < count-5 {
			t.Fatalf("bad samples for %d frames: %v", count, frames)
		}
		for i := 1; i < len(frames); i++ {
			if d := frames[i] - frames[i-1]; d < 1 || d > 8 {
				t.Fatalf("bad spacing %v", frames)
			}
		}
	}
	frames, _ := speechSamples(946.0/editFPS, editFPS, 32)
	if len(frames) != 32 || frames[0] != 14 || frames[1] != 44 || frames[31] != 937 {
		t.Fatalf("long replica cadence changed: %v", frames)
	}
	// An unobserved two-frame shot between two hit samples cannot become a
	// third paid take. An intervening negative sample also stays untouched.
	hit := EditHitPlan{ShotFrames: []int{29, 31}, Samples: []replicaHitSample{{18, false}, {25, true}, {33, true}, {40, false}, {47, true}}}
	if got := sampledReplicaWindows(hit, 53); !slices.Equal(got, []EditWindow{{21, 29}, {31, 36}, {43, 53}}) {
		t.Fatalf("unexpected cross-second ranges %v", got)
	}
}

// Exercise real FFmpeg samples. A red square first appears on frame 21,
// and stays visible across a hard cut on frame 49.
func TestShortReplicaEntryAndCut(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "entry.mp4")
	filter := "drawbox=c=white:t=fill:enable='gte(n,49)',drawbox=x=60:y=60:w=40:h=40:c=red:t=fill:enable='gte(n,21)'"
	out, err := exec.Command(ffmpeg, "-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=black:s=160x160:r=30:d=4.2", "-vf", filter, "-c:v", "libx264", file).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	ordinary, err := extractEditHitFrames(ctx, file, t.TempDir(), 4.2, false)
	if err != nil || len(ordinary) != 5 {
		t.Fatalf("ordinary samples %d: %v", len(ordinary), err)
	}
	verifyShortReplica(t, file, 126, []EditWindow{{21, 49}, {49, 126}}, func(sample editHitFrame) bool {
		b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sample.Data, "data:image/jpeg;base64,"))
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		r, g, _, _ := img.At(80, 80).RGBA()
		isRed := r > 50000 && g < 10000
		if isRed != (sample.SourceFrame >= 21) {
			t.Fatalf("mislabelled frame %d", sample.SourceFrame)
		}
		return isRed
	})
}

// Optional local clips. Use the original cuts and sampled frames with
// manually labelled product presence; no remote vision calls are made.
func TestShortReplicaLocalClips(t *testing.T) {
	dir := os.Getenv("REPLICA_SAMPLE_DIR")
	if dir == "" {
		t.Skip("set REPLICA_SAMPLE_DIR to the three local clip directories")
	}
	for _, tc := range []struct {
		name   string
		frames int
		want   []EditWindow
	}{
		{"01b", 126, []EditWindow{{21, 49}, {49, 126}}},
		{"06a", 121, []EditWindow{{43, 81}}},
		{"06b", 147, []EditWindow{{42, 100}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			verifyShortReplica(t, filepath.Join(dir, tc.name, "原片测试段.mp4"), tc.frames, tc.want, func(sample editHitFrame) bool {
				for _, w := range tc.want {
					if sample.SourceFrame >= w.StartFrame && sample.SourceFrame < w.EndFrame {
						return true
					}
				}
				return false
			})
		})
	}
}

type shortReplicaPlanner struct{ hit EditHitPlan }

func (p shortReplicaPlanner) PlanHits(context.Context, EditHitRequest) (EditHitPlan, error) {
	return p.hit, nil
}

func verifyShortReplica(t *testing.T, file string, count int, want []EditWindow, classify func(editHitFrame) bool) {
	t.Helper()
	ctx := context.Background()
	duration := float64(count) / editFPS
	samples, err := extractEditHitFrames(ctx, file, t.TempDir(), duration, true)
	if err != nil {
		t.Fatal(err)
	}
	var results []hitFrameResult
	for _, sample := range samples {
		results = append(results, hitFrameResult{Index: sample.Index, Hit: classify(sample)})
	}
	hit := shortReplicaHits(results, samples, duration)
	hit.ShotFrames, err = detectSourceCuts(ctx, file, duration, true)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(hit.cachedCuts(true))
	if err != nil {
		t.Fatal(err)
	}
	cached := EditHitPlan{Spans: hit.Spans}
	if err := json.Unmarshal(encoded, cached.cachedCuts(true)); err != nil || !reflect.DeepEqual(cached, hit) {
		t.Fatalf("lost sample evidence in cache: %v", err)
	}
	input := strings.Replace(replicaQuoteExample, `"productRefs"`, `"replicaEnhanced":true,"productRefs"`, 1)
	plan, err := resolveReplicaPlan(ctx, "user-a", []byte(input), durationAssets{duration: duration}, shortReplicaPlanner{cached})
	if err != nil {
		t.Fatal(err)
	}
	var got []EditWindow
	for _, w := range plan.EditWindows {
		got = append(got, w...)
	}
	t.Logf("frames=%d samples=%d cuts=%v production=%v", count, len(samples), hit.ShotFrames, got)
	if !slices.Equal(got, want) {
		t.Fatalf("want %v", want)
	}
}
