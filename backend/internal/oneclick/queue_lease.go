package oneclick

import (
	"context"
	"time"
)

// renewLease cannot resurrect an expired lease or extend a different owner's
// claim. A concurrent terminal transition or recovery causes a safe conflict.
func (q *Queue) renewLease(ctx context.Context, owner, id, token string, lease time.Duration) error {
	if q == nil || q.db == nil || !identity.MatchString(owner) || !identity.MatchString(id) || !identity.MatchString(token) || lease <= 0 || lease > time.Hour {
		return ErrInvalid
	}
	now := q.now()
	result := q.db.WithContext(ctx).Model(&Job{}).
		Where("id = ? AND owner = ? AND status = ? AND lease_token = ? AND lease_until > ?", id, owner, "running", token, now).
		UpdateColumn("lease_until", now.Add(lease))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrConflict
	}
	return nil
}

// keepLease cancels all associated provider requests if ownership can no
// longer be established. Failed or ambiguous renewal never resubmits work.
func keepLease(ctx context.Context, cancel context.CancelCauseFunc, q *Queue, job *Job, lease, interval time.Duration) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		timer := time.NewTicker(interval)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				renewCtx, stop := context.WithTimeout(ctx, 30*time.Second)
				err := q.renewLease(renewCtx, job.Owner, job.ID, job.LeaseToken, lease)
				stop()
				if err != nil {
					cancel(err)
					return
				}
			}
		}
	}()
	return done
}
