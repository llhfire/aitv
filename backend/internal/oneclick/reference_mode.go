package oneclick

import "infinite-canvas/backend/internal/creativestudio"

// Seedance accepts adaptive or the documented output aspect ratios for a new
// reference-guided video. Editing follows a separate fixed-parameter path.
func validReferenceRatio(ratio string) bool {
	switch ratio {
	case "adaptive", "16:9", "9:16", "1:1", "4:3", "3:4", "21:9":
		return true
	}
	return false
}

func validReplicaModel(stage, name string) bool {
	return (stage == "video_generate" || stage == "video_edit") && name == creativestudio.ManagedVideoStandard
}
