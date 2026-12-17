// Package legacyimport imports verified snapshots without modifying their source.
package legacyimport

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"infinite-canvas/backend/internal/model"
)

var safeKey = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,255}$`)

type mediaSource struct {
	Key, Owner, MIME, Name, SHA string
	Size                        int64
}
type MediaStore interface {
	StoreStream(context.Context, string, string, string, string, int64, int, int, int64, io.Reader, *string) (*model.Resource, bool, error)
	OpenStream(context.Context, string, string, int64) (*model.Resource, io.ReadCloser, int64, error)
}
type MediaMapping struct {
	SourceKey  string `gorm:"primaryKey;size:255"`
	Owner      string `gorm:"not null;index;size:64"`
	SHA256     string `gorm:"not null;size:64"`
	ResourceID string `gorm:"not null;size:36"`
	CreatedAt  time.Time
}

func (MediaMapping) TableName() string { return "creative_legacy_media_mappings" }

type MediaReport struct{ Total, Imported, AlreadyImported int }

// ImportMedia performs a complete preflight before any object is written. The
// source filesystem must itself prevent symlink escapes (e.g. os.OpenRoot.FS).
// Replays only accept the same owner, checksum and resource identity.
func ImportMedia(ctx context.Context, source, accounts *sql.DB, files fs.FS, target *gorm.DB, store MediaStore) (MediaReport, error) {
	var report MediaReport
	if source == nil || accounts == nil || files == nil || target == nil || store == nil {
		return report, errors.New("迁移配置无效")
	}
	if err := target.AutoMigrate(&MediaMapping{}); err != nil {
		return report, err
	}
	tx, err := source.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return report, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT key,userId,contentType,COALESCE(displayName,''),size,sha256 FROM MediaAsset ORDER BY key`)
	if err != nil {
		return report, err
	}
	var records []mediaSource
	for rows.Next() {
		var r mediaSource
		if err = rows.Scan(&r.Key, &r.Owner, &r.MIME, &r.Name, &r.Size, &r.SHA); err != nil {
			rows.Close()
			return report, err
		}
		if !safeKey.MatchString(r.Key) || r.Key == "." || r.Key == ".." || r.Size <= 0 || len(r.SHA) != 64 {
			rows.Close()
			return report, errors.New("旧素材元数据无效")
		}
		if _, err = hex.DecodeString(r.SHA); err != nil {
			rows.Close()
			return report, errors.New("旧素材校验值无效")
		}
		records = append(records, r)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return report, err
	}
	rows.Close()
	report.Total = len(records)
	for _, r := range records {
		var count int
		if err = accounts.QueryRowContext(ctx, `SELECT COUNT(*) FROM creative_accounts WHERE id = ?`, r.Owner).Scan(&count); err != nil || count != 1 {
			return report, errors.New("旧素材所属账号未导入")
		}
		if err = verifyFile(files, r); err != nil {
			return report, err
		}
	}
	for _, r := range records {
		var old MediaMapping
		lookup := target.WithContext(ctx).First(&old, "source_key = ?", r.Key).Error
		if lookup == nil {
			if old.Owner != r.Owner || old.SHA256 != r.SHA {
				return report, errors.New("旧素材迁移映射冲突")
			}
			if err = verifyStored(ctx, store, r, old.ResourceID); err != nil {
				return report, err
			}
			report.AlreadyImported++
			continue
		}
		if !errors.Is(lookup, gorm.ErrRecordNotFound) {
			return report, lookup
		}
		file, openErr := files.Open(r.Key)
		if openErr != nil {
			return report, openErr
		}
		identity := sha256.Sum256([]byte("marketstudio-media-v1:" + r.Key))
		key := hex.EncodeToString(identity[:])
		resource, _, putErr := store.StoreStream(ctx, r.Owner, "", r.Name, r.MIME, r.Size, 0, 0, 0, file, &key)
		closeErr := file.Close()
		if putErr != nil {
			return report, putErr
		}
		if closeErr != nil {
			return report, closeErr
		}
		if resource == nil || resource.UserID != r.Owner || resource.ETag != r.SHA || resource.Size != r.Size {
			return report, errors.New("上传后素材校验失败")
		}
		if err = verifyStored(ctx, store, r, resource.ID); err != nil {
			return report, err
		}
		m := MediaMapping{SourceKey: r.Key, Owner: r.Owner, SHA256: r.SHA, ResourceID: resource.ID, CreatedAt: time.Now().UTC()}
		result := target.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&m)
		if result.Error != nil {
			return report, result.Error
		}
		if result.RowsAffected != 1 {
			return report, errors.New("旧素材迁移映射发生并发冲突")
		}
		report.Imported++
	}
	return report, tx.Commit()
}
func verifyFile(files fs.FS, r mediaSource) error {
	f, err := files.Open(r.Key)
	if err != nil {
		return fmt.Errorf("旧素材不可读取: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != r.Size {
		return errors.New("旧素材文件大小或类型不匹配")
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil || n != r.Size || hex.EncodeToString(h.Sum(nil)) != strings.ToLower(r.SHA) {
		return errors.New("旧素材文件校验失败")
	}
	return nil
}
func verifyStored(ctx context.Context, store MediaStore, r mediaSource, id string) error {
	resource, body, size, err := store.OpenStream(ctx, r.Owner, id, r.Size)
	if err != nil {
		return err
	}
	if body == nil {
		return errors.New("远程素材为空")
	}
	defer body.Close()
	if resource == nil || resource.UserID != r.Owner || resource.ID != id || size != r.Size {
		return errors.New("远程素材归属或大小不匹配")
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(body, r.Size+1))
	if err != nil {
		return errors.New("远程素材读取中断")
	}
	if n != r.Size {
		return errors.New("远程素材返回大小不匹配")
	}
	if hex.EncodeToString(h.Sum(nil)) != strings.ToLower(r.SHA) {
		return errors.New("远程素材内容哈希不匹配")
	}
	return nil
}
