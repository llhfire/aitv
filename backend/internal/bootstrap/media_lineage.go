package bootstrap

import (
	"context"
	"encoding/json"
	"errors"

	"infinite-canvas/backend/internal/assets"
	"infinite-canvas/backend/internal/model"
)

// MediaLineage is a bounded read-only view of imported BeefTV records. IDs
// must still be checked against the caller's independently owned media store.
type MediaLineage struct {
	Versions []MediaLineageVersion `json:"versions"`
	History  []MediaLineageHistory `json:"history"`
	Projects []MediaLineageProject `json:"projects"`
	Current  []MediaLineageCanvas  `json:"current"`
}
type MediaLineageCanvas struct {
	CanvasID    string `json:"canvasId"`
	CanvasTitle string `json:"canvasTitle"`
}
type MediaLineageVersion struct {
	AssetID    string `json:"assetId"`
	Title      string `json:"title"`
	ResourceID string `json:"resourceId"`
	Version    int    `json:"version"`
}
type MediaLineageHistory struct {
	CanvasID    string `json:"canvasId"`
	CanvasTitle string `json:"canvasTitle"`
	SnapshotID  string `json:"snapshotId"`
	Revision    int64  `json:"revision"`
}
type MediaLineageProject struct {
	ProjectID   string `json:"projectId"`
	ProjectName string `json:"projectName"`
}

func (r *Runtime) ReadMediaLineage(ctx context.Context, owner, resource string) (MediaLineage, error) {
	var result MediaLineage
	db := r.db.WithContext(ctx)
	// The canonical canvas history extractor understands resource locator fields
	// and does not mistake free-text prompts for links. Bound total parsing work;
	// reject instead of presenting an incomplete index as an exhaustive result.
	var limits struct {
		Count   int64
		Bytes   int64
		Largest int64
	}
	if err := db.Model(&model.CanvasProject{}).Where("user_id=?", owner).Select("COUNT(*) AS count,COALESCE(SUM(LENGTH(CAST(payload_json AS BLOB))),0) AS bytes,COALESCE(MAX(LENGTH(CAST(payload_json AS BLOB))),0) AS largest").Scan(&limits).Error; err != nil {
		return result, err
	}
	if limits.Count > 1000 || limits.Bytes > 64<<20 || limits.Largest > 8<<20 {
		return result, errors.New("画布引用超过安全扫描上限")
	}
	var canvases []model.CanvasProject
	if err := db.Select("id,title,payload_json").Where("user_id=? AND LENGTH(CAST(payload_json AS BLOB))<=?", owner, 8<<20).Order("id").Limit(1001).Find(&canvases).Error; err != nil {
		return result, err
	}
	if len(canvases) > 1000 || int64(len(canvases)) != limits.Count {
		return result, errors.New("画布引用扫描期间数据变化，请重试")
	}
	total := 0
	for _, item := range canvases {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		total += len(item.PayloadJSON)
		if total > 64<<20 {
			return result, errors.New("画布引用超过安全扫描上限")
		}
		var document map[string]any
		if err := json.Unmarshal([]byte(item.PayloadJSON), &document); err != nil || document == nil {
			return result, errors.New("画布引用无法完整解析")
		}
		refs := map[string]struct{}{}
		if err := assets.CollectOwnedDocumentReferencesFromDecoded(item.PayloadJSON, document, refs); err != nil {
			return result, errors.New("画布引用无法完整解析")
		}
		if _, ok := refs[resource]; ok {
			result.Current = append(result.Current, MediaLineageCanvas{CanvasID: item.ID, CanvasTitle: item.Title})
		}
	}
	// A resource can be shared by several versions and each must be scoped by
	// asset ownership. Only sibling versions of those assets are returned.
	err := db.Raw(`SELECT DISTINCT a.id AS asset_id,a.title,rep.resource_id,v.version
		FROM assets a JOIN asset_versions v ON v.asset_id=a.id JOIN asset_representations rep ON rep.asset_version_id=v.id
		WHERE a.user_id=? AND a.id IN (SELECT a2.id FROM assets a2 JOIN asset_versions v2 ON v2.asset_id=a2.id JOIN asset_representations r2 ON r2.asset_version_id=v2.id WHERE a2.user_id=? AND r2.resource_id=?)
		ORDER BY a.id,v.version LIMIT 500`, owner, owner, resource).Scan(&result.Versions).Error
	if err != nil {
		return result, err
	}
	if db.Migrator().HasTable("creative_beeftv_snapshot_refs") {
		err = db.Raw(`SELECT DISTINCT c.id AS canvas_id,c.title AS canvas_title,s.id AS snapshot_id,s.revision
			FROM creative_beeftv_snapshot_refs p JOIN canvas_snapshots s ON s.id=p.snapshot_id JOIN canvas_projects c ON c.id=s.canvas_id
			WHERE p.owner=? AND s.user_id=? AND c.user_id=? AND p.resource_id=? ORDER BY s.revision DESC LIMIT 500`, owner, owner, owner, resource).Scan(&result.History).Error
		if err != nil {
			return result, err
		}
	}
	if db.Migrator().HasTable("canvas_snapshot_resources") {
		var native []MediaLineageHistory
		err = db.Raw(`SELECT DISTINCT c.id AS canvas_id,c.title AS canvas_title,s.id AS snapshot_id,s.revision
			FROM canvas_snapshot_resources p JOIN canvas_snapshots s ON s.id=p.snapshot_id JOIN canvas_projects c ON c.id=s.canvas_id
			WHERE s.user_id=? AND c.user_id=? AND p.resource_id=? ORDER BY s.revision DESC LIMIT 500`, owner, owner, resource).Scan(&native).Error
		if err != nil {
			return result, err
		}
		seen := map[string]bool{}
		for _, row := range result.History {
			seen[row.SnapshotID] = true
		}
		for _, row := range native {
			if !seen[row.SnapshotID] && len(result.History) < 500 {
				result.History = append(result.History, row)
				seen[row.SnapshotID] = true
			}
		}
	}
	err = db.Raw(`SELECT DISTINCT p.id AS project_id,p.name AS project_name FROM projects p JOIN project_asset_links l ON l.project_id=p.id JOIN assets a ON a.id=l.asset_id JOIN asset_versions v ON v.asset_id=a.id JOIN asset_representations rep ON rep.asset_version_id=v.id WHERE p.user_id=? AND a.user_id=? AND rep.resource_id=? ORDER BY p.name LIMIT 500`, owner, owner, resource).Scan(&result.Projects).Error
	return result, err
}
