// creative-model-repair updates a known imported model endpoint only inside a
// separately marked preview. It stores an exclusive private pre-change backup.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
)

func run(root, oldEndpoint string) error {
	if !filepath.IsAbs(root) || !strings.HasPrefix(oldEndpoint, "https://") || !strings.HasSuffix(oldEndpoint, "/v1") {
		return errors.New("invalid repair parameters")
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return errors.New("invalid isolated directory")
	}
	for name, expected := range map[string]string{".creative-preview-only": "creative-preview-v1\n", ".creative-model-repair-only": "model-endpoint-repair-v1\n"} {
		b, e := os.ReadFile(filepath.Join(root, name))
		if e != nil || string(b) != expected {
			return errors.New("missing explicit isolated repair marker")
		}
	}
	path := filepath.Join(root, "accounts.sqlite")
	info, err = os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("missing isolated accounts")
	}
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: path})
	if err != nil {
		return err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	if err = database.ConfigurePool(db); err != nil {
		return err
	}
	var admin creativestudio.Account
	if err = db.Where("username = ? AND role = ? AND disabled = ?", "admin@admin.com", "admin", false).Take(&admin).Error; err != nil {
		return errors.New("admin unavailable")
	}
	var rows []creativestudio.StageModel
	if err = db.Where("stage IN ?", []string{"video_generate", "video_edit"}).Find(&rows).Error; err != nil {
		return err
	}
	type backupRow struct {
		Stage, Model, Endpoint, EncryptedKey, UpdatedBy string
		Version                                         int64
		Verified                                        bool
		UpdatedAt                                       string
	}
	var selected []creativestudio.StageModel
	var backup []backupRow
	for _, row := range rows {
		if row.Endpoint != oldEndpoint || row.Model != "doubao-seedance-2-5-flash" {
			continue
		}
		selected = append(selected, row)
		backup = append(backup, backupRow{row.Stage, row.Model, row.Endpoint, row.EncryptedKey, row.UpdatedBy, row.Version, row.Verified, row.UpdatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00")})
	}
	if len(selected) == 0 {
		fmt.Println("没有匹配的旧默认配置；未修改")
		return nil
	}
	backupBytes, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(root, "model-endpoint-before-repair.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errors.New("backup exists or is unavailable; no changes made")
	}
	if _, err = f.Write(backupBytes); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	newEndpoint := strings.TrimSuffix(oldEndpoint, "/v1") + "/api/v3"
	err = db.Transaction(func(tx *gorm.DB) error {
		for _, row := range selected {
			res := tx.Model(&creativestudio.StageModel{}).Where("stage = ? AND endpoint = ? AND model = ? AND version = ? AND encrypted_key = ?", row.Stage, oldEndpoint, row.Model, row.Version, row.EncryptedKey).Updates(map[string]any{"endpoint": newEndpoint, "version": row.Version + 1, "verified": false, "updated_by": admin.ID, "updated_at": time.Now().UTC()})
			if res.Error != nil || res.RowsAffected != 1 {
				return errors.New("model configuration changed during repair")
			}
			if err := tx.Create(&creativestudio.Audit{ID: uuid.NewString(), ActorID: admin.ID, TargetID: row.Stage, Action: "model_endpoint_repair", Detail: row.Model, CreatedAt: time.Now().UTC()}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Printf("已修正 %d 个匹配阶段，验证状态已重置；原配置已加密备份\n", len(selected))
	return nil
}
func main() {
	root := flag.String("root", "", "new isolated preview root")
	old := flag.String("expected-old-endpoint", "", "exact previously imported endpoint")
	flag.Parse()
	if err := run(*root, *old); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
