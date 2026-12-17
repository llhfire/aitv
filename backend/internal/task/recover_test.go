package task

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/beeftv"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"
)

type spyRecoveryPort struct {
	resetBackoffCalls []string
	deliveryCalls     []string
	imageCalls        []string
	videoCalls        []string
	tasks             map[string]*model.Task
}

type captureHistoryLogs struct {
	records []model.VideoHistoryRecord
	failAt  int
}

func (c *captureHistoryLogs) Log(_, _, _, message, payload string) error {
	if message == model.VideoHistoryLogMessage {
		var record model.VideoHistoryRecord
		if err := json.Unmarshal([]byte(payload), &record); err != nil {
			return err
		}
		c.records = append(c.records, record)
		if c.failAt > 0 && len(c.records) == c.failAt {
			return errors.New("history storage unavailable")
		}
	}
	return nil
}

func TestManualVideoRecoveryRecordsStartAndFinish(t *testing.T) {
	tasks := map[string]*model.Task{"task-video": {ID: "task-video", UserID: "user-1", Type: "canvas_video", Status: model.TaskStatusFailed}}
	logs := &captureHistoryLogs{}
	svc := NewService(&forbidMutationStore{tasks: tasks}, Dependencies{Runtime: noopRuntime{}, Recovery: &spyRecoveryPort{tasks: tasks}, Present: identityPresenter{}, Logs: logs})
	if _, err := svc.RecoverTask(WithManualRecovery(context.Background()), "user-1", "task-video"); err != nil {
		t.Fatal(err)
	}
	if len(logs.records) != 3 || logs.records[0].Kind != "generation" || logs.records[0].Status != "failed" || logs.records[1].Status != "running" || logs.records[2].Status != "succeeded" || logs.records[1].ID != logs.records[2].ID || logs.records[2].CompletedAt == nil {
		t.Fatalf("records=%+v", logs.records)
	}
}

func TestManualVideoRecoveryReportsHistoryWriteFailure(t *testing.T) {
	tasks := map[string]*model.Task{"task-video": {ID: "task-video", UserID: "user-1", Type: "canvas_video", Status: model.TaskStatusFailed}}
	logs := &captureHistoryLogs{failAt: 3}
	svc := NewService(&forbidMutationStore{tasks: tasks}, Dependencies{Runtime: noopRuntime{}, Recovery: &spyRecoveryPort{tasks: tasks}, Present: identityPresenter{}, Logs: logs})
	result, err := svc.RecoverTask(WithManualRecovery(context.Background()), "user-1", "task-video")
	if result != nil || err == nil || !strings.Contains(err.Error(), "历史记录保存失败") {
		t.Fatalf("result=%v error=%v", result, err)
	}
}

func TestVideoHistoryLogProjectionRetainsSafeTiming(t *testing.T) {
	started := time.Now().Add(-time.Minute)
	ended := time.Now()
	data, err := json.Marshal(model.VideoHistoryRecord{ID: "attempt", Kind: "retrieve", Status: "failed", StartedAt: &started, CompletedAt: &ended, Error: "upstream unavailable"})
	if err != nil {
		t.Fatal(err)
	}
	logs := PresentTaskLogs([]model.TaskLog{{Message: model.VideoHistoryLogMessage, Payload: string(data)}})
	if len(logs) != 1 || logs[0].VideoHistory == nil || logs[0].VideoHistory.ID != "attempt" || logs[0].VideoHistory.CompletedAt == nil || logs[0].Payload != "" {
		t.Fatalf("projected=%+v", logs)
	}
}

func (s *spyRecoveryPort) ResetBackoff(_, taskID string) error {
	s.resetBackoffCalls = append(s.resetBackoffCalls, taskID)
	if task := s.tasks[taskID]; task != nil {
		task.NextPollAt = nil
	}
	return nil
}

func (s *spyRecoveryPort) ResumeDelivery(_ context.Context, _, taskID string) (*model.Task, error) {
	s.deliveryCalls = append(s.deliveryCalls, taskID)
	task := s.tasks[taskID]
	if task == nil {
		return nil, errors.New("not found")
	}
	cp := *task
	cp.Stage = "全部生成结果已入库"
	return &cp, nil
}

func (s *spyRecoveryPort) RecoverImage(_ context.Context, _, taskID string) (*model.Task, error) {
	s.imageCalls = append(s.imageCalls, taskID)
	task := s.tasks[taskID]
	if task == nil {
		return nil, errors.New("not found")
	}
	cp := *task
	cp.Status = model.TaskStatusSucceeded
	cp.Stage = "图片已从上游完成回执恢复"
	return &cp, nil
}

