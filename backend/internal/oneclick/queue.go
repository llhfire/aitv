// Package oneclick holds tenant-scoped durable work; it never calls providers.
package oneclick

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"infinite-canvas/backend/internal/creativestudio"
)

var ErrInvalid = errors.New("invalid_task")
var ErrConflict = errors.New("task_conflict")
var ErrNotFound = errors.New("task_not_found")
var ErrTooManyActive = errors.New("too_many_active_jobs")
var identity = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
var externalIdentity = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,256}$`)
var validKinds = map[string]bool{"marketing-studio": true, "drama-studio": true, "ad-reference": true, "ad-skit": true, "voice-only": true, "mediakit": true}

const defaultMaxActiveJobsPerOwner = 5

// maxActiveJobsPerOwner bounds queued/running jobs per account so a single
// account cannot flood the shared worker queue. CREATIVE_MAX_ACTIVE_ONECLICK_JOBS
// accepts 1-100; missing or invalid values fall back to the default.
func maxActiveJobsPerOwner() int {
	raw := strings.TrimSpace(os.Getenv("CREATIVE_MAX_ACTIVE_ONECLICK_JOBS"))
	if raw == "" {
		return defaultMaxActiveJobsPerOwner
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 1 || parsed > 100 {
		return defaultMaxActiveJobsPerOwner
	}
	return parsed
}

func checkActiveJobLimit(tx *gorm.DB, owner, excludeJobID string) error {
	// PostgreSQL serializes quota checks per account via the account row so two
	// concurrent confirmations cannot both observe the last free slot.
	if tx.Dialector != nil && tx.Dialector.Name() == "postgres" {
		var lock creativestudio.Account
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", owner).Take(&lock).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}
	limit := maxActiveJobsPerOwner()
	query := tx.Model(&Job{}).Where("owner = ? AND status IN ?", owner, []string{"queued", "running"})
	if excludeJobID != "" {
		query = query.Where("id <> ?", excludeJobID)
	}
	var active int64
	if err := query.Count(&active).Error; err != nil {
		return err
	}
	if active >= int64(limit) {
		return ErrTooManyActive
	}
	return nil
}

type Job struct {
	ToolLabel  string     `json:"toolLabel,omitempty" gorm:"-"`
	ID         string     `json:"id" gorm:"primaryKey;size:36"`
	Owner      string     `json:"-" gorm:"not null;size:128;index:idx_oneclick_owner_created,priority:1;uniqueIndex:idx_oneclick_owner_key,priority:1"`
	Key        string     `json:"-" gorm:"not null;size:64;uniqueIndex:idx_oneclick_owner_key,priority:2"`
	Kind       string     `json:"kind" gorm:"not null;size:32"`
	Input      string     `json:"-" gorm:"not null;type:text"`
	InputHash  string     `json:"-" gorm:"not null;size:64"`
	Status     string     `json:"status" gorm:"not null;size:24;index"`
	Stage      string     `json:"stage" gorm:"size:64"`
	ExternalID string     `json:"-" gorm:"size:256"`
	Output     string     `json:"-" gorm:"type:text"`
	Error      string     `json:"error,omitempty" gorm:"type:text"`
	LeaseToken string     `json:"-" gorm:"size:36"`
	LeaseUntil *time.Time `json:"-" gorm:"index"`
	// Derived, owner-facing metadata stored for server-side filtering/paging.
	Title       string    `json:"title,omitempty" gorm:"size:200;index"`
	Summary     string    `json:"summary,omitempty" gorm:"size:400"`
	Mode        string    `json:"mode,omitempty" gorm:"size:32"`
	DurationSec int       `json:"durationSec,omitempty"`
	Ratio       string    `json:"ratio,omitempty" gorm:"size:16"`
	CreatedAt   time.Time `json:"createdAt" gorm:"index:idx_oneclick_owner_created,priority:2"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (Job) TableName() string { return "creative_oneclick_jobs" }

