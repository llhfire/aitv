package creativepreview

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"gorm.io/gorm"

	"infinite-canvas/backend/internal/database"
)

const canvasTaskTracerName = "creativepreview"

const canvasTaskAssetPrefix = "creative-res-"

func canvasTaskAssetID(resourceID string) string {
	id := strings.TrimSpace(resourceID)
	if id == "" {
		return ""
	}
	return canvasTaskAssetPrefix + id
}

type canvasTaskExecResult struct {
	Text    string
	Outputs []canvasTaskOutput
	Result  map[string]any
}
type canvasTaskOutput struct {
	OutputIndex              int    `json:"outputIndex"`
	MediaType                string `json:"mediaType"`
	ResourceID               string `json:"resourceId,omitempty"`
	ProviderArtifactRef      string `json:"providerArtifactRef,omitempty"`
	MaterializedAssetID      string `json:"materializedAssetId,omitempty"`
	MaterializationErrorCode string `json:"materializationErrorCode,omitempty"`
}
type canvasTaskRow struct {
	ID                string `gorm:"primaryKey;size:64"`
	UserID            string `gorm:"index;size:64"`
	ProjectID         string `gorm:"index;size:128"`
	ClientOperationID string `gorm:"index;size:191"`
	NodeID            string `gorm:"index;size:191"`
	Type              string `gorm:"size:64"`
	Operation         string `gorm:"size:128"`
	Status            string `gorm:"index;size:24"`
	Progress          int
	Stage             string `gorm:"size:128"`
	Prompt            string `gorm:"type:text"`
	Model             string `gorm:"size:191"`
	InputJSON         string `gorm:"type:text"`
	OutputsJSON       string `gorm:"type:text"`
	ResultJSON        string `gorm:"type:text"`
	ResultState       string `gorm:"size:48"`
	TextDraft         string `gorm:"type:text"`
	Error             string `gorm:"type:text"`
	ErrorCode         string `gorm:"size:96"`
	OutcomeJSON       string `gorm:"type:text"`
	ClientContextJSON string `gorm:"type:text"`
	LogsJSON          string `gorm:"type:text"`
	ExternalTaskID    string `gorm:"size:256"`
	UpstreamStage     string `gorm:"size:64;default:''"`
	Attempts          int
	StartedAt         *time.Time
	CompletedAt       *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

func (canvasTaskRow) TableName() string { return "creative_canvas_tasks" }

func (row canvasTaskRow) view() map[string]any {
	outputs := []canvasTaskOutput{}
	if raw := strings.TrimSpace(row.OutputsJSON); raw != "" {
		_ = json.Unmarshal([]byte(raw), &outputs)
		if outputs == nil {
			outputs = []canvasTaskOutput{}
		}
	}
	if row.Status == "succeeded" {
		for index := range outputs {
			if strings.TrimSpace(outputs[index].ResourceID) != "" && strings.TrimSpace(outputs[index].MaterializedAssetID) == "" {
				outputs[index].MaterializedAssetID = canvasTaskAssetID(outputs[index].ResourceID)
			}
		}
	}
	outcome := json.RawMessage(strings.TrimSpace(row.OutcomeJSON))
	if len(outcome) == 0 || !json.Valid(outcome) || string(outcome) == "null" {
		outcome = canvasTaskOutcome(row.Status)
	}
	view := map[string]any{"id": row.ID, "projectId": row.ProjectID, "type": row.Type, "operation": row.Operation,
		"status": row.Status, "progress": row.Progress, "stage": row.Stage, "prompt": row.Prompt, "model": row.Model,
		"inputJson": row.InputJSON, "resultJson": row.ResultJSON, "resultState": row.ResultState, "outputs": outputs,
		"textDraft": row.TextDraft, "error": row.Error, "errorCode": row.ErrorCode, "outcome": outcome,
		"clientOperationId": row.ClientOperationID, "clientContext": nil, "attempts": row.Attempts,
		"startedAt": row.StartedAt, "completedAt": row.CompletedAt, "createdAt": row.CreatedAt, "updatedAt": row.UpdatedAt}
	if raw := strings.TrimSpace(row.ClientContextJSON); raw != "" && json.Valid([]byte(raw)) {
		view["clientContext"] = json.RawMessage(raw)
	}
	if strings.TrimSpace(row.ExternalTaskID) != "" {
		view["providerRequestId"] = row.ExternalTaskID
	}
	return view
}
func canvasTaskOutcome(status string) json.RawMessage {
	phase, regenerate, reason := "running", "blocked", "task_running"
	switch status {
	case "succeeded":
		phase, regenerate, reason = "ready", "allowed", "result_ready"
	case "failed":
		phase, regenerate, reason = "failed", "allowed", "task_failed"
	case "cancelled":
		phase, regenerate, reason = "failed", "allowed", "task_cancelled"
	}
	raw, _ := json.Marshal(map[string]string{"phase": phase, "regenerate": regenerate, "reason": reason})
	return raw
}
func canvasTaskTerminal(status string) bool {
	return status == "succeeded" || status == "failed" || status == "cancelled"
}
func canvasTaskFinalText(row canvasTaskRow) string {
	if row.Status != "succeeded" {
		return ""
	}
	var result struct {
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(row.ResultJSON), &result) == nil && result.Text != "" {
		return result.Text
	}
	return row.TextDraft
}
func canvasTaskText(row canvasTaskRow) string {
	if row.TextDraft != "" {
		return row.TextDraft
	}
	return canvasTaskFinalText(row)
}

type canvasTaskRun struct{ cancel context.CancelFunc }
type canvasTaskManager struct {
	db           *gorm.DB
	ownsDB       bool
	mu           sync.Mutex
	runs         map[string]*canvasTaskRun
	wg           sync.WaitGroup
	closed       bool
	closeOnce    sync.Once
	testClient   *http.Client
	pollInterval time.Duration
	retryBackoff time.Duration
}

func (m *canvasTaskManager) activeCount() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.runs)
}

