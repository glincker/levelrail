package alerting

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type pagedAttempts struct {
	all   []store.DeployAttempt
	pages int
}

func (p *pagedAttempts) ListDeployAttempts(context.Context, string) ([]store.DeployAttempt, error) {
	panic("full history read")
}

func (p *pagedAttempts) ListDeployAttemptsPage(_ context.Context, _ string, after *store.DeployAttemptKey, limit int) ([]store.DeployAttempt, error) {
	p.pages++
	start := 0
	if after != nil {
		for i, a := range p.all {
			if a.ID == after.ID {
				start = i + 1
			}
		}
	}
	return p.all[start:min(start+limit, len(p.all))], nil
}

func TestCountDeploysSinceStopsAtWindow(t *testing.T) {
	now := time.Now().UTC()
	src := &pagedAttempts{}
	for i := range 100 {
		status := store.DeployAttemptStatusSucceeded
		if i%5 == 0 {
			status = store.DeployAttemptStatusFailed
		}
		src.all = append(src.all, store.DeployAttempt{ID: time.Duration(i).String(), Status: status, StartedAt: now.Add(-time.Duration(i) * time.Hour)})
	}
	total, failed, err := countDeploysSince(context.Background(), WeeklySources{Attempts: src}, "web", now.Add(-30*time.Hour))
	if err != nil || total != 31 || failed != 7 {
		t.Fatalf("total=%d failed=%d err=%v", total, failed, err)
	}
	if src.pages != 2 {
		t.Fatalf("pages = %d, want 2", src.pages)
	}
}