func (s *spyRecoveryPort) RecoverVideoOrUpscale(_ context.Context, _, taskID string) (*model.Task, error) {
	s.videoCalls = append(s.videoCalls, taskID)
	task := s.tasks[taskID]
	if task == nil {
		return nil, errors.New("not found")
	}
	cp := *task
	cp.Status = model.TaskStatusSucceeded
	cp.Stage = "视频生成完成"
	return &cp, nil
}

type forbidMutationStore struct {
	tasks     map[string]*model.Task
	retryRun  int
	createRun int
}

func (s *forbidMutationStore) TaskForUser(userID, id string) (*model.Task, error) {
	t := s.tasks[id]
	if t == nil || t.UserID != userID {
		return nil, errors.New("not found")
	}
	cp := *t
	return &cp, nil
}

func (s *forbidMutationStore) TaskByClientOperation(string, string) (*model.Task, error) {
	return nil, nil
}

func (s *forbidMutationStore) ActiveTaskCount(string) (int64, error) {
	return 0, nil
}

func (s *forbidMutationStore) CreateWithLimit(*model.Task, int) error {
	s.createRun++
	return errors.New("CreateWithLimit must never be called by RecoverTask")
}

func (s *forbidMutationStore) Retry(string, *model.Task, int) (*model.Task, error) {
	s.retryRun++
	return nil, errors.New("Retry must never be called by RecoverTask")
}

func (s *forbidMutationStore) CancelIfStatus(string, string, model.TaskStatus, time.Time) (bool, error) {
	return false, errors.New("CancelIfStatus must never be called by RecoverTask")
}

func (s *forbidMutationStore) StopRecoveryIfFailed(string, string, time.Time) (bool, error) {
	return false, errors.New("StopRecoveryIfFailed must never be called by RecoverTask")
}

func (s *forbidMutationStore) List(string, int, string, bool) ([]model.Task, error) {
	return nil, nil
}

func (s *forbidMutationStore) Logs(string, string) ([]model.TaskLog, error) {
	return nil, nil
}

func (s *forbidMutationStore) LatestProviderRequestID(string) (string, error) {
	return "", nil
}

type noopRuntime struct {
	draining bool
}

func (r noopRuntime) IsDraining() bool        { return r.draining }
func (r noopRuntime) StopLocalWait(string)    {}
func (r noopRuntime) Dispatch(fn func()) bool { fn(); return true }

type identityPresenter struct{}

func (identityPresenter) Task(t model.Task) *model.Task          { return &t }
func (identityPresenter) Summaries([]model.Task) []Summary       { return nil }
func (identityPresenter) Logs(l []model.TaskLog) []model.TaskLog { return l }

