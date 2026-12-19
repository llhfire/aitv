package imagemask

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"

	xdraw "golang.org/x/image/draw"
)

// Composite preserves the source where the mask is opaque and uses the edited
// image where the mask is transparent. Partial alpha blends the two images.
func Composite(ctx context.Context, source, mask, edited image.Image) (*image.NRGBA, error) {
	if source == nil || mask == nil || edited == nil || source.Bounds().Empty() || edited.Bounds().Empty() || source.Bounds().Size() != mask.Bounds().Size() {
		return nil, errors.New("局部重绘蒙版尺寸必须与原图一致")
	}
	srcBounds, maskBounds := source.Bounds(), mask.Bounds()
	bounds := image.Rect(0, 0, srcBounds.Dx(), srcBounds.Dy())
	resized := image.NewNRGBA(bounds)
	xdraw.CatmullRom.Scale(resized, bounds, edited, edited.Bounds(), draw.Src, nil)
	output := image.NewNRGBA(bounds)
	draw.Draw(output, bounds, source, srcBounds.Min, draw.Src)
	for y := 0; y < bounds.Dy(); y++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for x := 0; x < bounds.Dx(); x++ {
			_, _, _, alpha := mask.At(maskBounds.Min.X+x, maskBounds.Min.Y+y).RGBA()
			if alpha == 65535 {
				continue
			}
			original, result := output.NRGBAAt(x, y), resized.NRGBAAt(x, y)
			blend := func(a, b uint8) uint8 {
				return uint8((uint32(a)*alpha + uint32(b)*(65535-alpha) + 32767) / 65535)
			}
			output.SetNRGBA(x, y, color.NRGBA{R: blend(original.R, result.R), G: blend(original.G, result.G), B: blend(original.B, result.B), A: blend(original.A, result.A)})
		}
	}
	return output, nil
}
