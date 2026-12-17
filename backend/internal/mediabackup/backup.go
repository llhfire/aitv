// Package mediabackup keeps a resumable TOS copy of locally owned media.
package mediabackup

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"infinite-canvas/backend/internal/asset"
	"infinite-canvas/backend/internal/referencestorage"

	"gorm.io/gorm"
)

type Config struct {
	Enabled        bool   `json:"enabled"`
	R2Database     string `json:"r2Database,omitempty"`
	R2Blobs        string `json:"r2Blobs,omitempty"`
	StudioDatabase string `json:"studioDatabase,omitempty"`
	StudioMedia    string `json:"studioMedia,omitempty"`
}

type entry struct {
	Fingerprint string    `json:"fingerprint"`
	Bucket      string    `json:"bucket"`
	ObjectKey   string    `json:"objectKey"`
	Size        int64     `json:"size"`
	VerifiedAt  time.Time `json:"verifiedAt"`
}

type manifest struct {
	Version int              `json:"version"`
	Entries map[string]entry `json:"entries"`
}

type Worker struct {
	Dir    string
	DB     *gorm.DB
	upload func(context.Context, referencestorage.Config, string) (string, error)
}

func New(dir string, db *gorm.DB) *Worker {
	return &Worker{Dir: dir, DB: db, upload: func(ctx context.Context, c referencestorage.Config, path string) (string, error) {
		return referencestorage.Upload(ctx, c, path)
	}}
}

