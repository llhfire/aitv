package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/referencestorage"
)

const fakeDSN = "postgres://user:pw123@db:5432/beeftv"

func envLookup(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func makeIsolatedRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, isolatedMarkerName), []byte(isolatedMarkerBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "accounts.sqlite"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestParseOptionsDefaultsAndEnvFallback(t *testing.T) {
	opts, err := parseOptions(nil, envLookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	if opts.dbDriver != "sqlite" || opts.origin != defaultOrigin || opts.dsn != "" {
		t.Fatalf("unexpected defaults: %+v", opts)
	}
	opts, err = parseOptions(nil, envLookup(map[string]string{
		"DATABASE_URL":          fakeDSN,
		"CREATIVE_TOS_ENV_FILE": "/run/private/tos.env",
		"MEDIA_WORKER_ROOT":     "/tmp/isolated",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if opts.dbDriver != "postgres" || opts.dsn != fakeDSN || opts.tosEnvFile != "/run/private/tos.env" || opts.root != "/tmp/isolated" {
		t.Fatalf("env fallback not applied: %+v", opts)
	}
	opts, err = parseOptions([]string{"-db-driver", "sqlite", "-root", "/tmp/explicit", "-tos-env-file", "/tmp/tos.env", "-origin", "http://127.0.0.1:9000"}, envLookup(map[string]string{
		"DATABASE_URL":          fakeDSN,
		"CREATIVE_TOS_ENV_FILE": "/env/tos.env",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if opts.dbDriver != "sqlite" || !opts.dbDriverExplicit || opts.root != "/tmp/explicit" || opts.tosEnvFile != "/tmp/tos.env" || opts.origin != "http://127.0.0.1:9000" {
		t.Fatalf("explicit flags did not win: %+v", opts)
	}
	if _, err := parseOptions([]string{"extra"}, envLookup(nil)); err == nil {
		t.Fatal("unexpected extra positional argument accepted")
	}
}

func TestResolveDatabaseValidation(t *testing.T) {
	if _, err := resolveDatabase(options{dbDriver: "mysql", dbDriverExplicit: true}, envLookup(nil)); err == nil {
		t.Fatal("invalid driver accepted")
	}
	if _, err := resolveDatabase(options{dbDriver: "postgres", dbDriverExplicit: true}, envLookup(nil)); err == nil {
		t.Fatal("postgres without DSN accepted")
	}
	if _, err := resolveDatabase(options{dbDriver: "sqlite", dbDriverExplicit: true}, envLookup(map[string]string{"DATABASE_URL": fakeDSN})); err == nil {
		t.Fatal("sqlite without root accepted")
	}
	cfg, err := resolveDatabase(options{dbDriver: "postgres", dbDriverExplicit: true, dsn: fakeDSN}, envLookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Driver != "postgres" || cfg.DSN != fakeDSN {
		t.Fatalf("unexpected postgres config: %+v", cfg)
	}
	cfg, err = resolveDatabase(options{dbDriver: "sqlite"}, envLookup(map[string]string{"DATABASE_URL": fakeDSN}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Driver != "postgres" {
		t.Fatalf("DATABASE_URL should select postgres, got %s", cfg.Driver)
	}
	root := makeIsolatedRoot(t)
	cfg, err = resolveDatabase(options{dbDriver: "sqlite", dbDriverExplicit: true, root: root}, envLookup(map[string]string{"DATABASE_URL": fakeDSN}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Driver != "sqlite" || cfg.DSN != filepath.Join(root, "accounts.sqlite") {
		t.Fatalf("unexpected sqlite config: %+v", cfg)
	}
}

func TestValidateIsolatedRootGuard(t *testing.T) {
	if _, err := validateIsolatedRoot("relative/root"); err == nil {
		t.Fatal("relative root accepted")
	}
	if _, err := validateIsolatedRoot(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing root accepted")
	}
	base := t.TempDir()
	link := filepath.Join(base, "root-link")
	if err := os.Symlink(base, link); err == nil {
		if _, err := validateIsolatedRoot(link); err == nil {
			t.Fatal("symlink root accepted")
		}
	}
	root := makeIsolatedRoot(t)
	if _, err := validateIsolatedRoot(root); err != nil {
		t.Fatalf("valid root rejected: %v", err)
	}

	noMarker := t.TempDir()
	if err := os.WriteFile(filepath.Join(noMarker, "accounts.sqlite"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := validateIsolatedRoot(noMarker); err == nil {
		t.Fatal("root without marker accepted")
	}

	wrongMarker := t.TempDir()
	if err := os.WriteFile(filepath.Join(wrongMarker, isolatedMarkerName), []byte("wrong\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wrongMarker, "accounts.sqlite"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := validateIsolatedRoot(wrongMarker); err == nil {
		t.Fatal("root with wrong marker accepted")
	}

	noAccounts := t.TempDir()
	if err := os.WriteFile(filepath.Join(noAccounts, isolatedMarkerName), []byte(isolatedMarkerBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := validateIsolatedRoot(noAccounts); err == nil {
		t.Fatal("root without accounts.sqlite accepted")
	}

	symlinkAccounts := t.TempDir()
	if err := os.WriteFile(filepath.Join(symlinkAccounts, isolatedMarkerName), []byte(isolatedMarkerBody), 0o600); err != nil {
		t.Fatal(err)
	}
	realAccounts := filepath.Join(t.TempDir(), "real.sqlite")
	if err := os.WriteFile(realAccounts, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realAccounts, filepath.Join(symlinkAccounts, "accounts.sqlite")); err == nil {
		if _, err := validateIsolatedRoot(symlinkAccounts); err == nil {
			t.Fatal("symlink accounts.sqlite accepted")
		}
	}
}

func TestResolveTOSConfig(t *testing.T) {
	if _, err := resolveTOSConfig("", envLookup(nil)); err == nil {
		t.Fatal("missing TOS config accepted")
	}
	tosKey := "test-tos-key-value"
	_, err := resolveTOSConfig("", envLookup(map[string]string{
		"TOS_BUCKET":            "test-bucket",
		"TOS_REGION":            "cn-beijing",
		"TOS_SECRET_ACCESS_KEY": tosKey,
	}))
	if err == nil {
		t.Fatal("partial TOS env accepted")
	}
	if strings.Contains(err.Error(), tosKey) {
		t.Fatal("TOS error leaked key")
	}
	cfg, err := resolveTOSConfig("", envLookup(map[string]string{
		"TOS_BUCKET":            "test-bucket",
		"TOS_REGION":            "cn-beijing",
		"TOS_ENDPOINT":          "http://127.0.0.1:9000",
		"TOS_ACCESS_KEY_ID":     "ak-test",
		"TOS_SECRET_ACCESS_KEY": tosKey,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Bucket != "test-bucket" || cfg.AccessKeyID != "ak-test" || cfg.SecretAccessKey != tosKey || !cfg.SignedRead {
		t.Fatalf("unexpected TOS config: %+v", cfg)
	}
	_, err = resolveTOSConfig("", envLookup(map[string]string{
		"TOS_BUCKET":            "test-bucket",
		"TOS_REGION":            "cn-beijing",
		"TOS_ENDPOINT":          "not a url",
		"TOS_ACCESS_KEY_ID":     "ak-test",
		"TOS_SECRET_ACCESS_KEY": tosKey,
	}))
	if err == nil {
		t.Fatal("invalid TOS config accepted")
	}
	if strings.Contains(err.Error(), tosKey) {
		t.Fatal("invalid TOS error leaked key")
	}

	envFile := filepath.Join(t.TempDir(), "tos.env")
	body := "TOS_BUCKET=test-bucket\nTOS_REGION=cn-beijing\nTOS_ENDPOINT=http://127.0.0.1:9000\nTOS_ACCESS_KEY_ID=ak-file\nTOS_SECRET_ACCESS_KEY=" + tosKey + "\n"
	if err := os.WriteFile(envFile, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(envFile, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = resolveTOSConfig(envFile, envLookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AccessKeyID != "ak-file" || !cfg.Enabled {
		t.Fatalf("unexpected file TOS config: %+v", cfg)
	}
}

func TestParseSubtitlesFilter(t *testing.T) {
	cases := []struct {
		name   string
		output string
		want   bool
	}{
		{
			name:   "real filter row",
			output: " ... abench            A->A       Benchmark.\n ... subtitles         V->V       Render text subtitles onto input video using the libass library.\n",
			want:   true,
		},
		{
			name:   "flags variant",
			output: "T.C subtitles         V->V       Render text subtitles.\n",
			want:   true,
		},
		{
			name:   "description only",
			output: " ... ass               V->V       Render text subtitles onto input video using the libass library.\n",
			want:   false,
		},
		{
			name:   "empty",
			output: "",
			want:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseSubtitlesFilter(tc.output); got != tc.want {
				t.Fatalf("parseSubtitlesFilter() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCheckRuntimeRealProbe(t *testing.T) {
	status, err := checkRuntime(context.Background(), false)
	if err != nil {
		if strings.Contains(err.Error(), "未找到") {
			t.Skipf("本机未安装 ffmpeg/ffprobe：%v", err)
		}
		t.Fatalf("checkRuntime failed: %v", err)
	}
	if status.FFmpegPath == "" || status.FFprobePath == "" {
		t.Fatalf("probe returned empty paths: %+v", status)
	}
	if status.SubtitlesAvailable {
		t.Fatalf("subtitles should not be probed unless required: %+v", status)
	}
	if !strings.Contains(status.summary(), "媒体运行环境检查通过") {
		t.Fatalf("unexpected summary: %s", status.summary())
	}
}

func TestCheckRuntimeRequireSubtitles(t *testing.T) {
	status, err := checkRuntime(context.Background(), true)
	if err != nil {
		if strings.Contains(err.Error(), "未找到") || strings.Contains(err.Error(), "subtitles 滤镜") {
			t.Skipf("本机 ffmpeg/ffprobe 不满足 subtitles 校验：%v", err)
		}
		t.Fatalf("checkRuntime(requireSubtitles) failed: %v", err)
	}
	if !status.SubtitlesAvailable || !status.RequireSubtitles || !strings.Contains(status.summary(), "subtitles 滤镜可用") {
		t.Fatalf("subtitles status not reported: %+v", status)
	}
}

func TestCheckRuntimeMissingBinary(t *testing.T) {
	t.Setenv("CANVAS_FFMPEG_PATH", filepath.Join(t.TempDir(), "missing-ffmpeg"))
	if _, err := checkRuntime(context.Background(), false); err == nil || !strings.Contains(err.Error(), "ffmpeg") {
		t.Fatalf("expected ffmpeg error, got %v", err)
	}
}

func TestCheckRuntimeSubtitlesWithFakeTools(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stub tools are not executable on Windows")
	}
	dir := t.TempDir()
	ffmpeg := filepath.Join(dir, "ffmpeg")
	ffprobe := filepath.Join(dir, "ffprobe")
	writeStub := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeStub(ffprobe, "exit 0")
	writeStub(ffmpeg, `printf ' ... subtitles         V->V       Render text subtitles.\n'`)
	t.Setenv("CANVAS_FFMPEG_PATH", ffmpeg)
	t.Setenv("CANVAS_FFPROBE_PATH", ffprobe)
	status, err := checkRuntime(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if !status.SubtitlesAvailable || !strings.Contains(status.summary(), "subtitles 滤镜可用") {
		t.Fatalf("subtitles filter not detected: %+v", status)
	}
	writeStub(ffmpeg, `printf ' ... ass               V->V       Render text subtitles onto input video.\n'`)
	if _, err := checkRuntime(context.Background(), true); err == nil || !strings.Contains(err.Error(), "subtitles 滤镜") {
		t.Fatalf("missing subtitles filter not rejected: %v", err)
	}
}

func TestRunWorkerLoopGracefulCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	run := func(runCtx context.Context) error {
		close(started)
		<-runCtx.Done()
		return runCtx.Err()
	}
	go func() {
		<-started
		cancel()
	}()
	if err := runWorkerLoop(ctx, run, time.Second); err != nil {
		t.Fatalf("graceful cancel returned error: %v", err)
	}
}

func TestRunWorkerLoopContextAlreadyCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	run := func(runCtx context.Context) error { return runCtx.Err() }
	if err := runWorkerLoop(ctx, run, time.Second); err != nil {
		t.Fatalf("pre-canceled context returned error: %v", err)
	}
}

func TestRunWorkerLoopPropagatesError(t *testing.T) {
	boom := errors.New("worker failed")
	err := runWorkerLoop(context.Background(), func(context.Context) error { return boom }, time.Second)
	if !errors.Is(err, boom) {
		t.Fatalf("expected boom, got %v", err)
	}
}

func TestRunWorkerLoopGraceTimeout(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	release := make(chan struct{})
	finished := make(chan struct{})
	run := func(runCtx context.Context) error {
		<-runCtx.Done()
		<-release
		close(finished)
		return runCtx.Err()
	}
	cancel()
	err := runWorkerLoop(ctx, run, 20*time.Millisecond)
	close(release)
	<-finished
	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatalf("expected grace timeout error, got %v", err)
	}
}

func TestBuildWorkerAndGracefulStop(t *testing.T) {
	root := makeIsolatedRoot(t)
	cfg, err := resolveDatabase(options{dbDriver: "sqlite", dbDriverExplicit: true, root: root}, envLookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.ConfigurePool(db); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	tosConfig := referencestorage.Config{
		Enabled:         true,
		Bucket:          "test-bucket",
		Region:          "cn-beijing",
		Endpoint:        "http://127.0.0.1:9000",
		PublicBaseURL:   "http://127.0.0.1:9000",
		AccessKeyID:     "ak-test",
		SecretAccessKey: "tos-key-value",
		SignedRead:      true,
	}
	worker, err := buildWorker(db, tosConfig, root, filepath.Join(root, "model-keys"))
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- runWorkerLoop(runCtx, worker.Run, 2*time.Second) }()
	deadline := time.Now().Add(5 * time.Second)
	for worker.Available(runCtx, "ad-skit") != nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if err := worker.Available(runCtx, "ad-skit"); err != nil {
		cancel()
		<-done
		t.Fatalf("worker did not start: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("worker shutdown returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not stop after context cancel")
	}
}

func TestSanitizeMessage(t *testing.T) {
	got := sanitizeMessage("dial " + fakeDSN + " failed")
	if strings.Contains(got, "postgres://user:") || !strings.Contains(got, "postgres://***@db") {
		t.Fatalf("credential not redacted: %s", got)
	}
}

func TestValidateOrigin(t *testing.T) {
	if err := validateOrigin("http://127.0.0.1:8080"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "ftp://127.0.0.1", "https://user:pw123@example.com", "https://example.com/?x=1"} {
		if err := validateOrigin(bad); err == nil {
			t.Fatalf("invalid origin accepted: %q", bad)
		}
	}
}

func TestResolveWorkAndKeyDirs(t *testing.T) {
	root := makeIsolatedRoot(t)
	work, err := resolveWorkDir("sqlite", root, envLookup(nil))
	if err != nil || work != filepath.Clean(root) {
		t.Fatalf("unexpected sqlite work dir: %q err=%v", work, err)
	}
	keyDir, err := resolveKeyDir("sqlite", root, "", envLookup(nil))
	if err != nil || keyDir != filepath.Join(root, "model-keys") {
		t.Fatalf("unexpected sqlite key dir: %q err=%v", keyDir, err)
	}
	work, err = resolveWorkDir("postgres", "", envLookup(map[string]string{"MEDIA_WORKER_WORK_DIR": "/work"}))
	if err != nil || work != "/work" {
		t.Fatalf("unexpected postgres work dir: %q err=%v", work, err)
	}
	if _, err := resolveWorkDir("postgres", "", envLookup(map[string]string{"MEDIA_WORKER_WORK_DIR": "relative"})); err == nil {
		t.Fatal("relative work dir accepted")
	}
	keyDir, err = resolveKeyDir("postgres", "", "", envLookup(map[string]string{"CANVAS_BACKEND_DATA_DIR": "/data"}))
	if err != nil || keyDir != "/data" {
		t.Fatalf("unexpected postgres key dir: %q err=%v", keyDir, err)
	}
}
