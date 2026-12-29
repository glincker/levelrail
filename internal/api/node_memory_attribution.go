package api

import (
	"context"
	"sort"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	memoryAttributionTTL = 15 * time.Second
	otherContainersTop   = 5

	envMemoryAttributionTimeout     = "APP_MEMORY_ATTRIBUTION_TIMEOUT"
	defaultMemoryAttributionTimeout = 30 * time.Second
)

// unmanagedContainerUsage is one running container Levelrail does not manage.
type unmanagedContainerUsage struct {
	Name        string  `json:"name"`
	MemoryBytes float64 `json:"memory_bytes"`
}

type hostMemoryAttribution struct {
	Levelrail       float64
	OtherContainers float64
	OtherTop        []unmanagedContainerUsage
}

// splitHostMemory attributes used host memory. System is the remainder after
// every named share, never negative; shares are clamped so the parts never
// exceed the used total.
func splitHostMemory(total, available, services, levelrail, other float64) (lr, oc, system float64) {
	remaining := total - available
	if remaining < 0 {
		remaining = 0
	}
	take := func(v float64) float64 {
		if v < 0 {
			v = 0
		}
		if v > remaining {
			v = remaining
		}
		remaining -= v
		return v
	}
	take(services)
	lr = take(levelrail)
	oc = take(other)
	return lr, oc, remaining
}

type memoryAttributionCache struct {
	mu      sync.Mutex
	at      time.Time
	data    hostMemoryAttribution
	refresh singleflight.Group
}

func (c *memoryAttributionCache) read() (hostMemoryAttribution, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.data, c.at
}

// localMemoryAttribution is cached briefly because it fans out one docker
// stats call per unmanaged container. A stale value is served while one
// refresh runs; only the very first caller waits.
func (rt *Router) localMemoryAttribution(ctx context.Context) hostMemoryAttribution {
	c := &rt.memAttribution
	data, at := c.read()
	if !at.IsZero() && time.Since(at) < memoryAttributionTTL {
		return data
	}
	done := c.refresh.DoChan("local", func() (any, error) {
		if data, at := c.read(); !at.IsZero() && time.Since(at) < memoryAttributionTTL {
			return data, nil
		}
		// The sample outlives the request that started it, so it needs its own bound.
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), envPositiveDuration(envMemoryAttributionTimeout, defaultMemoryAttributionTimeout))
		defer cancel()
		out := rt.sampleMemoryAttribution(sctx)
		c.mu.Lock()
		defer c.mu.Unlock()
		c.at, c.data = time.Now(), out
		return out, nil
	})
	if !at.IsZero() {
		return data
	}
	select {
	case r := <-done:
		out, _ := r.Val.(hostMemoryAttribution)
		return out
	case <-ctx.Done():
		return hostMemoryAttribution{Levelrail: float64(telemetry.SelfRSSBytes())}
	}
}

func (rt *Router) sampleMemoryAttribution(ctx context.Context) hostMemoryAttribution {
	out := hostMemoryAttribution{Levelrail: float64(telemetry.SelfRSSBytes())}
	if rt.containers == nil {
		return out
	}
	stats, ok := rt.containers.(docker.StatsInspector)
	if !ok {
		return out
	}
	list, err := rt.containers.ListByPrefix(ctx, "")
	if err != nil {
		return out
	}
	desired, err := rt.loadOrphanDesired(ctx)
	if err != nil {
		return out
	}
	own, other, top := containerUsage(ctx, list, desired, stats)
	out.Levelrail += own
	out.OtherContainers, out.OtherTop = other, top
	return out
}

// containerUsage splits what is not a desired app or database into Levelrail's
// own helpers and everything else. Apps and databases are counted elsewhere.
func containerUsage(ctx context.Context, list []docker.ContainerState, desired orphans.Desired, stats docker.StatsInspector) (own, sum float64, top []unmanagedContainerUsage) {
	var rows []unmanagedContainerUsage
	var picked []docker.ContainerState
	var ids []string
	for _, ct := range list {
		if !ct.Running || desired.ContainerNames[ct.Name] {
			continue
		}
		ours := docker.LevelrailOwned(ct.Labels)
		if !ours && orphans.IsManaged(ct, desired, "") {
			continue
		}
		picked, ids = append(picked, ct), append(ids, ct.ID)
	}
	for i, r := range docker.StatsMany(ctx, stats, ids) {
		if r.Err != nil {
			continue
		}
		ct := picked[i]
		v := float64(r.Stats.MemoryUsageBytes)
		if docker.LevelrailOwned(ct.Labels) {
			own += v
			continue
		}
		sum += v
		rows = append(rows, unmanagedContainerUsage{Name: ct.Name, MemoryBytes: v})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].MemoryBytes > rows[j].MemoryBytes })
	if len(rows) > otherContainersTop {
		rows = rows[:otherContainersTop]
	}
	return own, sum, rows
}

func (rt *Router) applyMemoryAttribution(ctx context.Context, row *nodeResourceUsageResource) {
	applyAttributionToRow(row, rt.localMemoryAttribution(ctx))
}

// applyAttributionToRow sets the levelrail/other/system split on row. Without
// host capacity only the raw shares are known, so system stays unset.
func applyAttributionToRow(row *nodeResourceUsageResource, attr hostMemoryAttribution) {
	lr, oc := attr.Levelrail, attr.OtherContainers
	row.LevelrailMemoryBytes = &lr
	row.OtherContainersMemoryBytes = &oc
	row.OtherContainers = attr.OtherTop
	if row.MemoryTotalBytes == nil || row.MemoryAvailableBytes == nil {
		return
	}
	var services float64
	if row.MemoryUsageBytes != nil {
		services = *row.MemoryUsageBytes
	}
	lr, oc, system := splitHostMemory(*row.MemoryTotalBytes, *row.MemoryAvailableBytes, services, attr.Levelrail, attr.OtherContainers)
	row.LevelrailMemoryBytes, row.OtherContainersMemoryBytes, row.SystemMemoryBytes = &lr, &oc, &system
}

// NodeHostReports is the control plane's latest per-node agent host report.
type NodeHostReports interface {
	Get(nodeID string) (agent.HostReport, bool)
}

// SetNodeHostReports wires remote nodes' agent-reported host memory split
// into GET /api/v1/nodes/resource-usage.
func (rt *Router) SetNodeHostReports(src NodeHostReports) {
	rt.nodeHostReports = src
}

// applyRemoteMemoryAttribution fills a remote row from its agent's report.
// An agent that predates host reports (or a stale one) leaves the row in
// the old shape, only the placed-services sum.
func (rt *Router) applyRemoteMemoryAttribution(row *nodeResourceUsageResource) {
	if rt.nodeHostReports == nil {
		return
	}
	rep, ok := rt.nodeHostReports.Get(row.NodeID)
	if !ok {
		return
	}
	if row.MemoryTotalBytes == nil && rep.MemoryTotalBytes > 0 {
		total, avail := float64(rep.MemoryTotalBytes), float64(rep.MemoryAvailableBytes)
		row.MemoryTotalBytes, row.MemoryAvailableBytes = &total, &avail
	}
	top := make([]unmanagedContainerUsage, 0, len(rep.OtherContainers))
	for _, c := range rep.OtherContainers {
		top = append(top, unmanagedContainerUsage{Name: c.Name, MemoryBytes: float64(c.MemoryBytes)})
	}
	attr := hostMemoryAttribution{
		Levelrail:       float64(rep.AgentRSSBytes),
		OtherContainers: float64(rep.OtherContainersMemoryBytes),
		OtherTop:        top,
	}
	applyAttributionToRow(row, attr)
}
