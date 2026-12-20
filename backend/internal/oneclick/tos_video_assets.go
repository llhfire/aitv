package oneclick

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"infinite-canvas/backend/internal/model"
	"io"
	"strings"
)

// ScopedTOS is implemented by tosassets.Store. Ownership checks occur in the
// storage implementation before signing or returning any resource.
type ScopedTOS interface {
	LookupResource(context.Context, string, string) (*model.Resource, error)
	PresignDownloadURL(context.Context, string, string, string) (*model.Resource, string, error)
	StoreStream(context.Context, string, string, string, string, int64, int, int, int64, io.Reader, *string) (*model.Resource, bool, error)
}
type scopedModelTOS interface {
	PresignModelInputURL(context.Context, string, string) (*model.Resource, string, error)
}
type TOSVideoAssets struct{ Store ScopedTOS }

func (a TOSVideoAssets) VerifyOwned(ctx context.Context, owner string, ids []string) error {
	if a.Store == nil {
		return ErrInvalid
	}
	for _, id := range ids {
		r, err := a.Store.LookupResource(ctx, owner, id)
		if err != nil || r == nil || r.UserID != owner || r.Status != model.ResourceStatusReady {
			return errors.New("resource not owned")
		}
	}
	return nil
}
func (a TOSVideoAssets) ReferenceURL(ctx context.Context, owner, id string) (string, error) {
	return a.referenceURL(ctx, owner, id, "image")
}
func (a TOSVideoAssets) ReferenceVideoURL(ctx context.Context, owner, id string) (string, error) {
	return a.referenceURL(ctx, owner, id, "video")
}
func (a TOSVideoAssets) ReferenceAudioURL(ctx context.Context, owner, id string) (string, error) {
	return a.referenceURL(ctx, owner, id, "audio")
}
func (a TOSVideoAssets) referenceURL(ctx context.Context, owner, id, kind string) (string, error) {
	if a.Store == nil {
		return "", ErrInvalid
	}
	signer, ok := a.Store.(scopedModelTOS)
	if !ok {
		return "", errors.New("model reference signer unavailable")
	}
	r, link, err := signer.PresignModelInputURL(ctx, owner, id)
	if err != nil || r == nil || r.UserID != owner || r.Status != model.ResourceStatusReady || r.Kind != kind {
		return "", errors.New("reference unavailable")
	}
	switch kind {
	case "video":
		if r.Size <= 0 || r.Size > maxEditVideoBytes || (r.MimeType != "video/mp4" && r.MimeType != "video/quicktime") {
			return "", errors.New("reference unavailable")
		}
	case "image":
		if r.Size <= 0 || r.Size > maxEditImageBytes || (r.MimeType != "image/png" && r.MimeType != "image/jpeg" && r.MimeType != "image/webp") {
			return "", errors.New("reference unavailable")
		}
	case "audio":
		if r.Size <= 0 || r.Size > maxEditAudioBytes || !strings.HasPrefix(r.MimeType, "audio/") {
			return "", errors.New("reference unavailable")
		}
	default:
		return "", errors.New("reference unavailable")
	}
	return link, nil
}
func (a TOSVideoAssets) SaveVideo(ctx context.Context, owner, key string, size int64, body io.Reader) (string, error) {
	if a.Store == nil || size < 12 || size > maxVideoBytes || body == nil || len(key) == 0 || len(key) > 256 {
		return "", ErrInvalid
	}
	// Seedance returns MP4; reject HTML and other unexpected upstream responses.
	header := make([]byte, 12)
	if _, err := io.ReadFull(body, header); err != nil || string(header[4:8]) != "ftyp" {
		return "", errors.New("invalid video format")
	}
	hash := sha256.Sum256([]byte("seedance-output:" + key))
	uploadKey := hex.EncodeToString(hash[:])
	resource, _, err := a.Store.StoreStream(ctx, owner, "video", "seedance.mp4", "video/mp4", size, 0, 0, 0, io.MultiReader(bytes.NewReader(header), body), &uploadKey)
	if err != nil || resource == nil || resource.UserID != owner || resource.Status != model.ResourceStatusReady {
		return "", errors.New("output persistence failed")
	}
	return resource.ID, nil
}
