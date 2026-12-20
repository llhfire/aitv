package oneclick

import (
	"cmp"
	"context"
	"fmt"
	"image"
	"image/color"
	"os"
	"slices"

	"golang.org/x/image/draw"
)

// Chroma alone can nominate frames, never reject a clip. Count only pixels
// whose centers lie inside the track, with no margin for surrounding props.
type replicaChroma [256]float64

func trackChroma(rgb []byte, box [4]int) replicaChroma {
	var hist replicaChroma
	bound := func(n int) int { return (n*riskSide + 499) / 1000 }
	x0, y0, x1, y1 := bound(box[0]), bound(box[1]), bound(box[2]), bound(box[3])
	area := (x1 - x0) * (y1 - y0)
	if area < 16 {
		return hist
	}
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			p := (y*riskSide + x) * 3
			r, g, b := rgb[p], rgb[p+1], rgb[p+2]
			if max(r, g, b)-min(r, g, b) < 24 {
				continue
			}
			_, cb, cr := color.RGBToYCbCr(r, g, b)
			hist[int(cb>>4)*16+int(cr>>4)] += 1 / float64(area)
		}
	}
	return hist
}

type trackPalette struct {
	frame       int
	old, target replicaChroma
}

func (p trackPalette) residual(original, candidate replicaChroma) float64 {
	var ret float64
	for i, v := range p.old {
		// Require support in both the approved instant's original crop
		// and the current source crop. Ignore colors retained by the target.
		ret += max(0, min(v, original[i], candidate[i])-p.target[i])
	}
	return ret
}

type replicaScan struct {
	rgb  [2][]byte
	refs map[int][]trackPalette
}

func (s *replicaScan) load(dir string, frames int) error {
	s.refs = make(map[int][]trackPalette)
	for i := range s.rgb {
		data, err := os.ReadFile(detailRGB(dir, i))
		if err != nil || len(data) != frames*riskBytes {
			return errDetailImage
		}
		s.rgb[i] = data
	}
	return nil
}

func (s *replicaScan) observe(n int, items []ReplicaTrackItem, target image.Image) {
	thumb := image.NewRGBA(image.Rect(0, 0, riskSide, riskSide))
	draw.BiLinear.Scale(thumb, thumb.Bounds(), target, target.Bounds(), draw.Src, nil)
	var buf [riskBytes]byte
	for i := 0; i < riskBytes/3; i++ {
		copy(buf[3*i:3*i+3], thumb.Pix[4*i:4*i+3])
	}
	for _, item := range items {
		s.refs[item.ID] = append(s.refs[item.ID], trackPalette{n, trackChroma(s.rgb[0][n*riskBytes:], item.Box), trackChroma(buf[:], item.Box)})
	}
}

type temporalSample struct {
	frame int
	item  ReplicaTrackItem
	score float64
}

func (s *replicaScan) peaks(r ReplicaDetailRequest) []temporalSample {
	var samples []temporalSample
	var exact temporalSample
	for n := 0; n < r.Frames && len(s.refs) > 0; n++ {
		for _, it := range replicaItemsAt(n, r.Indices, r.Tracks) {
			refs := s.refs[it.ID]
			if len(refs) == 0 {
				continue
			}
			ref := refs[0]
			for _, p := range refs[1:] {
				if absCaption(p.frame-n) < absCaption(ref.frame-n) {
					ref = p
				}
			}
			value := ref.residual(trackChroma(s.rgb[0][n*riskBytes:], it.Box), trackChroma(s.rgb[1][n*riskBytes:], it.Box))
			if value >= 0.04 {
				// A tiny edge sliver can be 100% skin or reflection.
				// Rank by actual returned color area, capping the advantage
				// of a large object when it covers a tenth of the screen.
				b := it.Box
				area := (b[2] - b[0]) * (b[3] - b[1])
				p := temporalSample{n, it, value * float64(min(100000, area)) / 100000}
				if p.score < 0.02 {
					continue
				}
				if n == ref.frame && p.score > exact.score {
					exact = p
				}
				samples = append(samples, p)
			}
		}
	}
	slices.SortStableFunc(samples, func(a, b temporalSample) int {
		return cmp.Compare(b.score, a.score)
	})
	// At most two new results in the same request. Keep brief returns
	// distinct from a longer run, and give separate items separate votes.
	var chosen []temporalSample
	// An exact match has two stronger sources of evidence: the track
	// was directly observed and the approved still shows this very pose.
	if exact.score > 0 {
		chosen = append(chosen, exact)
	}
	for _, p := range samples {
		if len(chosen) == 0 || chosen[0].item.ID != p.item.ID || absCaption(chosen[0].frame-p.frame) > editFPS/3 {
			chosen = append(chosen, p)
			if len(chosen) == 2 {
				break
			}
		}
	}
	return chosen
}

