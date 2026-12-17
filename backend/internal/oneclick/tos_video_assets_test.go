package oneclick

import (
	"bytes"
	"context"
	"errors"
	"infinite-canvas/backend/internal/model"
	"io"
	"testing"
)

type fakeTOS struct {
	stored []byte
	key    string
}

func (f *fakeTOS) LookupResource(_ context.Context, owner, id string) (*model.Resource, error) {
	if owner != "user-a" || (id != "image-a" && id != "video-a") {
		return nil, errors.New("not found")
	}
	if id == "video-a" {
		return &model.Resource{ID: id, UserID: owner, Kind: "video", MimeType: "video/mp4", Size: 1000, Status: model.ResourceStatusReady}, nil
	}
	return &model.Resource{ID: id, UserID: owner, Kind: "image", MimeType: "image/png", Size: 123, Status: model.ResourceStatusReady}, nil
}
func (f *fakeTOS) PresignModelInputURL(ctx context.Context, owner, id string) (*model.Resource, string, error) {
	return f.PresignDownloadURL(ctx, owner, id, "inline")
}
func (f *fakeTOS) PresignDownloadURL(ctx context.Context, owner, id, mode string) (*model.Resource, string, error) {
	r, err := f.LookupResource(ctx, owner, id)
	return r, "https://tos.example.test/signed", err
}
func (f *fakeTOS) StoreStream(_ context.Context, owner, kind, name, mime string, size int64, _, _ int, _ int64, body io.Reader, key *string) (*model.Resource, bool, error) {
	if owner != "user-a" || kind != "video" || mime != "video/mp4" {
		return nil, false, errors.New("invalid")
	}
	f.stored, _ = io.ReadAll(body)
	f.key = *key
	if int64(len(f.stored)) != size {
		return nil, false, errors.New("size")
	}
	return &model.Resource{ID: "output-a", UserID: owner, Status: model.ResourceStatusReady}, true, nil
}
func TestTOSVideoAssetsOwnershipValidationAndIdempotency(t *testing.T) {
	store := &fakeTOS{}
	assets := TOSVideoAssets{Store: store}
	ctx := context.Background()
	if _, err := assets.ReferenceURL(ctx, "user-b", "image-a"); err == nil {
		t.Fatal("foreign reference signed")
	}
	if _, err := assets.ReferenceURL(ctx, "user-a", "image-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := assets.ReferenceVideoURL(ctx, "user-a", "video-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := assets.ReferenceVideoURL(ctx, "user-b", "video-a"); err == nil {
		t.Fatal("foreign video signed")
	}
	if _, err := assets.ReferenceVideoURL(ctx, "user-a", "image-a"); err == nil {
		t.Fatal("image accepted as video")
	}
	if _, err := assets.SaveVideo(ctx, "user-a", "job:stage", 12, bytes.NewReader([]byte("<html>oops!!"))); err == nil {
		t.Fatal("html saved as video")
	}
	data := []byte{0, 0, 0, 12, 'f', 't', 'y', 'p', 'm', 'p', '4', '2'}
	id, err := assets.SaveVideo(ctx, "user-a", "job:stage", int64(len(data)), bytes.NewReader(data))
	if err != nil || id != "output-a" || !bytes.Equal(data, store.stored) || len(store.key) != 64 {
		t.Fatal("video persistence failed")
	}
	key := store.key
	if _, err = assets.SaveVideo(ctx, "user-a", "job:stage", int64(len(data)), bytes.NewReader(data)); err != nil || store.key != key {
		t.Fatal("upload identity changed")
	}
}
