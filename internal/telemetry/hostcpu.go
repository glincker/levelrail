package telemetry

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
)

// Host and platform CPU metric names. Host values are percent of all cores; process values are percent of one core.
const (
	MetricHostCPUBusyPercent     = "host_cpu_busy_percent"
	MetricHostCPUStealPercent    = "host_cpu_steal_percent"
	MetricHostCPUCores           = "host_cpu_cores"
	MetricControlPlaneCPUPercent = "control_plane_cpu_percent"
	MetricDockerdCPUPercent      = "dockerd_cpu_percent"

	// PlatformCPUResourceID holds the control plane and dockerd CPU series.
	PlatformCPUResourceID = "platform:control-plane"
)

const defaultProcRoot = "/proc"

// LocalNodeID names the control plane's own server when mesh gives it no node id.
const LocalNodeID = "local"

// LocalNodeResourceID is the single resource id for this host's series, so mesh on and off never both record it.
func LocalNodeResourceID(meshNodeID string) string {
	// ref: 63946e04f1b2
	if meshNodeID == "" {
		meshNodeID = LocalNodeID
	}
	return "node:" + meshNodeID
}

// cpuTimes is the aggregate line of /proc/stat. guest time is already inside user, so it is not summed.
type cpuTimes struct {
	total, idle, iowait, steal uint64
	haveSteal                  bool
	cores                      int
}

func readCPUTimes(root string) (cpuTimes, bool) {
	if root == "" {
		root = defaultProcRoot
	}
	data, err := os.ReadFile(filepath.Join(root, "stat")) //nolint:gosec // fixed /proc layout, root only overridden by tests
	if err != nil {
		return cpuTimes{}, false
	}
	var t cpuTimes
	var found bool
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || !strings.HasPrefix(f[0], "cpu") {
			continue
		}
		if f[0] != "cpu" {
			t.cores++
			continue
		}
		if len(f) < 5 {
			return cpuTimes{}, false
		}
		for i := 1; i < len(f) && i <= 8; i++ {
			v, err := strconv.ParseUint(f[i], 10, 64)
			if err != nil {
				return cpuTimes{}, false
			}
			t.total += v
			switch i {
			case 4:
				t.idle = v
			case 5:
				t.iowait = v
			case 8:
				t.steal, t.haveSteal = v, true
			}
		}
		found = true
	}
	return t, found
}

// HostCPU is one interval reading; a nil field is unknown, never zero.
type HostCPU struct {
	BusyPercent  *float64
	StealPercent *float64
}

// CPUSampler turns /proc/stat counters into interval percentages. The first call only sets the baseline.
type CPUSampler struct {
	Root string

	mu   sync.Mutex
	prev *cpuTimes
}

// Sample reads the counters and compares them with the previous call.
func (s *CPUSampler) Sample() HostCPU {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := readCPUTimes(s.Root)
	if !ok {
		s.prev = nil
		return HostCPU{}
	}
	prev := s.prev
	s.prev = &cur
	if prev == nil || cur.total <= prev.total || cur.idle < prev.idle || cur.steal < prev.steal {
		return HostCPU{}
	}
	total := float64(cur.total - prev.total)
	idle := float64(cur.idle - prev.idle)
	// iowait is allowed to step backwards on Linux, so clamp instead of rejecting.
	wait := max(float64(cur.iowait)-float64(prev.iowait), 0)
	steal := float64(cur.steal - prev.steal)
	busy := min(max((total-idle-wait-steal)/total*100, 0), 100)
	out := HostCPU{BusyPercent: &busy}
	if cur.haveSteal && prev.haveSteal {
		pct := min(steal/total*100, 100)
		out.StealPercent = &pct
	}
	return out
}

// ProcessCPUSampler reports one process's CPU as a percent of one core. Name "" means this process.
type ProcessCPUSampler struct {
	Root string
	Name string

	mu        sync.Mutex
	pid       string
	prevTicks uint64
	prevTotal uint64
}

