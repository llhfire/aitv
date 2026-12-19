package creativepreview

import (
	"context"
	"encoding/csv"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"infinite-canvas/backend/internal/creativestudio"
)

type adminAnalyticsKPI struct {
	TotalUsers          int     `json:"totalUsers"`
	NewUsers            int     `json:"newUsers"`
	ActiveUsers         int     `json:"activeUsers"`
	TotalOrgs           int     `json:"totalOrgs"`
	ActiveOrgs          int     `json:"activeOrgs"`
	TotalTasks          int     `json:"totalTasks"`
	SucceededTasks      int     `json:"succeededTasks"`
	FailedTasks         int     `json:"failedTasks"`
	SuccessRatePct      float64 `json:"successRatePct"`
	AvgDurationSec      float64 `json:"avgDurationSec"`
	CreditsRecharged    int64   `json:"creditsRecharged"`
	CreditsConsumed     int64   `json:"creditsConsumed"`
	EstimatedRevenueFen int64   `json:"estimatedRevenueFen"`
	EstimatedCostFen    int64   `json:"estimatedCostFen"`
	GrossMarginPct      float64 `json:"grossMarginPct"`
}

type adminAnalyticsDailyTrend struct {
	Date            string `json:"date"`
	NewUsers        int    `json:"newUsers"`
	TasksTotal      int    `json:"tasksTotal"`
	TasksSucceeded  int    `json:"tasksSucceeded"`
	TasksFailed     int    `json:"tasksFailed"`
	CreditsConsumed int64  `json:"creditsConsumed"`
}

type adminAnalyticsFailureReason struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

type adminAnalyticsScenarioBreakdown struct {
	Category string `json:"category"`
	Label    string `json:"label"`
	Tasks    int    `json:"tasks"`
	Credits  int64  `json:"credits"`
}

type adminAnalyticsModelBreakdown struct {
	Model     string `json:"model"`
	Tasks     int    `json:"tasks"`
	Succeeded int    `json:"succeeded"`
	Failed    int    `json:"failed"`
}

type adminAnalyticsTopConsumer struct {
	AccountID       string `json:"accountId"`
	Username        string `json:"username"`
	AccountType     string `json:"accountType"`
	OrgName         string `json:"orgName,omitempty"`
	CreditsConsumed int64  `json:"creditsConsumed"`
	TaskCount       int    `json:"taskCount"`
}

type adminAnalyticsData struct {
	Range             string                            `json:"range"`
	KPI               adminAnalyticsKPI                 `json:"kpi"`
	DailyTrend        []adminAnalyticsDailyTrend        `json:"dailyTrend"`
	FailureReasons    []adminAnalyticsFailureReason     `json:"failureReasons"`
	ScenarioBreakdown []adminAnalyticsScenarioBreakdown `json:"scenarioBreakdown"`
	ModelBreakdown    []adminAnalyticsModelBreakdown    `json:"modelBreakdown"`
	TopConsumers      []adminAnalyticsTopConsumer       `json:"topConsumers"`
}

var adminScenarioCategoryOrder = []struct{ Key, Label string }{
	{"canvas", "画布单步生成"},
	{"oneclick", "四大一键创作工坊"},
	{"toolbox", "创作工具箱"},
	{"commerce", "达人带货项目"},
}

func parseAdminAnalyticsRange(raw string) (string, time.Time, int, error) {
	key := strings.TrimSpace(raw)
	if key == "" {
		key = "7d"
	}
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	days := 0
	switch key {
	case "today":
		days = 1
	case "7d":
		days = 7
	case "30d":
		days = 30
	default:
		return "", time.Time{}, 0, creativestudio.ErrInvalid
	}
	return key, today.AddDate(0, 0, -(days - 1)), days, nil
}

