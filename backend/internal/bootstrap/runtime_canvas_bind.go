package bootstrap

import (
	"encoding/json"
	"errors"

	"infinite-canvas/backend/internal/canvas"
)

var errCanvasServiceUnavailable = errors.New("画布服务不可用")

func (r *Runtime) canvasService() (*canvas.Service, error) {
	if r == nil || r.service == nil {
		return nil, errCanvasServiceUnavailable
	}
	svc := r.service.CanvasService()
	if svc == nil {
		return nil, errCanvasServiceUnavailable
	}
	return svc, nil
}

// BindCanvasTaskOutput writes a finished task output onto an existing canvas
// node through the runtime's canvas domain service.
func (r *Runtime) BindCanvasTaskOutput(userID string, patch canvas.TaskOutputBind) (canvas.TaskOutputBindResult, error) {
	svc, err := r.canvasService()
	if err != nil {
		return canvas.TaskOutputBindResult{}, err
	}
	return svc.BindTaskOutputToExistingNode(userID, patch)
}

// UserCanvasProject returns the owner's canvas document JSON.
func (r *Runtime) UserCanvasProject(userID, canvasID string) (json.RawMessage, error) {
	svc, err := r.canvasService()
	if err != nil {
		return nil, err
	}
	return svc.UserCanvasProject(userID, canvasID)
}