// Event retains each upstream submission, even after the job moves on to a
// different stage. The upstream ID is only available to the owning account.
type Event struct {
	ID         string    `json:"id" gorm:"primaryKey;size:36"`
	JobID      string    `json:"jobId" gorm:"not null;index;size:36;uniqueIndex:idx_oneclick_external,priority:1"`
	Owner      string    `json:"-" gorm:"not null;index;size:128"`
	Stage      string    `json:"stage" gorm:"not null;size:64;uniqueIndex:idx_oneclick_external,priority:2"`
	Status     string    `json:"status" gorm:"not null;size:24"`
	ExternalID string    `json:"externalId,omitempty" gorm:"size:256;uniqueIndex:idx_oneclick_external,priority:3"`
	Message    string    `json:"message,omitempty" gorm:"type:text"`
	CreatedAt  time.Time `json:"createdAt"`
}

func (Event) TableName() string { return "creative_oneclick_events" }

// HistoryRecord is append-only and independent from the submission event's
// uniqueness constraint. Existing event records remain untouched.
type HistoryRecord struct {
	Sequence  int64  `gorm:"primaryKey;autoIncrement"`
	ID        string `gorm:"uniqueIndex;not null;size:36"`
	JobID     string `gorm:"not null;index;size:36"`
	Owner     string `gorm:"not null;index;size:128"`
	Stage     string `gorm:"size:64"`
	Status    string `gorm:"not null;size:24"`
	Message   string `gorm:"type:text"`
	CreatedAt time.Time
}

func (HistoryRecord) TableName() string { return "creative_oneclick_history_records" }

type Queue struct {
	db  *gorm.DB
	now func() time.Time
}

func New(db *gorm.DB) (*Queue, error) {
	if db == nil {
		return nil, ErrInvalid
	}
	if err := MigrateAll(db); err != nil {
		return nil, err
	}
	backfillJobMeta(db)
	return &Queue{db: db, now: func() time.Time { return time.Now().UTC() }}, nil
}

// backfillJobMeta fills derived list columns for rows created before the
// columns existed. It is bounded and skips rows that already carry a title.
func backfillJobMeta(db *gorm.DB) {
	var jobs []Job
	if err := db.Where("title = ? OR title IS NULL", "").Select("id", "kind", "input").FindInBatches(&jobs, 200, func(tx *gorm.DB, batch int) error {
		for _, job := range jobs {
			meta := deriveJobMeta(job.Kind, job.Input)
			if meta.Title == "" {
				continue
			}
			if err := tx.Model(&Job{}).Where("id = ?", job.ID).Updates(map[string]any{
				"title": meta.Title, "summary": meta.Summary, "mode": meta.Mode, "duration_sec": meta.DurationSec, "ratio": meta.Ratio,
			}).Error; err != nil {
				return err
			}
		}
		return nil
	}).Error; err != nil {
		return
	}
}
func (q *Queue) Enqueue(ctx context.Context, owner, kind, key string, input json.RawMessage) (*Job, error) {
	if !identity.MatchString(owner) || !validKinds[kind] || !identity.MatchString(key) || len(input) == 0 || len(input) > 1<<20 || !json.Valid(input) {
		return nil, ErrInvalid
	}
	var decoded map[string]json.RawMessage
	if json.Unmarshal(input, &decoded) != nil || decoded == nil {
		return nil, ErrInvalid
	}
	var untrusted any
	if json.Unmarshal(input, &untrusted) != nil || hasClientModelConfig(untrusted) {
		return nil, ErrInvalid
	}
	canonical, err := json.Marshal(decoded)
	if err != nil {
		return nil, ErrInvalid
	}
	hash := sha256.Sum256(canonical)
	digest := hex.EncodeToString(hash[:])
	kh := sha256.Sum256([]byte(key))
	hashedKey := hex.EncodeToString(kh[:])
	now := q.now()
	meta := deriveJobMeta(kind, string(canonical))
	job := Job{ID: uuid.NewString(), Owner: owner, Kind: kind, Key: hashedKey, Input: string(canonical), InputHash: digest, Status: "queued", Title: meta.Title, Summary: meta.Summary, Mode: meta.Mode, DurationSec: meta.DurationSec, Ratio: meta.Ratio, CreatedAt: now, UpdatedAt: now}
	if err = q.db.WithContext(ctx).Create(&job).Error; err == nil {
		return &job, nil
	}
	var prev Job
	if e := q.db.WithContext(ctx).Where("owner = ? AND key = ?", owner, hashedKey).Take(&prev).Error; e != nil {
		return nil, err
	}
	if prev.Kind != kind || prev.InputHash != digest {
		return nil, ErrConflict
	}
	return &prev, nil
}

