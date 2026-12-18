package creativepreview

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/oneclick"
)

func TestAdminAnalyticsExportAndAudits(t *testing.T) {
	f := newAdminAPIFixture(t, false)
	now := time.Now().UTC()
	requireAdminOK(t, f.adminDo(http.MethodPut, "/api/admin/settings/registration", map[string]any{
		"mode": "open", "defaultBonusCredits": 20, "defaultOrgSeatLimit": 5, "creditYuanRate": 10,
	}), nil)
	prices := []map[string]any{
		{"scenarioKey": "canvas.image_generate", "credits": 10, "costFen": 20, "billingUnit": "per_call", "enabled": true},
		{"scenarioKey": "canvas.video_generate", "credits": 50, "costFen": 100, "billingUnit": "per_sec", "enabled": true},
		{"scenarioKey": "canvas.text_generate", "credits": 2, "costFen": 1, "billingUnit": "per_call", "enabled": true},
		{"scenarioKey": "oneclick.drama", "credits": 30, "costFen": 60, "billingUnit": "per_call", "enabled": true},
		{"scenarioKey": "commerce.selection_parse", "credits": 5, "costFen": 10, "billingUnit": "per_call", "enabled": true},
	}
	for _, price := range prices {
		requireAdminOK(t, f.adminDo(http.MethodPut, "/api/admin/pricing/scenario", price), nil)
	}
	user1, user1Token := f.seedUserViaAdmin("metrics-user-one", 100)
	user2, _ := f.seedUserViaAdmin("metrics-user-two", 50)
	regRec := f.do(http.MethodPost, "/api/auth/register", map[string]any{
		"accountType": "enterprise", "companyName": "Metrics Org", "username": "metrics-boss",
		"password": "long-register-pass-123", "displayName": "指标企业主",
	}, nil, "")
	var boss struct {
		UserID string `json:"userId"`
		OrgID  string `json:"orgId"`
	}
	requireAdminOK(t, regRec, &boss)
	if boss.UserID == "" || boss.OrgID == "" {
		t.Fatalf("enterprise register result: %+v", boss)
	}
	if err := oneclick.MigrateAll(f.store.DB()); err != nil {
		t.Fatal(err)
	}
	startImg := adminTestTodayTime(now, -40*time.Second)
	endImg := startImg.Add(10 * time.Second)
	startVid := adminTestTodayTime(now, -30*time.Second)
	endVid := startVid.Add(4 * time.Second)
	startTxt := adminTestTodayTime(now, -20*time.Second)
	endTxt := startTxt.Add(6 * time.Second)
	commerceAt := adminTestTodayTime(now, -10*time.Second)
	oldStart := now.Add(-10 * 24 * time.Hour)
	oldEnd := oldStart.Add(2 * time.Second)
	rows := []canvasTaskRow{
		{ID: "an-image", UserID: user1, ProjectID: "proj-1", Type: "canvas_image", Operation: "generate_image",
			Status: "succeeded", Progress: 100, Stage: "done", Model: "model-a", StartedAt: &startImg,
			CompletedAt: &endImg, CreatedAt: startImg, UpdatedAt: endImg},
		{ID: "an-video", UserID: user1, ProjectID: "proj-1", Type: "canvas_video", Operation: "video_generate",
			Status: "failed", Progress: 40, Stage: "polling", Model: "model-b", ExternalTaskID: "ext-video-1",
			Error: "upstream error api_key=sk-analytics-secret https://internal.example/v1 上游超时", Attempts: 1,
			StartedAt: &startVid, CompletedAt: &endVid, CreatedAt: startVid, UpdatedAt: endVid},
		{ID: "an-text", UserID: user1, ProjectID: "proj-1", Type: "canvas_text", Operation: "text_generate",
			Status: "succeeded", Progress: 100, Stage: "done", Model: "model-a", StartedAt: &startTxt,
			CompletedAt: &endTxt, CreatedAt: startTxt, UpdatedAt: endTxt},
		{ID: "an-commerce", UserID: user1, Type: "canvas_image", Operation: "parse_selection",
			Status: "succeeded", Progress: 100, Stage: "done", Model: "model-a",
			ClientContextJSON: `{"commerceProjectId":"commerce-1"}`, StartedAt: &commerceAt,
			CompletedAt: &commerceAt, CreatedAt: commerceAt, UpdatedAt: commerceAt},
		{ID: "an-old", UserID: user2, ProjectID: "proj-old", Type: "canvas_image", Operation: "generate_image",
			Status: "failed", Progress: 0, Stage: "generate", Model: "model-c", Error: "old error", Attempts: 1,
			StartedAt: &oldStart, CompletedAt: &oldEnd, CreatedAt: oldStart, UpdatedAt: oldEnd},
	}
	for i := range rows {
		if err := f.srv.tasks.db.Create(&rows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	jobAt := adminTestTodayTime(now, -5*time.Second)
	job := oneclick.Job{ID: "job-analysis-drama", Owner: user2, Key: "analysis-key", Kind: "drama-studio",
		Input: "{}", InputHash: "hash", Status: "failed", Stage: "script", Error: "stage failed: 上游超时",
		CreatedAt: jobAt, UpdatedAt: jobAt}
	if err := f.store.DB().Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	ledgers := []creativestudio.Ledger{
		{ID: "an-ledger-u1", AccountID: user1, ActorID: "system", Delta: -40, Reason: "generation", CreatedAt: adminTestTodayTime(now, -time.Hour)},
		{ID: "an-ledger-org", AccountID: "org:" + boss.OrgID, ActorID: "system", Delta: -10, Reason: "generation_budget", CreatedAt: adminTestTodayTime(now, -30*time.Minute)},
		{ID: "an-ledger-u2", AccountID: user2, ActorID: "system", Delta: -25, Reason: "generation", CreatedAt: now.Add(-3 * 24 * time.Hour)},
		{ID: "an-ledger-refund", AccountID: user1, ActorID: "system", Delta: 5, Reason: "generation_refund", CreatedAt: now},
	}
	for i := range ledgers {
		if err := f.store.DB().Create(&ledgers[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	var data adminAnalyticsData
	analyticsRec := f.adminDo(http.MethodGet, "/api/admin/analytics?range=7d", nil)
	requireAdminOK(t, analyticsRec, &data)
	if strings.Contains(analyticsRec.Body.String(), "sk-analytics-secret") ||
		strings.Contains(analyticsRec.Body.String(), "internal.example") {
		t.Fatalf("analytics leaked raw error content: %s", analyticsRec.Body.String())
	}
	kpi := data.KPI
	if kpi.TotalUsers != 4 || kpi.NewUsers != 4 || kpi.ActiveUsers != 3 || kpi.TotalOrgs != 1 || kpi.ActiveOrgs != 1 {
		t.Fatalf("user/org kpis: %+v", kpi)
	}
	if kpi.TotalTasks != 5 || kpi.SucceededTasks != 3 || kpi.FailedTasks != 2 ||
		kpi.SuccessRatePct != 60 || kpi.AvgDurationSec != 4 {
		t.Fatalf("task kpis: %+v", kpi)
	}
	if kpi.CreditsRecharged != 170 || kpi.CreditsConsumed != 75 || kpi.EstimatedRevenueFen != 750 ||
		kpi.EstimatedCostFen != 191 || kpi.GrossMarginPct != creativestudio.ScenarioGrossMarginPct(75, 191, 10) {
		t.Fatalf("finance kpis: %+v", kpi)
	}
	if data.Range != "7d" || len(data.DailyTrend) != 7 {
		t.Fatalf("trend shape: range=%s len=%d", data.Range, len(data.DailyTrend))
	}
	todayStr := now.Format("2006-01-02")
	threeDaysAgo := now.Add(-3 * 24 * time.Hour).Format("2006-01-02")
	var todayRow, threeDayRow adminAnalyticsDailyTrend
	for _, day := range data.DailyTrend {
		switch day.Date {
		case todayStr:
			todayRow = day
		case threeDaysAgo:
			threeDayRow = day
		}
	}
	if todayRow.NewUsers != 4 || todayRow.TasksTotal != 5 || todayRow.TasksSucceeded != 3 ||
		todayRow.TasksFailed != 2 || todayRow.CreditsConsumed != 50 {
		t.Fatalf("today trend: %+v", todayRow)
	}
	if threeDayRow.CreditsConsumed != 25 || threeDayRow.TasksTotal != 0 {
		t.Fatalf("three-day trend: %+v", threeDayRow)
	}
	if len(data.FailureReasons) != 2 {
		t.Fatalf("failure reasons: %+v", data.FailureReasons)
	}
	for _, reason := range data.FailureReasons {
		if reason.Count != 1 || strings.Contains(reason.Reason, "sk-") || strings.Contains(reason.Reason, "internal.example") {
			t.Fatalf("failure reason not sanitized: %+v", reason)
		}
	}
	if data.FailureReasons[0].Reason != "stage failed: 上游超时" || !strings.Contains(data.FailureReasons[1].Reason, "[已隐去]") {
		t.Fatalf("failure reason ordering/sanitizing: %+v", data.FailureReasons)
	}
	if len(data.ScenarioBreakdown) != 4 {
		t.Fatalf("scenario breakdown: %+v", data.ScenarioBreakdown)
	}
	scenarioByKey := map[string]adminAnalyticsScenarioBreakdown{}
	for _, item := range data.ScenarioBreakdown {
		scenarioByKey[item.Category] = item
	}
	if scenarioByKey["canvas"].Tasks != 3 || scenarioByKey["canvas"].Credits != 62 || scenarioByKey["canvas"].Label != "画布单步生成" ||
		scenarioByKey["oneclick"].Tasks != 1 || scenarioByKey["oneclick"].Credits != 30 ||
		scenarioByKey["commerce"].Tasks != 1 || scenarioByKey["commerce"].Credits != 5 ||
		scenarioByKey["toolbox"].Tasks != 0 {
		t.Fatalf("scenario buckets: %+v", scenarioByKey)
	}
	modelByKey := map[string]adminAnalyticsModelBreakdown{}
	for _, item := range data.ModelBreakdown {
		modelByKey[item.Model] = item
	}
	if modelByKey["model-a"].Tasks != 3 || modelByKey["model-a"].Succeeded != 3 ||
		modelByKey["model-b"].Tasks != 1 || modelByKey["model-b"].Failed != 1 ||
		modelByKey["平台默认"].Tasks != 1 || modelByKey["平台默认"].Failed != 1 {
		t.Fatalf("model breakdown: %+v", data.ModelBreakdown)
	}
	if len(data.TopConsumers) != 3 ||
		data.TopConsumers[0].AccountID != user1 || data.TopConsumers[0].CreditsConsumed != 40 ||
		data.TopConsumers[0].Username != "metrics-user-one" || data.TopConsumers[0].TaskCount != 4 ||
		data.TopConsumers[1].AccountID != user2 || data.TopConsumers[1].CreditsConsumed != 25 ||
		data.TopConsumers[2].AccountID != boss.UserID || data.TopConsumers[2].CreditsConsumed != 10 ||
		data.TopConsumers[2].Username != "metrics-boss" || data.TopConsumers[2].OrgName != "Metrics Org" ||
		data.TopConsumers[2].AccountType != "enterprise" {
		t.Fatalf("top consumers: %+v", data.TopConsumers)
	}

	var todayData adminAnalyticsData
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/analytics?range=today", nil), &todayData)
	if todayData.Range != "today" || len(todayData.DailyTrend) != 1 ||
		todayData.KPI.CreditsConsumed != 50 || todayData.KPI.EstimatedRevenueFen != 500 ||
		todayData.KPI.GrossMarginPct != creativestudio.ScenarioGrossMarginPct(50, 191, 10) ||
		len(todayData.TopConsumers) != 2 {
		t.Fatalf("today analytics: %+v", todayData.KPI)
	}
	var monthData adminAnalyticsData
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/analytics?range=30d", nil), &monthData)
	if monthData.Range != "30d" || len(monthData.DailyTrend) != 30 ||
		monthData.KPI.TotalTasks != 6 || monthData.KPI.SucceededTasks != 3 || monthData.KPI.FailedTasks != 3 ||
		monthData.KPI.SuccessRatePct != 50 || monthData.KPI.AvgDurationSec != 3.67 ||
		monthData.KPI.EstimatedCostFen != 211 || monthData.KPI.CreditsConsumed != 75 ||
		monthData.KPI.GrossMarginPct != creativestudio.ScenarioGrossMarginPct(75, 211, 10) ||
		len(monthData.FailureReasons) != 3 {
		t.Fatalf("30d analytics: %+v", monthData.KPI)
	}
	monthModels := map[string]adminAnalyticsModelBreakdown{}
	for _, item := range monthData.ModelBreakdown {
		monthModels[item.Model] = item
	}
	if monthModels["model-c"].Failed != 1 || monthModels["model-c"].Tasks != 1 {
		t.Fatalf("30d model breakdown: %+v", monthData.ModelBreakdown)
	}
	requireAdminError(t, f.adminDo(http.MethodGet, "/api/admin/analytics?range=year", nil), http.StatusBadRequest, "invalid_input")
	requireAdminError(t, f.adminDo(http.MethodGet, "/api/admin/analytics?range=year&page=1", nil), http.StatusBadRequest, "invalid_input")

	// CSV export is a direct browser download: no workspace header required.
	exportRec := f.do(http.MethodGet, "/api/admin/analytics/export?range=7d", nil, f.adminCookie, "")
	if exportRec.Code != http.StatusOK {
		t.Fatalf("export status: %d %s", exportRec.Code, exportRec.Body)
	}
	if got := exportRec.Header().Get("Content-Type"); got != "text/csv; charset=utf-8" {
		t.Fatalf("export content type: %q", got)
	}
	wantDisposition := `attachment; filename="beeftv-analytics-7d-` + now.Format("20060102") + `.csv"`
	if got := exportRec.Header().Get("Content-Disposition"); got != wantDisposition {
		t.Fatalf("export disposition: %q want %q", got, wantDisposition)
	}
	rawCSV := exportRec.Body.Bytes()
	if len(rawCSV) < 3 || !bytes.Equal(rawCSV[:3], []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("export missing UTF-8 BOM")
	}
	if strings.Contains(string(rawCSV), "sk-analytics-secret") {
		t.Fatal("export leaked secret")
	}
	reader := csv.NewReader(bytes.NewReader(rawCSV[3:]))
	reader.FieldsPerRecord = -1
	csvRows, err := reader.ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(csvRows) != 25 {
		t.Fatalf("csv row count = %d", len(csvRows))
	}
	metrics := map[string]string{}
	for _, row := range csvRows {
		if len(row) == 2 {
			metrics[row[0]] = row[1]
		}
	}
	if metrics["metric"] != "value" || metrics["range"] != "7d" || metrics["creditsConsumed"] != "75" ||
		metrics["estimatedCostFen"] != "191" || metrics["totalTasks"] != "5" {
		t.Fatalf("csv metrics: %+v", metrics)
	}
	if csvRows[len(csvRows)-1][0] != todayStr {
		t.Fatalf("last csv trend row: %+v", csvRows[len(csvRows)-1])
	}
	nonAdminCookie := &http.Cookie{Name: "creative_session", Value: user1Token}
	requireAdminError(t, f.do(http.MethodGet, "/api/admin/analytics/export?range=7d", nil, nonAdminCookie, ""), http.StatusForbidden, "forbidden")
	requireAdminError(t, f.do(http.MethodGet, "/api/admin/analytics/export?range=7d", nil, nil, ""), http.StatusUnauthorized, "unauthenticated")
	requireAdminError(t, f.do(http.MethodGet, "/api/admin/analytics/export?range=year", nil, f.adminCookie, ""), http.StatusBadRequest, "invalid_input")
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/analytics/export", map[string]any{}), http.StatusMethodNotAllowed, "method_not_allowed")

	// Audits: SQL-level filter/search, actor name mapping and LIKE escaping.
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/users/"+user1+"/credits", map[string]any{
		"delta": 1, "reason": "audit-search-comp", "operationId": "op-audit-search-0001",
	}), nil)
	systemAudit := creativestudio.Audit{ID: "audit-system-an", ActorID: "system", TargetID: "settings:registration",
		Action: "system_settings_update", Detail: "mode=open", CreatedAt: now}
	if err := f.store.DB().Create(&systemAudit).Error; err != nil {
		t.Fatal(err)
	}
	var audits struct {
		Audits []adminAuditItemDTO `json:"audits"`
		Total  int64               `json:"total"`
		Page   int                 `json:"page"`
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/audits?action=adjust_credits&query=op-audit-search", nil), &audits)
	if audits.Total != 1 || len(audits.Audits) != 1 || audits.Audits[0].TargetType != "account" ||
		audits.Audits[0].ActorUsername != "admin@example.test" || audits.Audits[0].TargetID != user1 {
		t.Fatalf("audit action/query filter: %+v", audits)
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/audits?query=settings:registration", nil), &audits)
	if audits.Total != 1 || audits.Audits[0].ActorUsername != "系统" || audits.Audits[0].TargetType != "settings" {
		t.Fatalf("system audit mapping: %+v", audits)
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/audits?query=metrics-user-one", nil), &audits)
	if audits.Total != 0 {
		t.Fatalf("target username should not be searchable as actor/target id: %+v", audits)
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/audits?query=%25", nil), &audits)
	if audits.Total != 0 {
		t.Fatalf("LIKE wildcard not escaped: %+v", audits)
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/audits?page=1&pageSize=2", nil), &audits)
	if audits.Total < 3 || len(audits.Audits) != 2 || audits.Page != 1 {
		t.Fatalf("audit paging: %+v", audits)
	}
	requireAdminError(t, f.adminDo(http.MethodGet, "/api/admin/audits?pageSize=500", nil), http.StatusBadRequest, "invalid_input")
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/audits", map[string]any{}), http.StatusMethodNotAllowed, "method_not_allowed")
}
