package oneclick

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
	"infinite-canvas/backend/internal/mediatools"
)

// Map the visible bounds separately on each native raster. Round outward,
// including a narrow margin for displaced print and occluding fingers.
func detailCrop(bounds image.Rectangle, box [4]int) image.Rectangle {
	w, h := bounds.Dx(), bounds.Dy()
	x0, y0 := w*box[0]/1000, h*box[1]/1000
	x1, y1 := (w*box[2]+999)/1000, (h*box[3]+999)/1000
	mx, my := (x1-x0+9)/10, (y1-y0+9)/10
	return image.Rect(x0-mx, y0-my, x1+mx, y1+my).Add(bounds.Min).Intersect(bounds)
}

type detailPanel struct {
	img    image.Image
	region image.Rectangle
}

// Draw each crop directly from the native source. Never crop a thumbnail or
// stretch differently shaped references to a common aspect ratio.
func detailPanels(side int, panels ...detailPanel) (string, error) {
	// Keep equal square columns for the three differently shaped detail
	// views. Master and overview images need no extra grey side bars.
	cell := image.Pt(side, side)
	if len(panels) < 3 {
		cell = image.Point{}
	}
	sizes := make([]image.Point, len(panels))
	for i, p := range panels {
		w, h := p.region.Dx(), p.region.Dy()
		if w <= 0 || h <= 0 || !p.region.In(p.img.Bounds()) {
			return "", ErrInvalid
		}
		longest := max(w, h)
		sizes[i] = image.Pt(max(1, w*side/longest), max(1, h*side/longest))
		cell.X, cell.Y = max(cell.X, sizes[i].X), max(cell.Y, sizes[i].Y)
	}
	canvas := image.NewRGBA(image.Rect(0, 0, cell.X*len(panels), cell.Y))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.Gray{Y: 214}), image.Point{}, draw.Src)
	for i, p := range panels {
		at := image.Pt(i*cell.X, 0).Add(cell.Sub(sizes[i]).Div(2))
		draw.ApproxBiLinear.Scale(canvas, image.Rectangle{Min: at, Max: at.Add(sizes[i])}, p.img, p.region, draw.Over, nil)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: 94}); err != nil {
		return "", errors.New("商标局部图编码失败")
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

var errDetailImage = errors.New("商品局部复核所需的原分辨率画面缺失或不可读")

func decodeDetailImage(reader io.ReadSeeker, mime string) (image.Image, error) {
	cfg, format, err := image.DecodeConfig(reader)
	if err != nil || mime != "image/"+format || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 24<<20 {
		return nil, errDetailImage
	}
	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		return nil, errDetailImage
	}
	img, _, err := image.Decode(reader)
	if err != nil {
		return nil, errDetailImage
	}
	return img, nil
}

func (d *QwenEditHitDetector) detailImage(ctx context.Context, owner, id string) (image.Image, error) {
	uri, err := d.referenceDataURL(ctx, owner, id)
	if err != nil {
		return nil, errDetailImage
	}
	header, payload, _ := strings.Cut(uri, ",")
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return nil, errDetailImage
	}
	return decodeDetailImage(bytes.NewReader(data), strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64"))
}

func readDetailFrame(dir string, side, number int) (image.Image, error) {
	file, err := os.Open(filepath.Join(dir, fmt.Sprintf("%d-%03d.png", side, number)))
	if err != nil {
		return nil, errDetailImage
	}
	defer file.Close()
	return decodeDetailImage(file, "image/png")
}

// Convert both streams to the edit clock before selecting frame numbers.
// Keep native-resolution evidence separate from the small RGB scan.
func (d *QwenEditHitDetector) detailVideoFrames(ctx context.Context, r ReplicaDetailRequest, dir string) error {
	for side, id := range []string{r.Source, r.Candidate} {
		path := detailClip(dir, side)
		if err := d.downloadSource(ctx, EditHitRequest{Owner: r.Owner, SourceVideo: id}, path); err != nil {
			return errDetailImage
		}
		n := 0
		if len(r.approved) > 0 {
			n = r.Frames
		}
		if err := extractDetailSamples(ctx, dir, side, side, r.Indices, n); err != nil {
			return err
		}
	}
	return nil
}

func detailClip(dir string, side int) string {
	return filepath.Join(dir, fmt.Sprintf("clip-%d.mp4", side))
}
func detailRGB(dir string, side int) string {
	return filepath.Join(dir, fmt.Sprintf("clip-%d.rgb", side))
}

func extractDetailSamples(ctx context.Context, dir string, side, prefix int, indices []int, scan int) error {
	ffmpeg, err := resolveEditHitFFmpeg()
	if err != nil {
		return err
	}
	var selection []string
	for _, n := range indices {
		selection = append(selection, fmt.Sprintf("eq(n,%d)", n))
	}
	clock := fmt.Sprintf("setpts=PTS-STARTPTS,fps=%d", editFPS)
	vf := clock + ",select='" + strings.Join(selection, "+") + "'"
	args := appendVideoInput([]string{"-nostdin", "-v", "error", "-xerror", "-threads", "2"}, detailClip(dir, side))
	args = append(args, "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", vf, "-vsync", "vfr", "-frames:v", fmt.Sprint(len(indices)), "-threads", "1", "-compression_level", "1", filepath.Join(dir, fmt.Sprint(prefix)+"-%03d.png"))
	if scan > 0 {
		f := clock + fmt.Sprintf(",trim=end_frame=%d,scale=%d:%d:flags=area,format=rgb24", scan, riskSide, riskSide)
		args = append(args, "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", f, "-frames:v", fmt.Sprint(scan), "-threads", "1", "-f", "rawvideo", detailRGB(dir, side))
	}
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	mediatools.HideConsole(cmd)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errDetailImage
	}
	return nil
}
