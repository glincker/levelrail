package docker

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type gatedStats struct{ running, peak atomic.Int32 }

func (g *gatedStats) Stats(_ context.Context, id string) (ContainerStats, error) {
	n := g.running.Add(1)
	defer g.running.Add(-1)
	for p := g.peak.Load(); n > p; p = g.peak.Load() {
		if g.peak.CompareAndSwap(p, n) {
			break
		}
	}
	time.Sleep(5 * time.Millisecond)
	if id == "bad" {
		return ContainerStats{}, errors.New("gone")
	}
	return ContainerStats{MemoryUsageBytes: uint64(len(id))}, nil
}

func TestStatsManyKeepsOrderWithinLimit(t *testing.T) {
	t.Setenv(envStatsConcurrency, "2")
	si := &gatedStats{}
	got := StatsMany(context.Background(), si, []string{"a", "bad", "ccc", "dddd", "eeeee"})
	for i, want := range []uint64{1, 0, 3, 4, 5} {
		if got[i].Stats.MemoryUsageBytes != want || (got[i].Err != nil) != (i == 1) {
			t.Fatalf("outcome %d = %+v", i, got[i])
		}
	}
	if p := si.peak.Load(); p > 2 {
		t.Fatalf("peak concurrency %d, limit 2", p)
	}
}
