package creativepreview

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"

	_ "golang.org/x/image/webp"
	"infinite-canvas/backend/internal/imagemask"
)

const canvasMaskMaxPixels = int64(32_000_000)

func decodeCanvasMaskImage(data []byte) (image.Image, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || int64(config.Width)*int64(config.Height) > canvasMaskMaxPixels {
		return nil, errors.New("局部重绘图片格式或尺寸不支持")
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("局部重绘图片读取失败")
	}
	return decoded, nil
}

func (s *Server) loadCanvasMaskInputs(ctx context.Context, userID, sourceID, maskID string) (image.Image, image.Image, error) {
	sourceBytes, _, err := s.canvasReadOwnedImage(ctx, userID, sourceID)
	if err != nil {
		return nil, nil, err
	}
	maskBytes, _, err := s.canvasReadOwnedImage(ctx, userID, maskID)
	if err != nil {
		return nil, nil, err
	}
	source, err := decodeCanvasMaskImage(sourceBytes)
	if err != nil {
		return nil, nil, err
	}
	mask, err := decodeCanvasMaskImage(maskBytes)
	if err != nil {
		return nil, nil, err
	}
	if source.Bounds().Size() != mask.Bounds().Size() {
		return nil, nil, errors.New("局部重绘蒙版尺寸必须与原图一致")
	}
	return source, mask, nil
}

func compositeCanvasMaskResult(ctx context.Context, source, mask image.Image, editedBytes []byte) ([]byte, error) {
	edited, err := decodeCanvasMaskImage(editedBytes)
	if err != nil {
		return nil, err
	}
	result, err := imagemask.Composite(ctx, source, mask, edited)
	if err != nil {
		return nil, err
	}
	var output bytes.Buffer
	if err := png.Encode(&output, result); err != nil || int64(output.Len()) > canvasMaxImageBytes {
		return nil, errors.New("局部重绘结果保存失败")
	}
	return output.Bytes(), nil
}
