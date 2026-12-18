package creativepreview

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/oneclick"
)

type adminTaskActionRequest struct {
	Reason string `json:"reason"`
}

func (s *Server) handleAdminTaskAction(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, source, id, action string) {
	var payload adminTaskActionRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	reason, ok := validAdminReason(payload.Reason)
	if !ok {
		writeAdminDomainError(w, creativestudio.ErrInvalid)
		return
	}
	if action != "recover" && action != "cancel" && action != "retry" {
		writeAdminDomainError(w, creativestudio.ErrInvalid)
		return
	}
	if strings.TrimSpace(id) == "" || len(id) > 128 {
		writeAdminDomainError(w, creativestudio.ErrInvalid)
		return
	}
	id = strings.TrimSpace(id)
	var err error
	var followup func()
	switch source {
	case "canvas", "commerce":
		followup, err = s.adminCanvasTaskAction(r.Context(), actor.ID, source, id, action, reason)
	case "oneclick":
		err = s.adminOneclickTaskAction(r.Context(), actor.ID, id, action, reason)
	default:
		adminNotFound(w)
		return
	}
	if err != nil {
		s.writeAdminTaskActionError(w, err)
		return
	}
	item, err := s.adminTaskItemByID(r.Context(), source, id)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, *item)
	if followup != nil {
		followup()
	}
}

func (s *Server) writeAdminTaskActionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errAdminTaskBudgetInflight):
		previewError(w, http.StatusConflict, "budget_inflight", "任务存在正在执行的上游步骤，暂无法取消，请稍后重试")
	case errors.Is(err, errAdminTaskInvalidState):
		previewError(w, http.StatusConflict, "invalid_task_state", "当前任务状态不支持该操作")
	default:
		writeAdminDomainError(w, err)
	}
}

var errAdminTaskInvalidState = errors.New("admin_task_invalid_state")

func (s *Server) adminTaskAuditError(ctx context.Context, actorID, targetID, action, detail string) error {
	if err := writeAdminAudit(ctx, s, actorID, targetID, action, detail); err != nil {
		return err
	}
	return nil
}

func (s *Server) adminCanvasRowSource(ctx context.Context, row *canvasTaskRow) string {
	if row == nil {
		return ""
	}
	if row.ProjectID != "" {
		db := s.store.DB()
		if db != nil && db.Migrator().HasTable("commerce_projects") {
			var count int64
			if err := db.WithContext(ctx).Table("commerce_projects").Where("id = ?", row.ProjectID).Count(&count).Error; err == nil && count > 0 {
				return "commerce"
			}
		}
	}
	if strings.Contains(row.ClientContextJSON, `"commerceProjectId"`) {
		return "commerce"
	}
	return "canvas"
}

func (s *Server) adminCanvasTaskAction(ctx context.Context, actorID, source, id, action, reason string) (func(), error) {
	if s.tasks == nil || s.tasks.db == nil {
		return nil, creativestudio.ErrNotFound
	}
	var row canvasTaskRow
	if err := s.tasks.db.WithContext(ctx).Where("id = ?", id).Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, creativestudio.ErrNotFound
		}
		return nil, err
	}
	if s.adminCanvasRowSource(ctx, &row) != source {
		return nil, creativestudio.ErrNotFound
	}
	now := time.Now().UTC()
	switch action {
	case "recover":
		if row.Type != "canvas_video" || strings.TrimSpace(row.ExternalTaskID) == "" || row.Status != "failed" {
			return nil, errAdminTaskInvalidState
		}
		res := s.tasks.db.WithContext(ctx).Model(&canvasTaskRow{}).
			Where("id = ? AND status = ?", id, "failed").
			Updates(map[string]any{
				"status": "running", "stage": "polling", "error": "", "error_code": "",
				"outcome_json": string(canvasTaskOutcome("running")), "completed_at": nil, "updated_at": now,
			})
		if res.Error != nil {
			return nil, res.Error
		}
		if res.RowsAffected != 1 {
			return nil, errAdminTaskInvalidState
		}
		detail := reason
		if detail == "" {
			detail = "recover"
		}
		if err := s.adminTaskAuditError(ctx, actorID, id, "admin_task_recover", detail); err != nil {
			return nil, err
		}
		return func() { go s.resumeCanvasVideoTask(row.ID, row.UserID) }, nil
	case "cancel":
		if row.Status != "queued" && row.Status != "running" {
			return nil, errAdminTaskInvalidState
		}
		s.tasks.cancel(id)
		res := s.tasks.db.WithContext(ctx).Model(&canvasTaskRow{}).
			Where("id = ? AND status IN ?", id, []string{"queued", "running"}).
			Updates(map[string]any{
				"status": "cancelled", "stage": "cancelled", "error": "任务已取消",
				"outcome_json": string(canvasTaskOutcome("cancelled")), "completed_at": now, "updated_at": now,
			})
		if res.Error != nil {
			return nil, res.Error
		}
		if res.RowsAffected != 1 {
			return nil, errAdminTaskInvalidState
		}
		detail := reason
		if detail == "" {
			detail = "cancel"
		}
		if err := s.adminTaskAuditError(ctx, actorID, id, "admin_task_cancel", detail); err != nil {
			return nil, err
		}
		return nil, nil
	case "retry":
		if row.Status != "failed" && row.Status != "cancelled" {
			return nil, errAdminTaskInvalidState
		}
		res := s.tasks.db.WithContext(ctx).Model(&canvasTaskRow{}).
			Where("id = ? AND status IN ?", id, []string{"failed", "cancelled"}).
			Updates(map[string]any{
				"status": "queued", "stage": "queued", "progress": 0, "attempts": gorm.Expr("attempts + 1"),
				"external_task_id": "", "error": "", "error_code": "", "result_json": "",
				"outputs_json": "[]", "result_state": "", "text_draft": "", "outcome_json": "",
				"started_at": now, "completed_at": nil, "updated_at": now,
			})
		if res.Error != nil {
			return nil, res.Error
		}
		if res.RowsAffected != 1 {
			return nil, errAdminTaskInvalidState
		}
		detail := reason
		if detail == "" {
			detail = "retry"
		}
		if err := s.adminTaskAuditError(ctx, actorID, id, "admin_task_retry", detail); err != nil {
			return nil, err
		}
		return func() { go s.runCanvasTask(row.ID, row.UserID) }, nil
	default:
		return nil, creativestudio.ErrInvalid
	}
}

