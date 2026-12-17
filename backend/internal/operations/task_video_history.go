package operations

import (
	"encoding/json"
	"strings"

	localtask "infinite-canvas/backend/internal/task"
)

type videoHistoryDomain interface {
	VideoNodeHistory(userID, canvasID, nodeID string, page, pageSize int) ([]localtask.VideoHistoryTask, error)
}

func registerVideoTaskHistoryOp(r *Registry) {
	r.Register(Op{AssistantCanvas: true, ID: "task.video_history", Summary: "读取视频节点的生成与取回历史", ReadOnly: true, Scope: ScopeWorkspaceRead,
		Params: json.RawMessage(`{"type":"object","properties":{"canvasId":{"type":"string"},"nodeId":{"type":"string"},"page":{"type":"integer","minimum":1},"pageSize":{"type":"integer","minimum":1,"maximum":100}},"required":["canvasId","nodeId"]}`), Handler: opVideoTaskHistory})
}

func opVideoTaskHistory(ctx *Context, params json.RawMessage) (any, error) {
	var args struct {
		CanvasID string `json:"canvasId"`
		NodeID   string `json:"nodeId"`
		Page     int    `json:"page"`
		PageSize int    `json:"pageSize"`
	}
	if err := decodeParams(params, &args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.CanvasID) == "" || strings.TrimSpace(args.NodeID) == "" {
		return nil, InvalidArg("invalid_params", "canvasId 和 nodeId 必填")
	}
	if args.Page < 1 {
		args.Page = 1
	}
	if args.PageSize < 1 {
		args.PageSize = 20
	}
	if args.PageSize > 100 {
		return nil, InvalidArg("invalid_params", "pageSize 最多为 100")
	}
	reader, ok := ctx.Domain.(videoHistoryDomain)
	if !ok {
		return nil, InvalidArg("unavailable", "视频历史查询不可用")
	}
	rows, err := reader.VideoNodeHistory(ctx.UserID, args.CanvasID, args.NodeID, args.Page, args.PageSize)
	if err != nil {
		return nil, mapDomainError(err)
	}
	return map[string]any{"tasks": rows, "page": args.Page, "hasMore": len(rows) == args.PageSize}, nil
}
