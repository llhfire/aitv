// media-worker is the standalone background media and one-click execution
// process. Queue mode consumes the durable one-click queue; media HTTP mode
// (MEDIA_WORKER_MODE=http or -media-http) exposes the token-authenticated
// internal media API for isolated FFmpeg containers. Neither mode is a public
// port: queue mode serves no HTTP, and media HTTP mode binds an internal
// address authenticated by MEDIA_WORKER_TOKEN.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"infinite-canvas/backend/internal/database"
	_ "infinite-canvas/backend/internal/database/pgdriver"
	"infinite-canvas/backend/internal/referencestorage"
	"infinite-canvas/backend/internal/tosassets"

	"gorm.io/gorm"
)

const (
	defaultOrigin      = "http://127.0.0.1:8080"
	shutdownGrace      = 15 * time.Second
	isolatedMarkerName = ".creative-preview-only"
	isolatedMarkerBody = "creative-preview-v1\n"
)

var errAlreadyReported = errors.New("error already reported")

type options struct {
	checkRuntime     bool
	requireSubtitles bool
	dbDriver         string
	dbDriverExplicit bool
	dsn              string
	root             string
	tosEnvFile       string
	origin           string
	keyDir           string
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if mediaHTTPModeRequested(os.Args[1:], os.Getenv) {
		if err := runMediaHTTP(ctx, loadMediaHTTPConfig(os.Getenv)); err != nil {
			fmt.Fprintln(os.Stderr, "media-worker 退出："+sanitizeMessage(err.Error()))
			os.Exit(1)
		}
		return
	}
	opts, err := parseOptions(os.Args[1:], os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "media-worker 参数错误："+sanitizeMessage(err.Error()))
		os.Exit(2)
	}
	if err := run(ctx, opts, os.Getenv, os.Stdout); err != nil {
		if !errors.Is(err, errAlreadyReported) {
			fmt.Fprintln(os.Stderr, "media-worker 退出："+sanitizeMessage(err.Error()))
		}
		os.Exit(1)
	}
}

func parseOptions(args []string, getenv func(string) string) (options, error) {
	fs := flag.NewFlagSet("media-worker", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	defaultDriver := strings.TrimSpace(getenv("CANVAS_DATABASE_DRIVER"))
	if defaultDriver == "" {
		if strings.TrimSpace(getenv("DATABASE_URL")) != "" {
			defaultDriver = "postgres"
		} else {
			defaultDriver = "sqlite"
		}
	}
	var opts options
	fs.BoolVar(&opts.checkRuntime, "check-runtime", false, "仅检查媒体运行环境（ffmpeg/ffprobe）后退出")
	fs.BoolVar(&opts.requireSubtitles, "require-subtitles", false, "检查媒体运行环境时要求 ffmpeg 支持 subtitles 滤镜")
	fs.StringVar(&opts.dbDriver, "db-driver", defaultDriver, "数据库驱动：sqlite 或 postgres（默认 sqlite，检测到 DATABASE_URL 时使用 postgres）")
	fs.StringVar(&opts.dsn, "dsn", strings.TrimSpace(getenv("DATABASE_URL")), "PostgreSQL 连接串（缺省读取 DATABASE_URL）")
	fs.StringVar(&opts.root, "root", strings.TrimSpace(getenv("MEDIA_WORKER_ROOT")), "SQLite 隔离工作区目录（须含 .creative-preview-only 与 accounts.sqlite）")
	fs.StringVar(&opts.tosEnvFile, "tos-env-file", strings.TrimSpace(getenv("CREATIVE_TOS_ENV_FILE")), "私有 TOS 配置文件路径")
	fs.StringVar(&opts.origin, "origin", defaultOrigin, "oneclick 安全构造使用的来源地址")
	fs.StringVar(&opts.keyDir, "key-dir", strings.TrimSpace(getenv("MEDIA_WORKER_KEY_DIR")), "工作区密钥目录（默认 SQLite 使用隔离目录，服务端读取 CANVAS_BACKEND_DATA_DIR）")
	if err := fs.Parse(args); err != nil {
		return options{}, err
	}
	if fs.NArg() > 0 {
		return options{}, fmt.Errorf("不支持的额外参数：%s", fs.Arg(0))
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "db-driver" {
			opts.dbDriverExplicit = true
		}
	})
	return opts, nil
}

