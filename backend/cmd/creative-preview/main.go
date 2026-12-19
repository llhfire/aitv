// creative-preview is a loopback-only, restricted integration harness.
// Model, media and task endpoints remain disabled until independently verified.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gorm.io/gorm"

	"infinite-canvas/backend/internal/creativepreview"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/legacyimport"
	"infinite-canvas/backend/internal/loopbackhost"
	"infinite-canvas/backend/internal/oneclick"
	"infinite-canvas/backend/internal/runtimeinfo"
	"infinite-canvas/backend/internal/tosassets"
)

type previewConfig struct {
	root         string
	port         int
	publicHost   string
	canvasDist   string
	tosEnv       string
	oneClick     bool
	startWorker  bool
	canvasAgent  bool
	agentHostDir string
	databaseURL  string
	prodMode     bool
	origin       string
	listenHost   string
}

func main() {
	root := flag.String("root", "", "absolute path to an explicitly marked isolated preview directory")
	port := flag.Int("port", 8894, "loopback port")
	publicHost := flag.String("host", "127.0.0.1", "loopback browser host")
	canvasDist := flag.String("canvas-dist", "", "absolute path to built canvas frontend")
	tosEnv := flag.String("tos-env-file", "", "private TOS configuration file for imported archive")
	oneClick := flag.Bool("oneclick", false, "mount isolated one-click preview")
	startWorker := flag.Bool("oneclick-worker", false, "run confirmed one-click jobs in this isolated preview")
	canvasAgent := flag.Bool("canvas-agent", true, "enable isolated multi-tenant canvas assistant")
	agentHostDir := flag.String("agent-host-dir", "", "optional agent-host directory override")
	databaseURL := flag.String("database-url", strings.TrimSpace(os.Getenv(previewDatabaseURLEnv)), "optional PostgreSQL connection string (postgres://...) shared by accounts, one-click, TOS metadata and canvas tasks")
	prodFlag := flag.Bool("prod", false, "production mode: require non-loopback HTTPS origin, secure cookies and reject loopback/fake-IP switches")
	origin := flag.String("origin", previewOriginDefault(), "public browser origin (required non-loopback HTTPS in -prod mode)")
	listenHost := flag.String("listen", strings.TrimSpace(os.Getenv(previewListenHostEnv)), "listen host (default 127.0.0.1)")
	flag.Parse()
	err := run(previewConfig{
		root: *root, port: *port, publicHost: *publicHost, canvasDist: *canvasDist,
		tosEnv: *tosEnv, oneClick: *oneClick, startWorker: *startWorker,
		canvasAgent: *canvasAgent, agentHostDir: *agentHostDir,
		databaseURL: *databaseURL, prodMode: previewProdModeEnabled(*prodFlag, os.Getenv),
		origin: *origin, listenHost: *listenHost,
	})
	if err != nil {
		log.Fatal(err)
	}
}