// Run retries incomplete work on every pass and after every restart. It never
// removes source files or remote objects and does not modify resource rows.
func (w *Worker) Run(ctx context.Context) {
	for {
		if err := w.Sync(ctx); err != nil && ctx.Err() == nil {
			log.Printf("media TOS backup incomplete: %v", err)
		}
		timer := time.NewTimer(30 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (w *Worker) Sync(ctx context.Context) error {
	body, err := os.ReadFile(filepath.Join(w.Dir, "media-backup.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var cfg Config
	if err = json.Unmarshal(body, &cfg); err != nil {
		return errors.New("媒体备份配置损坏")
	}
	if !cfg.Enabled {
		return nil
	}
	storage, err := referencestorage.Load(w.Dir)
	if err != nil || !storage.Enabled {
		return errors.New("TOS 备份配置不可用")
	}
	state, err := w.load()
	if err != nil {
		return err
	}
	var failures int
	store := asset.NewFileStore(w.Dir)
	rows, err := w.DB.WithContext(ctx).Table("resources").Select("id, object_key, size").Where("status = ? AND (provider = ? OR provider = ? OR provider IS NULL) AND (kind IN ? OR mime_type LIKE ? OR mime_type LIKE ? OR mime_type LIKE ?)", "ready", "local", "", []string{"image", "video", "audio"}, "image/%", "video/%", "audio/%").Rows()
	if err != nil {
		return errors.New("无法读取本地资源目录")
	}
	type localResource struct {
		id, key string
		size    int64
	}
	var resources []localResource
	for rows.Next() {
		var item localResource
		if err := rows.Scan(&item.id, &item.key, &item.size); err != nil {
			failures++
			continue
		}
		resources = append(resources, item)
	}
	if rows.Err() != nil {
		failures++
	}
	rows.Close()
	for _, item := range resources {
		id, key, size := item.id, item.key, item.size
		file, err := store.Open(key)
		if err != nil {
			failures++
			continue
		}
		path := file.Name()
		info, statErr := file.Stat()
		file.Close()
		if statErr != nil || info.Size() != size || size <= 0 {
			failures++
			continue
		}
		if err := w.copy(ctx, storage, &state, "beeftv:"+id, key, path, info); err != nil {
			failures++
		}
		if ctx.Err() != nil {
			break
		}
	}
	if cfg.R2Database != "" || cfg.R2Blobs != "" {
		if err := w.syncR2(ctx, storage, cfg, &state); err != nil {
			failures++
		}
	}
	if cfg.StudioDatabase != "" || cfg.StudioMedia != "" {
		if err := w.syncStudio(ctx, storage, cfg, &state); err != nil {
			failures++
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if failures > 0 {
		return fmt.Errorf("%d 项备份失败，将自动重试", failures)
	}
	return nil
}

func (w *Worker) syncStudio(ctx context.Context, storage referencestorage.Config, cfg Config, state *manifest) error {
	if !filepath.IsAbs(cfg.StudioDatabase) || !filepath.IsAbs(cfg.StudioMedia) {
		return errors.New("工作台素材目录无效")
	}
	u := &url.URL{Scheme: "file", Path: cfg.StudioDatabase}
	db, err := sql.Open("sqlite3", u.String()+"?mode=ro&_busy_timeout=5000")
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT key FROM MediaAsset WHERE lower(contentType) LIKE 'image/%' OR lower(contentType) LIKE 'video/%' OR lower(contentType) LIKE 'audio/%'`)
	if err != nil {
		return errors.New("无法读取工作台素材目录")
	}
	var keys []string
	failures := 0
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			failures++
			continue
		}
		keys = append(keys, key)
	}
	if rows.Err() != nil {
		failures++
	}
	rows.Close()
	for _, key := range keys {
		if key == "." || key == ".." || filepath.Base(key) != key || strings.ContainsAny(key, `/\`) {
			failures++
			continue
		}
		path := filepath.Join(cfg.StudioMedia, key)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
			failures++
			continue
		}
		if err = w.copy(ctx, storage, state, "studio:"+key, key, path, info); err != nil {
			failures++
		}
		if ctx.Err() != nil {
			break
		}
	}
	if failures > 0 {
		return errors.New("SaaS 工作台素材备份未完成")
	}
	return nil
}

var safeBlob = regexp.MustCompile(`^[a-f0-9]+$`)

func (w *Worker) syncR2(ctx context.Context, storage referencestorage.Config, cfg Config, state *manifest) error {
	if !filepath.IsAbs(cfg.R2Database) || !filepath.IsAbs(cfg.R2Blobs) {
		return errors.New("R2 本地源地址无效")
	}
	u := &url.URL{Scheme: "file", Path: cfg.R2Database}
	db, err := sql.Open("sqlite3", u.String()+"?mode=ro&_busy_timeout=5000")
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT key,blob_id,size FROM _mf_objects WHERE lower(http_metadata) LIKE '%image/%' OR lower(http_metadata) LIKE '%video/%' OR lower(http_metadata) LIKE '%audio/%'`)
	if err != nil {
		return errors.New("无法读取工作台资源目录")
	}
	failures := 0
	type r2Resource struct {
		key, blob string
		size      int64
	}
	var resources []r2Resource
	for rows.Next() {
		var item r2Resource
		if err := rows.Scan(&item.key, &item.blob, &item.size); err != nil || !safeBlob.MatchString(item.blob) {
			failures++
			continue
		}
		resources = append(resources, item)
	}
	if rows.Err() != nil {
		failures++
	}
	rows.Close()
	for _, item := range resources {
		key, blob, size := item.key, item.blob, item.size
		path := filepath.Join(cfg.R2Blobs, blob)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() != size || size <= 0 {
			failures++
			continue
		}
		if err := w.copy(ctx, storage, state, "workbench:"+key, blob, path, info); err != nil {
			failures++
		}
		if ctx.Err() != nil {
			break
		}
	}
	if failures > 0 {
		return errors.New("工作台素材备份未完成")
	}
	return nil
}

func (w *Worker) copy(ctx context.Context, storage referencestorage.Config, state *manifest, id, source, path string, info os.FileInfo) error {
	fingerprint := fmt.Sprintf("%s:%s:%d:%d", storage.Endpoint, source, info.Size(), info.ModTime().UnixNano())
	if old, ok := state.Entries[id]; ok && old.Fingerprint == fingerprint && old.Bucket == storage.Bucket {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	hash := sha256.New()
	_, err = io.Copy(hash, file)
	file.Close()
	if err != nil {
		return err
	}
	objectKey := "beeftv/references/" + hex.EncodeToString(hash.Sum(nil))
	for _, old := range state.Entries {
		if old.Bucket == storage.Bucket && old.ObjectKey == objectKey && strings.HasPrefix(old.Fingerprint, storage.Endpoint+":") {
			current, err := os.Stat(path)
			if err != nil || current.Size() != info.Size() || !current.ModTime().Equal(info.ModTime()) {
				return errors.New("素材读取期间发生变化")
			}
			state.Entries[id] = entry{Fingerprint: fingerprint, Bucket: storage.Bucket, ObjectKey: objectKey, Size: info.Size(), VerifiedAt: old.VerifiedAt}
			return w.save(*state)
		}
	}
	link, err := w.upload(ctx, storage, path)
	if err != nil {
		return err
	}
	current, err := os.Stat(path)
	if err != nil || current.Size() != info.Size() || !current.ModTime().Equal(info.ModTime()) {
		return errors.New("素材上传期间发生变化")
	}
	u, err := url.Parse(link)
	if err != nil || strings.TrimPrefix(u.Path, "/") != objectKey {
		return errors.New("存储返回的素材地址无效")
	}
	state.Entries[id] = entry{Fingerprint: fingerprint, Bucket: storage.Bucket, ObjectKey: strings.TrimPrefix(u.Path, "/"), Size: info.Size(), VerifiedAt: time.Now().UTC()}
	return w.save(*state)
}

func (w *Worker) load() (manifest, error) {
	state := manifest{Version: 1, Entries: map[string]entry{}}
	body, err := os.ReadFile(filepath.Join(w.Dir, "media-backup-manifest.json"))
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if json.Unmarshal(body, &state) != nil || state.Version != 1 || state.Entries == nil {
		return state, errors.New("媒体备份清单损坏")
	}
	return state, nil
}

func (w *Worker) save(state manifest) error {
	body, err := json.Marshal(state)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(w.Dir, ".media-backup-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(body)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(w.Dir, "media-backup-manifest.json"))
}