func run(ctx context.Context, opts options, getenv func(string) string, stdout io.Writer) error {
	if opts.checkRuntime {
		status, err := checkRuntime(ctx, opts.requireSubtitles)
		if err != nil {
			fmt.Fprintln(stdout, "媒体运行环境检查未通过："+sanitizeMessage(err.Error()))
			return errAlreadyReported
		}
		fmt.Fprintln(stdout, status.summary())
		return nil
	}
	if err := validateOrigin(opts.origin); err != nil {
		return err
	}
	dbConfig, err := resolveDatabase(opts, getenv)
	if err != nil {
		return err
	}
	tosConfig, err := resolveTOSConfig(opts.tosEnvFile, getenv)
	if err != nil {
		return err
	}
	workDir, err := resolveWorkDir(dbConfig.Driver, opts.root, getenv)
	if err != nil {
		return err
	}
	keyDir, err := resolveKeyDir(dbConfig.Driver, opts.root, opts.keyDir, getenv)
	if err != nil {
		return err
	}
	db, err := database.Open(dbConfig)
	if err != nil {
		return fmt.Errorf("数据库连接失败：%s", sanitizeMessage(err.Error()))
	}
	if err := database.ConfigurePool(db); err != nil {
		closeDatabase(db)
		return fmt.Errorf("数据库连接池配置失败：%s", sanitizeMessage(err.Error()))
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("数据库连接不可用：%s", sanitizeMessage(err.Error()))
	}
	defer sqlDB.Close()
	worker, err := buildWorker(db, tosConfig, workDir, keyDir)
	if err != nil {
		return err
	}
	log.Printf("media-worker 已启动：数据库驱动=%s，origin=%s", dbConfig.Driver, opts.origin)
	err = runWorkerLoop(ctx, worker.Run, shutdownGrace)
	log.Printf("media-worker 已停止")
	return err
}

func closeDatabase(db *gorm.DB) {
	if db == nil {
		return
	}
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
}

func validateOrigin(origin string) error {
	trimmed := strings.TrimSpace(origin)
	if trimmed == "" {
		return errors.New("-origin 不能为空")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("-origin 必须是不含凭据、查询参数或片段的 http(s) 地址")
	}
	return nil
}

// resolveDatabase selects PostgreSQL when -db-driver explicitly says so or
// when DATABASE_URL is configured without an explicit sqlite override.
func resolveDatabase(opts options, getenv func(string) string) (database.Config, error) {
	driver := strings.ToLower(strings.TrimSpace(opts.dbDriver))
	if driver == "" {
		driver = strings.ToLower(strings.TrimSpace(getenv("CANVAS_DATABASE_DRIVER")))
	}
	envURL := strings.TrimSpace(getenv("DATABASE_URL"))
	if driver == "" {
		if envURL != "" {
			driver = "postgres"
		} else {
			driver = "sqlite"
		}
	}
	if driver == "sqlite" && !opts.dbDriverExplicit && envURL != "" {
		driver = "postgres"
	}
	dsn := strings.TrimSpace(opts.dsn)
	if dsn == "" {
		dsn = envURL
	}
	switch driver {
	case "sqlite":
		root := strings.TrimSpace(opts.root)
		if root == "" {
			return database.Config{}, errors.New("SQLite 模式必须指定隔离目录 -root")
		}
		accountPath, err := validateIsolatedRoot(root)
		if err != nil {
			return database.Config{}, err
		}
		return database.Config{Driver: "sqlite", DSN: accountPath}, nil
	case "postgres", "pgx":
		if dsn == "" {
			return database.Config{}, errors.New("PostgreSQL 模式缺少连接串（-dsn 或 DATABASE_URL）")
		}
		return database.Config{Driver: "postgres", DSN: dsn}, nil
	default:
		return database.Config{}, fmt.Errorf("不支持的数据库驱动：%s", driver)
	}
}

// validateIsolatedRoot mirrors the creative-preview isolation guard: an
// absolute real directory with the explicit marker and an existing regular
// account database file.
func validateIsolatedRoot(root string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", errors.New("隔离目录必须为绝对路径")
	}
	root = filepath.Clean(root)
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("隔离目录必须是已存在的非符号链接目录")
	}
	marker, err := os.ReadFile(filepath.Join(root, isolatedMarkerName))
	if err != nil || string(marker) != isolatedMarkerBody {
		return "", errors.New("隔离目录缺少预览标记 .creative-preview-only")
	}
	accountPath := filepath.Join(root, "accounts.sqlite")
	info, err = os.Lstat(accountPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("隔离目录缺少既有 accounts.sqlite 数据库")
	}
	return accountPath, nil
}

