package api

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

// busyCoreStats reports one busy core of four, with large totals since boot.
type busyCoreStats struct {
	mu    sync.Mutex
	calls int
}

func (b *busyCoreStats) Stats(context.Context, string) (docker.ContainerStats, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls++
	n := uint64(b.calls) //nolint:gosec // small test counter
	return docker.ContainerStats{CPURaw: docker.CPUStatsRaw{
		TotalUsageNanos: 1000 + n*100, SystemUsageNanos: 1_000_000 + n*400, OnlineCPUs: 4,
	}}, nil
}

func TestSampleContainerStatsUsesDeltaNotBootTotals(t *testing.T) {
	t.Setenv(envContainersCPUSampleGap, "1ms")
	si := &busyCoreStats{}
	got := sampleContainerStats(context.Background(), si, []string{"cpu-delta"})
	if p := got["cpu-delta"].CPUPercent; p != 100 {
		t.Fatalf("first read cpu = %v, want 100", p)
	}
	if si.calls != 2 {
		t.Fatalf("calls = %d, want 2 for a container with no previous sample", si.calls)
	}
}

func TestSampleContainerStatsReusesPreviousSample(t *testing.T) {
	t.Setenv(envContainersCPUSampleGap, "1ms")
	si := &busyCoreStats{}
	ids := []string{"cpu-reuse"}
	sampleContainerStats(context.Background(), si, ids)
	time.Sleep(5 * time.Millisecond)
	got := sampleContainerStats(context.Background(), si, ids)
	if p := got["cpu-reuse"].CPUPercent; p != 100 || si.calls != 3 {
		t.Fatalf("cpu = %v after %d calls, want 100 after 3", p, si.calls)
	}
}
