package oneclick

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/protocol"
)

type countedStillAssets struct {
	TOSVideoAssets
	scans int
}

func (a *countedStillAssets) DetectReplicaStills(ctx context.Context, owner, source string, windows []EditWindow) ([]bool, error) {
	a.scans++
	return a.TOSVideoAssets.DetectReplicaStills(ctx, owner, source, windows)
}

func TestReplicaStillQuoteChecksEveryNativeFrameOnce(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	path := filepath.Join(t.TempDir(), "source.mp4")
	// A single changed subtitle stroke in each middle shot. The second
	// stroke is at the last native frame before the following cut.
	filter := "drawbox=x=28:y=74:w=2:h=2:color=white:t=fill:enable='eq(n,86)+eq(n,179)'"
	if data, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=black:size=160x90:rate=60:d=4",
		"-vf", filter, "-c:v", "libx264", "-qp", "0", path).CombinedOutput(); err != nil {
		t.Fatalf("fixture %v %s", err, data)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	store := &probeStore{fixtures: map[string]probeFixture{}}
	addProbeResource(store, "user-a", "source", "video", "video/mp4", data)
	addProbeResource(store, "user-a", "gift", "image", "image/jpeg", nil)
	assets := &countedStillAssets{TOSVideoAssets: TOSVideoAssets{Store: store}}
	budget, q := budgetFixture(t, 500)
	budget.assets = assets
	budget.EditPlanner = &staticEditHitPlanner{spans: []EditHitSpan{{0, 4}}, shotCuts: []int{30, 60, 90}}
	if err := q.db.Model(&creativestudio.StageModel{}).Where("stage=?", "video_generate").Updates(map[string]any{"model": creativestudio.ManagedVideoStandard, "video_protocol": protocol.Sub2APIVideoProtocol}).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	quote, lines, err := budget.Quote(ctx, "user-a", "ad-reference", json.RawMessage(replicaQuoteExample))
	if err != nil {
		t.Fatal(err)
	}
	var videos []string
	for _, line := range lines {
		if line.Stage == "video_generate" {
			videos = append(videos, line.Name)
		}
	}
	if !reflect.DeepEqual(videos, []string{"replica-video-02", "replica-video-03"}) || quote.Total != 110 || assets.scans != 1 {
		t.Fatalf("videos=%v total=%d scans=%d", videos, quote.Total, assets.scans)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := resolveVideoPlan(ctx, "user-a", job.Kind, json.RawMessage(job.Input), assets, nil)
	if err != nil || assets.scans != 1 || !reflect.DeepEqual(plan.Segments, []int{0, 4, 4, 0}) {
		t.Fatalf("worker segments=%v scans=%d err=%v", plan.Segments, assets.scans, err)
	}
	if _, err := assets.DetectReplicaStills(ctx, "user-b", "source", []EditWindow{{0, 30}}); err == nil {
		t.Fatal("cross-owner source accepted")
	}
}

func TestReplicaStillsRequireWholeSourceShot(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	store := &probeStore{fixtures: map[string]probeFixture{}}
	addProbeResource(store, "user-a", "source", "video", "video/mp4", makeVideoFixture(t, ffmpeg, t.TempDir(), "still", "160x90", "31"))
	addProbeResource(store, "user-a", "gift", "image", "image/jpeg", nil)
	assets := &countedStillAssets{TOSVideoAssets: TOSVideoAssets{Store: store}}
	cases := []struct {
		end     int
		cuts    []int
		seconds []int
		scans   int
	}{
		{31, nil, []int{16, 15}, 0},
		{30, nil, []int{30}, 0},
		{30, []int{900}, []int{0}, 1},
		{31, []int{3, 7, 900}, []int{0, 0, 0, 0}, 2},
	}
	for _, c := range cases {
		hits := &staticEditHitPlanner{spans: []EditHitSpan{{0, c.end}}, shotCuts: c.cuts}
		plan, err := resolveReplicaPlan(context.Background(), "user-a", json.RawMessage(replicaQuoteExample), assets, hits)
		if err != nil || !reflect.DeepEqual(plan.Segments, c.seconds) || assets.scans != c.scans {
			t.Fatalf("case %+v segments=%v scans=%d err=%v", c, plan.Segments, assets.scans, err)
		}
	}
}
