// creative-account-import imports an immutable backup into a new database.
// It does not connect the accounts to the desktop workspace or migrate media.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
)

func fingerprint(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err = io.Copy(h, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func run(ctx context.Context, sourcePath, targetPath string) error {
	if !filepath.IsAbs(sourcePath) || !filepath.IsAbs(targetPath) || filepath.Clean(sourcePath) == filepath.Clean(targetPath) {
		return errors.New("source and target must be different absolute paths")
	}
	info, err := os.Lstat(sourcePath)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("source must be a regular snapshot file")
	}
	if wal, err := os.Stat(sourcePath + "-wal"); err == nil && wal.Size() > 0 {
		return errors.New("source has a WAL; create a consistent backup first")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	before, err := fingerprint(sourcePath)
	if err != nil {
		return err
	}
	created, err := os.OpenFile(targetPath, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if err = created.Close(); err != nil {
		return err
	}
	sourceURL := (&url.URL{Scheme: "file", Path: sourcePath}).String() + "?mode=ro&immutable=1&_query_only=1&_busy_timeout=5000"
	source, err := sql.Open("sqlite3", sourceURL)
	if err != nil {
		return err
	}
	defer source.Close()
	if err = source.PingContext(ctx); err != nil {
		return err
	}
	target, err := database.Open(database.Config{Driver: "sqlite", DSN: targetPath})
	if err != nil {
		return err
	}
	db, err := target.DB()
	if err != nil {
		return err
	}
	defer db.Close()
	store := creativestudio.NewStore(target.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}))
	if err = store.Migrate(); err != nil {
		return err
	}
	if err = store.ImportLegacySnapshot(ctx, source, before); err != nil {
		return err
	}
	after, err := fingerprint(sourcePath)
	if err != nil {
		return err
	}
	if before != after {
		return errors.New("source snapshot changed during import; do not use target")
	}
	return nil
}
func main() {
	source := flag.String("source-snapshot", "", "absolute path to a consistent, immutable legacy SQLite backup")
	target := flag.String("target", "", "absolute path to a new account database")
	flag.Parse()
	if err := run(context.Background(), *source, *target); err != nil {
		fmt.Fprintln(os.Stderr, "import failed:", err)
		os.Exit(1)
	}
	fmt.Println("Account, balance and legacy audit records imported into the new database; source unchanged.")
}
