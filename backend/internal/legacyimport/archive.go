package legacyimport

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"gorm.io/gorm"
)

type archiveSpec struct {
	Table string
	Keys  []string
}

var legacyTables = []archiveSpec{
	{"Creation", []string{"id"}}, {"WorkspaceProject", []string{"id"}}, {"WorkspaceRevision", []string{"projectId", "revision"}},
	{"WorkspaceTimeline", []string{"projectId"}}, {"WorkspaceTimelineRevision", []string{"projectId", "revision"}}, {"CanvasWorkflow", []string{"id"}},
	{"WorkspaceRun", []string{"id"}}, {"MediaAsset", []string{"key"}}, {"MediaAssetGroup", []string{"id"}},
	{"MediaAssetVersion", []string{"mediaKey"}}, {"MediaAssetTag", []string{"groupId", "value"}},
}
var columnName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

type archiveCell struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Value []byte `json:"value"`
}
type ArchivedRow struct {
	Table     string `gorm:"column:table_name;primaryKey;size:64"`
	SourceKey string `gorm:"primaryKey;size:64"`
	Owner     string `gorm:"not null;index;size:64"`
	Digest    string `gorm:"not null;size:64"`
	Payload   []byte `gorm:"not null"`
	CreatedAt time.Time
}

func (ArchivedRow) TableName() string { return "creative_legacy_archive" }

type ArchiveReport struct{ Total, Imported, AlreadyImported int }

// ArchiveSnapshot preserves each record as typed raw SQLite values before any
// format conversion. Ownership is checked before the target transaction starts.
// Existing records are never overwritten; changed sources cause a conflict.
func ArchiveSnapshot(ctx context.Context, source, accounts *sql.DB, target *gorm.DB) (ArchiveReport, error) {
	var report ArchiveReport
	if source == nil || accounts == nil || target == nil {
		return report, errors.New("归档配置无效")
	}
	if err := target.AutoMigrate(&ArchivedRow{}); err != nil {
		return report, err
	}
	tx, err := source.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return report, err
	}
	defer tx.Rollback()
	var all []ArchivedRow
	for _, spec := range legacyTables {
		cols, err := tableColumns(ctx, tx, spec.Table)
		if err != nil {
			return report, err
		}
		found := map[string]bool{}
		for _, col := range cols {
			found[col] = true
		}
		if !found["userId"] {
			return report, fmt.Errorf("旧数据缺少归属列: %s", spec.Table)
		}
		for _, key := range spec.Keys {
			if !found[key] {
				return report, fmt.Errorf("旧数据缺少主键: %s", spec.Table)
			}
		}
		query := "SELECT "
		for i, col := range cols {
			if i > 0 {
				query += ","
			}
			query += `typeof("` + col + `"),CAST("` + col + `" AS BLOB)`
		}
		query += ` FROM "` + spec.Table + `"`
		rows, err := tx.QueryContext(ctx, query)
		if err != nil {
			return report, err
		}
		for rows.Next() {
			cells := make([]archiveCell, len(cols))
			args := make([]any, 0, len(cols)*2)
			for i, col := range cols {
				cells[i].Name = col
				args = append(args, &cells[i].Type, &cells[i].Value)
			}
			if err = rows.Scan(args...); err != nil {
				rows.Close()
				return report, err
			}
			byName := map[string]archiveCell{}
			for _, cell := range cells {
				byName[cell.Name] = cell
			}
			owner := string(byName["userId"].Value)
			if owner == "" {
				rows.Close()
				return report, errors.New("旧数据缺少归属")
			}
			keys := make([]archiveCell, 0, len(spec.Keys))
			for _, key := range spec.Keys {
				cell := byName[key]
				if cell.Type == "null" || len(cell.Value) == 0 {
					rows.Close()
					return report, errors.New("旧数据主键无效")
				}
				keys = append(keys, cell)
			}
			keyJSON, err := json.Marshal(keys)
			if err != nil {
				rows.Close()
				return report, err
			}
			id := sha256.Sum256(keyJSON)
			payload, err := json.Marshal(cells)
			if err != nil {
				rows.Close()
				return report, err
			}
			hash := sha256.Sum256(payload)
			all = append(all, ArchivedRow{Table: spec.Table, SourceKey: hex.EncodeToString(id[:]), Owner: owner, Digest: hex.EncodeToString(hash[:]), Payload: payload, CreatedAt: time.Now().UTC()})
		}
		if err = rows.Err(); err != nil {
			rows.Close()
			return report, err
		}
		rows.Close()
	}
	report.Total = len(all)
	checked := map[string]bool{}
	for _, item := range all {
		if checked[item.Owner] {
			continue
		}
		var n int
		if err = accounts.QueryRowContext(ctx, `SELECT COUNT(*) FROM creative_accounts WHERE id=?`, item.Owner).Scan(&n); err != nil || n != 1 {
			return report, errors.New("旧作品所属账号未导入")
		}
		checked[item.Owner] = true
	}
	err = target.WithContext(ctx).Transaction(func(dst *gorm.DB) error {
		for _, item := range all {
			var previous ArchivedRow
			find := dst.Where("table_name = ? AND source_key = ?", item.Table, item.SourceKey).First(&previous).Error
			if find == nil {
				if previous.Owner != item.Owner || previous.Digest != item.Digest {
					return errors.New("旧数据归档冲突，未覆盖")
				}
				report.AlreadyImported++
				continue
			}
			if !errors.Is(find, gorm.ErrRecordNotFound) {
				return find
			}
			if createErr := dst.Create(&item).Error; createErr != nil {
				return createErr
			}
			report.Imported++
		}
		return nil
	})
	if err != nil {
		return ArchiveReport{Total: report.Total}, err
	}
	if err = tx.Commit(); err != nil {
		return ArchiveReport{Total: report.Total}, err
	}
	return report, nil
}
func tableColumns(ctx context.Context, tx *sql.Tx, table string) ([]string, error) {
	if !columnName.MatchString(table) {
		return nil, errors.New("旧数据表名无效")
	}
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info("`+table+`")`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var def sql.NullString
		if err = rows.Scan(&cid, &name, &typ, &notnull, &def, &pk); err != nil {
			return nil, err
		}
		if !columnName.MatchString(name) {
			return nil, errors.New("旧数据列名无效")
		}
		cols = append(cols, name)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(cols) == 0 {
		return nil, fmt.Errorf("旧数据表不存在: %s", table)
	}
	return cols, nil
}

// DecodeArchivedRow returns raw typed values for later deterministic conversion.
func DecodeArchivedRow(row ArchivedRow) (map[string]any, error) {
	var cells []archiveCell
	if err := json.Unmarshal(row.Payload, &cells); err != nil {
		return nil, err
	}
	out := make(map[string]any, len(cells))
	for _, c := range cells {
		switch c.Type {
		case "null":
			out[c.Name] = nil
		case "text":
			out[c.Name] = string(c.Value)
		case "blob":
			out[c.Name] = c.Value
		case "integer":
			v, e := strconv.ParseInt(string(c.Value), 10, 64)
			if e != nil {
				return nil, e
			}
			out[c.Name] = v
		case "real":
			v, e := strconv.ParseFloat(string(c.Value), 64)
			if e != nil {
				return nil, e
			}
			out[c.Name] = v
		default:
			return nil, errors.New("旧数据类型无效")
		}
	}
	return out, nil
}