// Send a matched three-column crop and a strip from the candidate at
// roughly +/- 100ms. Never step beyond visible bounds or into padding.
func addTemporalEvidence(ctx context.Context, dir string, r ReplicaDetailRequest, product image.Image, peaks []temporalSample, codes map[int]rune, add func(string, string), groups []replicaDetailGroup) ([]replicaDetailGroup, error) {
	if len(peaks) == 0 {
		return groups, nil
	}
	var src, cand []int
	windows := make([][]temporalSample, len(peaks))
	for i, p := range peaks {
		src = append(src, p.frame)
		windows[i] = []temporalSample{p}
		for _, d := range []int{-1, 1} {
			for step := 1; step <= 3; step++ {
				n := p.frame + d*step
				if n < 0 || n >= r.Frames {
					break
				}
				items := replicaItemsAt(n, r.Indices, r.Tracks)
				j := slices.IndexFunc(items, func(it ReplicaTrackItem) bool { return it.ID == p.item.ID })
				if j < 0 {
					break
				}
				q := temporalSample{frame: n, item: items[j]}
				if step == 1 {
					windows[i] = append(windows[i], q)
				} else {
					windows[i][len(windows[i])-1] = q
				}
			}
		}
		slices.SortFunc(windows[i], func(a, b temporalSample) int { return a.frame - b.frame })
		for _, v := range windows[i] {
			cand = append(cand, v.frame)
		}
	}
	for side, indices := range [][]int{src, cand} {
		slices.Sort(indices)
		indices = slices.Compact(indices)
		if side == 0 {
			src = indices
		} else {
			cand = indices
		}
		if err := extractDetailSamples(ctx, dir, side, side+2, indices, 0); err != nil {
			return nil, err
		}
	}
	for i, p := range peaks {
		k, _ := slices.BinarySearch(src, p.frame)
		original, err := readDetailFrame(dir, 2, k+1)
		if err != nil {
			return nil, err
		}
		var seq []detailPanel
		var times []string
		var center detailPanel
		for _, v := range windows[i] {
			k, _ := slices.BinarySearch(cand, v.frame)
			im, err := readDetailFrame(dir, 3, k+1)
			if err != nil {
				return nil, err
			}
			col := detailPanel{im, detailCrop(im.Bounds(), v.item.Box)}
			seq = append(seq, col)
			times = append(times, fmt.Sprintf("%.3f", float64(v.frame)/editFPS))
			if v.frame == p.frame {
				center = col
			}
		}
		if len(seq) > 1 {
			strip, err := detailPanels(300, seq...)
			if err != nil {
				return nil, err
			}
			add(fmt.Sprintf("辅助时序图，仅候选，从左至右为镜头内 %v 秒。只为下一组提供动作和遮挡上下文，不单列结论。", times), strip)
		}
		matched, err := detailPanels(440, detailPanel{product, product.Bounds()}, detailPanel{original, detailCrop(original.Bounds(), p.item.Box)}, center)
		if err != nil {
			return nil, err
		}
		group := editHitFrame{Index: len(groups) + 1, Time: float64(p.frame) / editFPS}
		add(fmt.Sprintf("帧 %d，时间 %.2f 秒。时序专检，商品代号 %c，千分位框 %v，左商品参考、中原片、右候选。仅核对该物件此刻有无旧包装回现。跟踪框可能偏移，排除背景、手指、邻近物、运动模糊和反光。没有明确旧包装证据就通过，不凭色差推断。", group.Index, group.Time, codes[p.item.ID], p.item.Box), matched)
		groups = append(groups, replicaDetailGroup{group, fmt.Sprintf("商品 #%d 时序", p.item.ID)})
	}
	return groups, nil
}
