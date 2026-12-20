package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"time"
)

type replicaInputMedia interface {
	PrepareReplicaInput(context.Context, string, string, replicaTake, int) (string, error)
}

// PrepareReplicaInput creates only a provider reference. Never replace the
// source used by tracking, review, caption restoration or final composition.
// The unmodified resource ID means there was insufficient evidence to act.
func (c *TOSComposer) PrepareReplicaInput(ctx context.Context, owner, job string, t replicaTake, frames int) (string, error) {
	if c == nil || ctx == nil || !identity.MatchString(job) || t.tracking.Validate(len(t.indices)) != nil ||
		len(t.keys) < 1 || len(t.keys) > replicaEditTargets {
		return "", ErrInvalid
	}
	for i, at := range t.indices {
		if at < 0 || at >= frames || i > 0 && t.indices[i-1] >= at {
			return "", ErrInvalid
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp(c.root, "replica-input-*")
	if err != nil {
		return "", errors.New("镜头输入临时目录不可用")
	}
	defer os.RemoveAll(dir)
	src, err := c.readCaptionSource(ctx, owner, t.source, dir, frames)
	if err != nil {
		return "", err
	}
	plan, err := json.Marshal(replicaTrackRecord{Indices: t.indices, Tracking: t.tracking})
	if err != nil {
		return "", ErrInvalid
	}
	key := fmt.Sprintf("replica-input-v1:%s:%s:%d:%s", job, t.source, frames, mediaPartKey(string(plan)))
	for i, ref := range t.keys {
		pos, ok := slices.BinarySearch(t.indices, ref.frame)
		if !ok || len(t.tracking.Frames[pos].Items) == 0 || !identity.MatchString(ref.image) || ref.image == ref.base ||
			i > 0 && (t.keys[i-1].frame >= ref.frame || t.keys[i-1].image == ref.image) {
			return "", ErrInvalid
		}
		key += fmt.Sprintf(":%d:%s", ref.frame, ref.image)
	}
	if id, err := c.previousReplicaPart(ctx, owner, key, "video", "video/mp4", src.width, src.height, src.frames); err != nil || id != "" {
		return id, err
	}
	// A box is not a segmentation mask. Exclude each item whose parts
	// have mixed color permissions or no explicit permission to recolor.
	palettes := map[int]*inputPalette{}
	for _, part := range t.tracking.Parts {
		if part.Recolor == nil || !*part.Recolor {
			palettes[part.ID] = nil
		} else if _, exists := palettes[part.ID]; !exists {
			palettes[part.ID] = &inputPalette{}
		}
	}
	if len(palettes) == 0 {
		return t.source, nil
	}
	next := 0
	err = c.captionFrames(ctx, src, src.path, t.keys[len(t.keys)-1].frame+1, func(i int, frame []byte) error {
		if i != t.keys[next].frame {
			return nil
		}
		path := filepath.Join(dir, fmt.Sprintf("target-%d", next))
		cfg, _, err := c.replicaImage(ctx, owner, t.keys[next].image, path)
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return errDetailImage
		}
		defer f.Close()
		// replicaImage already verified format, owner and MIME.
		if cfg.Width*cfg.Height > 24<<20 || ratioNameForDims(cfg.Width, cfg.Height, 0.02) != ratioNameForDims(src.width, src.height, 0.02) {
			return errDetailImage
		}
		target, _, err := image.Decode(f)
		if err != nil {
			return errDetailImage
		}
		for _, it := range replicaItemsAt(i, t.indices, t.tracking.Frames) {
			if p := palettes[it.ID]; p != nil {
				p.observe(src, frame, it.Box, target)
			}
		}
		next++
		return nil
	})
	if err != nil {
		return "", err
	}
	for id, p := range palettes {
		if p == nil || !p.selectColors() {
			delete(palettes, id)
		}
	}
	if len(palettes) == 0 {
		return t.source, nil
	}
	out := filepath.Join(dir, "reference.mp4")
	changed := false
	err = c.transformReplicaInput(ctx, src, src.path, out, frames, func(i int, frame []byte) {
		items := replicaItemsAt(i, t.indices, t.tracking.Frames)
		for _, it := range items {
			if p := palettes[it.ID]; p != nil && p.soften(src, frame, it, items) > 0 {
				changed = true
			}
		}
	})
	if err != nil {
		return "", err
	}
	if !changed {
		return t.source, nil
	}
	return c.storeMediaPart(ctx, owner, key, out, "reference.mp4", "video", "video/mp4", src.width, src.height, src.frames)
}

// Work on 2x2 chroma cells. Learn an item-specific palette from the old
// source colors that systematically changed in approved, time-aligned
// images. A similar color around the box is evidence of skin or background.
type inputPalette struct {
	samples    [16384]struct{ inside, shifted, outside int }
	selected   [16384]bool
	area, ring int
}

func (s captionSource) inputRect(box [4]int) image.Rectangle {
	return image.Rect((box[0]*s.width+1999)/2000, (box[1]*s.height+1999)/2000, box[2]*s.width/2000, box[3]*s.height/2000)
}

func inputColor(frame []byte, s captionSource, x, y int) (int, int, int, int) {
	i := (y*s.width + x) * 2
	luma := (int(frame[i]) + int(frame[i+1]) + int(frame[i+s.width]) + int(frame[i+s.width+1])) / 4
	j := s.width*s.height + y*(s.width/2) + x
	u, v := int(frame[j]), int(frame[j+s.width*s.height/4])
	return (luma>>4)<<10 | (u>>3)<<5 | (v >> 3), luma, u - 128, v - 128
}

func (p *inputPalette) observe(s captionSource, frame []byte, box [4]int, target image.Image) {
	rect := s.inputRect(box)
	if min(rect.Dx(), rect.Dy()) < 14 {
		return
	}
	ring := rect.Inset(-max(4, min(rect.Dx(), rect.Dy())/5)).Intersect(image.Rect(0, 0, s.width/2, s.height/2))
	b := target.Bounds()
	for y := ring.Min.Y; y < ring.Max.Y; y++ {
		for x := ring.Min.X; x < ring.Max.X; x++ {
			idx, _, u, v := inputColor(frame, s, x, y)
			a := &p.samples[idx]
			if !image.Pt(x, y).In(rect) {
				p.ring++
				a.outside++
				continue
			}
			p.area++
			a.inside++
			r, g, blue, alpha := target.At(b.Min.X+(2*x+1)*b.Dx()/s.width, b.Min.Y+(2*y+1)*b.Dy()/s.height).RGBA()
			if alpha != 65535 || u*u+v*v < 144 {
				continue
			}
			_, cb, cr := color.RGBToYCbCr(byte(r>>8), byte(g>>8), byte(blue>>8))
			// Project the new chroma onto the old hue. A brightness change
			// alone, or a more vivid version of the same hue, is not a cue.
			if 2*((int(cb)-128)*u+(int(cr)-128)*v) < u*u+v*v {
				a.shifted++
			}
		}
	}
}

func (p *inputPalette) selectColors() bool {
	total := 0
	for i, a := range p.samples {
		if a.inside >= 16 && 4*a.shifted >= 3*a.inside && int64(a.inside)*int64(p.ring) > 4*int64(a.outside)*int64(p.area) {
			p.selected[i] = true
			total += a.inside
		}
	}
	return total >= max(32, p.area/100)
}

func (p *inputPalette) soften(s captionSource, frame []byte, it ReplicaTrackItem, items []ReplicaTrackItem) int {
	rect := s.inputRect(it.Box).Inset(2)
	if min(rect.Dx(), rect.Dy()) < 10 {
		return 0
	}
	var excluded []image.Rectangle
	for _, other := range items {
		if other.ID != it.ID {
			excluded = append(excluded, s.inputRect(other.Box).Inset(-1))
		}
	}
	stride := rect.Dx()
	eligible := make([]byte, stride*rect.Dy())
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
	pixels:
		for x := rect.Min.X; x < rect.Max.X; x++ {
			idx, luma, u, v := inputColor(frame, s, x, y)
			if !p.selected[idx] || luma < 32 || luma > 216 || u*u+v*v < 144 {
				continue
			}
			// Warm, red-weighted skin frequently shares a box with gold or
			// orange packaging. Keep the ambiguous cells intact.
			if u >= -40 && u <= 4 && v > 7 && v < 50 && 5*v >= -8*u {
				continue
			}
			for _, r := range excluded {
				if image.Pt(x, y).In(r) {
					continue pixels
				}
			}
			i := (y*s.width + x) * 2
			// Avoid specular highlights and steep edges, including between
			// fingers and package. Only attenuate fine luminance texture.
			for _, off := range [...]int{0, 1, s.width, s.width + 1, -2, 3, -2 * s.width, 3 * s.width} {
				if absCaption(int(frame[i+off])-luma) > 24 {
					continue pixels
				}
			}
			eligible[(y-rect.Min.Y)*stride+x-rect.Min.X] = 1
		}
	}
	// Drop isolated matches. Taper toward gaps instead of creating tiny
	// desaturated dots along a moving hand or a specular reflection.
	n := 0
	for y := rect.Min.Y + 1; y < rect.Max.Y-1; y++ {
		for x := rect.Min.X + 1; x < rect.Max.X-1; x++ {
			at := (y-rect.Min.Y)*stride + x - rect.Min.X
			if eligible[at] == 0 {
				continue
			}
			weight := 0
			for _, j := range [...]int{at - stride, at, at + stride} {
				weight += int(eligible[j-1] + eligible[j] + eligible[j+1])
			}
			if weight < 5 {
				continue
			}
			_, luma, u, v := inputColor(frame, s, x, y)
			i := (y*s.width + x) * 2
			for _, off := range [...]int{0, 1, s.width, s.width + 1} {
				frame[i+off] = byte((int(frame[i+off]) + luma + 1) / 2)
			}
			j := s.width*s.height + y*(s.width/2) + x
			frame[j] = byte(128 + u*(18-weight)/18)
			frame[j+s.width*s.height/4] = byte(128 + v*(18-weight)/18)
			n++
		}
	}
	return n
}
