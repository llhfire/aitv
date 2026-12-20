package operations

import (
	"encoding/json"
	"infinite-canvas/backend/internal/mediakit"
)

// Does not look up assets or imply access to a paid service.
func registerVideoPlan(r *Registry) {
	r.Register(Op{AssistantCanvas: true, ID: "media.video_plan", Scope: ScopeWorkspaceRead, ReadOnly: true,
		Summary: "创意工作台视频处理参数。空参查看目录，给 action 查看字段，再传 values 生成可导入草稿。不会读取素材、报价或提交任务。",
		Params:  json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"action":{"type":"string"},"values":{"type":"object","additionalProperties":{"type":"string"},"description":"仅限该动作的表单字段。数字和开关也使用字符串。"}}}`),
		Handler: videoPlan})
}

func videoPlan(_ *Context, raw json.RawMessage) (any, error) {
	var a struct {
		Action string            `json:"action"`
		Values map[string]string `json:"values"`
	}
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &a) != nil || json.Unmarshal(raw, &keys) != nil || keys == nil {
		return nil, InvalidArg("invalid_video_plan", "请提供视频处理动作和表单参数")
	}
	for key := range keys {
		if key != "action" && key != "values" {
			return nil, InvalidArg("invalid_video_plan", "只允许 action 和 values")
		}
	}
	if len(keys) == 0 {
		var list []map[string]string
		for _, t := range mediakit.Catalog() {
			list = append(list, map[string]string{"action": t.ID, "group": t.Group, "label": t.Label})
		}
		return list, nil
	}
	t, ok := mediakit.Find(a.Action)
	if !ok {
		return nil, InvalidArg("invalid_video_plan", "未知视频处理动作")
	}
	if a.Values == nil {
		return t, nil
	}
	values, err := mediakit.FormValues(t, a.Values)
	if err != nil {
		return nil, InvalidArg("invalid_video_plan", err.Error())
	}
	return map[string]any{"draft": map[string]any{"action": t.ID, "values": values}, "path": "/studio/tools?media=" + t.ID, "next": "将 draft 导入视频处理表单，由用户选择素材并核对报价。"}, nil
}