func adminScenarioKeyForTask(item adminTaskItem) (string, string) {
	text := strings.ToLower(item.operation + " " + item.Kind + " " + item.Stage)
	switch item.Source {
	case "oneclick":
		switch item.Kind {
		case "drama-studio":
			return "oneclick.drama", "oneclick"
		case "ad-skit":
			return "oneclick.ad_skit", "oneclick"
		case "ad-reference":
			return "oneclick.ad_reference", "oneclick"
		default:
			return "oneclick.marketing", "oneclick"
		}
	case "commerce":
		switch {
		case strings.Contains(text, "parse") || strings.Contains(text, "selection") || strings.Contains(text, "goods"):
			return "commerce.selection_parse", "commerce"
		case strings.Contains(text, "script") || strings.Contains(text, "plan") || strings.Contains(text, "storyboard"):
			return "commerce.script_plan", "commerce"
		case strings.Contains(text, "align") || strings.Contains(text, "voice") || strings.Contains(text, "lip"):
			return "commerce.voice_align", "commerce"
		case strings.Contains(text, "render") || strings.Contains(text, "compose") || strings.Contains(text, "final"):
			return "commerce.final_render", "commerce"
		default:
			return "commerce.ai_hook", "commerce"
		}
	default:
		switch {
		case strings.Contains(text, "transcribe") || strings.Contains(text, "subtitle"):
			return "toolbox.transcribe", "toolbox"
		case strings.Contains(text, "reframe"):
			return "toolbox.reframe", "toolbox"
		case strings.Contains(text, "keyframe") || strings.Contains(text, "frame"):
			return "toolbox.keyframe", "toolbox"
		case strings.Contains(text, "script_breakdown") || strings.Contains(text, "breakdown"):
			return "toolbox.script_breakdown", "toolbox"
		}
		switch {
		case strings.Contains(item.Kind, "video"):
			return "canvas.video_generate", "canvas"
		case strings.Contains(item.Kind, "image"):
			if strings.Contains(text, "edit") {
				return "canvas.image_edit", "canvas"
			}
			return "canvas.image_generate", "canvas"
		case strings.Contains(item.Kind, "audio") || strings.Contains(text, "voice"):
			return "canvas.voice_generate", "canvas"
		case strings.Contains(item.Kind, "vision"):
			return "canvas.vision", "canvas"
		case strings.Contains(text, "compose"):
			return "canvas.local_compose", "canvas"
		case strings.Contains(item.Kind, "text"):
			return "canvas.text_generate", "canvas"
		default:
			return "canvas.text_generate", "canvas"
		}
	}
}

func sanitizeAdminErrorText(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "未知错误"
	}
	fields := strings.Fields(trimmed)
	for i, token := range fields {
		lower := strings.ToLower(token)
		if strings.Contains(lower, "://") || strings.HasPrefix(lower, "http") ||
			strings.Contains(lower, "api_key") || strings.Contains(lower, "apikey") ||
			strings.Contains(lower, "token=") || strings.HasPrefix(lower, "sk-") {
			fields[i] = "[已隐去]"
		}
	}
	cleaned := strings.Join(fields, " ")
	if cleaned == "" {
		return "未知错误"
	}
	return adminTruncate(cleaned, 120)
}

