package oneclick

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/image/draw"
)

// Crop size affects whether a zoom is useful, never whether a design exists.
func (p ReplicaPart) hasPrint() bool {
	return len(p.Box) == 4 && p.Print != "" && p.Print != "无" && !strings.HasPrefix(p.Print, "无印字") && !strings.HasPrefix(p.Print, "无文字") &&
		!strings.Contains(p.Print, "未知") && !strings.Contains(p.Print, "不清") &&
		!strings.Contains(p.Print, "模糊") && !strings.Contains(p.Print, "不可辨")
}

func (p ReplicaPart) printArea() int {
	if !p.valid() || !p.hasPrint() {
		return 0
	}
	w, h := p.Box[2]-p.Box[0], p.Box[3]-p.Box[1]
	// A whole product or a pinpoint is not useful as a detail reference.
	if min(w, h) < 10 || w*h > 550000 {
		return 0
	}
	return w * h
}

// FeaturedPart selects one small printed detail visible at this one-based
// observation, after applying the source pose and occlusion constraints.
func (t ReplicaTracking) FeaturedPart(ordinal int) (ReplicaPart, bool) {
	var chosen ReplicaPart
	if ordinal < 1 || ordinal > len(t.Frames) || t.Validate(len(t.Frames)) != nil {
		return chosen, false
	}
	best := 0
	for _, p := range t.Parts {
		if !slices.ContainsFunc(t.Frames[ordinal-1].Items, func(it ReplicaTrackItem) bool { return p.printVisible(ordinal, it) }) {
			continue
		}
		area := p.printArea()
		if area > 0 && (best == 0 || area < best) {
			chosen, best = p, area
		}
	}
	return chosen, best > 0
}

// Give a thin mark enough nearby surface to retain the relation to its
// carrier. Shift the window at an edge, never stretch the mark to fill it.
func partRegion(bounds image.Rectangle, box [4]int) image.Rectangle {
	region := detailCrop(bounds, box)
	center := region.Min.Add(region.Max).Div(2)
	minimum := max(max(region.Dx(), region.Dy())/2, min(bounds.Dx(), bounds.Dy())/3)
	w := min(bounds.Dx(), max(region.Dx(), minimum))
	h := min(bounds.Dy(), max(region.Dy(), minimum))
	x := max(bounds.Min.X, min(bounds.Max.X-w, center.X-w/2))
	y := max(bounds.Min.Y, min(bounds.Max.Y-h, center.Y-h/2))
	return image.Rect(x, y, x+w, y+h)
}

func (c *TOSComposer) ReplicaPartCrop(ctx context.Context, owner, job, product string, part ReplicaPart) (string, error) {
	if c == nil || ctx == nil || c.store == nil || !identity.MatchString(owner) || !identity.MatchString(job) || !identity.MatchString(product) || part.printArea() == 0 {
		return "", ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	select {
	case editProbeSlots <- struct{}{}:
		defer func() { <-editProbeSlots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	dir, err := os.MkdirTemp(c.root, "replica-print-*")
	if err != nil {
		return "", errors.New("商品部件临时目录不可用")
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "product")
	cfg, _, err := c.replicaImage(ctx, owner, product, src)
	if err != nil || cfg.Width*cfg.Height > 24<<20 {
		return "", errDetailImage
	}
	crop := partRegion(image.Rect(0, 0, cfg.Width, cfg.Height), [4]int(part.Box))
	longest := max(crop.Dx(), crop.Dy())
	side := min(1536, max(768, longest))
	w, h := (crop.Dx()*side+longest/2)/longest, (crop.Dy()*side+longest/2)/longest
	if min(w, h) < 1 {
		return "", errDetailImage
	}
	key := fmt.Sprintf("replica-print-v1:%s:%s:%v", job, product, crop)
	if previous, err := c.previousReplicaPart(ctx, owner, key, "image", "image/png", w, h, 0); err != nil || previous != "" {
		return previous, err
	}
	in, err := os.Open(src)
	if err != nil {
		return "", errDetailImage
	}
	defer in.Close()
	img, _, err := image.Decode(in)
	if err != nil || !crop.In(img.Bounds()) {
		return "", errDetailImage
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(out, out.Bounds(), img, crop, draw.Src, nil)
	path := filepath.Join(dir, "print.png")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", errDetailImage
	}
	encodeErr := png.Encode(file, out)
	if file.Close() != nil || encodeErr != nil {
		return "", errDetailImage
	}
	return c.storeMediaPart(ctx, owner, key, path, "print.png", "image", "image/png", w, h, 0)
}
