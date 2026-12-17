package bootstrap

import (
	"context"
	"infinite-canvas/backend/internal/mediabackup"
)

func (r *Runtime) startMediaBackup() {
	if r.cfg.Profile == ProfileWeb {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.mediaBackupCancel, r.mediaBackupDone = cancel, make(chan struct{})
	go func() { defer close(r.mediaBackupDone); mediabackup.New(r.cfg.DataDir, r.db).Run(ctx) }()
}

func (r *Runtime) stopMediaBackup(ctx context.Context) {
	if r.mediaBackupCancel == nil {
		return
	}
	r.mediaBackupCancel()
	select {
	case <-r.mediaBackupDone:
	case <-ctx.Done():
	}
}