// Sample returns nil when the process or /proc is not readable, and on the first reading of a process.
func (s *ProcessCPUSampler) Sample() *float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	root := s.Root
	if root == "" {
		root = defaultProcRoot
	}
	pid := "self"
	if s.Name != "" {
		pid = s.findPID(root)
	}
	host, ok := readCPUTimes(root)
	if pid == "" || !ok || host.cores == 0 {
		s.pid, s.prevTotal = "", 0
		return nil
	}
	ticks, ok := readProcessTicks(filepath.Join(root, pid, "stat"))
	if !ok {
		s.pid, s.prevTotal = "", 0
		return nil
	}
	prevPID, prevTicks, prevTotal := s.pid, s.prevTicks, s.prevTotal
	s.pid, s.prevTicks, s.prevTotal = pid, ticks, host.total
	if prevPID != pid || prevTotal == 0 || host.total <= prevTotal || ticks < prevTicks {
		return nil
	}
	pct := float64(ticks-prevTicks) / (float64(host.total-prevTotal) / float64(host.cores)) * 100
	return &pct
}

func (s *ProcessCPUSampler) findPID(root string) string {
	named := func(pid string) bool {
		b, err := os.ReadFile(filepath.Join(root, pid, "comm")) //nolint:gosec // see readCPUTimes
		return err == nil && strings.TrimSpace(string(b)) == s.Name
	}
	if s.pid != "" && named(s.pid) {
		return s.pid
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err == nil && named(e.Name()) {
			return e.Name()
		}
	}
	return ""
}

// readProcessTicks sums utime and stime; fields are counted after the command name, which may hold spaces.
func readProcessTicks(path string) (uint64, bool) {
	data, err := os.ReadFile(path) //nolint:gosec // see readCPUTimes
	if err != nil {
		return 0, false
	}
	end := strings.LastIndexByte(string(data), ')')
	if end < 0 {
		return 0, false
	}
	f := strings.Fields(string(data[end+1:]))
	if len(f) < 13 {
		return 0, false
	}
	utime, err1 := strconv.ParseUint(f[11], 10, 64)
	stime, err2 := strconv.ParseUint(f[12], 10, 64)
	return utime + stime, err1 == nil && err2 == nil
}

// HostCPUCollector writes host CPU for the control plane's own node and the control plane and dockerd CPU.
type HostCPUCollector struct {
	nodeResourceID string
	store          *DB
	interval       time.Duration
	logger         *slog.Logger
	host           CPUSampler
	self           ProcessCPUSampler
	dockerd        ProcessCPUSampler
}

// NewHostCPUCollector builds a collector; an empty nodeResourceID skips the host series (no node to attribute them to).
func NewHostCPUCollector(nodeResourceID string, store *DB, interval time.Duration, logger *slog.Logger) *HostCPUCollector {
	if logger == nil {
		logger = slog.Default()
	}
	return &HostCPUCollector{nodeResourceID: nodeResourceID, store: store, interval: interval, logger: logger, dockerd: ProcessCPUSampler{Name: "dockerd"}}
}

// HostCPUSamples builds the node series for one reading, leaving unknown values out.
func HostCPUSamples(resourceID string, at time.Time, cpu HostCPU, cores int) []Sample {
	var out []Sample
	add := func(metric string, v *float64) {
		if v != nil {
			out = append(out, Sample{ResourceID: resourceID, Metric: metric, Timestamp: at, Value: *v})
		}
	}
	add(MetricHostCPUBusyPercent, cpu.BusyPercent)
	add(MetricHostCPUStealPercent, cpu.StealPercent)
	if cores > 0 && len(out) > 0 {
		n := float64(cores)
		add(MetricHostCPUCores, &n)
	}
	return out
}

// CollectOnce writes whatever is known this tick.
func (c *HostCPUCollector) CollectOnce(ctx context.Context) error {
	now := time.Now()
	var samples []Sample
	if c.nodeResourceID != "" {
		times, _ := readCPUTimes(c.host.Root)
		samples = HostCPUSamples(c.nodeResourceID, now, c.host.Sample(), times.cores)
	}
	for metric, s := range map[string]*ProcessCPUSampler{MetricControlPlaneCPUPercent: &c.self, MetricDockerdCPUPercent: &c.dockerd} {
		if v := s.Sample(); v != nil {
			samples = append(samples, Sample{ResourceID: PlatformCPUResourceID, Metric: metric, Timestamp: now, Value: *v})
		}
	}
	if len(samples) == 0 {
		return nil
	}
	return c.store.WriteSamples(ctx, samples)
}

// Run calls CollectOnce every interval until ctx is done. It schedules ticks on a timer and returns at once.
func (c *HostCPUCollector) Run(ctx context.Context) error {
	footprint.After(ctx, c.interval, c.interval, func(ctx context.Context) {
		if err := c.CollectOnce(ctx); err != nil {
			c.logger.Warn("telemetry: host cpu collection tick failed", slog.String("error", err.Error()))
		}
	})
	return nil
}