func (s *Server) buildAdminAnalytics(ctx context.Context, actor *creativestudio.Account, rangeKey string) (adminAnalyticsData, error) {
	key, startDay, days, err := parseAdminAnalyticsRange(rangeKey)
	if err != nil {
		return adminAnalyticsData{}, err
	}
	data := adminAnalyticsData{Range: key}
	db := s.store.DB()
	if db == nil {
		return data, creativestudio.ErrInvalid
	}
	settings, err := s.store.GetRegistrationSettings(ctx)
	if err != nil {
		return data, err
	}
	rate := settings.CreditYuanRate
	if rate <= 0 {
		rate = 10
	}
	priceRows, err := s.store.ListScenarioPrices(ctx, actor.ID)
	if err != nil {
		return data, err
	}
	prices := make(map[string]creativestudio.ScenarioPriceView, len(priceRows))
	for _, row := range priceRows {
		prices[row.ScenarioKey] = row
	}
	var accounts []creativestudio.Account
	if err := db.WithContext(ctx).Select("id", "username", "account_type", "created_at", "last_login_at").Find(&accounts).Error; err != nil {
		return data, err
	}
	accountByID := make(map[string]creativestudio.Account, len(accounts))
	projectedNew := map[string]int{}
	newUsers := 0
	activeUserSet := map[string]bool{}
	for _, account := range accounts {
		accountByID[account.ID] = account
		if !account.CreatedAt.Before(startDay) {
			newUsers++
			projectedNew[account.CreatedAt.UTC().Format("2006-01-02")]++
		}
		if account.LastLoginAt != nil && !account.LastLoginAt.Before(startDay) {
			activeUserSet[account.ID] = true
		}
	}
	var organizations []creativestudio.Organization
	if err := db.WithContext(ctx).Select("id", "name", "status", "owner_user_id").Find(&organizations).Error; err != nil {
		return data, err
	}
	orgByID := make(map[string]creativestudio.Organization, len(organizations))
	activeOrgs := 0
	for _, org := range organizations {
		orgByID[org.ID] = org
		if org.Status == "active" {
			activeOrgs++
		}
	}
	var ledger []creativestudio.Ledger
	if err := db.WithContext(ctx).Where("created_at >= ?", startDay).Find(&ledger).Error; err != nil {
		return data, err
	}
	allTasks, err := s.adminTaskItems(ctx)
	if err != nil {
		return data, err
	}
	tasks := make([]adminTaskItem, 0, len(allTasks))
	for _, item := range allTasks {
		if item.CreatedAt.Before(startDay) {
			continue
		}
		tasks = append(tasks, item)
		if item.UserID != "" {
			activeUserSet[item.UserID] = true
		}
	}
	trendIndex := map[string]int{}
	trend := make([]adminAnalyticsDailyTrend, 0, days)
	for i := 0; i < days; i++ {
		date := startDay.AddDate(0, 0, i).Format("2006-01-02")
		trendIndex[date] = len(trend)
		trend = append(trend, adminAnalyticsDailyTrend{Date: date, NewUsers: projectedNew[date]})
	}
	var recharged, consumed int64
	consumerCredits := map[string]int64{}
	for _, entry := range ledger {
		if entry.Delta > 0 {
			if entry.Reason != "generation_refund" && entry.Reason != "generation_budget_refund" {
				recharged += entry.Delta
			}
			continue
		}
		if entry.Delta >= 0 || (entry.Reason != "generation" && entry.Reason != "generation_budget") {
			continue
		}
		amount := -entry.Delta
		consumed += amount
		date := entry.CreatedAt.UTC().Format("2006-01-02")
		if idx, ok := trendIndex[date]; ok {
			trend[idx].CreditsConsumed += amount
		}
		accountID := entry.AccountID
		if strings.HasPrefix(accountID, "org:") {
			orgID := strings.TrimPrefix(accountID, "org:")
			if org, ok := orgByID[orgID]; ok && org.OwnerUserID != "" {
				accountID = org.OwnerUserID
			}
		}
		if accountID != "" {
			consumerCredits[accountID] += amount
		}
	}
	scenarioTotals := map[string]*adminAnalyticsScenarioBreakdown{}
	breakdown := make([]adminAnalyticsScenarioBreakdown, 0, len(adminScenarioCategoryOrder))
	for i := range adminScenarioCategoryOrder {
		entry := adminAnalyticsScenarioBreakdown{
			Category: adminScenarioCategoryOrder[i].Key,
			Label:    adminScenarioCategoryOrder[i].Label,
		}
		breakdown = append(breakdown, entry)
		scenarioTotals[entry.Category] = &breakdown[i]
	}
	modelTotals := map[string]*adminAnalyticsModelBreakdown{}
	failureCounts := map[string]int{}
	taskCountByUser := map[string]int{}
	var succeeded, failed, terminalCount int
	var durationSum int64
	var estimatedCost int64
	for _, item := range tasks {
		date := item.CreatedAt.UTC().Format("2006-01-02")
		if idx, ok := trendIndex[date]; ok {
			trend[idx].TasksTotal++
			if item.Status == "succeeded" {
				trend[idx].TasksSucceeded++
			} else if item.Status == "failed" || item.Status == "needs_attention" {
				trend[idx].TasksFailed++
			}
		}
		if item.UserID != "" {
			taskCountByUser[item.UserID]++
		}
		scenarioKey, category := adminScenarioKeyForTask(item)
		if view, ok := prices[scenarioKey]; ok && view.Category != "" {
			category = view.Category
		}
		if bucket, ok := scenarioTotals[category]; ok {
			bucket.Tasks++
			if view, found := prices[scenarioKey]; found {
				bucket.Credits += view.Credits
				estimatedCost += view.CostFen
			}
		}
		modelName := strings.TrimSpace(item.Model)
		if modelName == "" {
			modelName = "平台默认"
		}
		modelBucket, ok := modelTotals[modelName]
		if !ok {
			modelBucket = &adminAnalyticsModelBreakdown{Model: modelName}
			modelTotals[modelName] = modelBucket
		}
		modelBucket.Tasks++
		switch item.Status {
		case "succeeded":
			succeeded++
			modelBucket.Succeeded++
			terminalCount++
			durationSum += item.DurationSec
		case "failed", "needs_attention":
			failed++
			modelBucket.Failed++
			terminalCount++
			durationSum += item.DurationSec
			failureCounts[sanitizeAdminErrorText(item.Error)]++
		}
	}
	kpi := adminAnalyticsKPI{
		TotalUsers: len(accounts), NewUsers: newUsers, ActiveUsers: len(activeUserSet),
		TotalOrgs: len(organizations), ActiveOrgs: activeOrgs,
		TotalTasks: len(tasks), SucceededTasks: succeeded, FailedTasks: failed,
		CreditsRecharged: recharged, CreditsConsumed: consumed, EstimatedCostFen: estimatedCost,
	}
	if len(tasks) > 0 {
		kpi.SuccessRatePct = math.Round(float64(succeeded)*10000/float64(len(tasks))) / 100
	}
	if terminalCount > 0 {
		kpi.AvgDurationSec = math.Round(float64(durationSum)*100/float64(terminalCount)) / 100
	}
	kpi.EstimatedRevenueFen = int64(math.Round(float64(consumed) * 100 / float64(rate)))
	kpi.GrossMarginPct = creativestudio.ScenarioGrossMarginPct(consumed, estimatedCost, rate)
	failureReasons := make([]adminAnalyticsFailureReason, 0, len(failureCounts))
	for reason, count := range failureCounts {
		failureReasons = append(failureReasons, adminAnalyticsFailureReason{Reason: reason, Count: count})
	}
	sort.Slice(failureReasons, func(i, j int) bool {
		if failureReasons[i].Count != failureReasons[j].Count {
			return failureReasons[i].Count > failureReasons[j].Count
		}
		return failureReasons[i].Reason < failureReasons[j].Reason
	})
	if len(failureReasons) > 10 {
		failureReasons = failureReasons[:10]
	}
	modelBreakdown := make([]adminAnalyticsModelBreakdown, 0, len(modelTotals))
	for _, bucket := range modelTotals {
		modelBreakdown = append(modelBreakdown, *bucket)
	}
	sort.Slice(modelBreakdown, func(i, j int) bool {
		if modelBreakdown[i].Tasks != modelBreakdown[j].Tasks {
			return modelBreakdown[i].Tasks > modelBreakdown[j].Tasks
		}
		return modelBreakdown[i].Model < modelBreakdown[j].Model
	})
	if len(modelBreakdown) > 20 {
		modelBreakdown = modelBreakdown[:20]
	}
	consumerKeys := make([]string, 0, len(consumerCredits))
	for id := range consumerCredits {
		consumerKeys = append(consumerKeys, id)
	}
	orgNameByUser := map[string]string{}
	if len(consumerKeys) > 0 {
		var members []creativestudio.OrgMember
		if err := db.WithContext(ctx).Where("user_id IN ? AND status = ?", consumerKeys, "active").Order("joined_at ASC, org_id ASC").Find(&members).Error; err != nil {
			return data, err
		}
		for _, m := range members {
			if orgNameByUser[m.UserID] == "" {
				if org, ok := orgByID[m.OrgID]; ok {
					orgNameByUser[m.UserID] = org.Name
				}
			}
		}
	}
	topConsumers := make([]adminAnalyticsTopConsumer, 0, len(consumerCredits))
	for accountID, credits := range consumerCredits {
		if credits <= 0 {
			continue
		}
		entry := adminAnalyticsTopConsumer{
			AccountID: accountID, CreditsConsumed: credits,
			TaskCount: taskCountByUser[accountID], OrgName: orgNameByUser[accountID],
			AccountType: "personal",
		}
		if account, ok := accountByID[accountID]; ok {
			entry.Username = account.Username
			if account.AccountType != "" {
				entry.AccountType = account.AccountType
			}
		} else if entry.OrgName != "" {
			entry.AccountType = "enterprise"
		}
		topConsumers = append(topConsumers, entry)
	}
	sort.Slice(topConsumers, func(i, j int) bool {
		if topConsumers[i].CreditsConsumed != topConsumers[j].CreditsConsumed {
			return topConsumers[i].CreditsConsumed > topConsumers[j].CreditsConsumed
		}
		if topConsumers[i].TaskCount != topConsumers[j].TaskCount {
			return topConsumers[i].TaskCount > topConsumers[j].TaskCount
		}
		return topConsumers[i].AccountID < topConsumers[j].AccountID
	})
	if len(topConsumers) > 20 {
		topConsumers = topConsumers[:20]
	}
	data.KPI = kpi
	data.DailyTrend = trend
	data.FailureReasons = failureReasons
	data.ScenarioBreakdown = breakdown
	data.ModelBreakdown = modelBreakdown
	data.TopConsumers = topConsumers
	return data, nil
}

