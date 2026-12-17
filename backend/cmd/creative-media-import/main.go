// creative-media-import performs an isolated, resumable, non-destructive import.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	_ "github.com/mattn/go-sqlite3"
	"gorm.io/gorm/logger"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/legacyimport"
	"infinite-canvas/backend/internal/tosassets"
)

func readOnly(path string) (*sql.DB, error) {
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return nil, err
	}
	if err = db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
func run(ctx context.Context, root, snapshot, envPath string, archiveOnly, importEmptyCanvases bool) error {
	if !filepath.IsAbs(root) || !filepath.IsAbs(snapshot) {
		return errors.New("路径必须为绝对路径")
	}
	root = filepath.Clean(root)
	snapshot = filepath.Clean(snapshot)
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return errors.New("迁移目录必须是私有目录")
	}
	marker, err := os.ReadFile(filepath.Join(root, ".creative-preview-only"))
	if err != nil || string(marker) != "creative-preview-v1\n" {
		return errors.New("缺少独立预览目录标记")
	}
	if _, err = os.Stat(filepath.Join(snapshot, "manifest.json")); err != nil {
		return errors.New("快照清单不存在")
	}
	src, err := readOnly(filepath.Join(snapshot, "studio.sqlite"))
	if err != nil {
		return err
	}
	defer src.Close()
	accounts, err := readOnly(filepath.Join(root, "accounts.sqlite"))
	if err != nil {
		return err
	}
	defer accounts.Close()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(root, "media-import.sqlite")})
	if err != nil {
		return err
	}
	db.Logger = logger.Default.LogMode(logger.Silent)
	raw, err := db.DB()
	if err != nil {
		return err
	}
	defer raw.Close()
	archived, err := legacyimport.ArchiveSnapshot(ctx, src, accounts, db)
	fmt.Printf("旧记录总数=%d，本次归档=%d，已存在=%d\n", archived.Total, archived.Imported, archived.AlreadyImported)
	if err != nil {
		return err
	}
	if importEmptyCanvases {
		canvasPath := filepath.Join(root, "canvas", "open_ai_canvas.db")
		info, err := os.Lstat(canvasPath)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("独立画布数据库不存在")
		}
		canvasDB, err := database.Open(database.Config{Driver: "sqlite", DSN: canvasPath})
		if err != nil {
			return err
		}
		canvasDB.Logger = logger.Default.LogMode(logger.Silent)
		canvasSQL, err := canvasDB.DB()
		if err != nil {
			return err
		}
		defer canvasSQL.Close()
		converted, err := legacyimport.ImportEmptyCanvases(ctx, db, canvasDB)
		fmt.Printf("旧画布总数=%d，本次导入=%d，已存在=%d，需后续转换=%d\n", converted.Total, converted.Imported, converted.AlreadyImported, converted.NeedsConversion)
		if err != nil {
			return err
		}
	}
	if archiveOnly {
		return nil
	}
	media, err := os.OpenRoot(filepath.Join(snapshot, "media"))
	if err != nil {
		return err
	}
	defer media.Close()
	cfg, err := tosassets.LoadPrivateConfig(envPath)
	if err != nil {
		return errors.New("TOS 配置无效")
	}
	temp := filepath.Join(root, "media-import-temp")
	if err = os.Mkdir(temp, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	store, err := tosassets.New(db, tosassets.TOSBackend{Config: cfg}, temp)
	if err != nil {
		return err
	}
	report, err := legacyimport.ImportMedia(ctx, src, accounts, media.FS(), db, store)
	fmt.Printf("素材总数=%d，本次导入=%d，已验证的历史导入=%d\n", report.Total, report.Imported, report.AlreadyImported)
	return err
}
func main() {
	root := flag.String("root", "", "isolated preview root")
	snapshot := flag.String("snapshot", "", "legacy snapshot directory")
	env := flag.String("tos-env-file", "", "existing TOS configuration file")
	archiveOnly := flag.Bool("archive-only", false, "archive metadata without object operations")
	importEmptyCanvases := flag.Bool("import-empty-canvases", false, "add safely convertible empty canvases")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *root, *snapshot, *env, *archiveOnly, *importEmptyCanvases); err != nil {
		log.Fatal(err)
	}
}
