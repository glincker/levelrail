package telemetry

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

type hungSource struct{ release chan struct{} }

func (s hungSource) Stats(_ context.Context, _, containerID string) (docker.ContainerStats, error) {
	if containerID == "hung" {
		<-s.release // ignores its context on purpose
	}
	return docker.ContainerStats{MemoryUsageBytes: 1}, nil
}

func TestReadStats_HungTargetReturnsAtDeadlineAndKeepsOrder(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	c := NewCollector(hungSource{release}, nil, time.Second, nil)
	c.SetStatsLimits(func() (int, time.Duration) { return 2, 50 * time.Millisecond })
	got := c.readStats(context.Background(), []Target{{ContainerID: "hung"}, {ContainerID: "a"}, {ContainerID: "b"}})
	if got[0].err == nil || got[1].err != nil || got[2].err != nil {
		t.Fatalf("errors = %v, %v, %v", got[0].err, got[1].err, got[2].err)
	}
}
