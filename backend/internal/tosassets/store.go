// Package tosassets implements tenant-scoped TOS metadata and object access.
// It is deliberately not mounted until the API and browser flows are verified.
package tosassets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"infinite-canvas/backend/internal/asset"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/outbound"
	"infinite-canvas/backend/internal/referencestorage"

	"gorm.io/gorm"
)

const maxUpload = int64(512 << 20)

var accountID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ObjectBackend must retain immutable bytes and enforce account ownership on reads.
type ObjectBackend interface {
	Put(ctx context.Context, owner, path string) (referencestorage.OwnedObject, error)
	SignedRead(ctx context.Context, owner, key string) (string, error)
}

type TOSBackend struct{ Config referencestorage.Config }

func (b TOSBackend) Put(ctx context.Context, owner, path string) (referencestorage.OwnedObject, error) {
	return referencestorage.UploadOwned(ctx, b.Config, path, owner)
}
func (b TOSBackend) SignedRead(ctx context.Context, owner, key string) (string, error) {
	return referencestorage.SignedOwnedRead(ctx, b.Config, owner, key)
}
func (b TOSBackend) SignedModelRead(ctx context.Context, owner, key string) (string, error) {
	return referencestorage.SignedOwnedModelRead(ctx, b.Config, owner, key)
}

type record struct {
	ID            string  `gorm:"primaryKey;size:36"`
	Owner         string  `gorm:"not null;size:64;index:idx_tos_owner_created,priority:1;uniqueIndex:idx_tos_owner_upload,priority:1"`
	UploadKey     *string `gorm:"size:64;uniqueIndex:idx_tos_owner_upload,priority:2"`
	Kind          string  `gorm:"size:24"`
	MIME          string  `gorm:"size:120"`
	Size          int64
	Width, Height int
	DurationMs    int64
	SHA256        string               `gorm:"size:64"`
	ObjectKey     string               `gorm:"size:255"`
	ThumbnailKey  string               `gorm:"size:255"`
	Status        model.ResourceStatus `gorm:"size:24;index"`
	CreatedAt     time.Time            `gorm:"index:idx_tos_owner_created,priority:2"`
	UpdatedAt     time.Time
}

func (record) TableName() string { return "creative_tos_resources" }
func (r record) resource() model.Resource {
	return model.Resource{ID: r.ID, UserID: r.Owner, Kind: r.Kind, Status: r.Status, Provider: "tos", ObjectKey: r.ObjectKey, MimeType: r.MIME, Size: r.Size, Width: r.Width, Height: r.Height, DurationMs: r.DurationMs, ETag: r.SHA256, UploadKey: r.UploadKey, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

type Store struct {
	db      *gorm.DB
	objects ObjectBackend
	tempDir string
	client  *http.Client
}

var _ asset.CloudResourceStore = (*Store)(nil)

func New(db *gorm.DB, objects ObjectBackend, tempDir string) (*Store, error) {
	if db == nil || objects == nil || !strings.HasPrefix(tempDir, string(os.PathSeparator)) {
		return nil, errors.New("素材存储配置无效")
	}
	info, err := os.Lstat(tempDir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("素材临时目录必须是私有目录")
	}
	if err := db.AutoMigrate(&record{}); err != nil {
		return nil, err
	}
	// The URL is generated from server-owned TOS configuration, never from a
	// user's URL. Use the configured outbound route so local Fake-IP proxies
	// work; redirects remain disabled to prevent a signed request escaping it.
	client := outbound.OutboundHTTPClient(10 * time.Minute)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Store{db: db, objects: objects, tempDir: tempDir, client: client}, nil
}
func validOwner(owner string) bool { return accountID.MatchString(owner) }
func (s *Store) ListResources(ctx context.Context, owner string, limit int) ([]model.Resource, error) {
	if !validOwner(owner) {
		return nil, asset.ResourceMissing()
	}
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	var rows []record
	err := s.db.WithContext(ctx).Where("owner = ? AND status = ?", owner, model.ResourceStatusReady).Order("created_at DESC, id DESC").Limit(limit).Find(&rows).Error
	out := make([]model.Resource, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.resource())
	}
	return out, err
}

// ListResourcesPage returns a stable, owner-scoped page of ready resources.
// It is read-only and does not modify existing object or metadata records.
func (s *Store) ListResourcesPage(ctx context.Context, owner string, limit, offset int) ([]model.Resource, error) {
	if !validOwner(owner) || limit < 1 || limit > 101 || offset < 0 || offset > 60000000 {
		return nil, asset.ResourceMissing()
	}
	var rows []record
	err := s.db.WithContext(ctx).Where("owner = ? AND status = ?", owner, model.ResourceStatusReady).
		Order("created_at DESC, id DESC").Limit(limit).Offset(offset).Find(&rows).Error
	out := make([]model.Resource, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.resource())
	}
	return out, err
}
func (s *Store) LookupResource(ctx context.Context, owner, id string) (*model.Resource, error) {
	if !validOwner(owner) || id == "" || len(id) > 128 {
		return nil, asset.ResourceMissing()
	}
	var row record
	if err := s.db.WithContext(ctx).Where("owner = ? AND id = ? AND status = ?", owner, id, model.ResourceStatusReady).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, asset.ResourceMissing()
		}
		return nil, err
	}
	res := row.resource()
	return &res, nil
}
func (s *Store) LookupReadyByUploadKey(ctx context.Context, owner, key string) (*model.Resource, error) {
	if !validOwner(owner) || len(key) == 0 || len(key) > 64 {
		return nil, gorm.ErrRecordNotFound
	}
	var row record
	if err := s.db.WithContext(ctx).Where("owner = ? AND upload_key = ? AND status = ?", owner, key, model.ResourceStatusReady).First(&row).Error; err != nil {
		return nil, err
	}
	res := row.resource()
	return &res, nil
}