// Only the server-side model registry may select providers or credentials.
func hasClientModelConfig(value any) bool {
	switch item := value.(type) {
	case map[string]any:
		for key, nested := range item {
			normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(key))
			switch normalized {
			case "model", "modelid", "provider", "providerid", "apikey", "secret", "secretkey", "token", "authorization", "baseurl", "endpoint":
				return true
			}
			if hasClientModelConfig(nested) {
				return true
			}
		}
	case []any:
		for _, nested := range item {
			if hasClientModelConfig(nested) {
				return true
			}
		}
	}
	return false
}
func (q *Queue) Get(ctx context.Context, owner, id string) (*Job, error) {
	if !identity.MatchString(owner) || !identity.MatchString(id) {
		return nil, ErrInvalid
	}
	var job Job
	err := q.db.WithContext(ctx).Where("owner = ? AND id = ?", owner, id).Take(&job).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &job, err
}

// lockForClaim appends PostgreSQL row locking so concurrent worker instances
// skip a job already selected by another transaction. SQLite keeps its
// conditional-update claim safety without FOR UPDATE.
func lockForClaim(tx *gorm.DB, query *gorm.DB) *gorm.DB {
	if tx != nil && tx.Dialector != nil && tx.Dialector.Name() == "postgres" {
		return query.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
	}
	return query
}

func nextQueuedJobQuery(tx *gorm.DB) *gorm.DB {
	return lockForClaim(tx, tx.Model(&Job{}).Where("status = ?", "queued").Order("created_at,id"))
}

// Claim uses a transaction and a compare-and-swap update to ensure that only
// one worker owns a task. PostgreSQL also locks the selected row with SKIP
// LOCKED so concurrent instances neither block nor claim the same task.
func (q *Queue) Claim(ctx context.Context, lease time.Duration) (*Job, error) {
	if lease <= 0 || lease > time.Hour {
		return nil, ErrInvalid
	}
	var claimed *Job
	err := q.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var job Job
		err := nextQueuedJobQuery(tx).Take(&job).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		now := q.now()
		token := uuid.NewString()
		until := now.Add(lease)
		result := tx.Model(&Job{}).Where("id = ? AND status = ?", job.ID, "queued").Updates(map[string]any{"status": "running", "lease_token": token, "lease_until": until, "updated_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return nil
		}
		job.Status = "running"
		job.LeaseToken = token
		job.LeaseUntil = &until
		job.UpdatedAt = now
		claimed = &job
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}
func (q *Queue) transition(ctx context.Context, id, token string, updates map[string]any) error {
	if !identity.MatchString(id) || !identity.MatchString(token) {
		return ErrInvalid
	}
	updates["updated_at"] = q.now()
	result := q.db.WithContext(ctx).Model(&Job{}).Where("id = ? AND status = ? AND lease_token = ? AND lease_until > ?", id, "running", token, q.now()).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrConflict
	}
	return nil
}

// CheckpointExternal is persisted immediately after an upstream task ID is known.
func (q *Queue) CheckpointExternal(ctx context.Context, id, token, stage, externalID string) error {
	if !identity.MatchString(stage) || !externalIdentity.MatchString(externalID) {
		return ErrInvalid
	}
	return q.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txQueue := &Queue{db: tx, now: q.now}
		if err := txQueue.transition(ctx, id, token, map[string]any{"stage": stage, "external_id": externalID}); err != nil {
			return err
		}
		var job Job
		if err := tx.Select("id", "owner").Where("id = ?", id).Take(&job).Error; err != nil {
			return err
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&Event{ID: uuid.NewString(), JobID: id, Owner: job.Owner, Stage: stage, Status: "submitted", ExternalID: externalID, CreatedAt: q.now()}).Error
	})
}

