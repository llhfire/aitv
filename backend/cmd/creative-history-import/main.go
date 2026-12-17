package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"infinite-canvas/backend/internal/creativehistory"
)

func open(path string, readonly bool) (*gorm.DB, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("必须使用绝对路径")
	}
	u := url.URL{Scheme: "file", Path: path}
	if readonly {
		u.RawQuery = "mode=ro&_query_only=1"
	} else {
		u.RawQuery = "mode=rw"
	}
	return gorm.Open(sqlite.Open(u.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
}

func run(snapshot, canvasPath, accountsPath, keyDir string, details bool) error {
	if !filepath.IsAbs(snapshot) || !filepath.IsAbs(canvasPath) || !filepath.IsAbs(accountsPath) {
		return errors.New("必须使用绝对路径")
	}
	if details {
		if err := creativehistory.CheckDetailKey(keyDir); err != nil {
			return err
		}
	}
	sourcePath := filepath.Join(snapshot, "open_ai_canvas.db")
	manifestPath := filepath.Join(snapshot, "manifest.json")
	if err := rejectWAL(sourcePath); err != nil {
		return err
	}
	f, err := os.Open(sourcePath)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	_ = f.Close()
	if err != nil {
		return err
	}
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}
	h.Write(manifest)
	fingerprint := hex.EncodeToString(h.Sum(nil))
	sourceURL := url.URL{Scheme: "file", Path: sourcePath, RawQuery: "mode=ro&immutable=1&_query_only=1"}
	source, err := gorm.Open(sqlite.Open(sourceURL.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return err
	}
	sd, _ := source.DB()
	defer sd.Close()
	canvas, err := open(canvasPath, true)
	if err != nil {
		return err
	}
	cd, _ := canvas.DB()
	defer cd.Close()
	accounts, err := open(accountsPath, false)
	if err != nil {
		return err
	}
	ad, _ := accounts.DB()
	defer ad.Close()
	var owner string
	if err = canvas.Raw("select owner from creative_beeftv_imports where id = ?", fingerprint).Scan(&owner).Error; err != nil || owner == "" {
		return errors.New("未找到同一快照的画布迁移记录")
	}
	var count int64
	if err = accounts.Table("creative_accounts").Where("id = ? AND disabled = ?", owner, false).Count(&count).Error; err != nil || count != 1 {
		return errors.New("映射目标账号不可用")
	}
	n, err := creativehistory.Import(context.Background(), source, canvas, accounts, fingerprint)
	if err != nil {
		return err
	}
	fmt.Printf("已校验归档任务：%d\n", n)
	if details {
		matched, excluded, err := creativehistory.ImportDetails(context.Background(), source, accounts, keyDir, fingerprint, owner)
		if err != nil {
			return err
		}
		fmt.Printf("已校验日志：%d，未匹配跳过：%d\n", matched, excluded)
	}
	return nil
}

func rejectWAL(sourcePath string) error {
	info, err := os.Stat(sourcePath + "-wal")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != 0 {
		return errors.New("旧快照存在未合并 WAL，不能核验快照指纹")
	}
	return nil
}
func main() {
	snapshot := flag.String("snapshot", "", "read-only snapshot directory")
	canvas := flag.String("canvas-db", "", "existing migrated canvas db")
	accounts := flag.String("accounts-db", "", "isolated destination account db")
	details := flag.Bool("details", false, "import encrypted raw history details")
	keyDir := flag.String("key-dir", "", "directory containing existing encryption key")
	flag.Parse()
	if err := run(*snapshot, *canvas, *accounts, *keyDir, *details); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
