package oneclick

import "slices"

// A run of nearby changes often indicates a pan, an occlusion, or a
// transition. Never split these runs into short, independently billed shots.
// Keep every original strong cut, including those at the very edges.
func mergeReplicaCuts(strong, peaks []int64, duration int64) []int64 {
	const isolationMs = 400
	all := append(slices.Clone(strong), peaks...)
	slices.Sort(all)
	all = slices.Compact(all)
	cuts := slices.Clone(strong)
	for i, t := range all {
		if t < isolationMs || duration-t < isolationMs ||
			i > 0 && t-all[i-1] < isolationMs ||
			i+1 < len(all) && all[i+1]-t < isolationMs {
			continue
		}
		cuts = append(cuts, t)
	}
	slices.Sort(cuts)
	return slices.Compact(cuts)
}
