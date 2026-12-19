package creativepreview

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"infinite-canvas/backend/internal/bootstrap"
	"infinite-canvas/backend/internal/commerce"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/handler"
	"infinite-canvas/backend/internal/operations"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// PreviewOptions configures the optional isolated multi-tenant canvas assistant.
type PreviewOptions struct {
	EnableCanvasAgent    bool
	AgentHostDir         string   // optional; empty reads CREATIVE_AGENT_HOST_DIR or probes ./agent-host
	AgentHostRemoteURL   string   // optional test injection: existing/mock multi-tenant agent-host
	AgentHostRemoteToken string   // optional test injection: expected remote agent-host token
	ProdMode             bool     // production mode: reject loopback HTTP origins and enforce secure session cookies
	TaskDB               *gorm.DB // optional shared database pool for canvas tasks (PostgreSQL mode)
}

const (
	internalAgentTokenHeader = "X-Beeftv-Agent-Token"
	previewGuardrailReason   = "creative_preview_generation_disabled"
	previewGuardrailMessage  = "当前画布助手已开放对话策划与画布节点编排；画布内直接发起付费生图/生视频或执行本机脚本暂未开放，请先完成节点编排后使用左侧一键创作台生成素材"
	agentHealthTimeout       = 15 * time.Second
	agentStopTimeout         = 3 * time.Second
)

var disabledAgentOperations = map[string]bool{
	"canvas.generation.propose": true, "canvas.generation.submit": true, "canvas.generation.regenerate": true,
	"canvas.timeline.render": true, "business.call": true, "skill.script.run": true,
}

var verifiedAssistantTextStages = []string{"general_text", "drama_draft", "drama_rewrite", "skit_draft"}

// OpenWithOptions opens the isolated preview with optional multi-tenant canvas assistant support.
func OpenWithOptions(ctx context.Context, store *creativestudio.Store, origin, canvasDir string, opts PreviewOptions) (*Server, error) {
	allowLoopbackHTTP := !opts.ProdMode
	accounts, err := creativestudio.HTTPHandler(store, origin, allowLoopbackHTTP)
	if err != nil {
		return nil, err
	}
	remoteURL := strings.TrimSpace(opts.AgentHostRemoteURL)
	agentHostToken := ""
	if opts.EnableCanvasAgent || remoteURL != "" {
		agentHostToken = strings.TrimSpace(opts.AgentHostRemoteToken)
		if agentHostToken == "" {
			buf := make([]byte, 32)
			if _, err := rand.Read(buf); err != nil {
				return nil, errors.New("生成助手宿主凭据失败")
			}
			agentHostToken = hex.EncodeToString(buf)
		}
	}
	var auth gin.HandlerFunc
	if agentHostToken == "" {
		auth, err = handler.CreativeAuthMiddleware(store, origin, canvasDir, allowLoopbackHTTP)
	} else {
		auth, err = handler.CreativeAuthMiddlewareWithAgentToken(store, origin, canvasDir, agentHostToken, allowLoopbackHTTP)
	}
	if err != nil {
		return nil, err
	}
	u, _ := url.Parse(origin) // HTTPHandler has already validated the origin.
	s := &Server{
		accounts: accounts, store: store, host: u.Host, origin: u.Scheme + "://" + u.Host,
		modelKeyDir: filepath.Join(filepath.Dir(canvasDir), "model-keys"), agentHostToken: agentHostToken,
	}
	if db := store.DB(); db != nil {
		commerceStore := commerce.NewStore(db)
		if err := commerceStore.Migrate(); err != nil {
			return nil, errors.New("带货工作台存储初始化失败")
		}
		s.commerceStore = commerceStore
	}
	if agentHostToken != "" {
		if err := s.startInternalOps(); err != nil {
			return nil, err
		}
	}
	var tasks *canvasTaskManager
	if opts.TaskDB != nil {
		tasks, err = openCanvasTaskManagerWithDB(opts.TaskDB)
	} else {
		tasks, err = openCanvasTaskManager(filepath.Join(filepath.Dir(canvasDir), "canvas-tasks.sqlite"))
	}
	if err != nil {
		s.stopInternalOps(ctx)
		return nil, err
	}
	s.tasks = tasks
	s.archiveDir = filepath.Join(canvasDir, "tmp", "timeline-archives")
	s.resumeArchiveCleanup()
	if opts.EnableCanvasAgent && remoteURL == "" {
		host, port, startErr := startCanvasAgentHost(s.agentHostToken, s.internalOpsBaseURL, canvasDir, opts.AgentHostDir)
		if startErr != nil {
			log.Printf("creative preview: 内置画布助手宿主未启动，已降级为纯画布模式: %v", startErr)
		} else {
			s.agentHost = host
			remoteURL = fmt.Sprintf("http://127.0.0.1:%d", port)
		}
	}
	rt, err := bootstrap.Open(ctx, bootstrap.Config{
		Profile: bootstrap.ProfileServer, DataDir: canvasDir, ListenAddr: "127.0.0.1:0",
		AutoMigrate: true, RouterMiddleware: []gin.HandlerFunc{auth},
		AssistantHostRemoteURL:       remoteURL,
		AssistantHostRemoteToken:     agentHostToken,
		AssistantHostMultiTenant:     remoteURL != "",
		AssistantRuntimeAuthResolver: s.resolveAssistantRuntimeAuth,
		AssistantModelSummary:        s.assistantModelSummary,
	})
	if err != nil {
		if s.agentHost != nil {
			s.agentHost.close(ctx)
			s.agentHost = nil
		}
		s.stopInternalOps(ctx)
		if s.tasks != nil {
			s.tasks.Close()
		}
		return nil, err
	}
	s.canvas = rt
	s.canvasRuntime.Store(rt)
	return s, nil
}

