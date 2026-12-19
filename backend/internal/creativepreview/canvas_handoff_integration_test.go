package creativepreview

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/oneclick"
)

type handoffTestMedia struct{ fakeMedia }

func (f *handoffTestMedia) VerifyOwned(_ context.Context, owner string, ids []string) error {
	for _, id := range ids {
		if owner != f.owner || id != "res-a" {
			return fmt.Errorf("missing")
		}
	}
	return nil
}
func (f *handoffTestMedia) OpenRange(_ context.Context, owner, id, _ string) (*model.Resource, io.ReadCloser, int, int64, string, error) {
	if owner != f.owner || id != "res-a" {
		return nil, nil, 0, 0, "", fmt.Errorf("missing")
	}
	return &model.Resource{ID: id, UserID: owner, Kind: "video", Status: "ready", MimeType: "video/mp4"}, io.NopCloser(bytes.NewReader(f.data)), 200, int64(len(f.data)), "", nil
}

func (f *handoffTestMedia) LookupResource(_ context.Context, owner, id string) (*model.Resource, error) {
	if owner != f.owner || id != "res-a" {
		return nil, fmt.Errorf("missing")
	}
	return &model.Resource{ID: id, UserID: owner, Kind: "video", Status: "ready", MimeType: "video/mp4", Size: 100}, nil
}

