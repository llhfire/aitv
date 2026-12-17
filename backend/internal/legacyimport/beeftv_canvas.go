package legacyimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/model"
)

type BeefTVImport struct {
	ID                string `gorm:"primaryKey;size:64"`
	Owner             string `gorm:"size:64;not null"`
	ResourceMapDigest string `gorm:"size:64;not null"`
	CreatedAt         time.Time
}

func (BeefTVImport) TableName() string { return "creative_beeftv_imports" }

type BeefTVSnapshotRef struct {
	SnapshotID string `gorm:"primaryKey;size:36"`
	ResourceID string `gorm:"primaryKey;size:36"`
	Owner      string `gorm:"index;not null;size:64"`
}

func (BeefTVSnapshotRef) TableName() string { return "creative_beeftv_snapshot_refs" }

type BeefTVReport struct {
	Canvases, Snapshots, Folders, Assets, Versions, Representations, SnapshotRefs int
	AlreadyImported                                                               bool
}
type BeefTVMediaLookup interface {
	LookupResource(context.Context, string, string) (*model.Resource, error)
}

// ImportBeefTVGraphs copies verified single-owner graph data into an isolated
// workspace. Resource IDs must already refer to verified TOS objects owned by
// destinationOwner. Existing project IDs are never overwritten. Snapshot resource
// pins are kept separately until cloud resource GC gains an ownership-aware index.
func ImportBeefTVGraphs(ctx context.Context, source, target *gorm.DB, sourceOwner, destinationOwner, sourceFingerprint string, resourceIDs map[string]string, media BeefTVMediaLookup) (BeefTVReport, error) {
	var report BeefTVReport
	if source == nil || target == nil || media == nil || sourceOwner == "" || destinationOwner == "" || len(sourceFingerprint) != 64 {
		return report, errors.New("迁移参数无效")
	}
	if _, err := hex.DecodeString(sourceFingerprint); err != nil {
		return report, errors.New("快照摘要无效")
	}
	for oldID, newID := range resourceIDs {
		if oldID == "" || newID == "" {
			return report, errors.New("旧素材映射无效")
		}
		var original model.Resource
		if err := source.WithContext(ctx).Where("id = ? AND user_id = ?", oldID, sourceOwner).First(&original).Error; err != nil || original.Status != model.ResourceStatusReady {
			return report, errors.New("旧素材不存在或归属不匹配")
		}
		resource, err := media.LookupResource(ctx, destinationOwner, newID)
		if err != nil || resource == nil || resource.ID != newID || resource.UserID != destinationOwner || resource.Status != model.ResourceStatusReady || resource.Size != original.Size {
			return report, errors.New("目标素材不存在或归属不匹配")
		}
	}
	encoded, err := json.Marshal(resourceIDs)
	if err != nil {
		return report, err
	}
	mapHash := sha256.Sum256(encoded)
	mapDigest := hex.EncodeToString(mapHash[:])
	if err = target.AutoMigrate(&BeefTVImport{}, &BeefTVSnapshotRef{}); err != nil {
		return report, err
	}
	var projects []model.CanvasProject
	var folders []model.CanvasLibraryFolder
	var snapshots []model.CanvasSnapshot
	var assets []model.Asset
	var versions []model.AssetVersion
	var reps []model.AssetRepresentation
	if err = source.WithContext(ctx).Where("user_id = ?", sourceOwner).Find(&projects).Error; err != nil {
		return report, err
	}
	if err = source.WithContext(ctx).Where("user_id = ?", sourceOwner).Find(&folders).Error; err != nil {
		return report, err
	}
	if err = source.WithContext(ctx).Where("user_id = ?", sourceOwner).Find(&snapshots).Error; err != nil {
		return report, err
	}
	if err = source.WithContext(ctx).Where("user_id = ?", sourceOwner).Find(&assets).Error; err != nil {
		return report, err
	}
	projectIDs := map[string]bool{}
	folderIDs := map[string]bool{}
	assetIDs := map[string]bool{}
	snapshotIDs := map[string]bool{}
	for _, p := range projects {
		if p.ProjectID != "" {
			return report, errors.New("旧画布包含尚未支持的项目关联")
		}
		projectIDs[p.ID] = true
	}
	for _, f := range folders {
		folderIDs[f.ID] = true
	}
	for _, a := range assets {
		if a.FolderID != "" {
			return report, errors.New("旧素材文件夹尚未迁移")
		}
		assetIDs[a.ID] = true
	}
	for _, p := range projects {
		if p.LibraryFolderID != "" && !folderIDs[p.LibraryFolderID] {
			return report, errors.New("旧画布文件夹缺失")
		}
	}
	for _, s := range snapshots {
		if !projectIDs[s.CanvasID] {
			return report, errors.New("旧画布历史归属不一致")
		}
		snapshotIDs[s.ID] = true
	}
	if len(assets) > 0 {
		ids := make([]string, 0, len(assets))
		for id := range assetIDs {
			ids = append(ids, id)
		}
		if err = source.WithContext(ctx).Where("asset_id IN ?", ids).Find(&versions).Error; err != nil {
			return report, err
		}
	}
	if len(versions) > 0 {
		ids := make([]string, 0, len(versions))
		for _, v := range versions {
			ids = append(ids, v.ID)
		}
		if err = source.WithContext(ctx).Where("asset_version_id IN ?", ids).Find(&reps).Error; err != nil {
			return report, err
		}
	}
	var sourceRefs []model.CanvasSnapshotResource
	if len(snapshots) > 0 {
		ids := make([]string, 0, len(snapshots))
		for id := range snapshotIDs {
			ids = append(ids, id)
		}
		if err = source.WithContext(ctx).Where("snapshot_id IN ?", ids).Find(&sourceRefs).Error; err != nil {
			return report, err
		}
	}
	for i := range folders {
		folders[i].UserID = destinationOwner
		if folders[i].CoverResourceID != "" {
			mapped, ok := resourceIDs[folders[i].CoverResourceID]
			if !ok {
				return report, errors.New("文件夹封面素材缺少映射")
			}
			folders[i].CoverResourceID = mapped
		}
	}
	for i := range projects {
		projects[i].UserID = destinationOwner
		projects[i].PayloadJSON, err = mapBeefTVPayload(projects[i].PayloadJSON, resourceIDs)
		if err != nil {
			return report, err
		}
	}
	for i := range snapshots {
		snapshots[i].UserID = destinationOwner
		snapshots[i].PayloadJSON, err = mapBeefTVPayload(snapshots[i].PayloadJSON, resourceIDs)
		if err != nil {
			return report, err
		}
		snapshots[i].PayloadBytes = len([]byte(snapshots[i].PayloadJSON))
	}
	for i := range assets {
		assets[i].UserID = destinationOwner
		assets[i].PayloadJSON, err = mapBeefTVPayload(assets[i].PayloadJSON, resourceIDs)
		if err != nil {
			return report, err
		}
	}
	for i := range versions {
		versions[i].DefinitionJSON, err = mapBeefTVPayload(versions[i].DefinitionJSON, resourceIDs)
		if err != nil {
			return report, err
		}
	}
	for i := range reps {
		if reps[i].ResourceID != "" {
			mapped, ok := resourceIDs[reps[i].ResourceID]
			if !ok {
				return report, errors.New("旧素材版本缺少资源映射")
			}
			reps[i].ResourceID = mapped
		}
		reps[i].MetadataJSON, err = mapBeefTVPayload(reps[i].MetadataJSON, resourceIDs)
		if err != nil {
			return report, err
		}
	}
	var pins []BeefTVSnapshotRef
	for _, ref := range sourceRefs {
		mapped, ok := resourceIDs[ref.ResourceID]
		if !ok {
			return report, errors.New("旧画布历史缺少资源映射")
		}
		pins = append(pins, BeefTVSnapshotRef{SnapshotID: ref.SnapshotID, ResourceID: mapped, Owner: destinationOwner})
	}
	report = BeefTVReport{Canvases: len(projects), Snapshots: len(snapshots), Folders: len(folders), Assets: len(assets), Versions: len(versions), Representations: len(reps), SnapshotRefs: len(pins)}
	err = target.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var old BeefTVImport
		lookup := tx.Where("id = ?", sourceFingerprint).First(&old).Error
		if lookup == nil {
			if old.Owner != destinationOwner || old.ResourceMapDigest != mapDigest {
				return errors.New("旧快照映射冲突")
			}
			report.AlreadyImported = true
			return nil
		}
		if !errors.Is(lookup, gorm.ErrRecordNotFound) {
			return lookup
		}
		// Explicit Create calls fail on any existing ID and roll back the entire import.
		for _, batch := range []any{&folders, &projects, &snapshots, &assets, &versions, &reps, &pins} {
			if err := tx.Create(batch).Error; err != nil && !errors.Is(err, gorm.ErrEmptySlice) {
				return fmt.Errorf("旧画布导入失败: %w", err)
			}
		}
		return tx.Create(&BeefTVImport{ID: sourceFingerprint, Owner: destinationOwner, ResourceMapDigest: mapDigest, CreatedAt: time.Now().UTC()}).Error
	})
	return report, err
}
func mapBeefTVPayload(raw string, ids map[string]string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return raw, nil
	}
	var data any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&data); err != nil {
		return "", errors.New("旧画布数据不是有效 JSON")
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return "", errors.New("旧画布数据包含多余内容")
	}
	var walk func(any) (any, error)
	walk = func(value any) (any, error) {
		switch v := value.(type) {
		case string:
			if mapped, ok := ids[v]; ok {
				return mapped, nil
			}
			if strings.HasPrefix(v, "resource:") {
				id := strings.TrimPrefix(v, "resource:")
				mapped, ok := ids[id]
				if !ok {
					return nil, errors.New("旧画布素材缺少映射")
				}
				return "resource:" + mapped, nil
			}
			const prefix = "/api/resources/"
			if strings.HasPrefix(v, prefix) {
				part := strings.TrimPrefix(v, prefix)
				id, tail, _ := strings.Cut(part, "/")
				mapped, ok := ids[id]
				if !ok {
					return nil, errors.New("旧画布资源地址缺少映射")
				}
				if tail != "" {
					return prefix + mapped + "/" + tail, nil
				}
				return prefix + mapped, nil
			}
			for oldID := range ids {
				if strings.Contains(v, oldID) {
					return nil, errors.New("发现无法安全转换的旧素材引用")
				}
			}
			return v, nil
		case []any:
			for i := range v {
				next, err := walk(v[i])
				if err != nil {
					return nil, err
				}
				v[i] = next
			}
			return v, nil
		case map[string]any:
			for k, item := range v {
				next, err := walk(item)
				if err != nil {
					return nil, err
				}
				v[k] = next
			}
			return v, nil
		default:
			return value, nil
		}
	}
	data, err := walk(data)
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(data)
	return string(out), err
}
