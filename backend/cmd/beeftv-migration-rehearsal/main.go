// beeftv-migration-rehearsal runs only inside a marked private lab directory.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/legacyimport"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/tosassets"
	"io"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
)

func run(ctx context.Context, root, snapshot, tosFile string) error {
	if !filepath.IsAbs(root) || !filepath.IsAbs(snapshot) {
		return errors.New("路径必须为绝对路径")
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return errors.New("演练目录必须私有")
	}
	marker, err := os.ReadFile(filepath.Join(root, ".beeftv-migration-rehearsal"))
	if err != nil || string(marker) != "beeftv-migration-rehearsal-v1\n" {
		return errors.New("缺少专用演练标记")
	}
	sourcePath := filepath.Join(snapshot, "open_ai_canvas.db")
	if wal, err := os.Stat(sourcePath + "-wal"); err == nil && wal.Size() != 0 {
		return errors.New("快照含未合并 WAL，不允许演练")
	}
	manifest, err := os.ReadFile(filepath.Join(snapshot, "manifest.json"))
	if err != nil {
		return err
	}
	f, err := os.Open(sourcePath)
	if err != nil {
		return err
	}
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		f.Close()
		return err
	}
	f.Close()
	h.Write(manifest)
	fingerprint := hex.EncodeToString(h.Sum(nil))
	sourceURL := url.URL{Scheme: "file", Path: sourcePath, RawQuery: "mode=ro&_query_only=1"}
	source, err := gorm.Open(sqlite.Open(sourceURL.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return err
	}
	sourceDB, err := source.DB()
	if err != nil {
		return err
	}
	defer sourceDB.Close()
	var sourceOwners []string
	if err = source.Raw(`SELECT DISTINCT user_id FROM resources`).Scan(&sourceOwners).Error; err != nil || len(sourceOwners) != 1 || sourceOwners[0] == "" {
		return errors.New("旧数据必须有且仅有一个素材所有者")
	}
	accountURL := url.URL{Scheme: "file", Path: filepath.Join(root, "accounts.sqlite"), RawQuery: "mode=ro&_query_only=1"}
	account, err := gorm.Open(sqlite.Open(accountURL.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return err
	}
	accountDB, _ := account.DB()
	defer accountDB.Close()
	var owner string
	if err = accountDB.QueryRowContext(ctx, `SELECT id FROM creative_accounts WHERE username=? AND role='admin' AND disabled=0`, "admin@admin.com").Scan(&owner); err != nil {
		return errors.New("演练管理员账号不存在")
	}
	files, err := os.OpenRoot(filepath.Join(snapshot, "resources"))
	if err != nil {
		return err
	}
	defer files.Close()
	cfg, err := tosassets.LoadPrivateConfig(tosFile)
	if err != nil {
		return err
	}
	temp := filepath.Join(root, "temp")
	if err = os.Mkdir(temp, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	mediaDB, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(root, "media.sqlite")})
	if err != nil {
		return err
	}
	mediaDB.Logger = logger.Default.LogMode(logger.Silent)
	mediaSQL, _ := mediaDB.DB()
	defer mediaSQL.Close()
	store, err := tosassets.New(mediaDB, tosassets.TOSBackend{Config: cfg}, temp)
	if err != nil {
		return err
	}
	mediaReport, mapping, err := legacyimport.ImportBeefTVMedia(ctx, sourceDB, accountDB, files.FS(), manifest, sourceOwners[0], owner, mediaDB, store)
	fmt.Printf("旧素材总数=%d，本次导入=%d，已验证=%d\n", mediaReport.Total, mediaReport.Imported, mediaReport.AlreadyImported)
	if err != nil {
		return err
	}
	canvasDB, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(root, "canvas.sqlite")})
	if err != nil {
		return err
	}
	canvasDB.Logger = logger.Default.LogMode(logger.Silent)
	canvasSQL, _ := canvasDB.DB()
	defer canvasSQL.Close()
	if err = canvasDB.AutoMigrate(&model.CanvasProject{}, &model.CanvasLibraryFolder{}, &model.CanvasSnapshot{}, &model.Asset{}, &model.AssetVersion{}, &model.AssetRepresentation{}); err != nil {
		return err
	}
	report, err := legacyimport.ImportBeefTVGraphs(ctx, source, canvasDB, sourceOwners[0], owner, fingerprint, mapping, store)
	fmt.Printf("画布=%d，文件夹=%d，历史=%d，历史引用=%d，素材=%d，版本=%d，表现=%d，已导入=%t\n", report.Canvases, report.Folders, report.Snapshots, report.SnapshotRefs, report.Assets, report.Versions, report.Representations, report.AlreadyImported)
	return err
}
func main() {
	root := flag.String("root", "", "private rehearsal directory")
	snapshot := flag.String("snapshot", "", "BeefTV immutable snapshot")
	tos := flag.String("tos-env-file", "", "server TOS credentials file")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *root, *snapshot, *tos); err != nil {
		log.Fatal(err)
	}
}