func TestCanvasVideoHandoffRoutesPreserveOwnerAndDocuments(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(root, "accounts.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	store := creativestudio.NewStore(db)
	if err = store.Migrate(); err != nil {
		t.Fatal(err)
	}
	const secret = "integration-example-2026"
	if err = store.BootstrapAdmin(ctx, "owner@example.test", secret); err != nil {
		t.Fatal(err)
	}
	at, a, err := store.Login(ctx, "owner@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.CreateAccount(ctx, a.ID, "other@example.test", secret); err != nil {
		t.Fatal(err)
	}
	bt, b, err := store.Login(ctx, "other@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "http://localhost:8897"
	s, err := Open(ctx, store, origin, filepath.Join(root, "canvas"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(ctx)
	media := &handoffTestMedia{fakeMedia: fakeMedia{owner: a.ID, data: []byte("synthetic-video-fixture")}}
	s.legacy = &legacyCatalog{signer: media}
	queue, err := oneclick.New(db)
	if err != nil {
		t.Fatal(err)
	}
	job := oneclick.Job{ID: "completed-job", Owner: a.ID, Key: "fixture-key", Kind: "ad-skit", Input: "{}", InputHash: "fixture", Status: "completed", Output: `{"videoResourceId":"res-a"}`, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err = db.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	h, err := oneclick.HTTPHandler(queue, func(r *http.Request) (string, error) {
		account, e := store.AuthenticateRequest(r)
		if e != nil {
			return "", e
		}
		return account.ID, nil
	}, media, origin, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.MountOneClick(h); err != nil {
		t.Fatal(err)
	}
	// Exercise the same public login endpoint used by the workspace.
	login := func(username string) string {
		b, _ := json.Marshal(map[string]string{"username": username, "secret": secret})
		r := httptest.NewRequest("POST", origin+"/creative-auth/login", bytes.NewReader(b))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("http login: %d", w.Code)
		}
		for _, c := range w.Result().Cookies() {
			if c.Name == "creative_session" {
				return c.Value
			}
		}
		t.Fatal("missing session cookie")
		return ""
	}
	at = login("owner@example.test")
	bt = login("other@example.test")
	request := func(method, path, token, owner string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var data bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&data).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequest(method, origin+path, &data)
		r.RemoteAddr = "127.0.0.1:1234"
		r.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		r.Header.Set("X-Creative-Workspace-Id", owner)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	if w := request("GET", "/api/oneclick/jobs/completed-job", at, a.ID, nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"videoResourceId":"res-a"`) {
		t.Fatalf("owner task result: %d", w.Code)
	}
	if w := request("GET", "/api/oneclick/jobs/completed-job", bt, b.ID, nil); w.Code != 404 {
		t.Fatalf("foreign task result: %d", w.Code)
	}
	if w := request("GET", "/api/resources/res-a/file", at, a.ID, nil); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), media.data) {
		t.Fatal("video bytes before handoff differ")
	}
	if w := request("GET", "/api/resources/res-a/file", bt, b.ID, nil); w.Code != 404 {
		t.Fatal("foreign video accessible")
	}
	if w := request("GET", "/api/resources/res-a", at, a.ID, nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"kind":"video"`) {
		t.Fatalf("owner resource %d %s", w.Code, w.Body)
	}
	if w := request("GET", "/api/resources/res-a", bt, b.ID, nil); w.Code != 404 {
		t.Fatalf("foreign resource %d", w.Code)
	}
	for _, id := range []string{"existing-canvas", "handoff-canvas"} {
		body := map[string]any{"project": map[string]any{"id": id, "title": id, "revision": 0, "nodes": []any{}, "connections": []any{}}}
		if w := request("PUT", "/api/canvas-projects/"+id, at, a.ID, body); w.Code != 200 {
			t.Fatalf("create %s: %d %s", id, w.Code, w.Body)
		}
	}
	if w := request("GET", "/api/canvas-projects?page=1&pageSize=50&sort=updated", at, a.ID, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "existing-canvas") {
		t.Fatalf("canvas selector list %d", w.Code)
	}
	if w := request("GET", "/api/canvas-projects?page=1&pageSize=50&sort=updated", bt, b.ID, nil); w.Code != 200 || strings.Contains(w.Body.String(), "existing-canvas") {
		t.Fatal("foreign canvas exposed in selector")
	}
	node := map[string]any{"id": "video-handoff", "type": "video", "title": "生成视频", "position": map[string]int{"x": 0, "y": 0}, "width": 360, "height": 640, "metadata": map[string]any{"content": "/api/resources/res-a/file", "storageKey": "resource:res-a", "mimeType": "video/mp4", "status": "success"}}
	patch := map[string]any{"opId": "handoff-operation", "params": map[string]any{"canvasId": "handoff-canvas", "baseRevision": 1, "upsertNodes": []any{node}}}
	if w := request("POST", "/api/ops/canvas.document.patch", bt, b.ID, patch); w.Code == 200 {
		t.Fatal("foreign canvas patch accepted")
	}
	if w := request("POST", "/api/ops/canvas.document.patch", at, a.ID, patch); w.Code != 200 {
		t.Fatalf("owner patch %d %s", w.Code, w.Body)
	}
	if w := request("GET", "/api/canvas-projects/handoff-canvas", at, a.ID, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "resource:res-a") {
		t.Fatalf("new canvas missing node %d %s", w.Code, w.Body)
	}
	if w := request("GET", "/api/canvas-projects/handoff-canvas", bt, b.ID, nil); w.Code != 404 {
		t.Fatalf("foreign canvas exposed %d", w.Code)
	}
	if w := request("GET", "/api/canvas-projects/existing-canvas", at, a.ID, nil); w.Code != 200 || strings.Contains(w.Body.String(), "video-handoff") || !strings.Contains(w.Body.String(), "existing-canvas") {
		t.Fatalf("existing canvas changed %d %s", w.Code, w.Body)
	}
	// Existing-canvas handoff appends after prior edits; it never sends a blank
	// document. A concurrent edit with an old revision must not erase nodes.
	original := map[string]any{"id": "original-node", "type": "text", "title": "existing", "position": map[string]int{"x": 30, "y": 30}, "width": 300, "height": 200, "metadata": map[string]any{"content": "keep-original"}}
	addOriginal := map[string]any{"opId": "add-original", "params": map[string]any{"canvasId": "existing-canvas", "baseRevision": 1, "upsertNodes": []any{original}}}
	if w := request("POST", "/api/ops/canvas.document.patch", at, a.ID, addOriginal); w.Code != 200 {
		t.Fatalf("original patch: %d %s", w.Code, w.Body)
	}
	existingPatch := map[string]any{"opId": "handoff-existing", "params": map[string]any{"canvasId": "existing-canvas", "baseRevision": 2, "upsertNodes": []any{node}}}
	if w := request("POST", "/api/ops/canvas.document.patch", bt, b.ID, existingPatch); w.Code == 200 {
		t.Fatal("foreign existing-canvas write accepted")
	}
	if w := request("POST", "/api/ops/canvas.document.patch", at, a.ID, existingPatch); w.Code != 200 {
		t.Fatalf("existing handoff patch: %d %s", w.Code, w.Body)
	}
	if w := request("POST", "/api/ops/canvas.document.patch", at, a.ID, existingPatch); w.Code != 200 {
		t.Fatalf("handoff retry: %d %s", w.Code, w.Body)
	}
	concurrent := map[string]any{"id": "concurrent-node", "type": "text", "title": "concurrent", "position": map[string]int{"x": 80, "y": 80}, "width": 300, "height": 200, "metadata": map[string]any{"content": "concurrent-content"}}
	stale := map[string]any{"opId": "parallel-stale-edit", "params": map[string]any{"canvasId": "existing-canvas", "baseRevision": 2, "upsertNodes": []any{concurrent}}}
	w := request("POST", "/api/ops/canvas.document.patch", at, a.ID, stale)
	if w.Code == 409 {
		latest := request("GET", "/api/canvas-projects/existing-canvas", at, a.ID, nil)
		var body struct {
			Data struct {
				Project struct {
					Revision int64 `json:"revision"`
				} `json:"project"`
			} `json:"data"`
		}
		if latest.Code != 200 || json.Unmarshal(latest.Body.Bytes(), &body) != nil || body.Data.Project.Revision < 1 {
			t.Fatal("cannot load latest canvas for retry")
		}
		stale = map[string]any{"opId": "parallel-retry-edit", "params": map[string]any{"canvasId": "existing-canvas", "baseRevision": body.Data.Project.Revision, "upsertNodes": []any{concurrent}}}
		w = request("POST", "/api/ops/canvas.document.patch", at, a.ID, stale)
	}
	if w.Code != 200 {
		t.Fatalf("concurrent edit or retry failed: %d %s", w.Code, w.Body)
	}
	if w := request("GET", "/api/canvas-projects/existing-canvas", at, a.ID, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "keep-original") || !strings.Contains(w.Body.String(), "resource:res-a") || !strings.Contains(w.Body.String(), "concurrent-content") {
		t.Fatalf("existing content not preserved: %d %s", w.Code, w.Body)
	} else {
		var document any
		if err := json.Unmarshal(w.Body.Bytes(), &document); err != nil {
			t.Fatal(err)
		}
		var count func(any) int
		count = func(v any) int {
			switch x := v.(type) {
			case map[string]any:
				n := 0
				if x["id"] == "video-handoff" {
					n++
				}
				for _, child := range x {
					n += count(child)
				}
				return n
			case []any:
				n := 0
				for _, child := range x {
					n += count(child)
				}
				return n
			}
			return 0
		}
		if got := count(document); got != 1 {
			t.Fatalf("retry created %d video nodes", got)
		}
	}
	if w := request("GET", "/api/resources/res-a/file", at, a.ID, nil); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), media.data) {
		t.Fatal("video bytes changed after handoff")
	}
}