func (s *Store) StoreStream(ctx context.Context, owner, kind, fileName, mime string, size int64, width, height int, duration int64, body io.Reader, uploadKey *string) (*model.Resource, bool, error) {
	if !validOwner(owner) || body == nil || size <= 0 || size > maxUpload || width < 0 || height < 0 || duration < 0 || len(mime) > 120 {
		return nil, false, asset.MissingUpload()
	}
	if uploadKey != nil && (len(*uploadKey) == 0 || len(*uploadKey) > 64 || strings.TrimSpace(*uploadKey) != *uploadKey) {
		return nil, false, asset.UploadConflict()
	}
	temp, err := os.CreateTemp(s.tempDir, "tos-upload-*")
	if err != nil {
		return nil, false, err
	}
	name := temp.Name()
	defer os.Remove(name)
	hash := sha256.New()
	count, copyErr := io.Copy(io.MultiWriter(temp, hash), io.LimitReader(body, size+1))
	closeErr := temp.Close()
	if copyErr != nil {
		return nil, false, copyErr
	}
	if closeErr != nil {
		return nil, false, closeErr
	}
	if count != size {
		return nil, false, errors.New("素材大小不一致")
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	kind = asset.NormalizeKind(kind, mime)
	now := time.Now().UTC()
	row := record{ID: kernel.NewID(), Owner: owner, UploadKey: uploadKey, Kind: kind, MIME: mime, Size: size, Width: width, Height: height, DurationMs: duration, SHA256: digest, Status: model.ResourceStatusPending, CreatedAt: now, UpdatedAt: now}
	if err = s.db.WithContext(ctx).Create(&row).Error; err != nil {
		if uploadKey == nil {
			return nil, false, err
		}
		var existing record
		if lookup := s.db.WithContext(ctx).Where("owner = ? AND upload_key = ?", owner, *uploadKey).First(&existing).Error; lookup != nil {
			return nil, false, err
		}
		if existing.SHA256 != digest || existing.Size != size || existing.Kind != kind || existing.MIME != mime || existing.Width != width || existing.Height != height || existing.DurationMs != duration {
			return nil, false, asset.UploadConflict()
		}
		if existing.Status == model.ResourceStatusReady {
			res := existing.resource()
			return &res, false, nil
		}
		if existing.Status != model.ResourceStatusFailed {
			return nil, false, asset.UploadInProgress()
		}
		claim := s.db.WithContext(ctx).Model(&record{}).Where("id = ? AND owner = ? AND status = ?", existing.ID, owner, model.ResourceStatusFailed).Updates(map[string]any{"status": model.ResourceStatusPending, "updated_at": now})
		if claim.Error != nil {
			return nil, false, claim.Error
		}
		if claim.RowsAffected != 1 {
			return nil, false, asset.UploadInProgress()
		}
		row = existing
		row.Status = model.ResourceStatusPending
	}
	obj, putErr := s.objects.Put(ctx, owner, name)
	if putErr == nil && (obj.SHA256 != digest || obj.Size != size || obj.Key == "") {
		putErr = errors.New("TOS 上传校验失败")
	}
	if putErr != nil {
		// Detached context records failure even when the client disconnected.
		persist := s.db.WithContext(context.WithoutCancel(ctx)).Model(&record{}).Where("id = ? AND owner = ? AND status = ?", row.ID, owner, model.ResourceStatusPending).Updates(map[string]any{"status": model.ResourceStatusFailed, "updated_at": time.Now().UTC()}).Error
		return nil, true, errors.Join(putErr, persist)
	}
	result := s.db.WithContext(context.WithoutCancel(ctx)).Model(&record{}).Where("id = ? AND owner = ? AND status = ?", row.ID, owner, model.ResourceStatusPending).Updates(map[string]any{"status": model.ResourceStatusReady, "object_key": obj.Key, "updated_at": time.Now().UTC()})
	if result.Error != nil {
		return nil, true, result.Error
	}
	if result.RowsAffected != 1 {
		return nil, true, errors.New("素材记录状态已变化")
	}
	res, err := s.LookupResource(context.WithoutCancel(ctx), owner, row.ID)
	return res, true, err
}
func (s *Store) StoreFile(ctx context.Context, owner, identity, kind, fileName, mime, path string, width, height int, duration int64) (*model.Resource, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, asset.MissingUpload()
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var key *string
	if identity != "" {
		hash := sha256.Sum256([]byte(identity))
		str := hex.EncodeToString(hash[:])
		key = &str
	}
	res, _, err := s.StoreStream(ctx, owner, kind, fileName, mime, info.Size(), width, height, duration, file, key)
	return res, err
}
func (s *Store) PresignDownloadURL(ctx context.Context, owner, id, mode string) (*model.Resource, string, error) {
	if mode != "" && mode != "inline" && mode != "download" {
		return nil, "", errors.New("无效的访问方式")
	}
	res, err := s.LookupResource(ctx, owner, id)
	if err != nil {
		return nil, "", err
	}
	url, err := s.objects.SignedRead(ctx, owner, res.ObjectKey)
	if err != nil {
		return nil, "", err
	}
	return res, url, nil
}

// PresignModelInputURL is reserved for server-side model requests. Normal
// browser downloads continue using the shorter PresignDownloadURL lifetime.
func (s *Store) PresignModelInputURL(ctx context.Context, owner, id string) (*model.Resource, string, error) {
	res, err := s.LookupResource(ctx, owner, id)
	if err != nil {
		return nil, "", err
	}
	signer, ok := s.objects.(interface {
		SignedModelRead(context.Context, string, string) (string, error)
	})
	if !ok {
		return nil, "", errors.New("模型素材签名不可用")
	}
	url, err := signer.SignedModelRead(ctx, owner, res.ObjectKey)
	if err != nil {
		return nil, "", err
	}
	return res, url, nil
}
func (s *Store) OpenStream(ctx context.Context, owner, id string, maxBytes int64) (*model.Resource, io.ReadCloser, int64, error) {
	res, url, err := s.PresignDownloadURL(ctx, owner, id, "inline")
	if err != nil {
		return nil, nil, 0, err
	}
	if maxBytes > 0 && res.Size > maxBytes {
		return nil, nil, 0, errors.New("素材超过读取限制")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, 0, errors.New("TOS 读取请求无效")
	}
	response, err := s.client.Do(req)
	if err != nil {
		// net/http errors include the full presigned URL, so never return them.
		return nil, nil, 0, errors.New("TOS 素材读取失败，请检查网络")
	}
	if response.StatusCode != http.StatusOK || (response.ContentLength >= 0 && response.ContentLength != res.Size) {
		response.Body.Close()
		return nil, nil, 0, fmt.Errorf("TOS 素材读取失败: HTTP %d", response.StatusCode)
	}
	return res, response.Body, res.Size, nil
}
func (s *Store) DeleteResourcesInSpace(context.Context, string, []string) error {
	// No physical or metadata deletion until reference checks and retention are wired.
	return errors.New("素材删除尚未启用")
}
