package oneclick

import "strings"

// combineEditPrompt merges the two user-facing edit fields into one prompt.
// Empty pieces are omitted so the upstream never receives a leading/trailing
// newline or a bare newline prompt.
func combineEditPrompt(productNote, extraNote string) string {
	note := strings.TrimSpace(productNote)
	extra := strings.TrimSpace(extraNote)
	if note == "" {
		return extra
	}
	if extra == "" {
		return note
	}
	return note + "\n" + extra
}
