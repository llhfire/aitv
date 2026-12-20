package oneclick

import (
	"fmt"
	"strings"
)

// buildDramaShotRequest mirrors the original drama worker: reference images
// are ordered products -> cast -> scene, and every @imageN marker describes
// the actual resource at that position in the same order.
const dramaNoTextSuffix = "No subtitles, no captions, no on-screen text or watermark."

func buildDramaShotRequest(script DramaScript, segment DramaSegment, products []string, characters map[string]string, scene string) ([]string, string, error) {
	names := make(map[string]string, len(script.Characters))
	for _, person := range script.Characters {
		names[person.Key] = person.Name
	}
	refs := []string{}
	parts := []string{}
	appendRef := func(id, description string) {
		refs = append(refs, id)
		parts = append(parts, fmt.Sprintf("@image%d is %s", len(refs), description))
	}
	if segment.Product {
		for _, id := range products {
			appendRef(id, "the product; keep its packaging, logo and colors identical")
		}
	}
	for _, key := range segment.Cast {
		id := characters[key]
		if id == "" {
			return nil, "", ErrDefiniteFailure
		}
		name := names[key]
		if strings.TrimSpace(name) == "" {
			name = key
		}
		appendRef(id, fmt.Sprintf("%s; keep the same face, hairstyle and outfit", name))
	}
	appendRef(scene, "the scene/environment")
	// Never silently drop references or merge roles that reuse one resource.
	// The provider limit is nine reference images per shot.
	if len(refs) > 9 {
		return nil, "", ErrDefiniteFailure
	}
	prompt := strings.Join(parts, ". ") + ". Cinematic film shot. " + segment.Scene + ". " + segment.Action + ". "
	if strings.TrimSpace(segment.Dialogue) != "" {
		prompt += "The characters speak this dialogue OUT LOUD with clear audible spoken voice and natural lip-sync: " + segment.Dialogue + ". Dramatic, WITH SOUND and spoken audio. " + dramaNoTextSuffix
	} else {
		prompt += "Natural ambient sound only, no spoken language or dialogue. Dramatic, WITH SOUND. " + dramaNoTextSuffix
	}
	return refs, prompt, nil
}