func (m *canvasTaskManager) testHTTPClient() *http.Client {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.testClient
}

func (m *canvasTaskManager) testPollDuration() time.Duration {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pollInterval
}

func (m *canvasTaskManager) testRetryBackoff() time.Duration {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.retryBackoff
}

func openCanvasTaskManager(path string) (*canvasTaskManager, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: path + "?_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=on&_synchronous=NORMAL"})
	if err != nil {
		return nil, err
	}
	closeDB := func() {
		if sqlDB, e := db.DB(); e == nil {
			_ = sqlDB.Close()
		}
	}
	if err := database.ConfigurePool(db); err != nil {
		closeDB()
		return nil, err
	}
	manager, err := openCanvasTaskManagerWithDB(db)
	if err != nil {
		closeDB()
		return nil, err
	}
	manager.ownsDB = true
	return manager, nil
}

// openCanvasTaskManagerWithDB reuses an existing connection pool (for example
// the unified PostgreSQL pool) without applying SQLite DSN parameters. The
// caller keeps ownership of db and must close it after the manager is closed.
func openCanvasTaskManagerWithDB(db *gorm.DB) (*canvasTaskManager, error) {
	if db == nil {
		return nil, errors.New("任务数据库不可用")
	}
	if err := db.AutoMigrate(&canvasTaskRow{}); err != nil {
		return nil, err
	}
	manager := &canvasTaskManager{db: db, runs: map[string]*canvasTaskRun{}}
	if err := manager.reconcileOrphanedTasks(); err != nil {
		return nil, err
	}
	return manager, nil
}

const canvasTaskRecoveryStoppedOutcome = `{"phase":"retrievable","regenerate":"blocked","reason":"provider_result_pending"}`

