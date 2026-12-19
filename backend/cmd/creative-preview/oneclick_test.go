package main

import (
	"context"
	"errors"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/referencestorage"
	"infinite-canvas/backend/internal/tosassets"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type disabledObjectBackend struct{}

func (disabledObjectBackend) Put(context.Context, string, string) (referencestorage.OwnedObject, error) {
	return referencestorage.OwnedObject{}, errors.New("unexpected upload")
}
func (disabledObjectBackend) SignedRead(context.Context, string, string) (string, error) {
	return "", errors.New("unexpected signing")
}
func TestPreviewWorkerDoesNotAcceptJobsWithoutVerifiedModels(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(root, "account.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	accounts := creativestudio.NewStore(db)
	if err = accounts.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	secret := "fixture-worker-login-secret"
	if err = accounts.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	token, user, err := accounts.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(root, "temp")
	if err = os.Mkdir(temp, 0700); err != nil {
		t.Fatal(err)
	}
	objects, err := tosassets.New(db, disabledObjectBackend{}, temp)
	if err != nil {
		t.Fatal(err)
	}
	worker, handler, _, err := setupOneClick(db, accounts, objects, root, "http://workbench.localhost:8900")
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- worker.Run(runCtx) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(2 * time.Second)
	for worker.Available(ctx, "ad-skit") != nil && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if worker.Available(ctx, "ad-skit") != nil {
		t.Fatal("worker did not start")
	}
	request := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://workbench.localhost:8900"+path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: "creative_session", Value: token})
		r.Header.Set("Origin", "http://workbench.localhost:8900")
		r.Header.Set("X-Creative-Workspace-Id", user.ID)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if r := request("GET", "/api/oneclick/jobs", ""); r.Code != 200 {
		t.Fatalf("list %d", r.Code)
	}
	if r := request("POST", "/api/oneclick/jobs", `{"kind":"ad-skit","input":{"mode":"script","text":"test"}}`); r.Code != 409 {
		t.Fatalf("unverified task accepted: %d", r.Code)
	}
	if r := request("POST", "/api/oneclick/jobs/quotes", `{"kind":"ad-skit","input":{"mode":"script","text":"test"}}`); r.Code != 400 {
		t.Fatalf("unverified models produced quote: %d", r.Code)
	}
}
