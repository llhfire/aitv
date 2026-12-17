package creativepreview

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

func canvasTaskViewOutcome(t *testing.T, view map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(view["outcome"])
	if err != nil {
		t.Fatalf("marshal outcome: %v", err)
	}
	var outcome map[string]any
	if err := json.Unmarshal(raw, &outcome); err != nil {
		t.Fatalf("decode outcome %s: %v", raw, err)
	}
	return outcome
}

func TestCanvasTaskOrphanReconciliationOnStartup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "canvas-tasks.sqlite")
	m, err := openCanvasTaskManager(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	rows := []canvasTaskRow{
		{ID: "orphan-empty", UserID: "user-1", Type: "canvas_video", Status: "running", Stage: "submitting", OutputsJSON: "[]", LogsJSON: "[]", OutcomeJSON: string(canvasTaskOutcome("running")), StartedAt: &now, CreatedAt: now, UpdatedAt: now},
		{ID: "orphan-remote", UserID: "user-1", Type: "canvas_video", Status: "running", Stage: "generating", ExternalTaskID: "remote-vid-123", OutputsJSON: "[]", LogsJSON: "[]", OutcomeJSON: string(canvasTaskOutcome("running")), StartedAt: &now, CreatedAt: now, UpdatedAt: now},
		{ID: "done-ok", UserID: "user-1", Type: "canvas_video", Status: "succeeded", Stage: "succeeded", OutputsJSON: "[]", LogsJSON: "[]", OutcomeJSON: string(canvasTaskOutcome("succeeded")), CreatedAt: now, UpdatedAt: now},
	}
	for _, row := range rows {
		if err := m.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	m.Close()
	reopened, err := openCanvasTaskManager(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	load := func(id string) canvasTaskRow {
		var row canvasTaskRow
		if err := reopened.db.Where("id = ?", id).Take(&row).Error; err != nil {
			t.Fatalf("load %s: %v", id, err)
		}
		return row
	}

	empty := load("orphan-empty")
	if empty.Status != "failed" || empty.Stage != "interrupted" || empty.ErrorCode != "server_restarted" || empty.CompletedAt == nil {
		t.Fatalf("orphan without upstream id = %#v", empty)
	}
	emptyOutcome := canvasTaskViewOutcome(t, empty.view())
	if emptyOutcome["phase"] != "failed" || emptyOutcome["regenerate"] != "allowed" {
		t.Fatalf("orphan without upstream id outcome = %#v", emptyOutcome)
	}
	if _, present := empty.view()["providerRequestId"]; present {
		t.Fatalf("orphan without upstream id unexpectedly exposed providerRequestId: %#v", empty.view())
	}

	remote := load("orphan-remote")
	if remote.Status != "failed" || remote.Stage != "recovery_stopped" || remote.ErrorCode != "delivery_paused" || remote.CompletedAt == nil {
		t.Fatalf("orphan with upstream id = %#v", remote)
	}
	remoteView := remote.view()
	remoteOutcome := canvasTaskViewOutcome(t, remoteView)
	if remoteOutcome["phase"] != "retrievable" || remoteOutcome["regenerate"] != "blocked" || remoteOutcome["reason"] != "provider_result_pending" {
		t.Fatalf("orphan with upstream id outcome = %#v", remoteOutcome)
	}
	if remoteView["providerRequestId"] != "remote-vid-123" {
		t.Fatalf("orphan with upstream id providerRequestId = %#v", remoteView["providerRequestId"])
	}

	done := load("done-ok")
	if done.Status != "succeeded" {
		t.Fatalf("succeeded row was modified: %#v", done)
	}
	if outcome := canvasTaskViewOutcome(t, done.view()); outcome["phase"] != "ready" {
		t.Fatalf("succeeded row outcome = %#v", outcome)
	}
}

func TestCanvasTaskRecoverResumesUpstreamVideoWithoutResubmitting(t *testing.T) {
	f := newCanvasTaskFixture(t)
	f.verifyStage("video_generate", canvasTaskVideoModel, f.upstream.url+"/v1", canvasTaskVideoKey)
	now := time.Now().UTC()
	row := canvasTaskRow{
		ID: newCanvasTaskID(), UserID: f.a.ID, ProjectID: "canvas-recover", NodeID: "node-recover",
		Type: "canvas_video", Status: "running", Stage: "generating", ExternalTaskID: "remote-vid-recover-1",
		OutputsJSON: "[]", LogsJSON: "[]", OutcomeJSON: string(canvasTaskOutcome("running")),
		StartedAt: &now, CreatedAt: now, UpdatedAt: now,
	}
	if err := f.server.tasks.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	f.server.tasks.Close()
	reopened, err := openCanvasTaskManager(f.tasksPath)
	if err != nil {
		t.Fatal(err)
	}
	reopened.mu.Lock()
	reopened.pollInterval = 10 * time.Millisecond
	reopened.retryBackoff = 10 * time.Millisecond
	reopened.mu.Unlock()
	f.server.tasks = reopened

	reconciledRec := f.request(http.MethodGet, "/api/tasks/"+row.ID, f.at, f.a.ID, nil)
	if reconciledRec.Code != http.StatusOK {
		t.Fatalf("reconciled task read: %d %s", reconciledRec.Code, reconciledRec.Body)
	}
	reconciled := decodeCanvasTaskData(t, reconciledRec)
	if reconciled["status"] != "failed" || reconciled["stage"] != "recovery_stopped" {
		t.Fatalf("reconciled task = %#v", reconciled)
	}
	if raw, _ := json.Marshal(reconciled["outcome"]); !json.Valid(raw) {
		t.Fatalf("reconciled outcome invalid: %#v", reconciled["outcome"])
	}
	if outcome, _ := reconciled["outcome"].(map[string]any); outcome["phase"] != "retrievable" || outcome["regenerate"] != "blocked" {
		t.Fatalf("reconciled outcome = %#v", reconciled["outcome"])
	}

	if foreign := f.request(http.MethodPost, "/api/tasks/"+row.ID+"/recover", f.bt, f.b.ID, nil); foreign.Code != http.StatusNotFound {
		t.Fatalf("foreign recover: %d %s", foreign.Code, foreign.Body)
	}

	recoverRec := f.request(http.MethodPost, "/api/tasks/"+row.ID+"/recover", f.at, f.a.ID, nil)
	if recoverRec.Code != http.StatusOK {
		t.Fatalf("recover task: %d %s", recoverRec.Code, recoverRec.Body)
	}
	resumed := decodeCanvasTaskData(t, recoverRec)
	if resumed["status"] != "running" || resumed["stage"] != "polling" {
		t.Fatalf("recover response = %#v", resumed)
	}

	final := f.waitTerminal(f.at, f.a.ID, row.ID)
	if final["status"] != "succeeded" || final["resultState"] != "READY" {
		t.Fatalf("recovered task = %#v", final)
	}
	if outcome, _ := final["outcome"].(map[string]any); outcome["phase"] != "ready" {
		t.Fatalf("recovered task outcome = %#v", final["outcome"])
	}
	resourceID := canvasTaskResourceID(t, final, "video")
	outputs, _ := final["outputs"].([]any)
	firstOutput, _ := outputs[0].(map[string]any)
	if firstOutput["materializedAssetId"] != "creative-res-"+resourceID {
		t.Fatalf("materializedAssetId = %#v, want creative-res-%s", firstOutput["materializedAssetId"], resourceID)
	}
	f.assertResourceBytes(resourceID, canvasTaskVideoBytes)

	calls := f.upstream.callsSnapshot()
	if submits := canvasTaskCallsByPath(calls, http.MethodPost, "/v1/contents/generations/tasks"); len(submits) != 0 {
		t.Fatalf("recover resubmitted upstream task: %d submissions", len(submits))
	}
	polls := 0
	for _, call := range calls {
		if call.Method == http.MethodGet && call.Path == "/v1/contents/generations/tasks/remote-vid-recover-1" {
			polls++
		}
	}
	if polls < 1 {
		t.Fatalf("recover did not poll existing upstream task: %d polls", polls)
	}
}
