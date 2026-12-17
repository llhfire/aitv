package bootstrap

import (
	"context"
	"testing"
	"time"
)

func TestOpenServerConfiguresMultiTenantAssistantHost(t *testing.T) {
	rt, err := Open(context.Background(), Config{
		Profile:                  ProfileServer,
		DataDir:                  t.TempDir(),
		ListenAddr:               "127.0.0.1:0",
		AutoMigrate:              true,
		ShutdownTimeout:          5 * time.Second,
		AssistantHostMultiTenant: true,
		AssistantHostRemoteURL:   "  http://127.0.0.1:18500  ",
		AssistantHostRemoteToken: " remote-token ",
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = rt.Close(context.Background()) })
	if rt.assistantHost == nil || !rt.assistantHost.IsMultiTenant() {
		t.Fatalf("assistant host is not multi-tenant: %#v", rt.assistantHost)
	}
	if got := rt.assistantHost.Endpoint(); got != "http://127.0.0.1:18500" {
		t.Fatalf("assistant host endpoint = %q", got)
	}
}

func TestOpenServerDefaultsToLocalAssistantHost(t *testing.T) {
	rt, err := Open(context.Background(), Config{
		Profile:         ProfileServer,
		DataDir:         t.TempDir(),
		ListenAddr:      "127.0.0.1:0",
		AutoMigrate:     true,
		ShutdownTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = rt.Close(context.Background()) })
	if rt.assistantHost == nil || rt.assistantHost.IsMultiTenant() {
		t.Fatalf("default server assistant host should stay local: %#v", rt.assistantHost)
	}
}

func TestServerListenDefaultsToLoopback(t *testing.T) {
	got := (Config{Profile: ProfileServer}).withDefaults()
	if got.ListenAddr != DefaultServerListenAddr {
		t.Fatalf("server default listen = %q", got.ListenAddr)
	}
	if DefaultServerListenAddr != "127.0.0.1:8080" {
		t.Fatalf("loopback default changed: %q", DefaultServerListenAddr)
	}
	explicit := (Config{Profile: ProfileServer, ListenAddr: ":8080"}).withDefaults()
	if explicit.ListenAddr != ":8080" {
		t.Fatalf("explicit server listen = %q", explicit.ListenAddr)
	}
	desktop := (Config{Profile: ProfileDesktop}).withDefaults()
	if desktop.ListenAddr != "127.0.0.1:0" {
		t.Fatalf("desktop default listen = %q", desktop.ListenAddr)
	}
}