func (q *Queue) History(ctx context.Context, owner, id string) ([]Event, error) {
	if _, err := q.Get(ctx, owner, id); err != nil {
		return nil, err
	}
	var events []Event
	err := q.db.WithContext(ctx).Where("owner = ? AND job_id = ?", owner, id).Order("created_at,id").Find(&events).Error
	if err != nil {
		return nil, err
	}
	var records []HistoryRecord
	if err = q.db.WithContext(ctx).Where("owner = ? AND job_id = ?", owner, id).Order("sequence ASC").Find(&records).Error; err != nil {
		return nil, err
	}
	for _, r := range records {
		if r.Status == replicaEvidence {
			var rec replicaTrackRecord
			if json.Unmarshal([]byte(r.Message), &rec) == nil && rec.Tracking.Validate(len(rec.Indices)) == nil {
				r.Message = rec.description()
			} else {
				r.Message = "商品跟踪记录不可读"
			}
		}
		if r.Status == captionRestored {
			var binding captionBinding
			if json.Unmarshal([]byte(r.Message), &binding) == nil && binding.BarsOnly {
				r.Message = "已恢复原片上下黑边，保留生成原稿"
			} else {
				r.Message = "已按原片时间回填字幕，保留生成原稿"
			}
		}
		if r.Status == imageApproved {
			r.Message = "用户已确认本镜头参考图，视频仍须复核"
		}
		events = append(events, Event{ID: r.ID, JobID: r.JobID, Owner: r.Owner, Stage: r.Stage, Status: r.Status, Message: r.Message, CreatedAt: r.CreatedAt})
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].CreatedAt.Before(events[j].CreatedAt) })
	return events, nil
}
func (q *Queue) Complete(ctx context.Context, id, token string, output json.RawMessage) error {
	if len(output) == 0 || len(output) > 1<<20 || !json.Valid(output) {
		return ErrInvalid
	}
	return q.terminal(ctx, id, token, "completed", "", map[string]any{"status": "completed", "output": string(output), "lease_token": "", "lease_until": nil})
}
func (q *Queue) Fail(ctx context.Context, id, token, message string) error {
	message = strings.TrimSpace(message)
	if message == "" || len(message) > 1000 {
		return ErrInvalid
	}
	lower := strings.ToLower(message)
	if strings.Contains(lower, "http://") || strings.Contains(lower, "https://") || strings.Contains(lower, "bearer ") || strings.Contains(message, "?") {
		message = "任务失败，请联系运营人员核查"
	}
	return q.terminal(ctx, id, token, "failed", message, map[string]any{"status": "failed", "error": message, "lease_token": "", "lease_until": nil})
}

func (q *Queue) terminal(ctx context.Context, id, token, status, message string, updates map[string]any) error {
	return q.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txQueue := &Queue{db: tx, now: q.now}
		if err := txQueue.transition(ctx, id, token, updates); err != nil {
			return err
		}
		var job Job
		if err := tx.Select("id", "owner", "stage").Where("id = ?", id).Take(&job).Error; err != nil {
			return err
		}
		return tx.Create(&HistoryRecord{ID: uuid.NewString(), JobID: id, Owner: job.Owner, Stage: job.Stage, Status: status, Message: message, CreatedAt: q.now()}).Error
	})
}

// Expired jobs are never automatically re-submitted: submission may have
// succeeded upstream before the process died. Operators can reconcile them.
func (q *Queue) RecoverExpired(ctx context.Context) (int64, error) {
	res := q.db.WithContext(ctx).Model(&Job{}).Where("status = ? AND lease_until <= ?", "running", q.now()).Updates(map[string]any{"status": "needs_attention", "error": "任务中断，请先核对上游任务后再重试", "lease_token": "", "lease_until": nil, "updated_at": q.now()})
	return res.RowsAffected, res.Error
}