// InternalOpsBaseURL returns the loopback base URL (http://127.0.0.1:<port>) of the callback listener.
func (s *Server) InternalOpsBaseURL() string {
	if s == nil {
		return ""
	}
	return s.internalOpsBaseURL
}

func (s *Server) startInternalOps() error {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return errors.New("无法启动内部助手回调监听")
	}
	server := &http.Server{Handler: http.HandlerFunc(s.serveInternalOps), ReadHeaderTimeout: 10 * time.Second}
	s.internalOpsBaseURL = "http://" + listener.Addr().String()
	s.internalOpsServer = server
	go func() { _ = server.Serve(listener) }()
	return nil
}

func (s *Server) stopInternalOps(ctx context.Context) {
	if s.internalOpsServer == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	shutdownCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_ = s.internalOpsServer.Shutdown(shutdownCtx)
	_ = s.internalOpsServer.Close()
	s.internalOpsServer = nil
}

func (s *Server) serveInternalOps(w http.ResponseWriter, r *http.Request) {
	clean := path.Clean("/" + strings.TrimSpace(r.URL.Path))
	opsPath := clean == "/api/ops" || strings.HasPrefix(clean, "/api/ops/")
	runtimePath := strings.HasPrefix(clean, "/api/assistant/runtime/")
	if !opsPath && !runtimePath {
		http.NotFound(w, r)
		return
	}
	got := strings.TrimSpace(r.Header.Get(internalAgentTokenHeader))
	if s.agentHostToken == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.agentHostToken)) != 1 {
		previewError(w, http.StatusForbidden, "invalid_agent_token", "助手宿主凭据无效")
		return
	}
	if opsPath && disabledInternalOp(clean) {
		previewError(w, http.StatusForbidden, previewGuardrailReason, previewGuardrailMessage)
		return
	}
	if r.Method == http.MethodPost && clean == "/api/assistant/runtime/tool-precheck" {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			previewError(w, http.StatusBadRequest, "invalid_request", "请求体读取失败")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		var probe struct {
			OpName   string `json:"opName"`
			ToolName string `json:"toolName"`
		}
		if json.Unmarshal(body, &probe) == nil &&
			(disabledAgentOperations[strings.TrimSpace(probe.OpName)] || disabledAgentOperations[strings.TrimSpace(probe.ToolName)]) {
			previewError(w, http.StatusForbidden, previewGuardrailReason, previewGuardrailMessage)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	canvas := s.currentCanvas()
	if canvas == nil {
		previewError(w, http.StatusServiceUnavailable, "canvas_runtime_unavailable", "画布运行时尚未就绪")
		return
	}
	if clean == "/api/ops/canvas.project.export" {
		r = r.WithContext(operations.WithTimelineArchiveQueue(r.Context(), s))
	}
	canvas.Handler().ServeHTTP(w, r)
}

func disabledInternalOp(clean string) bool {
	rest, ok := strings.CutPrefix(clean, "/api/ops/")
	if !ok || rest == "" || strings.Contains(rest, "/") {
		return false
	}
	return disabledAgentOperations[rest]
}

func (s *Server) resolveAssistantRuntimeAuth(ctx context.Context, _ string) (map[string]any, error) {
	if s == nil || s.store == nil {
		return nil, creativestudio.ErrModelUnverified
	}
	for _, stage := range verifiedAssistantTextStages {
		resolved, err := s.store.ResolveStageModel(ctx, s.modelKeyDir, stage)
		if err != nil {
			if errors.Is(err, creativestudio.ErrModelUnverified) {
				continue
			}
			return nil, err
		}
		return map[string]any{
			"modelId": resolved.Model, "modelApi": "openai-completions", "modelExplicit": true,
			"baseUrl": resolved.Endpoint, "isRawBaseUrl": false, "apiKey": resolved.Secret,
			"headers": map[string]string{},
		}, nil
	}
	return nil, creativestudio.ErrModelUnverified
}

func (s *Server) assistantModelSummary(ctx context.Context) map[string]any {
	if s == nil || s.store == nil {
		return nil
	}
	for _, stage := range verifiedAssistantTextStages {
		resolved, err := s.store.ResolveStageModel(ctx, s.modelKeyDir, stage)
		if err != nil {
			continue
		}
		return map[string]any{
			"id": resolved.Model, "channelId": "creative-managed",
			"channelName": "平台托管模型", "stage": resolved.Stage,
		}
	}
	return nil
}

type canvasAgentHost struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	done      chan struct{}
	closeOnce sync.Once
}