func (m *canvasTaskManager) reconcileOrphanedTasks() error {
	if m == nil || m.db == nil {
		return nil
	}
	var rows []canvasTaskRow
	if err := m.db.Where("status IN ?", []string{"queued", "running"}).Find(&rows).Error; err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, row := range rows {
		values := map[string]any{"status": "failed", "error_code": "server_restarted", "error": "服务已重启，任务未完成，请点击重试",
			"outcome_json": string(canvasTaskOutcome("failed")), "completed_at": now, "updated_at": now}
		if strings.TrimSpace(row.ExternalTaskID) != "" {
			values["stage"], values["error_code"] = "recovery_stopped", "delivery_paused"
			values["error"] = "服务已重启，原上游任务已保留，请点击「继续取回」查询结果（不会重复提交）"
			values["outcome_json"] = canvasTaskRecoveryStoppedOutcome
		} else {
			values["stage"] = "interrupted"
		}
		res := m.db.Model(&canvasTaskRow{}).Where("id = ? AND status IN ?", row.ID, []string{"queued", "running"}).Updates(values)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected > 0 {
			metrics.canvasTasksOrphanReconciled.Add(res.RowsAffected)
		}
	}
	return nil
}
func (m *canvasTaskManager) Close() {
	if m == nil {
		return
	}
	m.closeOnce.Do(func() {
		m.mu.Lock()
		m.closed = true
		for _, run := range m.runs {
			run.cancel()
		}
		m.mu.Unlock()
		done := make(chan struct{})
		go func() { m.wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
		if m.ownsDB && m.db != nil {
			if sqlDB, err := m.db.DB(); err == nil {
				_ = sqlDB.Close()
			}
		}
	})
}
func (m *canvasTaskManager) register(id string) (context.Context, *canvasTaskRun, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return nil, nil, false
	}
	if prev := m.runs[id]; prev != nil {
		prev.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &canvasTaskRun{cancel: cancel}
	m.runs[id] = run
	m.wg.Add(1)
	return ctx, run, true
}
func (m *canvasTaskManager) release(id string, run *canvasTaskRun) {
	run.cancel()
	m.mu.Lock()
	if m.runs[id] == run {
		delete(m.runs, id)
	}
	m.mu.Unlock()
	m.wg.Done()
}
func (m *canvasTaskManager) cancel(id string) {
	m.mu.Lock()
	if run := m.runs[id]; run != nil {
		run.cancel()
	}
	m.mu.Unlock()
}
func newCanvasTaskID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("task-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}
func (s *Server) runCanvasTask(taskID, userID string) {
	if s == nil || s.tasks == nil || s.tasks.db == nil {
		return
	}
	ctx, run, ok := s.tasks.register(taskID)
	if !ok {
		return
	}
	defer s.tasks.release(taskID, run)
	ctx, span := otel.Tracer(canvasTaskTracerName).Start(ctx, "canvas_task.execute")
	defer span.End()
	span.SetAttributes(attribute.String("canvas.task.id", taskID))
	db := s.tasks.db
	var row canvasTaskRow
	if err := db.Where("id = ? AND user_id = ?", taskID, userID).Take(&row).Error; err != nil || row.Status != "queued" {
		return
	}
	span.SetAttributes(attribute.String("canvas.task.type", row.Type), attribute.String("canvas.task.operation", row.Operation))
	now := time.Now().UTC()
	res := db.Model(&canvasTaskRow{}).Where("id = ? AND user_id = ? AND status = ?", taskID, userID, "queued").Updates(map[string]any{"status": "running", "stage": "running", "progress": 10, "started_at": now, "outcome_json": string(canvasTaskOutcome("running")), "updated_at": now})
	if res.Error != nil || res.RowsAffected == 0 {
		return
	}
	row.Status, row.Stage, row.Progress, row.StartedAt = "running", "running", 10, &now
	result, err := s.executeCanvasTask(ctx, userID, row)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			span.SetStatus(codes.Error, "cancelled")
		} else {
			span.RecordError(err)
			span.SetStatus(codes.Error, "failed")
		}
	}
	finishCanvasTaskRun(db, taskID, userID, ctx, result, err)
}
func finishCanvasTaskRun(db *gorm.DB, taskID, userID string, ctx context.Context, result canvasTaskExecResult, err error) {
	done := time.Now().UTC()
	finish := func(values map[string]any) int64 {
		res := db.Model(&canvasTaskRow{}).Where("id = ? AND user_id = ? AND status = ?", taskID, userID, "running").Updates(values)
		if res.Error != nil {
			return 0
		}
		return res.RowsAffected
	}
	if err != nil || ctx.Err() != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			finish(map[string]any{"status": "cancelled", "stage": "cancelled", "error": "任务已取消", "outcome_json": string(canvasTaskOutcome("cancelled")), "completed_at": done, "updated_at": done})
			return
		}
		if rows := finish(map[string]any{"status": "failed", "stage": "failed", "error": err.Error(), "error_code": "task_failed", "outcome_json": string(canvasTaskOutcome("failed")), "completed_at": done, "updated_at": done}); rows > 0 {
			metrics.canvasTasksFailed.Add(rows)
		}
		return
	}
	outputsJSON := []byte("[]")
	if result.Outputs != nil {
		outputsJSON, _ = json.Marshal(result.Outputs)
	}
	resultMap := result.Result
	if resultMap == nil {
		resultMap = map[string]any{}
	}
	if _, exists := resultMap["text"]; !exists && result.Text != "" {
		resultMap["text"] = result.Text
	}
	resultJSON, _ := json.Marshal(resultMap)
	draft := result.Text
	if draft == "" {
		if text, _ := resultMap["text"].(string); text != "" {
			draft = text
		}
	}
	if rows := finish(map[string]any{"status": "succeeded", "stage": "succeeded", "progress": 100, "outputs_json": string(outputsJSON), "result_json": string(resultJSON), "result_state": "READY", "text_draft": draft, "error": "", "error_code": "", "outcome_json": string(canvasTaskOutcome("succeeded")), "completed_at": done, "updated_at": done}); rows > 0 {
		metrics.canvasTasksSucceeded.Add(rows)
	}
}
func (s *Server) resumeCanvasVideoTask(taskID, userID string) {
	if s == nil || s.tasks == nil || s.tasks.db == nil {
		return
	}
	ctx, run, ok := s.tasks.register(taskID)
	if !ok {
		return
	}
	defer s.tasks.release(taskID, run)
	ctx, span := otel.Tracer(canvasTaskTracerName).Start(ctx, "canvas_task.resume")
	defer span.End()
	span.SetAttributes(attribute.String("canvas.task.id", taskID))
	db := s.tasks.db
	var row canvasTaskRow
	if err := db.Where("id = ? AND user_id = ?", taskID, userID).Take(&row).Error; err != nil {
		return
	}
	span.SetAttributes(attribute.String("canvas.task.type", row.Type))
	if row.Status != "running" || strings.TrimSpace(row.ExternalTaskID) == "" {
		return
	}
	result, err := s.resumeCanvasVideo(ctx, userID, row)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			span.SetStatus(codes.Error, "cancelled")
		} else {
			span.RecordError(err)
			span.SetStatus(codes.Error, "failed")
		}
	}
	finishCanvasTaskRun(db, taskID, userID, ctx, result, err)
}

