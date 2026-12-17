package legacyimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/model"
)

type CanvasMapping struct {
	SourceKey string `gorm:"primaryKey;size:64"`
	Owner     string `gorm:"not null;index;size:64"`
	Digest    string `gorm:"not null;size:64"`
	CanvasID  string `gorm:"not null;uniqueIndex;size:80"`
	CreatedAt time.Time
}

func (CanvasMapping) TableName() string { return "creative_legacy_canvas_mappings" }

type CanvasReport struct{ Total, Imported, AlreadyImported, NeedsConversion int }

// ImportEmptyCanvases only converts empty documents of the known source shape.
// Other documents remain archived, not silently flattened or overwritten.
func ImportEmptyCanvases(ctx context.Context, archive, canvasDB *gorm.DB) (CanvasReport, error) {
	var report CanvasReport
	if archive == nil || canvasDB == nil || !canvasDB.Migrator().HasTable(&model.CanvasProject{}) {
		return report, errors.New("目标画布数据库不可用")
	}
	if err := canvasDB.AutoMigrate(&CanvasMapping{}); err != nil {
		return report, err
	}
	var rows []ArchivedRow
	if err := archive.WithContext(ctx).Where("table_name = ?", "WorkspaceProject").Find(&rows).Error; err != nil {
		return report, err
	}
	report.Total = len(rows)
	for _, row := range rows {
		values, err := DecodeArchivedRow(row)
		if err != nil {
			return report, err
		}
		raw, ok := values["document"].(string)
		if !ok {
			report.NeedsConversion++
			continue
		}
		var doc map[string]json.RawMessage
		if json.Unmarshal([]byte(raw), &doc) != nil {
			report.NeedsConversion++
			continue
		}
		safe := true
		for key := range doc {
			if key != "version" && key != "nodes" && key != "edges" {
				safe = false
			}
		}
		var nodes, edges []json.RawMessage
		if !safe || json.Unmarshal(doc["nodes"], &nodes) != nil || json.Unmarshal(doc["edges"], &edges) != nil || nodes == nil || edges == nil || len(nodes) != 0 || len(edges) != 0 {
			report.NeedsConversion++
			continue
		}
		sourceID, ok := values["id"].(string)
		if !ok || sourceID == "" || row.Owner == "" {
			return report, errors.New("旧画布归属或标识缺失")
		}
		var history int64
		if err = archive.WithContext(ctx).Model(&ArchivedRow{}).Where("owner = ? AND table_name IN ?", row.Owner, []string{"WorkspaceRevision", "WorkspaceTimeline", "WorkspaceTimelineRevision"}).Count(&history).Error; err != nil {
			return report, err
		}
		// Until history conversion exists, never omit any user's associated history.
		if history > 0 {
			report.NeedsConversion++
			continue
		}
		title, _ := values["title"].(string)
		title = strings.TrimSpace(title)
		if title == "" {
			title = "旧画布"
		}
		digest := sha256.Sum256([]byte(row.Owner + "\x00" + sourceID))
		id := "legacy-" + hex.EncodeToString(digest[:16])
		created := parseLegacyTime(values["createdAt"])
		updated := parseLegacyTime(values["updatedAt"])
		payload, err := json.Marshal(map[string]any{"id": id, "title": title, "nodes": []any{}, "connections": []any{}, "viewport": map[string]any{"x": 0, "y": 0, "k": 1}, "createdAt": created, "updatedAt": updated, "revision": 1})
		if err != nil {
			return report, err
		}
		result := canvasDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var existing CanvasMapping
			err := tx.Where("source_key = ?", row.SourceKey).First(&existing).Error
			if err == nil {
				if existing.Owner != row.Owner || existing.Digest != row.Digest || existing.CanvasID != id {
					return errors.New("旧画布映射冲突")
				}
				report.AlreadyImported++
				return nil
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			var count int64
			if err = tx.Model(&model.CanvasProject{}).Where("id = ?", id).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return errors.New("目标画布标识已存在，未覆盖")
			}
			canvas := model.CanvasProject{ID: id, UserID: row.Owner, Title: title, PayloadJSON: string(payload), Revision: 1, CreatedAt: created, UpdatedAt: updated}
			if err = tx.Create(&canvas).Error; err != nil {
				return fmt.Errorf("创建旧画布副本失败: %w", err)
			}
			if err = tx.Create(&CanvasMapping{SourceKey: row.SourceKey, Owner: row.Owner, Digest: row.Digest, CanvasID: id, CreatedAt: time.Now().UTC()}).Error; err != nil {
				return err
			}
			report.Imported++
			return nil
		})
		if result != nil {
			return report, result
		}
	}
	return report, nil
}
func parseLegacyTime(value any) time.Time {
	if text, ok := value.(string); ok {
		if stamp, err := time.Parse(time.RFC3339Nano, text); err == nil {
			return stamp
		}
	}
	return time.Now().UTC()
}