func resolveAgentHostDir(override string) (string, error) {
	candidates := []string{override, os.Getenv("CREATIVE_AGENT_HOST_DIR"), "./agent-host", "../agent-host", "../../agent-host"}
	if executable, err := os.Executable(); err == nil {
		dir := filepath.Dir(executable)
		for i := 0; i < 5; i++ {
			candidates = append(candidates, filepath.Join(dir, "agent-host"))
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	for _, candidate := range candidates {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		abs, err := filepath.Abs(candidate)
		if err != nil {
			continue
		}
		if info, err := os.Stat(filepath.Join(abs, "server.mjs")); err != nil || !info.Mode().IsRegular() {
			continue
		}
		if info, err := os.Stat(filepath.Join(abs, "node_modules")); err != nil || !info.IsDir() {
			continue
		}
		return abs, nil
	}
	return "", errors.New("未找到可用的 agent-host 目录（需要 server.mjs 与 node_modules）")
}

func startCanvasAgentHost(token, opsBaseURL, canvasDir, overrideDir string) (*canvasAgentHost, int, error) {
	hostDir, err := resolveAgentHostDir(overrideDir)
	if err != nil {
		return nil, 0, err
	}
	nodePath, err := exec.LookPath("node")
	if err != nil {
		return nil, 0, errors.New("未找到本机 node 可执行文件")
	}
	dataDir := filepath.Join(filepath.Dir(canvasDir), "agent-host-data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, 0, errors.New("无法创建助手宿主数据目录")
	}
	_ = os.Chmod(dataDir, 0o700)
	port, err := freeLoopbackPort()
	if err != nil {
		return nil, 0, errors.New("无法分配助手宿主端口")
	}
	env := agentHostEnv(map[string]string{
		"BEEFTV_AGENT_MULTI_TENANT":   "1",
		"BEEFTV_AGENT_STORAGE":        "sqlite",
		"BEEFTV_AGENT_PORT":           strconv.Itoa(port),
		"BEEFTV_AGENT_HOST_TOKEN":     token,
		"BEEFTV_AGENT_DATA_DIR":       dataDir,
		"BEEFTV_OPS_URL":              strings.TrimRight(opsBaseURL, "/") + "/api",
		"BEEFTV_AGENT_LIFETIME_STDIN": "1",
	})
	cmd := exec.Command(nodePath, "server.mjs")
	cmd.Dir = hostDir
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, 0, errors.New("无法建立助手宿主标准输入管道")
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, 0, errors.New("无法启动内置画布助手宿主进程")
	}
	host := &canvasAgentHost{cmd: cmd, stdin: stdin, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(host.done)
	}()
	if err := host.waitHealthy(port, token); err != nil {
		host.close(context.Background())
		return nil, 0, err
	}
	return host, port, nil
}

func agentHostEnv(extra map[string]string) []string {
	keys := []string{
		"PATH", "HOME", "TMPDIR", "TMP", "TEMP",
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
		"http_proxy", "https_proxy", "all_proxy", "no_proxy",
	}
	env := make([]string, 0, len(keys)+len(extra)+1)
	proxySet := false
	for _, key := range keys {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			env = append(env, key+"="+value)
			upper := strings.ToUpper(key)
			if strings.Contains(upper, "PROXY") && upper != "NO_PROXY" {
				proxySet = true
			}
		}
	}
	if proxySet {
		env = append(env, "NODE_USE_ENV_PROXY=1")
	}
	for key, value := range extra {
		env = append(env, key+"="+value)
	}
	return env
}

func freeLoopbackPort() (int, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("invalid loopback address")
	}
	return addr.Port, nil
}

func (h *canvasAgentHost) waitHealthy(port int, token string) error {
	client := &http.Client{Timeout: 2 * time.Second}
	healthURL := fmt.Sprintf("http://127.0.0.1:%d/health", port)
	deadline := time.Now().Add(agentHealthTimeout)
	for {
		req, _ := http.NewRequest(http.MethodGet, healthURL, nil)
		req.Header.Set(internalAgentTokenHeader, token)
		if resp, err := client.Do(req); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return errors.New("等待内置画布助手宿主就绪超时")
		}
		select {
		case <-h.done:
			return errors.New("内置画布助手宿主提前退出")
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func (h *canvasAgentHost) close(_ context.Context) {
	if h == nil {
		return
	}
	h.closeOnce.Do(func() {
		if h.stdin != nil {
			_ = h.stdin.Close()
		}
		if h.cmd != nil && h.cmd.Process != nil {
			_ = h.cmd.Process.Signal(syscall.SIGTERM)
		}
		timer := time.NewTimer(agentStopTimeout)
		defer timer.Stop()
		select {
		case <-h.done:
		case <-timer.C:
			if h.cmd != nil && h.cmd.Process != nil {
				_ = h.cmd.Process.Kill()
			}
			select {
			case <-h.done:
			case <-time.After(time.Second):
			}
		}
	})
}
