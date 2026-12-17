package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"infinite-canvas/backend/internal/app"
	"infinite-canvas/backend/internal/assistantruntime"
	"infinite-canvas/backend/internal/supporttrace"
)

func newAssistantHost(cfg Config, svc *app.Service, ownerID string) *assistantruntime.Host {
	if cfg.Profile == ProfileServer && cfg.AssistantHostMultiTenant && strings.TrimSpace(cfg.AssistantHostRemoteURL) != "" {
		return assistantruntime.New(assistantruntime.Options{
			DataDir:     cfg.DataDir,
			RemoteURL:   strings.TrimSpace(cfg.AssistantHostRemoteURL),
			RemoteToken: strings.TrimSpace(cfg.AssistantHostRemoteToken),
			MultiTenant: true,
		})
	}
	assistantHostOpts := assistantruntime.OptionsFromService(svc)
	assistantHostOpts.OnLifecycle = func(ev assistantruntime.LifecycleEvent) {
		if traces := svc.SupportTrace(); traces != nil && ev.Reason != "" {
			traces.Event(context.Background(), "assistant.host", supporttrace.Fields{
				UserID: ownerID,
				Reason: ev.Reason,
			})
		}
	}
	return assistantruntime.New(assistantHostOpts)
}

// startAssistantHost 异步拉起内置助手宿主，避免冷启动 Node/杀软扫描耗时阻塞主应用就绪。
func (r *Runtime) startAssistantHost(opsURL string) {
	if r.assistantHost == nil {
		return
	}
	r.assistantStartMu.Lock()
	if !r.closed.Load() {
		assistantCtx, cancelAssistant := context.WithCancel(context.Background())
		assistantDone := make(chan struct{})
		r.assistantStartCancel = cancelAssistant
		r.assistantStartDone = assistantDone
		go func() {
			defer close(assistantDone)
			defer cancelAssistant()
			if err := r.assistantHost.StartContext(assistantCtx, opsURL, r.launchToken); err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("内置创作助手宿主未启动（不影响应用启动）：%v", err)
			}
		}()
	}
	r.assistantStartMu.Unlock()
}

func (r *Runtime) cancelAssistantStartup() chan struct{} {
	r.assistantStartMu.Lock()
	cancel := r.assistantStartCancel
	done := r.assistantStartDone
	r.assistantStartMu.Unlock()
	if cancel != nil {
		cancel()
	}
	return done
}

func (r *Runtime) stopAssistantStartup(ctx context.Context) error {
	done := r.cancelAssistantStartup()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("等待内置创作助手宿主启动退出：%w", ctx.Err())
	}
}