func TestRecoverTaskRoutesOnlyFreeRecoveryAndNeverCreatesOrRetries(t *testing.T) {
	future := time.Now().Add(time.Minute)
	tasks := map[string]*model.Task{
		"task-delivery": {
			ID:       "task-delivery",
			UserID:   "user-1",
			Type:     "canvas_image",
			Status:   model.TaskStatusSucceeded,
			RouteRun: 2,
		},
		"task-image": {
			ID:         "task-image",
			UserID:     "user-1",
			Type:       "canvas_image",
			Model:      "nanobanana-pro",
			Status:     model.TaskStatusFailed,
			RouteRun:   1,
			NextPollAt: &future,
		},
		"task-video": {
			ID:                "task-video",
			UserID:            "user-1",
			Type:              "canvas_video",
			Model:             "seedance-2.0",
			Status:            model.TaskStatusFailed,
			ProviderRequestID: "prov-video-1",
			RouteRun:          3,
			NextPollAt:        &future,
		},
		"task-image-upscale": {
			ID:                "task-image-upscale",
			UserID:            "user-1",
			Type:              "canvas_image",
			Model:             "topaz-standard-v2",
			InputJSON:         `{"mode":"image","upscale":{"factor":2}}`,
			Status:            model.TaskStatusFailed,
			ProviderRequestID: "prov-upscale-1",
			RouteRun:          1,
			NextPollAt:        &future,
		},
		"task-cancelled": {
			ID:       "task-cancelled",
			UserID:   "user-1",
			Type:     "canvas_video",
			Status:   model.TaskStatusCancelled,
			RouteRun: 1,
		},
	}

	store := &forbidMutationStore{tasks: tasks}
	recovery := &spyRecoveryPort{tasks: tasks}
	svc := NewService(store, Dependencies{
		Runtime:  noopRuntime{},
		Recovery: recovery,
		Present:  identityPresenter{},
	})

	ctx := context.Background()

	deliv, err := svc.RecoverTask(ctx, "user-1", "task-delivery")
	if err != nil {
		t.Fatalf("RecoverTask(delivery) error = %v", err)
	}
	if deliv.RouteRun != 2 || len(recovery.deliveryCalls) != 1 {
		t.Fatalf("unexpected delivery recover result: %+v calls=%v", deliv, recovery.deliveryCalls)
	}

	img, err := svc.RecoverTask(ctx, "user-1", "task-image")
	if err != nil {
		t.Fatalf("RecoverTask(image) error = %v", err)
	}
	if img.Status != model.TaskStatusSucceeded || img.RouteRun != 1 || len(recovery.imageCalls) != 1 {
		t.Fatalf("unexpected image recover result: %+v calls=%v", img, recovery.imageCalls)
	}

	vid, err := svc.RecoverTask(ctx, "user-1", "task-video")
	if err != nil {
		t.Fatalf("RecoverTask(video) error = %v", err)
	}
	if vid.Status != model.TaskStatusSucceeded || vid.RouteRun != 3 || len(recovery.videoCalls) != 1 {
		t.Fatalf("unexpected video recover result: %+v calls=%v", vid, recovery.videoCalls)
	}

	up, err := svc.RecoverTask(ctx, "user-1", "task-image-upscale")
	if err != nil {
		t.Fatalf("RecoverTask(image-upscale) error = %v", err)
	}
	if up.Status != model.TaskStatusSucceeded || up.RouteRun != 1 || len(recovery.videoCalls) != 2 {
		t.Fatalf("expected image upscale to route to RecoverVideoOrUpscale, got %+v videoCalls=%v imageCalls=%v", up, recovery.videoCalls, recovery.imageCalls)
	}
	if len(recovery.resetBackoffCalls) != 3 {
		t.Fatalf("expected ResetBackoff on all 3 failed tasks, got %v", recovery.resetBackoffCalls)
	}

	if _, err := svc.RecoverTask(ctx, "user-1", "task-cancelled"); err == nil {
		t.Fatal("expected cancelled task to be rejected by RecoverTask")
	}
	if store.retryRun != 0 || store.createRun != 0 {
		t.Fatalf("RecoverTask must never call Retry (%d) or CreateWithLimit (%d)", store.retryRun, store.createRun)
	}
}

func TestManualRecoveryPopulatesTransientLastErrorWithoutSchemaMigration(t *testing.T) {
	_, db, _ := specializedSQLite(t, nil)
	repo := repository.New(db)
	videoTask := model.Task{
		ID:        "vid-tls-fail",
		UserID:    "user-1",
		ProjectID: "canvas-1",
		Type:      "canvas_video",
		Status:    model.TaskStatusFailed,
	}
	imageTask := model.Task{
		ID:        "img-tls-fail",
		UserID:    "user-1",
		ProjectID: "canvas-1",
		Type:      "canvas_image",
		Status:    model.TaskStatusFailed,
	}
	if err := db.Create(&videoTask).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&imageTask).Error; err != nil {
		t.Fatal(err)
	}

	gotVideo, err := RecoverFailedVideoOrUpscaleForUser(
		context.Background(),
		repo,
		func(model.Task) error { return nil },
		func(context.Context, model.Task) error { return errors.New("remote error: tls: handshake failure") },
		nil,
		"user-1",
		videoTask.ID,
	)
	if err != nil {
		t.Fatalf("RecoverFailedVideoOrUpscaleForUser error = %v", err)
	}
	if gotVideo.RecoveryLastError != "下载连接失败，TLS 握手未完成" {
		t.Fatalf("expected translated TLS handshake error, got %q", gotVideo.RecoveryLastError)
	}

	gotConflict, err := RecoverFailedVideoOrUpscaleForUser(
		context.Background(),
		repo,
		func(model.Task) error { return nil },
		func(context.Context, model.Task) error { return repository.ErrTaskProviderRecoveryConflict },
		nil,
		"user-1",
		videoTask.ID,
	)
	if err != nil {
		t.Fatalf("RecoverFailedVideoOrUpscaleForUser conflict error = %v", err)
	}
	if gotConflict.RecoveryLastError != "" {
		t.Fatalf("expected empty RecoveryLastError on recovery conflict, got %q", gotConflict.RecoveryLastError)
	}

	gotImage, err := RecoverFailedImageForUser(
		context.Background(),
		repo,
		func(model.Task) error { return nil },
		func(model.Task) bool { return true },
		func(model.Task) bool { return false },
		func(context.Context, model.Task) error { return errors.New("remote error: tls: handshake failure") },
		"user-1",
		imageTask.ID,
	)
	if err != nil {
		t.Fatalf("RecoverFailedImageForUser error = %v", err)
	}
	if gotImage.RecoveryLastError != "下载连接失败，TLS 握手未完成" {
		t.Fatalf("expected translated image TLS handshake error, got %q", gotImage.RecoveryLastError)
	}
}

