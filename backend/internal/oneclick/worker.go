package oneclick

import (
	"context"
	"errors"
	"sync/atomic"
	"time"
)

// Worker must be started explicitly. This package never starts a worker or
// invokes external providers from initialization or database migration.
type Worker struct {
	Executor *Executor
	running  atomic.Bool
	// Private test-only override. Production stays closed until quote snapshots,
	// explicit confirmation and aggregate budget reservation are implemented.
	allowUnquotedForTests bool
	// Shortens the renewal interval in isolated tests only.
	renewIntervalForTests time.Duration
}

func (w *Worker) Available(ctx context.Context, kind string) error {
	if w == nil || !w.running.Load() {
		return ErrInvalid
	}
	if !w.allowUnquotedForTests {
		if w.Executor == nil || w.Executor.Budget == nil || !validKinds[kind] {
			return ErrInvalid
		}
		provider, ok := w.Executor.Provider.(interface{ Supports(string) bool })
		if !ok {
			return ErrInvalid
		}
		possible := provider.Supports("video_generate")
		switch kind {
		case "mediakit":
			possible = provider.Supports("mediakit")
		case "drama-studio":
			possible = possible || provider.Supports("drama_draft")
		case "ad-skit":
			possible = possible || provider.Supports("skit_draft")
		case "ad-reference":
			possible = provider.Supports("video_edit") || (provider.Supports("voice_generate") && provider.Supports("lip_sync"))
		case "voice-only":
			if !provider.Supports("voice_generate") || w.Executor.Models == nil || w.Executor.Prices == nil {
				return ErrInvalid
			}
			model, err := w.Executor.Models.Resolve(ctx, "voice_generate")
			if err != nil {
				return ErrInvalid
			}
			if specific, ok := w.Executor.Provider.(interface{ SupportsModel(string, string) bool }); ok && !specific.SupportsModel("voice_generate", model.Model) {
				return ErrInvalid
			}
			price, err := w.Executor.Prices.Price(ctx, "voice_generate")
			possible = err == nil && price >= 0
		}
		if !possible {
			return ErrInvalid
		}
		return ctx.Err()
	}
	return w.check(ctx, kind)
}
func (w *Worker) check(ctx context.Context, kind string) error {
	if w == nil || !w.allowUnquotedForTests || w.Executor == nil || !validKinds[kind] || w.Executor.Models == nil || w.Executor.Prices == nil || w.Executor.Provider == nil || w.Executor.Assets == nil || w.Executor.Credits == nil {
		return ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if kind == "drama-studio" && w.Executor.Composer == nil {
		return ErrInvalid
	}
	if kind == "drama-studio" {
		price, err := w.Executor.Prices.Price(ctx, "local_compose")
		if err != nil || price < 0 {
			return ErrInvalid
		}
	}
	supported, ok := w.Executor.Provider.(interface{ Supports(string) bool })
	if !ok {
		return ErrInvalid
	}
	required := map[string][]string{
		"marketing-studio": {"image_generate", "image_edit", "video_generate"},
		"ad-skit":          {"skit_draft", "skit_review", "image_generate", "video_generate"},
		"drama-studio":     {"drama_draft", "drama_review", "drama_rewrite", "image_generate", "video_generate"},
		"ad-reference":     {"video_edit", "general_text", "voice_generate", "lip_sync"},
		"voice-only":       {"voice_generate"},
	}
	for _, stage := range required[kind] {
		if !supported.Supports(stage) {
			return ErrInvalid
		}
		if _, err := w.Executor.Models.Resolve(ctx, stage); err != nil {
			return ErrInvalid
		}
		price, err := w.Executor.Prices.Price(ctx, stage)
		if err != nil || price < 0 {
			return ErrInvalid
		}
	}
	return nil
}
func (w *Worker) RunOnce(ctx context.Context) error {
	if w == nil || w.Executor == nil || w.Executor.Queue == nil || (!w.allowUnquotedForTests && w.Executor.Budget == nil) {
		return ErrInvalid
	}
	var job *Job
	var err error
	if w.allowUnquotedForTests {
		job, err = w.Executor.Queue.Claim(ctx, 30*time.Minute)
	} else {
		job, err = w.Executor.Queue.ClaimQuoted(ctx, 30*time.Minute)
	}
	if err != nil || job == nil {
		return err
	}
	jobCtx, cancelJob := context.WithCancelCause(ctx)
	interval := 5 * time.Minute
	if w.allowUnquotedForTests && w.renewIntervalForTests > 0 {
		interval = w.renewIntervalForTests
	}
	leaseDone := keepLease(jobCtx, cancelJob, w.Executor.Queue, job, 30*time.Minute, interval)
	defer func() { cancelJob(context.Canceled); <-leaseDone }()
	if w.allowUnquotedForTests {
		err = w.check(jobCtx, job.Kind)
	} else {
		err = w.checkJobQuote(jobCtx, job)
	}
	if err != nil {
		if saveErr := w.markAttention(ctx, job, "制作服务配置不可用"); saveErr != nil {
			return errors.Join(err, saveErr)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return nil
	}
	err = w.Executor.RunClaimed(jobCtx, job)
	if err == nil {
		return nil
	}
	if errors.Is(err, errDiagnosticPersistence) {
		return err
	}
	if saveErr := w.markAttention(ctx, job, "任务中断，请先核对状态"); saveErr != nil {
		return errors.Join(err, saveErr)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}

// A handled job error must not stop subsequent work, but only after a durable
// terminal/attention state has been confirmed. Storage failures propagate.
func (w *Worker) markAttention(ctx context.Context, job *Job, message string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	current, err := w.Executor.Queue.Get(ctx, job.Owner, job.ID)
	if err != nil {
		return err
	}
	if current.Status == "completed" || current.Status == "failed" || current.Status == "needs_attention" {
		return nil
	}
	err = w.Executor.Queue.transition(ctx, job.ID, job.LeaseToken, map[string]any{"status": "needs_attention", "error": message, "lease_token": "", "lease_until": nil})
	if err == nil {
		return nil
	}
	// An expired lease cannot be transitioned by a stale worker. Reconcile it
	// without re-submitting and verify that a safe state actually persisted.
	if current.LeaseUntil != nil && !current.LeaseUntil.After(w.Executor.Queue.now()) {
		var recoverErr error
		if w.allowUnquotedForTests {
			_, recoverErr = w.Executor.Queue.RecoverExpired(ctx)
		} else {
			_, recoverErr = w.Executor.Queue.RecoverExpiredQuoted(ctx)
		}
		if recoverErr != nil {
			return errors.Join(err, recoverErr)
		}
		updated, getErr := w.Executor.Queue.Get(ctx, job.Owner, job.ID)
		if getErr == nil && updated.Status == "needs_attention" {
			return nil
		}
		if getErr != nil {
			return errors.Join(err, getErr)
		}
	}
	return err
}
func (w *Worker) Run(ctx context.Context) error {
	if w == nil || w.Executor == nil || w.Executor.Queue == nil || w.Executor.Models == nil || w.Executor.Assets == nil || w.Executor.Credits == nil || w.Executor.Prices == nil || w.Executor.Provider == nil || (!w.allowUnquotedForTests && w.Executor.Budget == nil) {
		return ErrInvalid
	}
	if !w.running.CompareAndSwap(false, true) {
		return ErrConflict
	}
	defer w.running.Store(false)
	var recoveryErr error
	if w.allowUnquotedForTests {
		_, recoveryErr = w.Executor.Queue.RecoverExpired(ctx)
	} else {
		_, recoveryErr = w.Executor.Queue.RecoverExpiredQuoted(ctx)
	}
	if recoveryErr != nil {
		return recoveryErr
	}
	if w.Executor.Budget != nil {
		if _, err := w.Executor.Budget.ReconcileFinalized(ctx, 100); err != nil {
			return err
		}
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	reconcile := time.NewTicker(time.Minute)
	defer reconcile.Stop()
	for {
		if err := w.RunOnce(ctx); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		case <-reconcile.C:
			var err error
			if w.allowUnquotedForTests {
				_, err = w.Executor.Queue.RecoverExpired(ctx)
			} else {
				_, err = w.Executor.Queue.RecoverExpiredQuoted(ctx)
			}
			if err != nil {
				return err
			}
			if w.Executor.Budget != nil {
				if _, err := w.Executor.Budget.ReconcileFinalized(ctx, 100); err != nil {
					return err
				}
			}
		}
	}
}