func run(cfg previewConfig) error {
	if cfg.listenHost == "" {
		cfg.listenHost = "127.0.0.1"
	}
	prodMode := cfg.prodMode
	if prodMode {
		if err := validateProdEnvironment(os.Getenv); err != nil {
			return err
		}
		if err := validateProdOrigin(cfg.origin); err != nil {
			return err
		}
	}
	dsn, pgMode, err := validatePreviewDatabaseURL(cfg.databaseURL)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(cfg.root) || cfg.port < 1 || cfg.port > 65535 || (!prodMode && !loopbackhost.IsLoopbackHost(cfg.publicHost)) {
		return errors.New("invalid preview directory or port")
	}
	if cfg.startWorker && !cfg.oneClick {
		return errors.New("后台任务需要启用一键制作")
	}
	origin := strings.TrimSpace(cfg.origin)
	if prodMode {
		origin = strings.TrimSpace(cfg.origin)
	} else if origin == "" {
		origin = fmt.Sprintf("http://%s:%d", cfg.publicHost, cfg.port)
	}
	root := filepath.Clean(cfg.root)
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("preview root must be an existing directory")
	}
	marker, err := os.ReadFile(filepath.Join(root, ".creative-preview-only"))
	if err != nil || string(marker) != "creative-preview-v1\n" {
		return errors.New("missing isolated preview marker")
	}
	if !pgMode {
		accountPath := filepath.Join(root, "accounts.sqlite")
		info, err = os.Lstat(accountPath)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("isolated account database must already exist")
		}
	}
	lock, err := runtimeinfo.LockWorkspace(root)
	if err != nil {
		return err
	}
	defer lock.Close()
	network := "tcp4"
	if ip := net.ParseIP(cfg.listenHost); ip != nil && ip.To4() == nil {
		network = "tcp6"
	}
	listener, err := net.Listen(network, net.JoinHostPort(cfg.listenHost, strconv.Itoa(cfg.port)))
	if err != nil {
		return err
	}
	defer listener.Close()
	var db *gorm.DB
	if pgMode {
		db, err = database.Open(database.Config{Driver: "postgres", DSN: dsn})
		if err != nil {
			return errors.New("PostgreSQL 连接失败，请检查数据库配置")
		}
	} else {
		db, err = database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(root, "accounts.sqlite")})
		if err != nil {
			return err
		}
	}
	if err := database.ConfigurePool(db); err != nil {
		if sqlDB, e := db.DB(); e == nil {
			_ = sqlDB.Close()
		}
		return err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	store := creativestudio.NewStore(db)
	if err := store.Migrate(); err != nil {
		return err
	}
	canvasPath := filepath.Join(root, "canvas")
	opts := creativepreview.PreviewOptions{
		EnableCanvasAgent: cfg.canvasAgent,
		AgentHostDir:      cfg.agentHostDir,
		ProdMode:          prodMode,
	}
	if pgMode {
		opts.TaskDB = db
	}
	var app *creativepreview.Server
	if !cfg.canvasAgent && cfg.agentHostDir == "" && !pgMode && !prodMode {
		app, err = creativepreview.Open(context.Background(), store, origin, canvasPath)
	} else {
		app, err = creativepreview.OpenWithOptions(context.Background(), store, origin, canvasPath, opts)
	}
	if err != nil {
		return err
	}
	defer app.Close(context.Background())
	if cfg.canvasDist != "" {
		if !filepath.IsAbs(cfg.canvasDist) {
			return errors.New("canvas frontend path must be absolute")
		}
		files, err := os.OpenRoot(filepath.Clean(cfg.canvasDist))
		if err != nil {
			return err
		}
		defer files.Close()
		if err := app.MountCanvasUI(files.FS()); err != nil {
			return err
		}
	}
	var worker *oneclick.Worker
	var oneclickQueue *oneclick.Queue
	if cfg.tosEnv != "" {
		tosCfg, err := tosassets.LoadPrivateConfig(cfg.tosEnv)
		if err != nil {
			return err
		}
		temp := filepath.Join(root, "media-import-temp")
		if err := os.Mkdir(temp, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		assetDB := db
		legacyDB := db
		if !pgMode {
			legacyPath := filepath.Join(root, "media-import.sqlite")
			info, err := os.Lstat(legacyPath)
			if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
				return errors.New("isolated legacy archive is missing")
			}
			legacyDB, err = database.Open(database.Config{Driver: "sqlite", DSN: legacyPath})
			if err != nil {
				return err
			}
			if err := database.ConfigurePool(legacyDB); err != nil {
				if raw, e := legacyDB.DB(); e == nil {
					_ = raw.Close()
				}
				return err
			}
			legacySQL, err := legacyDB.DB()
			if err != nil {
				return err
			}
			defer legacySQL.Close()
			assetDB = legacyDB
		} else if err := db.AutoMigrate(&legacyimport.ArchivedRow{}, &legacyimport.MediaMapping{}); err != nil {
			return err
		}
		objects, err := tosassets.New(assetDB, tosassets.TOSBackend{Config: tosCfg}, temp)
		if err != nil {
			return err
		}
		if err := app.MountLegacy(legacyDB, objects); err != nil {
			return err
		}
		if cfg.oneClick {
			var handler http.Handler
			worker, handler, oneclickQueue, err = setupOneClick(db, store, objects, root, origin)
			if err != nil {
				return err
			}
			if err := app.MountOneClick(handler); err != nil {
				return err
			}
			if err := app.MountOneClickQueue(oneclickQueue); err != nil {
				return err
			}
		}
	}
	if cfg.oneClick && worker == nil {
		return errors.New("后台任务需要已配置的 TOS 素材存储")
	}
	if cfg.oneClick {
		if cfg.startWorker {
			log.Print("一键制作队列 worker 已启用")
		} else {
			log.Print("一键制作队列 worker 未启用（-oneclick-worker=false），一键制作能力将保持不可用")
		}
	}
	srv := &http.Server{Handler: app, ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	var workerDone chan error
	if cfg.startWorker {
		workerDone = make(chan error, 1)
		go func() { workerDone <- worker.Run(ctx) }()
		defer func() {
			stop()
			if workerDone == nil {
				return
			}
			select {
			case <-workerDone:
			case <-time.After(10 * time.Second):
				log.Print("后台任务未能在限定时间内停止")
			}
		}()
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	log.Printf("隔离预览仅监听 %s", origin)
	select {
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case err := <-workerDone:
		workerDone = nil
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
		if !errors.Is(err, context.Canceled) {
			return fmt.Errorf("后台任务已停止: %w", err)
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
	return nil
}
