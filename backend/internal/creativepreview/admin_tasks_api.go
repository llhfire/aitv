package creativepreview

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/oneclick"
)

const adminTaskTimeoutSeconds = 300

type adminTaskItem struct {
	ID          string `json:"id"`
	Source      string `json:"source"`
	Kind        string `json:"kind"`
	Stage       string `json:"stage"`
	Status      string `json:"status"`
	Progress    int    `json:"progress"`
	UserID      string `json:"userId"`
	Username    string `json:"username"`
	OrgName     string `json:"orgName,omitempty"`
	Model       string `json:"model"`
	ExternalID  string `json:"externalId,omitempty"`
	Error       string `json:"error,omitempty"`
	DurationSec int64  `json:"durationSec"`
	TimedOut    bool   `json:"timedOut"`
	CanRecover  bool   `json:"canRecover"`
	CanCancel   bool   `json:"canCancel"`
	CanRetry    bool   `json:"canRetry"`
	// ReservedCredits and its breakdown only cover one-click jobs that still
	// hold an unsettled quote; settled tasks return zero for all four fields.
	ReservedCredits   int64     `json:"reservedCredits"`
	CommittedCredits  int64     `json:"committedCredits"`
	RefundableCredits int64     `json:"refundableCredits"`
	InflightCredits   int64     `json:"inflightCredits"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
	finishAt          time.Time
	operation         string
}

type adminTasksSummary struct {
	Queued                   int   `json:"queued"`
	Running                  int   `json:"running"`
	TimedOut                 int   `json:"timedOut"`
	FailedToday              int   `json:"failedToday"`
	TotalActive              int   `json:"totalActive"`
	NeedsAttention           int   `json:"needsAttention"`
	AttentionReservedCredits int64 `json:"attentionReservedCredits"`
	AttentionInflightCredits int64 `json:"attentionInflightCredits"`
}

var errAdminTaskBudgetInflight = errors.New("admin_task_budget_inflight")

func adminClampProgress(value int) int {
	if value < 0 {
		return 0
	}
	if value > 100 {
		return 100
	}
	return value
}

func adminTaskStatus(raw string) string {
	switch strings.TrimSpace(raw) {
	case "queued", "running", "succeeded", "failed", "cancelled", "needs_attention":
		return strings.TrimSpace(raw)
	case "completed":
		return "succeeded"
	default:
		return strings.TrimSpace(raw)
	}
}

func adminTruncate(raw string, limit int) string {
	raw = strings.TrimSpace(raw)
	if utf8.RuneCountInString(raw) <= limit {
		return raw
	}
	return string([]rune(raw)[:limit])
}

func adminTaskErrorText(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	return adminTruncate(sanitizeAdminErrorText(raw), 500)
}

func (s *Server) adminTaskItems(ctx context.Context) ([]adminTaskItem, error) {
	now := time.Now().UTC()
	items := make([]adminTaskItem, 0)
	users := map[string]bool{}
	storeDB := s.store.DB()
	commerceProjects := map[string]bool{}
	if storeDB != nil && storeDB.Migrator().HasTable("commerce_projects") {
		var ids []string
		if err := storeDB.WithContext(ctx).Table("commerce_projects").Pluck("id", &ids).Error; err != nil {
			return nil, err
		}
		for _, id := range ids {
			commerceProjects[id] = true
		}
	}
	if s.tasks != nil && s.tasks.db != nil {
		var rows []canvasTaskRow
		if err := s.tasks.db.WithContext(ctx).Order("created_at DESC, id DESC").Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			source := "canvas"
			if (row.ProjectID != "" && commerceProjects[row.ProjectID]) ||
				strings.Contains(row.ClientContextJSON, `"commerceProjectId"`) {
				source = "commerce"
			}
			status := adminTaskStatus(row.Status)
			active := status == "queued" || status == "running"
			start := row.CreatedAt
			if row.StartedAt != nil && !row.StartedAt.IsZero() {
				start = *row.StartedAt
			}
			end := now
			if !active {
				switch {
				case row.CompletedAt != nil && !row.CompletedAt.IsZero():
					end = *row.CompletedAt
				case !row.UpdatedAt.IsZero():
					end = row.UpdatedAt
				}
			}
			duration := int64(end.Sub(start).Seconds())
			if duration < 0 || start.IsZero() {
				duration = 0
			}
			stage := strings.TrimSpace(row.Stage)
			if stage == "" {
				stage = strings.TrimSpace(row.Operation)
			}
			externalID := strings.TrimSpace(row.ExternalTaskID)
			item := adminTaskItem{
				ID: row.ID, Source: source, Kind: row.Type, Stage: stage, Status: status,
				Progress: adminClampProgress(row.Progress), UserID: row.UserID,
				Model: strings.TrimSpace(row.Model), ExternalID: externalID,
				Error: adminTaskErrorText(row.Error), DurationSec: duration,
				TimedOut:   active && duration > adminTaskTimeoutSeconds,
				CanRecover: row.Type == "canvas_video" && externalID != "" && status == "failed",
				CanCancel:  active, CanRetry: status == "failed" || status == "cancelled",
				CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, finishAt: row.UpdatedAt, operation: row.Operation,
			}
			if !active {
				if row.CompletedAt != nil && !row.CompletedAt.IsZero() {
					item.finishAt = *row.CompletedAt
				} else if row.UpdatedAt.IsZero() {
					item.finishAt = row.CreatedAt
				}
			}
			users[row.UserID] = true
			items = append(items, item)
		}
	}
	if storeDB != nil && storeDB.Migrator().HasTable("creative_oneclick_jobs") {
		var jobs []oneclick.Job
		if err := storeDB.WithContext(ctx).Order("created_at DESC, id DESC").Find(&jobs).Error; err != nil {
			return nil, err
		}
		jobIDs := make(map[string]bool, len(jobs))
		for _, job := range jobs {
			jobIDs[job.ID] = true
		}
		type oneclickBudget struct {
			reserved   bool
			total      int64
			inflight   int64
			committed  int64
			refundable int64
		}
		budgets := map[string]*oneclickBudget{}
		if len(jobs) > 0 && storeDB.Migrator().HasTable("creative_oneclick_budget_quotes") {
			var quotes []oneclick.BudgetQuote
			if err := storeDB.WithContext(ctx).Where("status = ?", "reserved").Find(&quotes).Error; err != nil {
				return nil, err
			}
			quoteJob := map[string]string{}
			for _, quote := range quotes {
				if !jobIDs[quote.JobID] {
					continue
				}
				quoteJob[quote.ID] = quote.JobID
				budget := budgets[quote.JobID]
				if budget == nil {
					budget = &oneclickBudget{}
					budgets[quote.JobID] = budget
				}
				budget.reserved = true
				budget.total += quote.Total
			}
			if len(quoteJob) > 0 && storeDB.Migrator().HasTable("creative_oneclick_budget_lines") {
				var lines []oneclick.BudgetLine
				if err := storeDB.WithContext(ctx).Table("creative_oneclick_budget_lines AS l").
					Select("l.*").
					Joins("JOIN creative_oneclick_budget_quotes AS q ON q.id = l.quote_id").
					Where("q.status = ?", "reserved").Find(&lines).Error; err != nil {
					return nil, err
				}
				for _, line := range lines {
					jobID, ok := quoteJob[line.QuoteID]
					if !ok {
						continue
					}
					budget := budgets[jobID]
					switch line.Status {
					case "committed":
						budget.committed += line.Price
					case "pending", "refunded":
						budget.refundable += line.Price
					case "inflight":
						budget.inflight += line.Price
					}
				}
			}
		}
		for _, job := range jobs {
			status := adminTaskStatus(job.Status)
			active := status == "queued" || status == "running"
			end := now
			if !active {
				end = job.UpdatedAt
			}
			duration := int64(end.Sub(job.CreatedAt).Seconds())
			if duration < 0 || job.CreatedAt.IsZero() {
				duration = 0
			}
			progress := 0
			switch status {
			case "succeeded":
				progress = 100
			case "running":
				progress = 50
			}
			stage := strings.TrimSpace(job.Stage)
			if stage == "" {
				stage = status
			}
			budget := budgets[job.ID]
			hasReserved := budget != nil && budget.reserved
			item := adminTaskItem{
				ID: job.ID, Source: "oneclick", Kind: job.Kind, Stage: stage, Status: status,
				Progress: progress, UserID: job.Owner, Model: "",
				ExternalID: strings.TrimSpace(job.ExternalID), Error: adminTaskErrorText(job.Error),
				DurationSec: duration, TimedOut: active && duration > adminTaskTimeoutSeconds,
				CanRecover: status == "needs_attention",
				CanCancel:  active || status == "needs_attention" || (status == "failed" && hasReserved),
				CanRetry:   (status == "failed" || status == "cancelled") && hasReserved,
				CreatedAt:  job.CreatedAt, UpdatedAt: job.UpdatedAt, finishAt: job.UpdatedAt, operation: job.Kind,
			}
			if budget != nil {
				item.ReservedCredits = budget.total
				item.CommittedCredits = budget.committed
				item.RefundableCredits = budget.refundable
				item.InflightCredits = budget.inflight
			}
			if job.CreatedAt.IsZero() {
				item.finishAt = time.Time{}
			}
			users[job.Owner] = true
			items = append(items, item)
		}
	}
	if storeDB == nil || len(users) == 0 {
		return items, nil
	}
	userIDs := make([]string, 0, len(users))
	for id := range users {
		if id != "" {
			userIDs = append(userIDs, id)
		}
	}
	names := map[string]string{}
	if len(userIDs) > 0 {
		var rows []creativestudio.Account
		if err := storeDB.WithContext(ctx).Select("id", "username", "account_type").Where("id IN ?", userIDs).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, a := range rows {
			names[a.ID] = a.Username
		}
	}
	orgNames := map[string]string{}
	if storeDB.Migrator().HasTable("creative_org_members") && storeDB.Migrator().HasTable("creative_organizations") {
		var members []creativestudio.OrgMember
		if err := storeDB.WithContext(ctx).Where("user_id IN ? AND status = ?", userIDs, "active").Order("joined_at ASC, org_id ASC").Find(&members).Error; err != nil {
			return nil, err
		}
		orgIDs := make([]string, 0, len(members))
		for _, m := range members {
			orgIDs = append(orgIDs, m.OrgID)
		}
		orgs := map[string]string{}
		if len(orgIDs) > 0 {
			var rows []creativestudio.Organization
			if err := storeDB.WithContext(ctx).Select("id", "name").Where("id IN ?", orgIDs).Find(&rows).Error; err != nil {
				return nil, err
			}
			for _, org := range rows {
				orgs[org.ID] = org.Name
			}
		}
		for _, m := range members {
			if orgNames[m.UserID] != "" {
				continue
			}
			if name := orgs[m.OrgID]; name != "" {
				orgNames[m.UserID] = name
			}
		}
	}
	for i := range items {
		items[i].Username = names[items[i].UserID]
		items[i].OrgName = orgNames[items[i].UserID]
	}
	return items, nil
}

func (s *Server) adminTaskItemByID(ctx context.Context, source, id string) (*adminTaskItem, error) {
	items, err := s.adminTaskItems(ctx)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].ID == id && items[i].Source == source {
			return &items[i], nil
		}
	}
	return nil, creativestudio.ErrNotFound
}

func adminTaskSummary(items []adminTaskItem, now time.Time) adminTasksSummary {
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	summary := adminTasksSummary{}
	for _, item := range items {
		switch item.Status {
		case "queued":
			summary.Queued++
		case "running":
			summary.Running++
		case "needs_attention":
			summary.NeedsAttention++
			summary.AttentionReservedCredits += item.ReservedCredits
			summary.AttentionInflightCredits += item.InflightCredits
		}
		if item.TimedOut {
			summary.TimedOut++
		}
		if item.Status == "failed" {
			finished := item.finishAt
			if finished.IsZero() {
				finished = item.UpdatedAt
			}
			if !finished.Before(dayStart) {
				summary.FailedToday++
			}
		}
	}
	summary.TotalActive = summary.Queued + summary.Running
	return summary
}

func adminTaskMatchesQuery(item adminTaskItem, query string) bool {
	haystack := strings.ToLower(strings.Join([]string{
		item.ID, item.Kind, item.Stage, item.UserID, item.Username, item.OrgName,
		item.Model, item.ExternalID, item.Error,
	}, " "))
	return strings.Contains(haystack, query)
}

func (s *Server) handleAdminListTasks(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	page, size, err := adminQueryPaging(r, 20)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	query := r.URL.Query()
	status := strings.TrimSpace(query.Get("status"))
	if status == "" {
		status = "all"
	}
	switch status {
	case "todo", "active", "all", "queued", "running", "succeeded", "failed", "cancelled", "needs_attention":
	default:
		writeAdminDomainError(w, creativestudio.ErrInvalid)
		return
	}
	source := strings.TrimSpace(query.Get("source"))
	if source == "" {
		source = "all"
	}
	switch source {
	case "all", "canvas", "oneclick", "commerce":
	default:
		writeAdminDomainError(w, creativestudio.ErrInvalid)
		return
	}
	search := strings.TrimSpace(query.Get("query"))
	if utf8.RuneCountInString(search) > 120 || hasUnsafeTextRune(search) {
		writeAdminDomainError(w, creativestudio.ErrInvalid)
		return
	}
	search = strings.ToLower(search)
	all, err := s.adminTaskItems(r.Context())
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	now := time.Now().UTC()
	summary := adminTaskSummary(all, now)
	filtered := make([]adminTaskItem, 0, len(all))
	for _, item := range all {
		if source != "all" && item.Source != source {
			continue
		}
		switch status {
		case "todo":
			if item.Status != "queued" && item.Status != "running" && item.Status != "needs_attention" {
				continue
			}
		case "active":
			if item.Status != "queued" && item.Status != "running" {
				continue
			}
		case "all":
		default:
			if item.Status != status {
				continue
			}
		}
		if search != "" && !adminTaskMatchesQuery(item, search) {
			continue
		}
		filtered = append(filtered, item)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		if !filtered[i].CreatedAt.Equal(filtered[j].CreatedAt) {
			return filtered[i].CreatedAt.After(filtered[j].CreatedAt)
		}
		return filtered[i].ID > filtered[j].ID
	})
	total := int64(len(filtered))
	offset := (page - 1) * size
	if offset > len(filtered) {
		offset = len(filtered)
	}
	end := offset + size
	if end > len(filtered) {
		end = len(filtered)
	}
	pageItems := filtered[offset:end]
	if pageItems == nil {
		pageItems = []adminTaskItem{}
	}
	mediaOK(w, map[string]any{"summary": summary, "tasks": pageItems, "total": total, "page": page})
}