type canvasTaskCreateRequest struct {
	ProjectID         string          `json:"projectId"`
	Type              string          `json:"type"`
	Operation         string          `json:"operation"`
	Prompt            string          `json:"prompt"`
	Model             string          `json:"model"`
	Input             map[string]any  `json:"input"`
	ClientOperationID string          `json:"clientOperationId"`
	ClientContext     json.RawMessage `json:"clientContext"`
	NodeID            string          `json:"nodeId"`
	VideoNodeID       string          `json:"videoNodeId"`
}

func taskInputString(input map[string]any, key string) string {
	metadata, _ := input["metadata"].(map[string]any)
	if metadata == nil {
		return ""
	}
	value, _ := metadata[key].(string)
	return strings.TrimSpace(value)
}
func canvasTaskClientContext(req canvasTaskCreateRequest, nodeID string) string {
	ctx := map[string]any{}
	if raw := strings.TrimSpace(string(req.ClientContext)); raw != "" && json.Valid([]byte(raw)) {
		_ = json.Unmarshal([]byte(raw), &ctx)
	}
	if metadata, ok := req.Input["metadata"].(map[string]any); ok {
		for _, key := range []string{"source", "sceneId", "conversationId", "messageId", "batchIndex", "batchCount", "domainProjectId", "chapterId", "shotId", "workflowStepId", "artifactType"} {
			if v, ok := metadata[key]; ok {
				ctx[key] = v
			}
		}
		if op, _ := metadata["operation"].(string); op != "" {
			ctx["chapterOperation"] = op
		}
	}
	if nodeID != "" {
		ctx["nodeId"] = nodeID
	}
	if len(ctx) == 0 {
		return ""
	}
	raw, _ := json.Marshal(ctx)
	return string(raw)
}
func (s *Server) findCanvasTask(ctx context.Context, userID, id string) (*canvasTaskRow, error) {
	var row canvasTaskRow
	if err := s.tasks.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).Take(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}
