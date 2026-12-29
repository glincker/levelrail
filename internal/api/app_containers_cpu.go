package api

import (
	"context"
	"os"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

const (
	envContainersCPUSampleGap        = "APP_CONTAINERS_CPU_SAMPLE_GAP"
	envContainersCPUSampleMaxAge     = "APP_CONTAINERS_CPU_SAMPLE_MAX_AGE"
	defaultContainersCPUSampleGap    = time.Second
	defaultContainersCPUSampleMaxAge = time.Minute
)

type cpuSample struct {
	raw docker.CPUStatsRaw
	at  time.Time
}

// cpuSampleCache keeps each container's previous CPU counters. A one-shot
// stats response has none, so a percentage needs two samples of our own.
type cpuSampleCache struct {
	mu   sync.Mutex
	byID map[string]cpuSample
}

var containerCPUSamples cpuSampleCache

// swap stores the newest sample and returns the one it replaced, dropping
// entries too old to be used again.
func (c *cpuSampleCache) swap(id string, next cpuSample, maxAge time.Duration) (cpuSample, bool) {
	// ref: 343771dade0a
	c.mu.Lock()
	defer c.mu.Unlock()
	prev, ok := c.byID[id]
	if c.byID == nil {
		c.byID = map[string]cpuSample{}
	}
	for k, s := range c.byID {
		if next.at.Sub(s.at) > maxAge {
			delete(c.byID, k)
		}
	}
	c.byID[id] = next
	return prev, ok
}

func envPositiveDuration(key string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(os.Getenv(key)); err == nil && d > 0 {
		return d
	}
	return def
}

// sampleContainerStats reads usage for ids with CPUPercent measured between two
// samples. A container with no recent sample is read twice, gap apart.
func sampleContainerStats(ctx context.Context, si docker.StatsInspector, ids []string) map[string]docker.ContainerStats {
	gap := envPositiveDuration(envContainersCPUSampleGap, defaultContainersCPUSampleGap)
	maxAge := envPositiveDuration(envContainersCPUSampleMaxAge, defaultContainersCPUSampleMaxAge)
	out := make(map[string]docker.ContainerStats, len(ids))
	first := map[string]docker.CPUStatsRaw{}
	var again []string
	for i, r := range docker.StatsMany(ctx, si, ids) {
		if r.Err != nil {
			continue
		}
		id, st := ids[i], r.Stats //nolint:gosec // StatsMany returns one outcome per id
		// Without system counters there is nothing to diff.
		if st.CPURaw.SystemUsageNanos == 0 {
			out[id] = st
			continue
		}
		now := time.Now()
		prev, ok := containerCPUSamples.swap(id, cpuSample{raw: st.CPURaw, at: now}, maxAge)
		if age := now.Sub(prev.at); ok && age >= gap && age <= maxAge {
			st.CPUPercent = docker.CPUPercent(st.CPURaw, prev.raw)
			out[id] = st
			continue
		}
		first[id] = st.CPURaw
		again = append(again, id)
	}
	if len(again) == 0 {
		return out
	}
	select {
	case <-ctx.Done():
		return out
	case <-time.After(gap):
	}
	for i, r := range docker.StatsMany(ctx, si, again) {
		if r.Err != nil {
			continue
		}
		id, st := again[i], r.Stats
		containerCPUSamples.swap(id, cpuSample{raw: st.CPURaw, at: time.Now()}, maxAge)
		st.CPUPercent = docker.CPUPercent(st.CPURaw, first[id])
		out[id] = st
	}
	return out
}

// containerStats samples the running replicas; a replica is absent when it is
// stopped or the transport cannot report its usage.
func containerStats(ctx context.Context, lister ContainerLister, owned []docker.ContainerState) map[string]*appContainerStats {
	si, ok := lister.(docker.StatsInspector)
	if !ok {
		return nil
	}
	var ids []string
	for _, s := range owned {
		if s.Running {
			ids = append(ids, s.ID)
		}
	}
	sampled := sampleContainerStats(ctx, si, ids)
	out := make(map[string]*appContainerStats, len(sampled))
	for id, st := range sampled {
		out[id] = &appContainerStats{CPUPercent: st.CPUPercent, MemoryBytes: st.MemoryUsageBytes, MemoryLimitBytes: st.MemoryLimitBytes}
	}
	return out
}