func (s *Server) handleAdminAnalytics(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	data, err := s.buildAdminAnalytics(r.Context(), actor, r.URL.Query().Get("range"))
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, data)
}

func (s *Server) handleAdminAnalyticsExport(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	data, err := s.buildAdminAnalytics(r.Context(), actor, r.URL.Query().Get("range"))
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	filename := "beeftv-analytics-" + data.Range + "-" + time.Now().UTC().Format("20060102") + ".csv"
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	writer := csv.NewWriter(w)
	_ = writer.Write([]string{"metric", "value"})
	kpi := data.KPI
	rows := [][]string{
		{"range", data.Range},
		{"totalUsers", strconv.Itoa(kpi.TotalUsers)},
		{"newUsers", strconv.Itoa(kpi.NewUsers)},
		{"activeUsers", strconv.Itoa(kpi.ActiveUsers)},
		{"totalOrgs", strconv.Itoa(kpi.TotalOrgs)},
		{"activeOrgs", strconv.Itoa(kpi.ActiveOrgs)},
		{"totalTasks", strconv.Itoa(kpi.TotalTasks)},
		{"succeededTasks", strconv.Itoa(kpi.SucceededTasks)},
		{"failedTasks", strconv.Itoa(kpi.FailedTasks)},
		{"successRatePct", strconv.FormatFloat(kpi.SuccessRatePct, 'f', -1, 64)},
		{"avgDurationSec", strconv.FormatFloat(kpi.AvgDurationSec, 'f', -1, 64)},
		{"creditsRecharged", strconv.FormatInt(kpi.CreditsRecharged, 10)},
		{"creditsConsumed", strconv.FormatInt(kpi.CreditsConsumed, 10)},
		{"estimatedRevenueFen", strconv.FormatInt(kpi.EstimatedRevenueFen, 10)},
		{"estimatedCostFen", strconv.FormatInt(kpi.EstimatedCostFen, 10)},
		{"grossMarginPct", strconv.FormatFloat(kpi.GrossMarginPct, 'f', -1, 64)},
	}
	for _, row := range rows {
		_ = writer.Write(row)
	}
	_ = writer.Write([]string{"date", "newUsers", "tasksTotal", "tasksSucceeded", "tasksFailed", "creditsConsumed"})
	for _, day := range data.DailyTrend {
		_ = writer.Write([]string{
			day.Date, strconv.Itoa(day.NewUsers), strconv.Itoa(day.TasksTotal),
			strconv.Itoa(day.TasksSucceeded), strconv.Itoa(day.TasksFailed),
			strconv.FormatInt(day.CreditsConsumed, 10),
		})
	}
	writer.Flush()
}

