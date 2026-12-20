package oneclick

import "slices"

// replicaItemsAt estimates visible boxes only between adjacent observations
// of the same physical item. Do not invent a trajectory through a gap.
func replicaItemsAt(frame int, indices []int, tracks []ReplicaTrackFrame) []ReplicaTrackItem {
	if len(indices) != len(tracks) {
		return nil
	}
	i, exact := slices.BinarySearch(indices, frame)
	if exact {
		return tracks[i].Items
	}
	if i == 0 || i == len(indices) {
		return nil
	}
	left, right := frame-indices[i-1], indices[i]-frame
	var items []ReplicaTrackItem
	for _, a := range tracks[i-1].Items {
		for _, b := range tracks[i].Items {
			if a.ID != b.ID || b.Reappeared {
				continue
			}
			it := ReplicaTrackItem{ID: a.ID, Anchor: a.Anchor}
			for k := range it.Box {
				it.Box[k] = (a.Box[k]*right + b.Box[k]*left + (left+right)/2) / (left + right)
			}
			items = append(items, it)
			break
		}
	}
	return items
}
