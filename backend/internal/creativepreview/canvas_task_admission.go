package creativepreview

import (
	"context"
	"errors"
	"net/http"
	"time"

	"gorm.io/gorm"
)

// Serialize the operation lookup and insert in this task manager. A repeated
// export must observe the first task even if the initial response is still pending.
func (m *canvasTaskManager) insertTask(ctx context.Context, row *canvasTaskRow) (bool, error) {
	db := m.db.WithContext(ctx)
	if row.ClientOperationID != "" {
		m.createMu.Lock()
		defer m.createMu.Unlock()
		var existing canvasTaskRow
		err := db.Where("user_id = ? AND client_operation_id = ?", row.UserID, row.ClientOperationID).Take(&existing).Error
		if err == nil {
			*row = existing
			return false, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return false, err
		}
	}
	row.ID = newCanvasTaskID()
	row.CreatedAt = time.Now().UTC()
	row.UpdatedAt = row.CreatedAt
	row.Status, row.Stage = "queued", "queued"
	row.OutputsJSON, row.LogsJSON = "[]", "[]"
	row.OutcomeJSON = string(canvasTaskOutcome(row.Status))
	return true, db.Create(row).Error
}

func (s *Server) enqueueCanvasTask(w http.ResponseWriter, r *http.Request, row canvasTaskRow) {
	err := s.submitCanvasTask(r.Context(), &row)
	if errors.Is(err, errOperationConflict) {
		previewError(w, http.StatusConflict, "operation_conflict", "操作编号已用于其他任务")
		return
	}
	if err != nil {
		previewError(w, http.StatusInternalServerError, "task_create_failed", "任务创建失败")
		return
	}
	mediaOK(w, row.view())
}

var errOperationConflict = errors.New("操作编号已用于其他任务")

func (s *Server) submitCanvasTask(ctx context.Context, row *canvasTaskRow) error {
	taskType, projectID := row.Type, row.ProjectID
	created, err := s.tasks.insertTask(ctx, row)
	if err != nil {
		return err
	}
	if !created && (row.Type != taskType || row.ProjectID != projectID) {
		return errOperationConflict
	}
	if created {
		metrics.canvasTasksCreated.Add(1)
		go s.runCanvasTask(row.ID, row.UserID)
	}
	return nil
}
