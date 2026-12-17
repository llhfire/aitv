package oneclick

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

type parallelShotProvider struct {
	mu           sync.Mutex
	active, peak int
	started      map[string]int
	barrier      chan struct{}
	fail         bool
}

type fourShotComposer struct{}

func (fourShotComposer) Compose(_ context.Context, owner, _ string, shots []string, _ string) (string, error) {
	if owner != "user-a" || len(shots) != 4 {
		return "", errors.New("wrong composition")
	}
	for i, shot := range shots {
		if shot != fmt.Sprintf("resource-shot-%d", i) {
			return "", errors.New("shot order changed")
		}
	}
	return "composed-video", nil
}

func (*parallelShotProvider) Supports(string) bool { return true }
func (p *parallelShotProvider) Submit(_ context.Context, r StageRequest) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.started[r.Step]++
	return "remote-" + r.Step, nil
}
func (p *parallelShotProvider) Await(ctx context.Context, r StageRequest, _ string) (string, error) {
	p.mu.Lock()
	p.active++
	if p.active > p.peak {
		p.peak = p.active
	}
	if p.active == 3 {
		select {
		case <-p.barrier:
		default:
			close(p.barrier)
		}
	}
	p.mu.Unlock()
	select {
	case <-p.barrier:
	case <-time.After(3 * time.Second):
		return "", errors.New("parallel barrier timed out")
	case <-ctx.Done():
		return "", ctx.Err()
	}
	p.mu.Lock()
	p.active--
	p.mu.Unlock()
	if p.fail && r.Step == "shot-0" {
		return "", ErrDefiniteFailure
	}
	if p.fail && r.Step == "shot-1" {
		return "", errors.New("unknown upstream outcome")
	}
	return "resource-" + r.Step, nil
}

func TestDramaShotConcurrencyAndFailureIsolation(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("failure=%v", fail), func(t *testing.T) {
			input := `{"script":` + dramaFixture("动作") + `,"existing":{"characters":{"hero":"existing-hero"},"scene":"existing-scene"}}`
			e, job, _, _ := setupExecutor(t, "drama-studio", input)
			p := &parallelShotProvider{started: map[string]int{}, barrier: make(chan struct{}), fail: fail}
			e.Provider = p
			e.Composer = fourShotComposer{}
			err := e.RunClaimed(context.Background(), job)
			if fail {
				if !errors.Is(err, ErrSubmissionUncertain) {
					t.Fatalf("expected uncertain outcome, got %v", err)
				}
				if p.started["shot-3"] != 0 {
					t.Fatal("started next batch after failure")
				}
				saved, getErr := e.Queue.Get(context.Background(), job.Owner, job.ID)
				if getErr != nil || saved.Status != "needs_attention" {
					t.Fatalf("wrong status: %+v %v", saved, getErr)
				}
				next, claimErr := e.Queue.Claim(context.Background(), time.Minute)
				if claimErr != nil || next != nil {
					t.Fatal("uncertain task was automatically resubmitted")
				}
				var steps []Step
				if err := e.Queue.db.Where("job_id = ? AND owner = ?", job.ID, job.Owner).Find(&steps).Error; err != nil {
					t.Fatal(err)
				}
				statuses := map[string]string{}
				for _, step := range steps {
					statuses[step.Name] = step.Status
				}
				if statuses["shot-0"] != "failed" || statuses["shot-1"] != "submitted" || statuses["shot-2"] != "ready" {
					t.Fatalf("failed to preserve per-shot recovery state: %+v", statuses)
				}
			} else if err != nil {
				var steps []Step
				e.Queue.db.Find(&steps)
				t.Fatalf("%v; steps=%+v started=%+v", err, steps, p.started)
			}
			if p.peak != 3 {
				t.Fatalf("expected bounded concurrency of 3, got %d", p.peak)
			}
			for step, count := range p.started {
				if !strings.HasPrefix(step, "shot-") || count != 1 {
					t.Fatalf("unexpected duplicate %s: %d", step, count)
				}
			}
		})
	}
}