func (s *Server) adminOneclickTaskAction(ctx context.Context, actorID, id, action, reason string) error {
	db := s.store.DB()
	if db == nil || !db.Migrator().HasTable("creative_oneclick_jobs") {
		return creativestudio.ErrNotFound
	}
	now := time.Now().UTC()
	auditID, err := randomHex()
	if err != nil {
		return err
	}
	detail := reason
	if detail == "" {
		detail = action
	}
	if action == "recover" {
		var job oneclick.Job
		if err := db.WithContext(ctx).Where("id = ?", id).Take(&job).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return creativestudio.ErrNotFound
			}
			return err
		}
		return errAdminTaskInvalidState
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var job oneclick.Job
		if err := tx.Where("id = ?", id).Take(&job).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return creativestudio.ErrNotFound
			}
			return err
		}
		if action == "cancel" {
			if job.Status != "queued" && job.Status != "running" {
				return errAdminTaskInvalidState
			}
			var quotes []oneclick.BudgetQuote
			if err := tx.Where("job_id = ? AND status = ?", job.ID, "reserved").Find(&quotes).Error; err != nil {
				return err
			}
			type refundPlan struct {
				quote  oneclick.BudgetQuote
				refund int64
			}
			plans := make([]refundPlan, 0, len(quotes))
			for _, quote := range quotes {
				var lines []oneclick.BudgetLine
				if err := tx.Where("quote_id = ?", quote.ID).Find(&lines).Error; err != nil {
					return err
				}
				var refund int64
				for _, line := range lines {
					switch line.Status {
					case "inflight":
						return errAdminTaskBudgetInflight
					case "pending", "refunded":
						refund += line.Price
					case "committed":
					default:
						return creativestudio.ErrConflict
					}
				}
				if refund < 0 || refund > quote.Total {
					return creativestudio.ErrConflict
				}
				plans = append(plans, refundPlan{quote: quote, refund: refund})
			}
			var totalRefund int64
			for _, plan := range plans {
				res := tx.Model(&oneclick.BudgetQuote{}).
					Where("id = ? AND owner = ? AND status = ?", plan.quote.ID, plan.quote.Owner, "reserved").
					Updates(map[string]any{"status": "settled", "updated_at": now})
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected != 1 {
					return creativestudio.ErrConflict
				}
				if plan.refund > 0 {
					updated := tx.Model(&creativestudio.Account{}).
						Where("id = ? AND credits <= ?", plan.quote.Owner, int64(math.MaxInt64)-plan.refund).
						UpdateColumn("credits", gorm.Expr("credits + ?", plan.refund))
					if updated.Error != nil {
						return updated.Error
					}
					if updated.RowsAffected != 1 {
						return creativestudio.ErrConflict
					}
					if err := tx.Create(&creativestudio.Ledger{
						ID: "budget-refund:" + plan.quote.ID, AccountID: plan.quote.Owner,
						ActorID: "system", Delta: plan.refund, Reason: "generation_budget_refund", CreatedAt: now,
					}).Error; err != nil {
						return err
					}
					totalRefund += plan.refund
				}
			}
			errorMessage := strings.TrimSpace(reason)
			if errorMessage == "" {
				errorMessage = "管理员取消任务"
			}
			res := tx.Model(&oneclick.Job{}).
				Where("id = ? AND status IN ?", job.ID, []string{"queued", "running"}).
				Updates(map[string]any{
					"status": "cancelled", "error": errorMessage, "lease_token": "", "lease_until": nil, "updated_at": now,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return errAdminTaskInvalidState
			}
			auditDetail := detail
			if totalRefund > 0 {
				auditDetail = fmt.Sprintf("%s;refund=%d", detail, totalRefund)
			}
			return tx.Create(&creativestudio.Audit{
				ID: auditID, ActorID: actorID, TargetID: job.ID, Action: "admin_task_cancel",
				Detail: auditDetail, CreatedAt: now,
			}).Error
		}
		if job.Status != "failed" && job.Status != "needs_attention" && job.Status != "cancelled" {
			return errAdminTaskInvalidState
		}
		res := tx.Model(&oneclick.Job{}).
			Where("id = ? AND status IN ?", job.ID, []string{"failed", "needs_attention", "cancelled"}).
			Updates(map[string]any{
				"status": "queued", "error": "", "lease_token": "", "lease_until": nil, "updated_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errAdminTaskInvalidState
		}
		return tx.Create(&creativestudio.Audit{
			ID: auditID, ActorID: actorID, TargetID: job.ID, Action: "admin_task_retry",
			Detail: detail, CreatedAt: now,
		}).Error
	})
}
