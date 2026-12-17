package operations

import (
	"encoding/json"
	"testing"

	localtask "infinite-canvas/backend/internal/task"
)

type videoHistoryTestDomain struct {
	Domain
	user, canvas, node string
	page, size         int
}

func (d *videoHistoryTestDomain) VideoNodeHistory(user, canvas, node string, page, size int) ([]localtask.VideoHistoryTask, error) {
	d.user, d.canvas, d.node, d.page, d.size = user, canvas, node, page, size
	return []localtask.VideoHistoryTask{{Task: localtask.Summary{ID: "task-1"}}}, nil
}

func TestVideoHistoryOpUsesOwnerAndNodeScope(t *testing.T) {
	domain := &videoHistoryTestDomain{}
	result, err := opVideoTaskHistory(&Context{UserID: "owner", Domain: domain}, json.RawMessage(`{"canvasId":"canvas-1","nodeId":"node-1","page":2,"pageSize":1}`))
	if err != nil || result == nil || domain.user != "owner" || domain.canvas != "canvas-1" || domain.node != "node-1" || domain.page != 2 || domain.size != 1 {
		t.Fatalf("result=%v domain=%+v error=%v", result, domain, err)
	}
	if _, err := opVideoTaskHistory(&Context{UserID: "owner", Domain: domain}, json.RawMessage(`{"canvasId":"canvas-1"}`)); err == nil {
		t.Fatal("missing nodeId must fail")
	}
}