func TestManualVideoRequeryUsesOriginalReceiptWithoutSubmitting(t *testing.T) {
	_, db, _ := specializedSQLite(t, nil)
	repo := repository.New(db)
	noResult := RecoveryNoResult
	task := model.Task{ID: "video-requery", UserID: "user-1", Type: "canvas_video", Status: model.TaskStatusFailed, ProviderRequestID: "provider-existing", RecoveryOutcome: &noResult}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if !TaskForOutput(task).CanRequeryOriginalVideo {
		t.Fatal("eligible video must expose requery action")
	}
	queries := 0
	query := func(ctx context.Context, original *model.Task, owner string) (*ProviderTaskQueryResult, error) {
		queries++
		if ManualRecovery(ctx) || original.ProviderRequestID != "provider-existing" || owner != task.UserID {
			t.Fatal("query must use original receipt and a query-only context")
		}
		return nil, errors.New("temporary upstream problem")
	}
	noResubmit := func(context.Context, model.Task) error {
		t.Fatal("must not use automatic recovery or submit again")
		return nil
	}
	got, err := RecoverFailedVideoOrUpscaleForUser(WithManualRecovery(context.Background()), repo, func(model.Task) error { return nil }, noResubmit, query, task.UserID, task.ID)
	if err != nil || got == nil || got.RecoveryLastError == "" || queries != 1 {
		t.Fatalf("got task=%v err=%v queries=%d", got, err, queries)
	}
	_, err = RecoverFailedVideoOrUpscaleForUser(context.Background(), repo, func(model.Task) error { return nil }, noResubmit, query, task.UserID, task.ID)
	if err != nil || queries != 1 {
		t.Fatalf("automatic recovery must not requery terminal tasks: err=%v queries=%d", err, queries)
	}
	task.ProviderRequestID = ""
	if TaskForOutput(task).CanRequeryOriginalVideo {
		t.Fatal("missing receipt must not expose requery")
	}
}

func TestRecoverManagedToolTaskMapsTerminalMediaFailureTo400AndKeepsPendingUnwrapped(t *testing.T) {
	_, db, _ := specializedSQLite(t, nil)
	repo := repository.New(db)
	task := model.Task{
		ID:                "managed-upscale-fail",
		UserID:            "user-1",
		ProjectID:         "canvas-1",
		Type:              "canvas_video",
		Status:            model.TaskStatusFailed,
		ProviderRequestID: "up-1",
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}

	run := func(queryErr error) error {
		_, err := RecoverManagedToolTaskForUser(context.Background(), ManagedToolRecoveryDeps{
			Repo:          repo,
			Deliver:       func(model.Task) error { return nil },
			ReloadTask:    repo.TaskForUser,
			ProjectTask:   func(t model.Task) *model.Task { return &t },
			HydrateReqID:  func(*model.Task) {},
			HasManagedRef: func(context.Context, model.Task) (bool, error) { return true, nil },
			RecordMissing: func(*model.Task, string) {},
			QueryFailed:   func(context.Context, string, string) (*ProviderTaskQueryResult, error) { return nil, queryErr },
		}, "user-1", task.ID, "超分", func(model.Task) bool { return true })
		return err
	}

	terminalErr := run(&beeftv.MediaTaskError{
		Code:        "media_generation_failed",
		Category:    "upstream",
		Message:     "upstream upscale failed",
		UserMessage: "超分处理失败，本次未扣费",
	})
	var appErr *kernel.AppError
	if !errors.As(terminalErr, &appErr) || appErr.Status != kernel.CodeInvalidArgument || appErr.Reason != kernel.ReasonInvalidArgument {
		t.Fatalf("expected 400 AppError for terminal MediaTaskError, got %T: %v", terminalErr, terminalErr)
	}
	if !strings.Contains(appErr.Message, "超分处理失败") {
		t.Fatalf("expected user-facing message, got %q", appErr.Message)
	}

	pendingRaw := &beeftv.MediaTaskError{
		Code:    "media_result_unknown",
		Message: "结果待确认",
	}
	pendingErr := run(pendingRaw)
	var pendingAppErr *kernel.AppError
	if errors.As(pendingErr, &pendingAppErr) {
		t.Fatalf("pending MediaTaskError must not be converted to terminal 400 AppError: %+v", pendingAppErr)
	}
	if !errors.Is(pendingErr, pendingRaw) {
		t.Fatalf("expected original pending error, got %v", pendingErr)
	}
}