func (s *Server) loadCanvasTask(w http.ResponseWriter, r *http.Request, userID, id string) (*canvasTaskRow, bool) {
	row, err := s.findCanvasTask(r.Context(), userID, id)
	if err != nil {
		previewError(w, http.StatusNotFound, "task_not_found", "任务不存在")
		return nil, false
	}
	return row, true
}

func (s *Server) serveCanvasTasks(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	if path != "/api/tasks" && !strings.HasPrefix(path, "/api/tasks/") {
		return false
	}
	account, ok := s.authorizePreviewAccount(w, r)
	if !ok {
		return true
	}
	if r.Method == http.MethodPost && (s.origin == "" || r.Header.Get("Origin") != s.origin) {
		previewError(w, http.StatusForbidden, "origin_forbidden", "请求来源无效")
		return true
	}
	if s.tasks == nil || s.tasks.db == nil {
		previewError(w, http.StatusServiceUnavailable, "tasks_unavailable", "任务服务不可用")
		return true
	}
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	uid := account.ID
	if path == "/api/tasks" {
		switch r.Method {
		case http.MethodPost:
			s.createCanvasTask(w, r, uid)
		case http.MethodGet:
			s.listCanvasTasks(w, r, uid)
		default:
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
		}
		return true
	}
	segs := strings.Split(strings.TrimPrefix(path, "/api/tasks/"), "/")
	if len(segs) == 2 && segs[0] == "by-operation" && segs[1] != "" && r.Method == http.MethodGet {
		s.canvasTaskByOperation(w, r, uid, segs[1])
		return true
	}
	if len(segs) > 2 || segs[0] == "" || !canvasID.MatchString(segs[0]) {
		previewError(w, http.StatusNotFound, "not_found", "接口不存在")
		return true
	}
	id, action := segs[0], ""
	if len(segs) == 2 {
		action = segs[1]
	}
	switch {
	case action == "" && r.Method == http.MethodGet:
		if row, found := s.loadCanvasTask(w, r, uid, id); found {
			mediaOK(w, row.view())
		}
	case action == "logs" && r.Method == http.MethodGet:
		s.canvasTaskLogs(w, r, uid, id)
	case action == "text-deltas" && r.Method == http.MethodGet:
		s.canvasTaskTextDeltas(w, r, uid, id)
	case action == "text-events" && r.Method == http.MethodGet:
		s.canvasTaskTextEvents(w, r, uid, id)
	case action == "cancel" && r.Method == http.MethodPost:
		s.cancelCanvasTask(w, r, uid, id)
	case action == "retry" && r.Method == http.MethodPost:
		s.retryCanvasTask(w, r, uid, id)
	case action == "recover" && r.Method == http.MethodPost:
		s.recoverCanvasTask(w, r, uid, id)
	case action == "" || action == "logs" || action == "text-deltas" || action == "text-events" || action == "cancel" || action == "retry" || action == "recover":
		previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
	default:
		previewError(w, http.StatusNotFound, "not_found", "接口不存在")
	}
	return true
}

