package oneclick

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
)

// The inspection request asks for one non-streaming answer. Some compatible
// services omit finish_reason. Never trust an explicitly incomplete answer.
func inspectionChatContent(raw []byte) (string, error) {
	if !unambiguousInspectionValue(json.NewDecoder(bytes.NewReader(raw)), 0, true) {
		return "", inspectionBody
	}
	var response struct {
		Error   json.RawMessage `json:"error"`
		Choices []struct {
			Finish  json.RawMessage `json:"finish_reason"`
			Message struct {
				Content json.RawMessage `json:"content"`
				Refusal *string         `json:"refusal"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(raw, &response) != nil || len(response.Choices) != 1 || len(response.Error) > 0 && string(response.Error) != "null" {
		return "", inspectionBody
	}
	answer := response.Choices[0]
	var reason string
	if len(answer.Finish) > 0 && (json.Unmarshal(answer.Finish, &reason) != nil || reason != "stop") {
		return "", inspectionBody
	}
	if answer.Message.Refusal != nil && *answer.Message.Refusal != "" {
		return "", inspectionBody
	}
	return chatText(answer.Message.Content, true)
}

var errInspectionServiceTimeout = errors.New("复核服务返回超时")

// Transport errors can include endpoints and provider data. Copy only the
// cause class. An unconfirmed request must never trigger a second submission.
func inspectionTransportError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	var timeout net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout() {
		return context.DeadlineExceeded
	}
	return nil
}
