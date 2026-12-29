package agent

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"runtime"
	"sort"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	hostReportInterval = 30 * time.Second
	// hostReportMaxAge is how long a node's last report stays usable, a few
	// missed ticks, so a silent agent falls back to the plain row shape.
	hostReportMaxAge = 3 * time.Minute
	otherTopN        = 5
)

// UnmanagedContainer is one running container on a node that Levelrail
// does not manage.
type UnmanagedContainer struct {
	Name        string
	MemoryBytes uint64
}

// HostReport is one node's host memory split as the agent reads it.
// MemoryTotalBytes, DiskTotalBytes and DiskFreeBytes are zero when unreadable.
type HostReport struct {
	MemoryTotalBytes           uint64
	MemoryAvailableBytes       uint64
	AgentRSSBytes              uint64
	OtherContainersMemoryBytes uint64
	OtherContainers            []UnmanagedContainer
	CPUCores                   uint32
	DiskTotalBytes             uint64
	DiskFreeBytes              uint64
	DiskInodesTotal            uint64
	DiskInodesFree             uint64
	SwapTotalBytes             uint64
	SwapFreeBytes              uint64
	// CPUBusyPercent and CPUStealPercent are nil when unknown.
	CPUBusyPercent  *float64
	CPUStealPercent *float64
}

// HostProbe reads the node's current host report.
type HostProbe func(ctx context.Context) HostReport

// WithHostProbe makes RunSession report this node's host memory split to
// the control plane periodically.
func WithHostProbe(p HostProbe) SessionOption {
	return func(c *sessionConfig) { c.hostProbe = p }
}

// NewHostProbe reads host memory, this process's RSS and the unmanaged
// running containers rt can see. A runtime without stats support yields no
// container breakdown.
func NewHostProbe(rt docker.Runtime, diskPath string) HostProbe {
	return newHostProbe(rt, diskPath, runtime.GOOS, slog.Default())
}

func newHostProbe(rt docker.Runtime, diskPath, goos string, logger *slog.Logger) HostProbe {
	var warnOnce sync.Once
	cpu := &telemetry.CPUSampler{}
	return func(ctx context.Context) HostReport {
		out := HostReport{AgentRSSBytes: telemetry.SelfRSSBytes(), CPUCores: uint32(max(runtime.NumCPU(), 0))} //nolint:gosec // NumCPU is small and positive
		reading := cpu.Sample()
		out.CPUBusyPercent, out.CPUStealPercent = reading.BusyPercent, reading.StealPercent
		if total, used, err := telemetry.HostDiskBytes(diskPath); err == nil && total > 0 {
			out.DiskTotalBytes = uint64(total)
			out.DiskFreeBytes = uint64(max(total-used, 0))
		}
		if total, free, err := telemetry.HostInodes(diskPath); err == nil {
			out.DiskInodesTotal, out.DiskInodesFree = total, free
		}
		if total, free, err := telemetry.HostSwapBytes(); err == nil && total > 0 {
			out.SwapTotalBytes, out.SwapFreeBytes = uint64(total), uint64(max(free, 0))
		}
		if total, avail, err := telemetry.HostMemoryBytes(); err == nil && total > 0 {
			out.MemoryTotalBytes = uint64(total)
			out.MemoryAvailableBytes = uint64(max(avail, 0))
		}
		if err := applyEngineCapacity(ctx, goos, rt, &out); err != nil {
			warnOnce.Do(func() {
				logger.Warn("agent: engine memory and cpu unreadable, reporting host totals as capacity", slog.String("error", err.Error()))
			})
		}
		stats, ok := rt.(docker.StatsInspector)
		if !ok {
			return out
		}
		list, err := rt.ListByPrefix(ctx, "")
		if err != nil {
			return out
		}
		out.OtherContainersMemoryBytes, out.OtherContainers = unmanagedContainerUsage(ctx, list, stats)
		return out
	}
}

var errNoEngineResources = errors.New("agent: runtime does not report engine memory and cpu")

// applyEngineCapacity swaps host memory and CPU for the engine's /info totals
// on Windows, where containers run inside the Docker Desktop VM and get only
// its share of the host. On error out is left as it was.
func applyEngineCapacity(ctx context.Context, goos string, rt docker.Runtime, out *HostReport) error {
	if goos != "windows" {
		return nil
	}
	er, ok := rt.(docker.EngineResourcesReader)
	if !ok {
		return errNoEngineResources
	}
	res, err := er.EngineResources(ctx)
	if err != nil {
		return err
	}
	if res.MemoryTotalBytes <= 0 && res.CPUs <= 0 {
		return errNoEngineResources
	}
	if res.MemoryTotalBytes > 0 {
		out.MemoryTotalBytes = uint64(res.MemoryTotalBytes)
		// The VM's free memory is not exposed; host free is an upper bound,
		// and the VM never has more free than its own total.
		out.MemoryAvailableBytes = min(out.MemoryAvailableBytes, out.MemoryTotalBytes)
	}
	if res.CPUs > 0 {
		out.CPUCores = uint32(min(res.CPUs, math.MaxInt32)) //nolint:gosec // clamped to uint32 range
	}
	return nil
}

