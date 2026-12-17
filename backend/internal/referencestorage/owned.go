package referencestorage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"infinite-canvas/backend/internal/outbound"
)

var ownedObjectKey = regexp.MustCompile(`^creative-studio/users/[a-f0-9]{64}/objects/[a-f0-9]{64}$`)

type OwnedObject struct {
	Key    string
	SHA256 string
	Size   int64
}

func ownerPrefix(owner string) (string, error) {
	if strings.TrimSpace(owner) != owner || len(owner) < 1 || len(owner) > 128 {
		return "", errors.New("无效的素材归属")
	}
	hash := sha256.Sum256([]byte(owner))
	return "creative-studio/users/" + hex.EncodeToString(hash[:]) + "/objects/", nil
}
func fileDigest(path string) (string, int64, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", 0, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 {
		return "", 0, errors.New("素材文件无效")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return "", 0, err
	}
	if size != info.Size() {
		return "", 0, errors.New("素材文件在上传期间发生变化")
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}

// UploadOwned stores immutable content under an account-scoped key. The
// returned value contains no credentials or temporary signed URL.
func UploadOwned(ctx context.Context, config Config, path, owner string) (OwnedObject, error) {
	if !config.Enabled {
		return OwnedObject{}, errors.New("对象存储未启用")
	}
	if err := config.Validate(); err != nil {
		return OwnedObject{}, err
	}
	client := outbound.OutboundHTTPClient(10 * time.Minute)
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	return uploadOwned(ctx, config, path, owner, client)
}
func uploadOwned(ctx context.Context, config Config, path, owner string, client *http.Client) (OwnedObject, error) {
	prefix, err := ownerPrefix(owner)
	if err != nil {
		return OwnedObject{}, err
	}
	digest, size, err := fileDigest(path)
	if err != nil {
		return OwnedObject{}, err
	}
	config.SignedRead = true
	link, err := uploadWithPrefix(ctx, config, path, client, prefix)
	if err != nil {
		return OwnedObject{}, err
	}
	parsed, err := url.Parse(link)
	if err != nil || !strings.HasSuffix(parsed.EscapedPath(), "/"+prefix+digest) {
		return OwnedObject{}, errors.New("素材文件在上传期间发生变化")
	}
	after, afterSize, err := fileDigest(path)
	if err != nil || after != digest || afterSize != size {
		return OwnedObject{}, errors.New("素材文件在上传期间发生变化")
	}
	return OwnedObject{Key: prefix + digest, SHA256: digest, Size: size}, nil
}

// SignedOwnedRead returns a short-lived URL only for the supplied owner. The
// caller must still verify resource metadata and account authorization.
func SignedOwnedRead(ctx context.Context, config Config, owner, key string) (string, error) {
	return signedOwnedRead(ctx, config, owner, key, 15*time.Minute)
}

// SignedOwnedModelRead is for server-to-model inputs only, allowing queued
// upstream tasks time to fetch the object. Never expose it in browser APIs.
func SignedOwnedModelRead(ctx context.Context, config Config, owner, key string) (string, error) {
	return signedOwnedRead(ctx, config, owner, key, 12*time.Hour)
}

func signedOwnedRead(ctx context.Context, config Config, owner, key string, ttl time.Duration) (string, error) {
	if !config.Enabled {
		return "", errors.New("对象存储未启用")
	}
	if err := config.Validate(); err != nil {
		return "", err
	}
	prefix, err := ownerPrefix(owner)
	if err != nil || !ownedObjectKey.MatchString(key) || !strings.HasPrefix(key, prefix) {
		return "", errors.New("素材归属不匹配")
	}
	return signedReadURLWithTTL(ctx, config, key, time.Now(), ttl)
}
