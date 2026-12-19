package creativepreview

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/commerce"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/oneclick"
)

type adminTaskListResponse struct {
	Summary adminTasksSummary `json:"summary"`
	Tasks   []adminTaskItem   `json:"tasks"`
	Total   int64             `json:"total"`
	Page    int               `json:"page"`
}

func TestAdminTaskMonitoringAndActions(t *testing.T) {
	f := newAdminAPIFixture(t, false)
	now := time.Now().UTC()
	userA, _ := f.seedUserViaAdmin("task-user-a", 100)
	userB, _ := f.seedUserViaAdmin("task-user-b", 50)
	if err := oneclick.MigrateAll(f.store.DB()); err != nil {
		t.Fatal(err)
	}
	queue, err := oneclick.New(f.store.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err = f.srv.MountOneClickQueue(queue); err != nil {
		t.Fatal(err)
	}
	if err := f.store.DB().Create(&commerce.CommerceProject{
		ID: "commerce-1", OwnerID: userA, Name: "Commerce One", Status: "active", Version: 1,
		CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	startedOld := now.Add(-10 * 24 * time.Hour)
	startedSuccess := now.Add(-90 * time.Second)
	completedSuccess := startedSuccess.Add(10 * time.Second)
	safeFailStart := adminTestTodayTime(now, -2*time.Minute)
	completedFail := safeFailStart.Add(4 * time.Second)
	startedRunning := now.Add(-10 * time.Minute)
	canvasRows := []canvasTaskRow{
		{ID: "cv-success", UserID: userA, ProjectID: "proj-normal", Type: "canvas_image", Operation: "generate_image",
			Status: "succeeded", Progress: 100, Stage: "done", Model: "model-a", StartedAt: &startedSuccess,
			CompletedAt: &completedSuccess, CreatedAt: startedSuccess, UpdatedAt: completedSuccess},
		{ID: "cv-commerce", UserID: userA, ProjectID: "commerce-1", Type: "canvas_image", Operation: "parse_selection",
			Status: "succeeded", Progress: 100, Stage: "done", Model: "model-a", StartedAt: &startedSuccess,
			CompletedAt: &completedSuccess, CreatedAt: startedSuccess, UpdatedAt: completedSuccess},
		{ID: "cv-failed-video", UserID: userA, ProjectID: "proj-normal", Type: "canvas_video", Operation: "video_generate",
			Status: "failed", Progress: 40, Stage: "polling", Model: "model-b", ExternalTaskID: "ext-fail-1",
			Error: "upstream failed api_key=sk-task-secret https://internal.example/v1 timeout", Attempts: 1,
			StartedAt: &safeFailStart, CompletedAt: &completedFail, CreatedAt: safeFailStart, UpdatedAt: completedFail},
		{ID: "cv-running", UserID: userA, ProjectID: "proj-normal", Type: "canvas_audio", Operation: "transcribe_audio",
			Status: "running", Progress: 35, Stage: "transcribing", Model: "whisper-x",
			StartedAt: &startedRunning, CreatedAt: startedRunning, UpdatedAt: startedRunning},
		{ID: "cv-old", UserID: userB, ProjectID: "proj-old", Type: "canvas_image", Operation: "generate_image",
			Status: "failed", Progress: 0, Stage: "generate", Model: "model-c", Error: "old failure", Attempts: 2,
			StartedAt: &startedOld, CompletedAt: &startedOld, CreatedAt: startedOld, UpdatedAt: startedOld},
	}
	for i := range canvasRows {
		if err := f.srv.tasks.db.Create(&canvasRows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	failAt := adminTestTodayTime(now, -30*time.Second)
	queuedAt := adminTestTodayTime(now, -15*time.Second)
	reservedFailAt := adminTestTodayTime(now, -20*time.Second)
	inflightAt := now.Add(-1 * time.Minute)
	recoverAt := adminTestTodayTime(now, -3*time.Minute)
	uncertainAt := adminTestTodayTime(now, -4*time.Minute)
	jobs := []oneclick.Job{
		{ID: "job-drama-failed", Owner: userB, Key: "k-drama-failed", Kind: "drama-studio", Input: "{}", InputHash: "h1",
			Status: "failed", Stage: "script", Error: "drama stage failed", CreatedAt: failAt, UpdatedAt: failAt},
		{ID: "job-marketing-queued", Owner: userB, Key: "k-marketing-queued", Kind: "marketing-video", Input: "{}", InputHash: "h2",
			Status: "queued", Stage: "queued", CreatedAt: queuedAt, UpdatedAt: queuedAt},
		{ID: "job-inflight", Owner: userA, Key: "k-inflight", Kind: "drama-studio", Input: "{}", InputHash: "h3",
			Status: "running", Stage: "render", CreatedAt: inflightAt, UpdatedAt: inflightAt},
		{ID: "job-attention-recover", Owner: userA, Key: "k-attention-recover", Kind: "drama-studio", Input: "{}", InputHash: "h4",
			Status: "needs_attention", Stage: "render", Error: "任务中断，请先核对上游任务后再重试", CreatedAt: recoverAt, UpdatedAt: recoverAt},
		{ID: "job-attention-uncertain", Owner: userA, Key: "k-attention-uncertain", Kind: "ad-reference", Input: "{}", InputHash: "h5",
			Status: "needs_attention", Stage: "video", Error: "结果待核对（上游请求超时），请勿重复提交", CreatedAt: uncertainAt, UpdatedAt: uncertainAt},
		{ID: "job-failed-reserved", Owner: userB, Key: "k-failed-reserved", Kind: "drama-studio", Input: "{}", InputHash: "h6",
			Status: "failed", Stage: "script", Error: "等待人工补跑", CreatedAt: reservedFailAt, UpdatedAt: reservedFailAt},
	}
	for i := range jobs {
		if err := f.store.DB().Create(&jobs[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	quotes := []oneclick.BudgetQuote{
		{ID: "quote-refund-1", Owner: userB, Kind: "drama", Input: "{}", Total: 15, Status: "reserved",
			JobID: "job-marketing-queued", ExpiresAt: now.Add(time.Hour), CreatedAt: queuedAt, UpdatedAt: queuedAt},
		{ID: "quote-inflight-1", Owner: userA, Kind: "drama", Input: "{}", Total: 8, Status: "reserved",
			JobID: "job-inflight", ExpiresAt: now.Add(time.Hour), CreatedAt: inflightAt, UpdatedAt: inflightAt},
		{ID: "quote-recover-1", Owner: userA, Kind: "drama", Input: "{}", Total: 15, Status: "reserved",
			JobID: "job-attention-recover", ExpiresAt: now.Add(time.Hour), CreatedAt: recoverAt, UpdatedAt: recoverAt},
		{ID: "quote-uncertain-1", Owner: userA, Kind: "ad-reference", Input: "{}", Total: 20, Status: "reserved",
			JobID: "job-attention-uncertain", ExpiresAt: now.Add(time.Hour), CreatedAt: uncertainAt, UpdatedAt: uncertainAt},
		{ID: "quote-retry-1", Owner: userB, Kind: "drama", Input: "{}", Total: 12, Status: "reserved",
			JobID: "job-failed-reserved", ExpiresAt: now.Add(time.Hour), CreatedAt: reservedFailAt, UpdatedAt: reservedFailAt},
	}
	for i := range quotes {
		if err := f.store.DB().Create(&quotes[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	lines := []oneclick.BudgetLine{
		{QuoteID: "quote-refund-1", Name: "script", Stage: "script", Price: 10, PriceVersion: 1, Status: "pending"},
		{QuoteID: "quote-refund-1", Name: "render", Stage: "render", Price: 5, PriceVersion: 1, Status: "committed"},
		{QuoteID: "quote-inflight-1", Name: "render", Stage: "render", Price: 8, PriceVersion: 1, Status: "inflight"},
		{QuoteID: "quote-recover-1", Name: "render", Stage: "render", Price: 15, PriceVersion: 1, Status: "committed"},
		{QuoteID: "quote-uncertain-1", Name: "video", Stage: "video_generate", Price: 12, PriceVersion: 1, Status: "inflight"},
		{QuoteID: "quote-uncertain-1", Name: "script", Stage: "drama_draft", Price: 8, PriceVersion: 1, Status: "refunded"},
		{QuoteID: "quote-retry-1", Name: "script", Stage: "drama_draft", Price: 12, PriceVersion: 1, Status: "pending"},
	}
	for i := range lines {
		if err := f.store.DB().Create(&lines[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	steps := []oneclick.Step{
		{JobID: "job-attention-recover", Name: "render", Owner: userA, Status: "ready", CreatedAt: recoverAt, UpdatedAt: recoverAt},
		{JobID: "job-attention-uncertain", Name: "video", Owner: userA, Status: "submitted", ExternalID: "", CreatedAt: uncertainAt, UpdatedAt: uncertainAt},
	}
	for i := range steps {
		if err := f.store.DB().Create(&steps[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	var listed adminTaskListResponse
	rec := f.adminDo(http.MethodGet, "/api/admin/tasks", nil)
	requireAdminOK(t, rec, &listed)
	if listed.Total != 11 || len(listed.Tasks) != 11 || listed.Page != 1 {
		t.Fatalf("unexpected task list total=%d len=%d page=%d", listed.Total, len(listed.Tasks), listed.Page)
	}
	if listed.Summary.Queued != 1 || listed.Summary.Running != 2 || listed.Summary.TimedOut != 1 ||
		listed.Summary.FailedToday != 3 || listed.Summary.TotalActive != 3 ||
		listed.Summary.NeedsAttention != 2 || listed.Summary.AttentionReservedCredits != 35 ||
		listed.Summary.AttentionInflightCredits != 12 {
		t.Fatalf("unexpected summary: %+v", listed.Summary)
	}
	body := rec.Body.String()
	if strings.Contains(body, "sk-task-secret") || strings.Contains(body, "internal.example") {
		t.Fatalf("task list leaked sanitized error content: %s", body)
	}
	sources := map[string]int{}
	for _, item := range listed.Tasks {
		sources[item.Source]++
		if item.CreatedAt.IsZero() || item.UpdatedAt.IsZero() {
			t.Fatalf("task missing timestamps: %+v", item)
		}
	}
	if sources["canvas"] != 4 || sources["commerce"] != 1 || sources["oneclick"] != 6 {
		t.Fatalf("unexpected source counts: %+v", sources)
	}
	for _, item := range listed.Tasks {
		switch item.ID {
		case "cv-failed-video":
			if item.Username != "task-user-a" || !item.CanRecover || !item.CanRetry || item.CanCancel || item.Source != "canvas" {
				t.Fatalf("failed video flags: %+v", item)
			}
			if strings.Contains(item.Error, "sk-task-secret") || !strings.Contains(item.Error, "[已隐去]") {
				t.Fatalf("task error not sanitized: %q", item.Error)
			}
		case "cv-commerce":
			if item.Source != "commerce" || item.Username != "task-user-a" {
				t.Fatalf("commerce classification: %+v", item)
			}
		case "cv-running":
			if !item.TimedOut || !item.CanCancel || item.CanRetry || item.Progress != 35 {
				t.Fatalf("running flags: %+v", item)
			}
		case "job-drama-failed":
			if item.Status != "failed" || item.Username != "task-user-b" || item.Model != "" || item.CanRetry || item.CanCancel {
				t.Fatalf("oneclick failed item: %+v", item)
			}
		case "job-failed-reserved":
			if !item.CanRetry || !item.CanCancel || item.CanRecover || item.ReservedCredits != 12 || item.RefundableCredits != 12 {
				t.Fatalf("failed reserved item: %+v", item)
			}
		case "job-marketing-queued":
			if item.ReservedCredits != 15 || item.CommittedCredits != 5 || item.RefundableCredits != 10 || item.InflightCredits != 0 {
				t.Fatalf("queued budget summary: %+v", item)
			}
		case "job-inflight":
			if item.ReservedCredits != 8 || item.InflightCredits != 8 || item.RefundableCredits != 0 {
				t.Fatalf("inflight budget summary: %+v", item)
			}
		case "job-attention-recover":
			if item.Status != "needs_attention" || !item.CanRecover || !item.CanCancel || item.CanRetry {
				t.Fatalf("recoverable attention flags: %+v", item)
			}
			if item.ReservedCredits != 15 || item.CommittedCredits != 15 || item.RefundableCredits != 0 || item.InflightCredits != 0 {
				t.Fatalf("recoverable attention budget: %+v", item)
			}
		case "job-attention-uncertain":
			if item.Status != "needs_attention" || !item.CanRecover || !item.CanCancel || item.CanRetry {
				t.Fatalf("uncertain attention flags: %+v", item)
			}
			if item.ReservedCredits != 20 || item.CommittedCredits != 0 || item.RefundableCredits != 8 || item.InflightCredits != 12 {
				t.Fatalf("uncertain attention budget: %+v", item)
			}
		}
	}
	var filtered adminTaskListResponse
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/tasks?source=oneclick", nil), &filtered)
	if filtered.Total != 6 {
		t.Fatalf("oneclick filter total = %d", filtered.Total)
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/tasks?source=commerce", nil), &filtered)
	if filtered.Total != 1 || filtered.Tasks[0].ID != "cv-commerce" {
		t.Fatalf("commerce filter: %+v", filtered)
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/tasks?status=active", nil), &filtered)
	if filtered.Total != 3 {
		t.Fatalf("active filter total = %d", filtered.Total)
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/tasks?status=failed&source=oneclick", nil), &filtered)
	if filtered.Total != 2 {
		t.Fatalf("failed oneclick filter: %+v", filtered)
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/tasks?status=needs_attention", nil), &filtered)
	if filtered.Total != 2 {
		t.Fatalf("needs_attention filter: %+v", filtered)
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/tasks?status=todo", nil), &filtered)
	if filtered.Total != 5 {
		t.Fatalf("todo filter total = %d", filtered.Total)
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/tasks?query=whisper-x", nil), &filtered)
	if filtered.Total != 1 || filtered.Tasks[0].ID != "cv-running" {
		t.Fatalf("query filter: %+v", filtered)
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/tasks?query=task-user-b&page=1&pageSize=2", nil), &filtered)
	if filtered.Total != 4 || len(filtered.Tasks) != 2 {
		t.Fatalf("query+paging filter: %+v", filtered)
	}
	requireAdminError(t, f.adminDo(http.MethodGet, "/api/admin/tasks?status=unknown", nil), http.StatusBadRequest, "invalid_input")
	requireAdminError(t, f.adminDo(http.MethodGet, "/api/admin/tasks?source=unknown", nil), http.StatusBadRequest, "invalid_input")
	requireAdminError(t, f.adminDo(http.MethodGet, "/api/admin/tasks?query="+strings.Repeat("a", 121), nil), http.StatusBadRequest, "invalid_input")

	// Canvas actions: reject invalid state, cancel active, retry cancelled, recover failed video.
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/tasks/canvas/cv-success/cancel", map[string]any{}), http.StatusConflict, "invalid_task_state")
	var cancelled adminTaskItem
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/tasks/canvas/cv-running/cancel", map[string]any{"reason": "测试取消"}), &cancelled)
	if cancelled.Status != "cancelled" || cancelled.CanRetry != true || cancelled.CanCancel || cancelled.Error == "" {
		t.Fatalf("canvas cancel response: %+v", cancelled)
	}
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/tasks/canvas/cv-running/cancel", map[string]any{}), http.StatusConflict, "invalid_task_state")
	var retried adminTaskItem
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/tasks/canvas/cv-running/retry", map[string]any{"reason": "重新生成"}), &retried)
	if retried.Status != "queued" || retried.Progress != 0 {
		t.Fatalf("canvas retry response: %+v", retried)
	}
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/tasks/commerce/cv-success/recover", map[string]any{}), http.StatusNotFound, "not_found")
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/tasks/canvas/cv-old/recover", map[string]any{}), http.StatusConflict, "invalid_task_state")

	// Oneclick actions: uncertain stages block retry/recover but allow operator-confirmed refund.
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/tasks/oneclick/job-inflight/recover", map[string]any{}), http.StatusConflict, "invalid_task_state")
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/tasks/oneclick/job-inflight/cancel", map[string]any{}), http.StatusConflict, "budget_inflight")
	var inflightJob oneclick.Job
	if err := f.store.DB().Where("id = ?", "job-inflight").Take(&inflightJob).Error; err != nil {
		t.Fatal(err)
	}
	var inflightQuote oneclick.BudgetQuote
	if err := f.store.DB().Where("id = ?", "quote-inflight-1").Take(&inflightQuote).Error; err != nil {
		t.Fatal(err)
	}
	if inflightJob.Status != "running" || inflightQuote.Status != "reserved" {
		t.Fatalf("inflight cancel mutated state: %+v %+v", inflightJob, inflightQuote)
	}
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/tasks/oneclick/job-attention-uncertain/recover", map[string]any{"reason": "尝试取回"}), http.StatusConflict, "task_uncertain")
	var stillUncertain oneclick.Job
	if err := f.store.DB().Where("id = ?", "job-attention-uncertain").Take(&stillUncertain).Error; err != nil {
		t.Fatal(err)
	}
	if stillUncertain.Status != "needs_attention" {
		t.Fatalf("uncertain recover mutated job: %+v", stillUncertain)
	}
	var recovered adminTaskItem
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/tasks/oneclick/job-attention-recover/recover", map[string]any{"reason": "上游已记账"}), &recovered)
	if recovered.Status != "queued" || recovered.Error != "" || recovered.CanRecover {
		t.Fatalf("oneclick recover response: %+v", recovered)
	}
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/tasks/oneclick/job-drama-failed/retry", map[string]any{"reason": "重试舞台"}), http.StatusConflict, "retry_settled")
	var retriedJob adminTaskItem
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/tasks/oneclick/job-failed-reserved/retry", map[string]any{"reason": "保留报价重试"}), &retriedJob)
	if retriedJob.Status != "queued" || retriedJob.Error != "" {
		t.Fatalf("oneclick retry response: %+v", retriedJob)
	}
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/tasks/oneclick/job-failed-reserved/retry", map[string]any{}), http.StatusConflict, "invalid_task_state")
	var cancelJob adminTaskItem
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/tasks/oneclick/job-marketing-queued/cancel", map[string]any{"reason": "预算取消"}), &cancelJob)
	if cancelJob.Status != "cancelled" || cancelJob.Error != "预算取消" || cancelJob.CanRetry {
		t.Fatalf("oneclick cancel response: %+v", cancelJob)
	}
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/tasks/oneclick/job-marketing-queued/cancel", map[string]any{}), http.StatusConflict, "invalid_task_state")
	var userBAccount creativestudio.Account
	if err := f.store.DB().Where("id = ?", userB).Take(&userBAccount).Error; err != nil {
		t.Fatal(err)
	}
	if userBAccount.Credits != 60 {
		t.Fatalf("refund credits = %d, want 60", userBAccount.Credits)
	}
	var refundQuote oneclick.BudgetQuote
	if err := f.store.DB().Where("id = ?", "quote-refund-1").Take(&refundQuote).Error; err != nil {
		t.Fatal(err)
	}
	if refundQuote.Status != "settled" {
		t.Fatalf("quote status = %s, want settled", refundQuote.Status)
	}
	var refundLedger creativestudio.Ledger
	if err := f.store.DB().Where("id = ?", "budget-refund:quote-refund-1").Take(&refundLedger).Error; err != nil {
		t.Fatal(err)
	}
	if refundLedger.Delta != 10 || refundLedger.Reason != "generation_budget_refund" || refundLedger.AccountID != userB {
		t.Fatalf("refund ledger: %+v", refundLedger)
	}
	var forcedCancel adminTaskItem
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/tasks/oneclick/job-attention-uncertain/cancel", map[string]any{"reason": "核对后确认未产出"}), &forcedCancel)
	if forcedCancel.Status != "cancelled" || forcedCancel.CanCancel || forcedCancel.CanRetry || forcedCancel.Error != "核对后确认未产出" {
		t.Fatalf("needs_attention cancel response: %+v", forcedCancel)
	}
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/tasks/oneclick/job-attention-uncertain/cancel", map[string]any{}), http.StatusConflict, "invalid_task_state")
	var userAAccount creativestudio.Account
	if err := f.store.DB().Where("id = ?", userA).Take(&userAAccount).Error; err != nil {
		t.Fatal(err)
	}
	if userAAccount.Credits != 120 {
		t.Fatalf("forced refund credits = %d, want 120", userAAccount.Credits)
	}
	var uncertainQuote oneclick.BudgetQuote
	if err := f.store.DB().Where("id = ?", "quote-uncertain-1").Take(&uncertainQuote).Error; err != nil {
		t.Fatal(err)
	}
	if uncertainQuote.Status != "settled" {
		t.Fatalf("uncertain quote status = %s, want settled", uncertainQuote.Status)
	}
	var forcedLedger creativestudio.Ledger
	if err := f.store.DB().Where("id = ?", "budget-refund:quote-uncertain-1").Take(&forcedLedger).Error; err != nil {
		t.Fatal(err)
	}
	if forcedLedger.Delta != 20 || forcedLedger.AccountID != userA {
		t.Fatalf("forced refund ledger: %+v", forcedLedger)
	}
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/tasks/canvas/missing-id/cancel", map[string]any{}), http.StatusNotFound, "not_found")
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/tasks/oneclick/job-marketing-queued/bogus", map[string]any{}), http.StatusBadRequest, "invalid_input")
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/tasks/canvas/cv-old/cancel", map[string]any{"reason": strings.Repeat("x", 201)}), http.StatusBadRequest, "invalid_input")

	// Task action audits are written and searchable.
	var audits struct {
		Audits []adminAuditItemDTO `json:"audits"`
		Total  int64               `json:"total"`
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/audits?action=admin_task_cancel&query=job-marketing-queued", nil), &audits)
	if audits.Total != 1 || audits.Audits[0].TargetType != "task" || !strings.Contains(audits.Audits[0].Detail, "refund=10") {
		t.Fatalf("task cancel audit: %+v", audits)
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/audits?action=admin_task_cancel&query=job-attention-uncertain", nil), &audits)
	if audits.Total != 1 || !strings.Contains(audits.Audits[0].Detail, "refund=20") {
		t.Fatalf("attention cancel audit: %+v", audits)
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/audits?action=admin_task_recover&query=job-attention-recover", nil), &audits)
	if audits.Total != 1 || audits.Audits[0].ActorUsername != "admin@example.test" {
		t.Fatalf("task recover audit: %+v", audits)
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/audits?action=admin_task_retry&query=cv-running", nil), &audits)
	if audits.Total != 1 || audits.Audits[0].ActorUsername != "admin@example.test" {
		t.Fatalf("task retry audit: %+v", audits)
	}
}
