package legacyimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"

	"gorm.io/gorm"
)

type beefTVManifest struct {
	Media []struct {
		Path string `json:"path"`
		Size int64  `json:"size"`
		SHA  string `json:"sha256"`
	} `json:"media"`
}
type mappedFS struct {
	root  fs.FS
	paths map[string]string
}

func (m mappedFS) Open(name string) (fs.File, error) {
	path, ok := m.paths[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return m.root.Open(path)
}

// ImportBeefTVMedia imports a single owner's immutable source media into a
// destination account's TOS store, using the pre-existing checksum manifest.
// The source filesystem must prevent symlinks from escaping its root.
func ImportBeefTVMedia(ctx context.Context, source, accounts *sql.DB, files fs.FS, manifestJSON []byte, sourceOwner, destinationOwner string, target *gorm.DB, store MediaStore) (MediaReport, map[string]string, error) {
	var report MediaReport
	if source == nil || accounts == nil || files == nil || target == nil || store == nil || sourceOwner == "" || destinationOwner == "" {
		return report, nil, errors.New("BeefTV 素材迁移配置无效")
	}
	var manifest beefTVManifest
	if err := json.Unmarshal(manifestJSON, &manifest); err != nil {
		return report, nil, errors.New("旧素材清单无效")
	}
	type entry struct {
		size int64
		sha  string
	}
	listed := map[string]entry{}
	for _, item := range manifest.Media {
		if !fs.ValidPath(item.Path) || strings.Contains(item.Path, "\\") || item.Size <= 0 || len(item.SHA) != 64 {
			return report, nil, errors.New("旧素材清单条目无效")
		}
		if _, ok := listed[item.Path]; ok {
			return report, nil, errors.New("旧素材清单路径重复")
		}
		listed[item.Path] = entry{item.Size, item.SHA}
	}
	temp, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		return report, nil, err
	}
	defer temp.Close()
	temp.SetMaxOpenConns(1)
	if _, err = temp.ExecContext(ctx, `CREATE TABLE MediaAsset (key TEXT,userId TEXT,contentType TEXT,displayName TEXT,size INTEGER,sha256 TEXT)`); err != nil {
		return report, nil, err
	}
	rows, err := source.QueryContext(ctx, `SELECT id,user_id,object_key,size,kind,mime_type,status,provider FROM resources ORDER BY id`)
	if err != nil {
		return report, nil, err
	}
	paths := map[string]string{}
	oldIDs := map[string]bool{}
	preflight := map[string]mediaSource{}
	for rows.Next() {
		var id, owner, path, kind, mime, status, provider string
		var size int64
		if err = rows.Scan(&id, &owner, &path, &size, &kind, &mime, &status, &provider); err != nil {
			rows.Close()
			return report, nil, err
		}
		item, ok := listed[path]
		if !ok || owner != sourceOwner || provider != "local" || status != "ready" || size != item.size || !safeKey.MatchString(id) {
			rows.Close()
			return report, nil, errors.New("BeefTV 素材归属或完整性不匹配")
		}
		key := "beeftv-" + id
		paths[key] = path
		oldIDs[id] = true
		preflight[key] = mediaSource{Key: key, Owner: destinationOwner, MIME: mime, Name: kind, Size: size, SHA: item.sha}
		if _, err = temp.ExecContext(ctx, `INSERT INTO MediaAsset VALUES (?,?,?,?,?,?)`, key, destinationOwner, mime, kind, size, item.sha); err != nil {
			rows.Close()
			return report, nil, err
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return report, nil, err
	}
	rows.Close()
	if len(paths) != len(manifest.Media) {
		return report, nil, errors.New("BeefTV 素材与快照清单数量不一致")
	}
	if err = target.AutoMigrate(&MediaMapping{}); err != nil {
		return report, nil, err
	}
	var accountCount int
	if err = accounts.QueryRowContext(ctx, `SELECT COUNT(*) FROM creative_accounts WHERE id = ?`, destinationOwner).Scan(&accountCount); err != nil || accountCount != 1 {
		return report, nil, errors.New("目标账号不存在")
	}
	// Confirm every source file before creating any mapping or object.
	mapped := mappedFS{root: files, paths: paths}
	for _, item := range preflight {
		if err = verifyFile(mapped, item); err != nil {
			return report, nil, err
		}
	}
	// Reuse already verified same-account content before considering a PUT.
	// This avoids rewriting content-addressed objects imported by another source.
	for key, item := range preflight {
		var old MediaMapping
		lookup := target.WithContext(ctx).Where("source_key = ?", key).First(&old).Error
		if lookup == nil {
			continue
		}
		if !errors.Is(lookup, gorm.ErrRecordNotFound) {
			return report, nil, lookup
		}
		var candidates []struct{ ID string }
		if err = target.WithContext(ctx).Table("creative_tos_resources").Select("id").Where("owner = ? AND sha256 = ? AND size = ? AND status = ?", destinationOwner, item.SHA, item.Size, "ready").Order("id").Limit(1).Find(&candidates).Error; err != nil {
			return report, nil, err
		}
		if len(candidates) == 0 {
			continue
		}
		if err = verifyStored(ctx, store, item, candidates[0].ID); err != nil {
			return report, nil, err
		}
		if err = target.WithContext(ctx).Create(&MediaMapping{SourceKey: key, Owner: destinationOwner, SHA256: item.SHA, ResourceID: candidates[0].ID}).Error; err != nil {
			return report, nil, err
		}
	}
	report, err = ImportMedia(ctx, temp, accounts, mapped, target, store)
	if err != nil {
		return report, nil, err
	}
	mapping := map[string]string{}
	for id := range oldIDs {
		var m MediaMapping
		if err = target.WithContext(ctx).Where("source_key = ? AND owner = ?", "beeftv-"+id, destinationOwner).First(&m).Error; err != nil {
			return report, nil, err
		}
		mapping[id] = m.ResourceID
	}
	return report, mapping, nil
}