// resolveTOSConfig prefers a private env file; server deployments that inject
// TOS_* through container environment are also supported without logging keys.
func resolveTOSConfig(path string, getenv func(string) string) (referencestorage.Config, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		path = strings.TrimSpace(getenv("CREATIVE_TOS_ENV_FILE"))
	}
	if path != "" {
		cfg, err := tosassets.LoadPrivateConfig(path)
		if err != nil {
			return referencestorage.Config{}, errors.New("TOS 私有配置文件无效或不可读取")
		}
		return cfg, nil
	}
	keys := []string{"TOS_BUCKET", "TOS_REGION", "TOS_ENDPOINT", "TOS_ACCESS_KEY_ID", "TOS_SECRET_ACCESS_KEY"}
	values := map[string]string{}
	present := 0
	for _, key := range keys {
		value := strings.TrimSpace(getenv(key))
		if value != "" {
			present++
		}
		values[key] = value
	}
	if present == 0 {
		return referencestorage.Config{}, errors.New("缺少 TOS 配置：请提供 -tos-env-file、CREATIVE_TOS_ENV_FILE 或 TOS_* 环境变量")
	}
	if present != len(keys) {
		return referencestorage.Config{}, errors.New("TOS 环境变量配置不完整")
	}
	cfg := referencestorage.Config{
		Enabled:         true,
		Bucket:          values["TOS_BUCKET"],
		Region:          values["TOS_REGION"],
		Endpoint:        values["TOS_ENDPOINT"],
		PublicBaseURL:   values["TOS_ENDPOINT"],
		AccessKeyID:     values["TOS_ACCESS_KEY_ID"],
		SecretAccessKey: values["TOS_SECRET_ACCESS_KEY"],
		SignedRead:      true,
	}
	if err := cfg.Validate(); err != nil {
		return referencestorage.Config{}, errors.New("TOS 环境变量配置无效")
	}
	return cfg, nil
}

func resolveWorkDir(dbDriver, root string, getenv func(string) string) (string, error) {
	if dbDriver == "sqlite" {
		return filepath.Clean(root), nil
	}
	dir := strings.TrimSpace(getenv("MEDIA_WORKER_WORK_DIR"))
	if dir == "" {
		dir = os.TempDir()
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("MEDIA_WORKER_WORK_DIR 必须为绝对路径")
	}
	return filepath.Clean(dir), nil
}

func resolveKeyDir(dbDriver, root, explicit string, getenv func(string) string) (string, error) {
	if dir := strings.TrimSpace(explicit); dir != "" {
		if !filepath.IsAbs(dir) {
			return "", errors.New("-key-dir 必须为绝对路径")
		}
		return filepath.Clean(dir), nil
	}
	if dbDriver == "sqlite" {
		return filepath.Join(filepath.Clean(root), "model-keys"), nil
	}
	if dir := strings.TrimSpace(getenv("CANVAS_BACKEND_DATA_DIR")); dir != "" {
		if !filepath.IsAbs(dir) {
			return "", errors.New("CANVAS_BACKEND_DATA_DIR 必须为绝对路径")
		}
		return filepath.Clean(dir), nil
	}
	work, err := resolveWorkDir(dbDriver, root, getenv)
	if err != nil {
		return "", err
	}
	return filepath.Join(work, "data"), nil
}

// runWorkerLoop starts the worker on ctx and gives in-flight work a bounded
// grace window after ctx is canceled before reporting a shutdown timeout.
func runWorkerLoop(ctx context.Context, run func(context.Context) error, grace time.Duration) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(runCtx) }()
	select {
	case err := <-done:
		return normalizeWorkerExit(err)
	case <-ctx.Done():
	}
	cancel()
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case err := <-done:
		return normalizeWorkerExit(err)
	case <-timer.C:
		return errors.New("等待后台任务优雅收尾超时")
	}
}

func normalizeWorkerExit(err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil
	}
	return err
}

var credentialURLPattern = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^/@\s]+@`)

// sanitizeMessage strips embedded credentials from messages before logging.
func sanitizeMessage(message string) string {
	return credentialURLPattern.ReplaceAllString(message, "${1}***@")
}