type adminAuditItemDTO struct {
	ID            string    `json:"id"`
	Action        string    `json:"action"`
	ActorID       string    `json:"actorId"`
	ActorUsername string    `json:"actorUsername"`
	TargetType    string    `json:"targetType"`
	TargetID      string    `json:"targetId"`
	Detail        string    `json:"detail,omitempty"`
	Reason        string    `json:"reason,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
}

func adminAuditTargetType(action string) string {
	switch {
	case strings.Contains(action, "task"):
		return "task"
	case strings.HasPrefix(action, "org"):
		return "organization"
	case strings.HasPrefix(action, "invite"):
		return "invite"
	case strings.HasPrefix(action, "catalog_model") || strings.HasPrefix(action, "model_channel") ||
		strings.HasPrefix(action, "model_stage") || strings.HasPrefix(action, "scenario_price") ||
		strings.HasPrefix(action, "stage_price") || strings.HasPrefix(action, "external"):
		return "model_config"
	case strings.HasPrefix(action, "system_settings") || strings.HasPrefix(action, "registration_settings"):
		return "settings"
	case strings.HasPrefix(action, "account") || action == "register_account" || action == "admin_create_account" || action == "adjust_credits":
		return "account"
	default:
		return "system"
	}
}

func adminLikePattern(input string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + strings.ToLower(replacer.Replace(input)) + "%"
}

func (s *Server) handleAdminListAudits(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	page, size, err := adminQueryPaging(r, 20)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	query := r.URL.Query()
	action := strings.TrimSpace(query.Get("action"))
	search := strings.TrimSpace(query.Get("query"))
	if len(action) > 40 || utf8.RuneCountInString(search) > 120 || hasUnsafeTextRune(action) || hasUnsafeTextRune(search) {
		writeAdminDomainError(w, creativestudio.ErrInvalid)
		return
	}
	db := s.store.DB()
	if db == nil {
		writeAdminDomainError(w, creativestudio.ErrInvalid)
		return
	}
	base := db.WithContext(r.Context()).Model(&creativestudio.Audit{})
	if action != "" {
		base = base.Where("action = ?", action)
	}
	if search != "" {
		pattern := adminLikePattern(search)
		base = base.Where("(LOWER(action) LIKE ? ESCAPE '\\' OR LOWER(target_id) LIKE ? ESCAPE '\\' OR LOWER(detail) LIKE ? ESCAPE '\\' OR LOWER(actor_id) LIKE ? ESCAPE '\\' OR actor_id IN (SELECT id FROM creative_accounts WHERE LOWER(username) LIKE ? ESCAPE '\\'))",
			pattern, pattern, pattern, pattern, pattern)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		writeAdminDomainError(w, err)
		return
	}
	var rows []creativestudio.Audit
	if err := base.Order("created_at DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		writeAdminDomainError(w, err)
		return
	}
	actorIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.ActorID != "" && row.ActorID != "system" {
			actorIDs = append(actorIDs, row.ActorID)
		}
	}
	names := map[string]string{}
	if len(actorIDs) > 0 {
		var accounts []creativestudio.Account
		if err := db.WithContext(r.Context()).Select("id", "username").Where("id IN ?", actorIDs).Find(&accounts).Error; err != nil {
			writeAdminDomainError(w, err)
			return
		}
		for _, a := range accounts {
			names[a.ID] = a.Username
		}
	}
	items := make([]adminAuditItemDTO, 0, len(rows))
	for _, row := range rows {
		actorName := names[row.ActorID]
		if row.ActorID == "system" || row.ActorID == "" {
			actorName = "系统"
		} else if actorName == "" {
			actorName = row.ActorID
		}
		items = append(items, adminAuditItemDTO{
			ID: row.ID, Action: row.Action, ActorID: row.ActorID, ActorUsername: actorName,
			TargetType: adminAuditTargetType(row.Action), TargetID: row.TargetID,
			Detail: row.Detail, CreatedAt: row.CreatedAt,
		})
	}
	mediaOK(w, map[string]any{"audits": items, "total": total, "page": page})
}
