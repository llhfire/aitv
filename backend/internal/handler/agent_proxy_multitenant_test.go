package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"infinite-canvas/backend/internal/assistantruntime"

	"github.com/gin-gonic/gin"
)

func TestAgentProxyMultiTenantStatusUsesModelSummary(t *testing.T) {
	gin.SetMode(gin.TestMode)
	env := newAssistantTestEnv(t, nil)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"multiTenant":true}`))
	}))
	t.Cleanup(remote.Close)

	host := assistantruntime.New(assistantruntime.Options{
		DataDir:     t.TempDir(),
		RemoteURL:   remote.URL,
		RemoteToken: "remote-token",
		MultiTenant: true,
	})
	var summary map[string]any
	router := gin.New()
	router.Use(RuntimeDependenciesMiddleware(RuntimeDependencies{
		AssistantHost: host,
		AssistantModelSummary: func(context.Context) map[string]any {
			return summary
		},
	}))
	RegisterAgentProxyRoutes(router.Group("/api"), env.service, env.clients, newUISessionStore(), host)

	callStatus := func() map[string]any {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18090/api/assistant/status", nil)
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d %s", rec.Code, rec.Body)
		}
		var envelope struct {
			Code int            `json:"code"`
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		if envelope.Code != 0 {
			t.Fatalf("status envelope = %s", rec.Body)
		}
		return envelope.Data
	}

	summary = map[string]any{"id": "creative-model", "modelId": "creative-model"}
	data := callStatus()
	if available, _ := data["available"].(bool); !available {
		t.Fatalf("expected available with model summary: %#v", data)
	}
	if multi, _ := data["multiTenant"].(bool); !multi {
		t.Fatalf("expected multiTenant flag: %#v", data)
	}
	for _, key := range []string{"model", "hostModel"} {
		got, _ := data[key].(map[string]any)
		if got["id"] != "creative-model" || got["modelId"] != "creative-model" {
			t.Fatalf("%s = %#v", key, data[key])
		}
	}

	summary = nil
	data = callStatus()
	if available, _ := data["available"].(bool); available {
		t.Fatalf("expected unavailable without model summary: %#v", data)
	}
	if data["reason"] != "creative_model_unverified" {
		t.Fatalf("reason = %#v", data["reason"])
	}
	if multi, _ := data["multiTenant"].(bool); !multi {
		t.Fatalf("expected multiTenant flag on unverified response: %#v", data)
	}
}
