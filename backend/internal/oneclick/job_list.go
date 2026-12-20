package oneclick

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

type JobListFilter struct {
	Owner    string
	Kind     string
	Statuses []string
	Query    string
	Hidden   bool
	Limit    int
	Offset   int
}

func escapeLikePattern(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `%`, `\%`)
	value = strings.ReplaceAll(value, `_`, `\_`)
	return value
}

// ListFiltered runs filtering, keyword search and pagination in SQL so the UI
// never pulls an entire table into memory. Hidden jobs are excluded by default.
func (q *Queue) ListFiltered(ctx context.Context, f JobListFilter) ([]Job, int64, error) {
	if q == nil || q.db == nil || !identity.MatchString(f.Owner) {
		return nil, 0, ErrInvalid
	}
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 100
	}
	if f.Offset < 0 {
		return nil, 0, ErrInvalid
	}
	base := q.db.WithContext(ctx).Model(&Job{}).Where("owner = ?", f.Owner)
	if f.Hidden {
		base = base.Where("EXISTS (SELECT 1 FROM creative_oneclick_hidden_jobs h WHERE h.job_id = creative_oneclick_jobs.id AND h.owner = creative_oneclick_jobs.owner)")
	} else {
		base = base.Where("NOT EXISTS (SELECT 1 FROM creative_oneclick_hidden_jobs h WHERE h.job_id = creative_oneclick_jobs.id AND h.owner = creative_oneclick_jobs.owner)")
	}
	if f.Kind != "" {
		if !validKinds[f.Kind] {
			return nil, 0, ErrInvalid
		}
		base = base.Where("kind = ?", f.Kind)
	}
	if len(f.Statuses) > 0 {
		base = base.Where("status IN ?", f.Statuses)
	}
	if keyword := strings.TrimSpace(f.Query); keyword != "" {
		escaped := escapeLikePattern(keyword)
		like := "%" + escaped + "%"
		base = base.Where("(title LIKE ? ESCAPE '\\' OR summary LIKE ? ESCAPE '\\')", like, like)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	jobs := make([]Job, 0, f.Limit)
	if err := base.Order("created_at DESC, id DESC").Offset(f.Offset).Limit(f.Limit).Find(&jobs).Error; err != nil {
		return nil, 0, err
	}
	return jobs, total, nil
}

type creditTotalRow struct {
	JobID string `gorm:"column:job_id"`
	Total int64  `gorm:"column:total"`
}

func (q *Queue) creditTotals(ctx context.Context, owner string, jobIDs []string) (map[string]int64, error) {
	totals := map[string]int64{}
	if q == nil || q.db == nil || len(jobIDs) == 0 {
		return totals, nil
	}
	var rows []creditTotalRow
	err := q.db.WithContext(ctx).Table("creative_oneclick_budget_lines AS l").
		Joins("JOIN creative_oneclick_budget_quotes AS q ON q.id = l.quote_id").
		Where("q.owner = ? AND q.job_id IN ? AND l.status = ?", owner, jobIDs, "committed").
		Select("q.job_id AS job_id, COALESCE(SUM(l.price), 0) AS total").
		Group("q.job_id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		totals[row.JobID] = row.Total
	}
	return totals, nil
}

func buildJobViews(ctx context.Context, q *Queue, owner string, jobs []Job) []JobView {
	views := make([]JobView, 0, len(jobs))
	ids := make([]string, 0, len(jobs))
	for i := range jobs {
		ids = append(ids, jobs[i].ID)
	}
	totals, _ := q.creditTotals(ctx, owner, ids)
	for _, job := range jobs {
		if job.Title == "" {
			meta := deriveJobMeta(job.Kind, job.Input)
			job.Title, job.Summary, job.Mode, job.DurationSec, job.Ratio = meta.Title, meta.Summary, meta.Mode, meta.DurationSec, meta.Ratio
		}
		views = append(views, JobView{Job: job, CreditTotal: totals[job.ID], CoverResourceID: coverResourceOf(&job)})
	}
	return views
}

// parseJobListFilter validates list query parameters. With neither page nor
// pageSize present it preserves the legacy first-100 response shape.
func parseJobListFilter(values url.Values, owner string, hidden bool) (JobListFilter, int, int, error) {
	filter := JobListFilter{Owner: owner, Hidden: hidden}
	kind := strings.TrimSpace(values.Get("kind"))
	if kind != "" {
		if !validKinds[kind] {
			return filter, 0, 0, ErrInvalid
		}
		filter.Kind = kind
	}
	statusRaw := strings.TrimSpace(values.Get("status"))
	switch statusRaw {
	case "":
	case "active":
		filter.Statuses = []string{"queued", "running"}
	case "completed", "failed", "needs_attention", "queued", "running", "upstream_failed":
		filter.Statuses = []string{statusRaw}
	default:
		allowed := map[string]bool{"queued": true, "running": true, "completed": true, "failed": true, "needs_attention": true, "upstream_failed": true}
		for _, part := range strings.Split(statusRaw, ",") {
			part = strings.TrimSpace(part)
			if !allowed[part] {
				return filter, 0, 0, ErrInvalid
			}
			filter.Statuses = append(filter.Statuses, part)
		}
	}
	if q := strings.TrimSpace(values.Get("q")); q != "" {
		filter.Query = truncateUTF8(q, 240)
	}
	if hidden {
		filter.Hidden = true
	} else if values.Get("archived") == "1" || values.Get("hidden") == "1" {
		filter.Hidden = true
	}
	page := 1
	pageSize := 100
	hasPage := values.Get("page") != ""
	hasSize := values.Get("pageSize") != ""
	if hasPage || hasSize {
		pageSize = 12
	}
	if hasPage {
		parsed, err := strconv.Atoi(values.Get("page"))
		if err != nil || parsed < 1 || parsed > 100000 {
			return filter, 0, 0, ErrInvalid
		}
		page = parsed
	}
	if hasSize {
		parsed, err := strconv.Atoi(values.Get("pageSize"))
		if err != nil || parsed < 1 || parsed > 100 {
			return filter, 0, 0, ErrInvalid
		}
		pageSize = parsed
	}
	filter.Limit = pageSize
	filter.Offset = (page - 1) * pageSize
	if filter.Offset < 0 {
		return filter, 0, 0, ErrInvalid
	}
	return filter, page, pageSize, nil
}
