package creativepreview

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"infinite-canvas/backend/internal/creativestudio"
)

// creativeToolChat accepts either text or ordered multimodal content parts.
func (s *Server) creativeToolChat(w http.ResponseWriter, ctx context.Context, resolved creativestudio.RuntimeModel, system string, content any) (string, bool) {
	messages := []any{
		map[string]any{"role": "system", "content": system},
		map[string]any{"role": "user", "content": content},
	}
	payload, err := json.Marshal(map[string]any{"model": resolved.Model, "messages": messages, "stream": false})
	if err != nil {
		previewError(w, http.StatusInternalServerError, "invalid_request", "模型请求组装失败")
		return "", false
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	target := strings.TrimRight(resolved.Endpoint, "/") + "/chat/completions"
	if err := s.canvasRequestJSON(ctx, http.MethodPost, target, resolved.Secret, "application/json", bytes.NewReader(payload), creativeToolMaxModelResponse, &out); err != nil {
		if ctx.Err() != nil {
			previewError(w, http.StatusRequestTimeout, "request_cancelled", "请求已取消")
			return "", false
		}
		previewError(w, http.StatusBadGateway, "model_request_failed", err.Error())
		return "", false
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		previewError(w, http.StatusBadGateway, "model_response_invalid", "模型返回内容为空")
		return "", false
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), true
}