func (s *Server) canvasTaskByOperation(w http.ResponseWriter, r *http.Request, userID, operationID string) {
	var row canvasTaskRow
	if err := s.tasks.db.WithContext(r.Context()).Where("user_id = ? AND client_operation_id = ?", userID, operationID).Take(&row).Error; err != nil {
		previewError(w, http.StatusNotFound, "task_not_found", "任务不存在")
		return
	}
	if projectID := strings.TrimSpace(r.URL.Query().Get("projectId")); projectID != "" && row.ProjectID != projectID {
		previewError(w, http.StatusNotFound, "task_not_found", "任务不存在")
		return
	}
	mediaOK(w, row.view())
}
func (s *Server) createCanvasTask(w http.ResponseWriter, r *http.Request, userID string) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	var req canvasTaskCreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		previewError(w, http.StatusBadRequest, "invalid_request", "任务参数无效")
		return
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	req.Input = input
	opID := strings.TrimSpace(req.ClientOperationID)
	if opID == "" {
		opID = taskInputString(input, "clientOperationId")
	}
	if opID == "" {
		value, _ := input["clientOperationId"].(string)
		opID = strings.TrimSpace(value)
	}
	if opID != "" {
		var existing canvasTaskRow
		err := s.tasks.db.WithContext(r.Context()).Where("user_id = ? AND client_operation_id = ?", userID, opID).Take(&existing).Error
		if err == nil {
			mediaOK(w, existing.view())
			return
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			previewError(w, http.StatusInternalServerError, "task_create_failed", "任务读取失败")
			return
		}
	}
	nodeID := strings.TrimSpace(req.NodeID)
	if nodeID == "" {
		nodeID = strings.TrimSpace(req.VideoNodeID)
	}
	if nodeID == "" {
		nodeID = taskInputString(input, "nodeId")
	}
	if nodeID == "" {
		value, _ := input["nodeId"].(string)
		nodeID = strings.TrimSpace(value)
	}
	inputJSON, err := json.Marshal(input)
	if err != nil {
		previewError(w, http.StatusBadRequest, "invalid_request", "任务输入格式无效")
		return
	}
	taskType := strings.TrimSpace(req.Type)
	if taskType == "" {
		taskType = "canvas_text"
	}
	now := time.Now().UTC()
	row := canvasTaskRow{ID: newCanvasTaskID(), UserID: userID, ProjectID: strings.TrimSpace(req.ProjectID), ClientOperationID: opID, NodeID: nodeID,
		Type: taskType, Operation: strings.TrimSpace(req.Operation), Status: "queued", Stage: "queued", Prompt: strings.TrimSpace(req.Prompt), Model: strings.TrimSpace(req.Model),
		InputJSON: string(inputJSON), OutputsJSON: "[]", LogsJSON: "[]", OutcomeJSON: string(canvasTaskOutcome("queued")), ClientContextJSON: canvasTaskClientContext(req, nodeID), CreatedAt: now, UpdatedAt: now}
	if err := s.tasks.db.WithContext(r.Context()).Create(&row).Error; err != nil {
		previewError(w, http.StatusInternalServerError, "task_create_failed", "任务创建失败")
		return
	}
	metrics.canvasTasksCreated.Add(1)
	view := row.view()
	go s.runCanvasTask(row.ID, userID)
	mediaOK(w, view)
}
func (s *Server) listCanvasTasks(w http.ResponseWriter, r *http.Request, userID string) {
	query := r.URL.Query()
	page, size := 1, 50
	if raw := query.Get("page"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 1_000_000 {
			previewError(w, http.StatusBadRequest, "invalid_page", "页码无效")
			return
		}
		page = value
	}
	if raw := query.Get("pageSize"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 100 {
			previewError(w, http.StatusBadRequest, "invalid_page", "页码无效")
			return
		}
		size = value
	}
	dbq := s.tasks.db.WithContext(r.Context()).Model(&canvasTaskRow{}).Where("user_id = ?", userID)
	if values, present := query["ids"]; present {
		ids := canvasTaskQueryIDs(strings.Join(values, ","))
		if len(ids) == 0 {
			mediaOK(w, []map[string]any{})
			return
		}
		dbq = dbq.Where("id IN ?", ids)
	}
	if strings.EqualFold(strings.TrimSpace(query.Get("activeOnly")), "true") {
		dbq = dbq.Where("status IN ?", []string{"queued", "running"})
	}
	if pid := strings.TrimSpace(query.Get("projectId")); pid != "" {
		dbq = dbq.Where("project_id = ?", pid)
	}
	if nid := strings.TrimSpace(query.Get("videoNodeId")); nid != "" {
		dbq = dbq.Where("node_id = ?", nid)
	}
	var rows []canvasTaskRow
	if err := dbq.Order("created_at DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		previewError(w, http.StatusInternalServerError, "task_list_failed", "任务列表读取失败")
		return
	}
	views := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		views = append(views, row.view())
	}
	mediaOK(w, views)
}
func (s *Server) canvasTaskLogs(w http.ResponseWriter, r *http.Request, userID, id string) {
	row, found := s.loadCanvasTask(w, r, userID, id)
	if !found {
		return
	}
	logs := []any{}
	if raw := strings.TrimSpace(row.LogsJSON); raw != "" {
		var parsed []any
		if json.Unmarshal([]byte(raw), &parsed) == nil && parsed != nil {
			logs = parsed
		}
	}
	mediaOK(w, logs)
}
func canvasTaskCursor(r *http.Request) (int64, error) {
	var cursor int64
	for _, raw := range []string{r.URL.Query().Get("after"), r.Header.Get("Last-Event-ID")} {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 0 {
			return 0, errors.New("invalid cursor")
		}
		if value > cursor {
			cursor = value
		}
	}
	return cursor, nil
}

