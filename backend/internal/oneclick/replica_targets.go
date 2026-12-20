package oneclick

import (
	"context"
	"slices"
	"strings"
)

type replicaRiskMedia interface {
	ReplicaRiskFrames(context.Context, string, string, string, int, int) ([]int, error)
}

const maxTargetAreaScore = 18

// Target positions are indices in the observation list. Keep the earliest
// visible pose, then cover unseen components and prefer a clear, distinct
// view. A tiny foreground detail must not lose to an unrelated large object.
func (t ReplicaTracking) targetPositions(indices []int, n int) []int {
	if n <= 0 || len(indices) != len(t.Frames) || n > len(indices) {
		return nil
	}
	// An existing paid asset belongs to its stored pose, even after a
	// selector upgrade. Validate before indexing the corresponding track.
	if t.frozenTargets != nil {
		if len(t.frozenTargets) != n {
			return nil
		}
		for i, k := range t.frozenTargets {
			if k < 0 || k >= len(t.Frames) || i > 0 && k <= t.frozenTargets[i-1] || len(t.Frames[k].Items) == 0 {
				return nil
			}
		}
		return slices.Clone(t.frozenTargets)
	}
	chosen := make([]int, 0, n)
	for i, f := range t.Frames {
		if len(f.Items) > 0 {
			chosen = append(chosen, i)
			break
		}
	}
	if len(chosen) == 0 {
		return nil
	}
	for len(chosen) < n {
		best, high := -1, -1
		for i, f := range t.Frames {
			if len(f.Items) == 0 || slices.Contains(chosen, i) {
				continue
			}
			distance := indices[len(indices)-1] + 1
			for _, k := range chosen {
				distance = min(distance, max(indices[k]-indices[i], indices[i]-indices[k]))
			}
			score := min(25, distance*25/max(1, indices[len(indices)-1]/3))
			for _, p := range t.Parts {
				if !slices.Contains(p.Seen, f.Frame) {
					continue
				}
				if !slices.ContainsFunc(chosen, func(k int) bool { return slices.Contains(p.Seen, t.Frames[k].Frame) }) {
					score += 60
				}
			}
			// If the object moves out and back (application, pouring, etc.),
			// favor the actual interaction over a second display pose. Count the
			// strongest excursion once; more visible objects do not imply more motion.
			excursion, transition := 0, 0
			for _, it := range f.Items {
				transition = max(transition, t.transitionScore(f.Frame, it, chosen))
				if it.Occlusion == "无" {
					score += 8
				}
				box := it.Box
				area := (box[2] - box[0]) * (box[3] - box[1])
				areaScore := min(maxTargetAreaScore, area/4000)
				score += areaScore
				first := t.Frames[chosen[0]]
				for _, prev := range first.Items {
					if prev.ID == it.ID {
						if it.Face != prev.Face {
							score += 10
						}
						if i > chosen[0] && i < len(t.Frames)-1 {
							for _, end := range t.Frames[len(t.Frames)-1].Items {
								if end.ID == it.ID {
									excursion = max(excursion, t.gestureScore(f.Frame, it, prev.Box, end.Box, areaScore))
								}
							}
						}
					}
				}
			}
			score += max(excursion, transition)
			if score > high {
				high, best = score, i
			}
		}
		if best < 0 {
			return nil
		}
		chosen = append(chosen, best)
	}
	slices.Sort(chosen)
	return chosen
}

// A newly exposed face or a return from occlusion can be brief. Let it
// outweigh spacing and apparent size, but not a newly revealed component.
// Apply the bonus once per pose, even if several objects turn together.
func (t ReplicaTracking) transitionScore(frame int, item ReplicaTrackItem, chosen []int) int {
	if item.Reappeared {
		return 36
	}
	face := item.presentationFace()
	if face == "" {
		return 0
	}
	turned, fromRim := false, false
	for _, k := range chosen {
		for _, prev := range t.Frames[k].Items {
			if prev.ID != item.ID {
				continue
			}
			prior := prev.presentationFace()
			if prior == face {
				return 0
			}
			turned = turned || prior != ""
			fromRim = fromRim || prev.rimOnly()
		}
	}
	// A side-on opening has no readable face. Prefer the first confirmed
	// reveal of the design over another front view late in the shot.
	if turned || fromRim && slices.ContainsFunc(t.Parts, func(p ReplicaPart) bool {
		return len(p.PrintSeen) > 0 && p.PrintSeen[0] == frame && p.hasPrint() && p.printVisible(frame, item)
	}) {
		return 36
	}
	return 0
}

// Ignore pose wording changes and ambiguous mixed views. A sliver of
// cropped rim alone is not evidence of a newly exposed side.
func (item ReplicaTrackItem) presentationFace() string {
	if item.rimOnly() || strings.Contains(item.Face, "模糊") || strings.Contains(item.Face, "不可见") {
		return ""
	}
	face := ""
	for _, name := range []string{"正面", "背面", "侧面", "底面", "盖面"} {
		if strings.Contains(item.Face, name) {
			if face != "" {
				return ""
			}
			face = name
		}
	}
	return face
}

// At similar points in a gesture a large passing silhouette can beat a
// smaller, readable contact pose. Compensate for the missing area only
// on the moving object, within the existing area and motion budget.
func (t ReplicaTracking) gestureScore(frame int, item ReplicaTrackItem, start, end [4]int, areaScore int) int {
	motion := poseExcursion(start, item.Box, end)
	if motion > 0 && slices.ContainsFunc(t.Parts, func(p ReplicaPart) bool {
		return p.PrintSeen != nil && p.printVisible(frame, item) && p.printArea() > 0
	}) {
		motion += min(maxTargetAreaScore-areaScore, motion)
	}
	return motion
}

// Distance outside the envelope of the opening and closing centers, in
// thousandths of the frame. Ignore jitter and prefer positions near the
// extreme of the gesture; keep newly revealed faces the highest priority.
func poseExcursion(start, now, end [4]int) int {
	var delta int
	for axis := range 2 {
		center := func(b [4]int) int { return (b[axis] + b[axis+2]) / 2 }
		a, x, b := center(start), center(now), center(end)
		delta = max(delta, min(a, b)-x, x-max(a, b))
	}
	return min(55, max(0, delta-50)/5)
}