// unmanagedContainerUsage sums running containers that carry no Levelrail
// label. The agent has no desired state, so labels are the whole test here.
func unmanagedContainerUsage(ctx context.Context, list []docker.ContainerState, stats docker.StatsInspector) (uint64, []UnmanagedContainer) {
	var rows []UnmanagedContainer
	var sum uint64
	var names, ids []string
	for _, ct := range list {
		if ct.Running && !docker.LevelrailOwned(ct.Labels) {
			names, ids = append(names, ct.Name), append(ids, ct.ID)
		}
	}
	for i, r := range docker.StatsMany(ctx, stats, ids) {
		if r.Err != nil {
			continue
		}
		sum += r.Stats.MemoryUsageBytes
		rows = append(rows, UnmanagedContainer{Name: names[i], MemoryBytes: r.Stats.MemoryUsageBytes})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].MemoryBytes > rows[j].MemoryBytes })
	if len(rows) > otherTopN {
		rows = rows[:otherTopN]
	}
	return sum, rows
}

func hostReportLoop(ctx context.Context, send func(*agentpb.AgentMessage), probe HostProbe, interval time.Duration, done <-chan struct{}) {
	report := func() {
		send(&agentpb.AgentMessage{Payload: &agentpb.AgentMessage_HostReport{HostReport: hostReportToPB(probe(ctx))}})
	}
	report()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			report()
		}
	}
}

func hostReportToPB(r HostReport) *agentpb.HostReport {
	out := &agentpb.HostReport{
		MemoryTotalBytes:           r.MemoryTotalBytes,
		MemoryAvailableBytes:       r.MemoryAvailableBytes,
		AgentRssBytes:              r.AgentRSSBytes,
		OtherContainersMemoryBytes: r.OtherContainersMemoryBytes,
		CpuCores:                   r.CPUCores,
		DiskTotalBytes:             r.DiskTotalBytes,
		DiskFreeBytes:              r.DiskFreeBytes,
		DiskInodesTotal:            r.DiskInodesTotal,
		DiskInodesFree:             r.DiskInodesFree,
		SwapTotalBytes:             r.SwapTotalBytes,
		SwapFreeBytes:              r.SwapFreeBytes,
		CpuBusyPercent:             r.CPUBusyPercent,
		CpuStealPercent:            r.CPUStealPercent,
	}
	for _, c := range r.OtherContainers {
		out.OtherContainers = append(out.OtherContainers, &agentpb.UnmanagedContainer{Name: c.Name, MemoryBytes: c.MemoryBytes})
	}
	return out
}

func hostReportFromPB(r *agentpb.HostReport) HostReport {
	out := HostReport{
		MemoryTotalBytes:           r.GetMemoryTotalBytes(),
		MemoryAvailableBytes:       r.GetMemoryAvailableBytes(),
		AgentRSSBytes:              r.GetAgentRssBytes(),
		OtherContainersMemoryBytes: r.GetOtherContainersMemoryBytes(),
		CPUCores:                   r.GetCpuCores(),
		DiskTotalBytes:             r.GetDiskTotalBytes(),
		DiskFreeBytes:              r.GetDiskFreeBytes(),
		DiskInodesTotal:            r.GetDiskInodesTotal(),
		DiskInodesFree:             r.GetDiskInodesFree(),
		SwapTotalBytes:             r.GetSwapTotalBytes(),
		SwapFreeBytes:              r.GetSwapFreeBytes(),
	}
	if r != nil {
		out.CPUBusyPercent, out.CPUStealPercent = r.CpuBusyPercent, r.CpuStealPercent
	}
	for _, c := range r.GetOtherContainers() {
		out.OtherContainers = append(out.OtherContainers, UnmanagedContainer{Name: c.GetName(), MemoryBytes: c.GetMemoryBytes()})
	}
	return out
}

// HostReportSink receives a node's host report on the control plane.
type HostReportSink interface {
	SetNodeHostReport(nodeID string, r HostReport)
}

// WithHostReportSink records the host reports agents send up their Session
// stream.
func WithHostReportSink(sink HostReportSink) Option {
	return func(s *Server) { s.hostSink = sink }
}

// HostReportStore keeps each node's latest host report in memory only: it
// is a live gauge, and a restart simply waits for the next agent tick.
type HostReportStore struct {
	mu      sync.Mutex
	now     func() time.Time
	observe func(nodeID string, at time.Time, r HostReport)
	reports map[string]storedHostReport
}

type storedHostReport struct {
	at     time.Time
	report HostReport
}

// NewHostReportStore returns an empty store.
func NewHostReportStore() *HostReportStore {
	return &HostReportStore{now: time.Now, reports: make(map[string]storedHostReport)}
}

// SetNodeHostReport implements HostReportSink.
func (s *HostReportStore) SetNodeHostReport(nodeID string, r HostReport) {
	s.mu.Lock()
	at, observe := s.now(), s.observe
	s.reports[nodeID] = storedHostReport{at: at, report: r}
	s.mu.Unlock()
	if observe != nil {
		observe(nodeID, at, r)
	}
}

// OnReport sets a callback run for every report, so history can be kept beside the live gauge.
func (s *HostReportStore) OnReport(fn func(nodeID string, at time.Time, r HostReport)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.observe = fn
}

// Get returns nodeID's latest report, false when none arrived or it is stale.
func (s *HostReportStore) Get(nodeID string) (HostReport, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.reports[nodeID]
	if !ok || s.now().Sub(st.at) > hostReportMaxAge {
		return HostReport{}, false
	}
	return st.report, true
}