type canvasTaskTextDelta struct {
	ID        string    `json:"id"`
	TaskID    string    `json:"taskId"`
	Sequence  int       `json:"sequence"`
	Content   string    `json:"content"`
	ByteCount int       `json:"byteCount"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func canvasTaskReplay(row canvasTaskRow, after int64) map[string]any {
	deltas := []canvasTaskTextDelta{}
	if text := canvasTaskText(row); after < 1 && text != "" {
		created := row.CreatedAt
		if created.IsZero() {
			created = row.UpdatedAt
		}
		deltas = append(deltas, canvasTaskTextDelta{ID: row.ID + "-1", TaskID: row.ID, Sequence: 1, Content: text, ByteCount: len(text), CreatedAt: created, ExpiresAt: created.Add(24 * time.Hour)})
	}
	return map[string]any{"deltas": deltas, "textDraft": row.TextDraft, "finalText": canvasTaskFinalText(row), "complete": canvasTaskTerminal(row.Status), "status": row.Status, "progress": row.Progress, "error": row.Error}
}
func (s *Server) canvasTaskTextDeltas(w http.ResponseWriter, r *http.Request, userID, id string) {
	row, found := s.loadCanvasTask(w, r, userID, id)
	if !found {
		return
	}
	after, err := canvasTaskCursor(r)
	if err != nil {
		previewError(w, http.StatusBadRequest, "invalid_cursor", "游标无效")
		return
	}
	mediaOK(w, canvasTaskReplay(*row, after))
}
func writeCanvasTaskSSE(w http.ResponseWriter, flusher http.Flusher, event string, id int, value any) bool {
	data, err := json.Marshal(value)
	if err != nil {
		return false
	}
	if id > 0 {
		if _, err := fmt.Fprintf(w, "id: %d\n", id); err != nil {
			return false
		}
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil {
		return false
	}
	if flusher != nil {
		flusher.Flush()
	}
	return true
}
func (s *Server) canvasTaskTextEvents(w http.ResponseWriter, r *http.Request, userID, id string) {
	after, err := canvasTaskCursor(r)
	if err != nil {
		previewError(w, http.StatusBadRequest, "invalid_cursor", "游标无效")
		return
	}
	row, found := s.loadCanvasTask(w, r, userID, id)
	if !found {
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	_, _ = fmt.Fprint(w, ": connected\n\n")
	if flusher != nil {
		flusher.Flush()
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if after < 1 {
			if !writeCanvasTaskSSE(w, flusher, "delta", 1, map[string]any{"sequence": 1, "content": canvasTaskText(*row)}) {
				return
			}
			after = 1
		}
		if canvasTaskTerminal(row.Status) {
			_ = writeCanvasTaskSSE(w, flusher, "terminal", 0, map[string]any{"status": row.Status, "textDraft": row.TextDraft, "finalText": canvasTaskFinalText(*row), "error": row.Error})
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			next, err := s.findCanvasTask(r.Context(), userID, id)
			if err != nil {
				_ = writeCanvasTaskSSE(w, flusher, "error", 0, map[string]string{"message": "任务不存在"})
				return
			}
			row = next
		}
	}
}
func (s *Server) cancelCanvasTask(w http.ResponseWriter, r *http.Request, userID, id string) {
	row, found := s.loadCanvasTask(w, r, userID, id)
	if !found {
		return
	}
	s.tasks.cancel(id)
	if canvasTaskTerminal(row.Status) {
		mediaOK(w, row.view())
		return
	}
	now := time.Now().UTC()
	res := s.tasks.db.WithContext(r.Context()).Model(&canvasTaskRow{}).Where("id = ? AND user_id = ? AND status IN ?", id, userID, []string{"queued", "running"}).
		Updates(map[string]any{"status": "cancelled", "stage": "cancelled", "error": "任务已取消", "outcome_json": string(canvasTaskOutcome("cancelled")), "completed_at": now, "updated_at": now})
	if res.Error != nil {
		previewError(w, http.StatusInternalServerError, "task_cancel_failed", "任务取消失败")
		return
	}
	latest, err := s.findCanvasTask(r.Context(), userID, id)
	if err != nil {
		previewError(w, http.StatusNotFound, "task_not_found", "任务不存在")
		return
	}
	mediaOK(w, latest.view())
}
func (s *Server) retryCanvasTask(w http.ResponseWriter, r *http.Request, userID, id string) {
	row, found := s.loadCanvasTask(w, r, userID, id)
	if !found {
		return
	}
	if row.Status != "failed" && row.Status != "cancelled" {
		previewError(w, http.StatusConflict, "invalid_task_state", "只有失败或已取消的任务可以重试")
		return
	}
	now := time.Now().UTC()
	res := s.tasks.db.WithContext(r.Context()).Model(&canvasTaskRow{}).Where("id = ? AND user_id = ? AND status IN ?", id, userID, []string{"failed", "cancelled"}).
		Updates(map[string]any{"status": "queued", "stage": "queued", "progress": 0, "attempts": gorm.Expr("attempts + 1"), "external_task_id": "", "upstream_stage": "", "error": "", "error_code": "", "result_json": "", "outputs_json": "[]", "result_state": "", "text_draft": "", "outcome_json": "", "started_at": now, "completed_at": nil, "updated_at": now})
	if res.Error != nil {
		previewError(w, http.StatusInternalServerError, "task_retry_failed", "任务重试失败")
		return
	}
	if res.RowsAffected == 0 {
		previewError(w, http.StatusConflict, "invalid_task_state", "任务状态已变化，无法重试")
		return
	}
	latest, err := s.findCanvasTask(r.Context(), userID, id)
	if err != nil {
		previewError(w, http.StatusNotFound, "task_not_found", "任务不存在")
		return
	}
	view := latest.view()
	go s.runCanvasTask(id, userID)
	mediaOK(w, view)
}
func (s *Server) recoverCanvasTask(w http.ResponseWriter, r *http.Request, userID, id string) {
	row, found := s.loadCanvasTask(w, r, userID, id)
	if !found {
		return
	}
	if row.Status == "succeeded" || row.Status == "queued" || row.Status == "running" {
		mediaOK(w, row.view())
		return
	}
	if row.Type == "canvas_video" && strings.TrimSpace(row.ExternalTaskID) != "" && row.Status != "cancelled" {
		now := time.Now().UTC()
		res := s.tasks.db.WithContext(r.Context()).Model(&canvasTaskRow{}).Where("id = ? AND user_id = ? AND status = 'failed'", id, userID).
			Updates(map[string]any{"status": "running", "stage": "polling", "error": "", "error_code": "", "outcome_json": string(canvasTaskOutcome("running")), "completed_at": nil, "updated_at": now})
		if res.Error != nil {
			previewError(w, http.StatusInternalServerError, "task_recover_failed", "任务恢复失败")
			return
		}
		if res.RowsAffected == 1 {
			metrics.canvasTasksRecovered.Add(1)
			latest, err := s.findCanvasTask(r.Context(), userID, id)
			if err != nil {
				previewError(w, http.StatusNotFound, "task_not_found", "任务不存在")
				return
			}
			view := latest.view()
			go s.resumeCanvasVideoTask(id, userID)
			mediaOK(w, view)
			return
		}
	}
	mediaOK(w, row.view())
}

func canvasTaskQueryIDs(raw string) []string {
	seen := map[string]struct{}{}
	ids := make([]string, 0)
	for _, part := range strings.Split(raw, ",") {
		id := strings.TrimSpace(part)
		if id == "" || !canvasID.MatchString(id) {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
		if len(ids) >= 100 {
			break
		}
	}
	return ids
}
