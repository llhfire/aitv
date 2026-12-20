package oneclick

import (
	"slices"
	"testing"
)

func TestReplicaTargetsCoverBriefTurnAndReentry(t *testing.T) {
	indices := []int{0, 3, 26, 52, 78, 90}
	var tr ReplicaTracking
	for i, face := range []string{"正面", "背面朝镜头", "正面略偏左", "正面略偏右", "正面", "正面"} {
		it := ReplicaTrackItem{ID: 1, Face: face, Box: [4]int{100, 100, 500, 500}, Occlusion: "无"}
		tr.Frames = append(tr.Frames, ReplicaTrackFrame{Frame: i + 1, Items: []ReplicaTrackItem{it}})
	}
	check := func(want ...int) {
		t.Helper()
		if got := tr.targetPositions(indices, len(want)); !slices.Equal(got, want) {
			t.Fatalf("targets %v, want %v", got, want)
		}
	}
	check(0, 1)
	// The third slot must not be wasted on a duplicate of the second.
	tr.Frames[2].Items[0].Face = "背面斜向镜头"
	tr.Frames[4].Items[0].Face = "侧面"
	check(0, 2, 4)
	tr.Frames[1].Items[0].Face = "背面运动模糊"
	tr.Frames[2].Items[0].Face = "正面和侧面"
	tr.Frames[4].Items[0].Face = "仅露侧面一角"
	check(0, 3)
	tr.Frames[1].Items = []ReplicaTrackItem{}
	it := &tr.Frames[2].Items[0]
	it.Face, it.Reappeared, it.Occlusion, it.Box = "正面", true, "手指遮挡", [4]int{100, 100, 255, 265}
	check(0, 2)
	tr.frozenTargets = []int{0, 3}
	check(0, 3)
}

func TestReplicaTargetsPreferPrintEvidenceOnMovingObject(t *testing.T) {
	// The larger in-transit view shows the stationary item's print. The
	// smaller view at the peak exposes the moving item's print instead.
	var tr ReplicaTracking
	for i, box := range [][4]int{
		{300, 700, 450, 800},
		{250, 420, 500, 580},
		{315, 440, 435, 540},
		{300, 700, 450, 800},
	} {
		tr.Frames = append(tr.Frames, ReplicaTrackFrame{Frame: i + 1, Items: []ReplicaTrackItem{
			{ID: 1, Box: [4]int{0, 630, 240, 880}}, {ID: 2, Box: box},
		}})
	}
	part := ReplicaPart{
		ID: 1, Name: "标贴", Print: "竖排字", Color: "白色", Material: "纸",
		Box: []int{20, 20, 120, 220}, Seen: []int{1, 2, 3, 4}, PrintSeen: []int{2},
	}
	tr.Parts = []ReplicaPart{part}
	part.ID, part.PrintSeen = 2, []int{1, 3}
	tr.Parts = append(tr.Parts, part)
	idx := []int{0, 39, 52, 90}
	check := func(want int) {
		t.Helper()
		if got := tr.targetPositions(idx, 2); !slices.Equal(got, []int{0, want}) {
			t.Fatalf("selected %v, want opening and observation %d", got, want)
		}
	}
	check(2)
	// When both poses expose the mark, the peak still wins.
	tr.Parts[1].PrintSeen = []int{1, 2, 3}
	check(2)
	tr.frozenTargets = []int{0, 1}
	check(1)
	tr.frozenTargets = nil
	// Unconfirmed or unknown marks should not displace the larger pose.
	tr.Parts[1].PrintSeen = nil
	check(1)
	tr.Parts[1].PrintSeen = []int{3}
	tr.Parts[1].Print = "未知"
	check(1)
}

func TestReplicaTargetsFirstConfirmedPrintAfterRim(t *testing.T) {
	indices := []int{0, 3, 15, 29, 53, 76}
	var tr ReplicaTracking
	for i, face := range []string{"侧缘朝镜头", "背面运动模糊", "盖面正对镜头", "盖面略左倾", "盖面正立", "盖面略右倾"} {
		it := ReplicaTrackItem{ID: 1, Face: face, Box: [4]int{100, 100, 500, 500}, Occlusion: "无"}
		tr.Frames = append(tr.Frames, ReplicaTrackFrame{Frame: i + 1, Items: []ReplicaTrackItem{it}})
	}
	tr.Parts = []ReplicaPart{{ID: 1, Name: "盒盖", Box: []int{100, 100, 900, 800}, Print: "中央浮雕字", Seen: []int{1, 2, 3, 4, 5, 6}, PrintSeen: []int{3, 4, 5, 6}}}
	if got := tr.targetPositions(indices, 2); !slices.Equal(got, []int{0, 2}) {
		t.Fatal("missed first visible print", got)
	}
	tr.Parts[0].PrintSeen = nil
	if got := tr.targetPositions(indices, 2); !slices.Equal(got, []int{0, 3}) {
		t.Fatal("inferred print from an unconfirmed view", got)
	}
}
