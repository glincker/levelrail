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

// Host disk and network interface series. Disk and link values are the worst device of the host.
const (
	MetricHostDiskBusyPercent = "host_disk_busy_percent"
	MetricHostDiskLatencyMS   = "host_disk_latency_ms"
	MetricHostNetLinkMbps     = "host_net_link_mbps"
	MetricHostNetErrorsPerSec = "host_net_errors_per_sec"
	MetricHostNetDropsPerSec  = "host_net_drops_per_sec"
	// Cumulative since boot, summed over physical interfaces; they restart at 0 on reboot.
	MetricHostNetRxBytes = "host_net_rx_bytes"
	MetricHostNetTxBytes = "host_net_tx_bytes"
)

const defaultSysRoot = "/sys"

type diskCounters struct{ ios, waitMS, busyMS uint64 }

type netCounters struct{ errors, drops uint64 }

// HostIO is one reading; a nil field is unknown, never zero.
type HostIO struct {
	DiskBusyPercent, DiskLatencyMS, LinkMbps *float64
	NetErrorsPerSec, NetDropsPerSec          *float64
	RxBytes, TxBytes                         *float64
}

// HostIOSampler turns /proc/diskstats and /sys/class/net counters into rates. The first call sets the baseline.
type HostIOSampler struct {
	ProcRoot, SysRoot string

	mu    sync.Mutex
	at    time.Time
	disks map[string]diskCounters
	nets  map[string]netCounters
}

func (s *HostIOSampler) roots() (string, string) {
	// ref: a08547810658
	proc, sys := s.ProcRoot, s.SysRoot
	if proc == "" {
		proc = defaultProcRoot
	}
	if sys == "" {
		sys = defaultSysRoot
	}
	return proc, sys
}

// Sample reads the counters at now and compares them with the previous call.
func (s *HostIOSampler) Sample(now time.Time) HostIO {
	s.mu.Lock()
	defer s.mu.Unlock()
	proc, sys := s.roots()
	disks := readDiskCounters(proc, sys)
	nets, link, rx, tx := readNetCounters(sys)
	out := HostIO{LinkMbps: link, RxBytes: rx, TxBytes: tx}
	elapsed := now.Sub(s.at).Seconds()
	if !s.at.IsZero() && elapsed > 0 {
		out.DiskBusyPercent, out.DiskLatencyMS = diskRates(s.disks, disks, elapsed)
		out.NetErrorsPerSec, out.NetDropsPerSec = netRates(s.nets, nets, elapsed)
	}
	s.at, s.disks, s.nets = now, disks, nets
	return out
}

func diskRates(prev, cur map[string]diskCounters, elapsed float64) (busy, latency *float64) {
	for name, c := range cur {
		p, ok := prev[name]
		if !ok || c.busyMS < p.busyMS || c.ios < p.ios || c.waitMS < p.waitMS {
			continue
		}
		b := min(float64(c.busyMS-p.busyMS)/(elapsed*1000)*100, 100)
		if busy == nil || b > *busy {
			busy = &b
		}
		var l float64
		if c.ios > p.ios {
			l = float64(c.waitMS-p.waitMS) / float64(c.ios-p.ios)
		}
		if latency == nil || l > *latency {
			latency = &l
		}
	}
	return busy, latency
}

func netRates(prev, cur map[string]netCounters, elapsed float64) (errs, drops *float64) {
	var e, d float64
	var seen bool
	for name, c := range cur {
		p, ok := prev[name]
		if !ok || c.errors < p.errors || c.drops < p.drops {
			continue
		}
		seen = true
		e += float64(c.errors - p.errors)
		d += float64(c.drops - p.drops)
	}
	if !seen {
		return nil, nil
	}
	e, d = e/elapsed, d/elapsed
	return &e, &d
}

// virtualDisk skips devices whose time is already counted on the disk below them.
func virtualDisk(name string) bool {
	for _, p := range []string{"loop", "ram", "zram", "dm-", "md", "sr", "fd", "nbd"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func readDiskCounters(proc, sys string) map[string]diskCounters {
	data, err := os.ReadFile(filepath.Join(proc, "diskstats")) //nolint:gosec // fixed /proc layout, root only overridden by tests
	if err != nil {
		return nil
	}
	out := map[string]diskCounters{}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 13 || virtualDisk(f[2]) {
			continue
		}
		// Only whole disks have a /sys/block entry; partitions would count twice.
		if _, err := os.Stat(filepath.Join(sys, "block", f[2])); err != nil { //nolint:gosec // kernel device name from /proc/diskstats
			continue
		}
		n := func(i int) uint64 { v, _ := strconv.ParseUint(f[i], 10, 64); return v }
		out[f[2]] = diskCounters{ios: n(3) + n(7), waitMS: n(6) + n(10), busyMS: n(12)}
	}
	return out
}

// readNetCounters reads physical interfaces only (they have a device link). link is the slowest connected one.
func readNetCounters(sys string) (map[string]netCounters, *float64, *float64, *float64) {
	dir := filepath.Join(sys, "class", "net")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, nil, nil
	}
	out := map[string]netCounters{}
	var link, rx, tx *float64
	for _, e := range entries {
		base := filepath.Join(dir, e.Name())
		if _, err := os.Stat(filepath.Join(base, "device")); err != nil {
			continue
		}
		read := func(parts ...string) (float64, bool) {
			b, err := os.ReadFile(filepath.Join(append([]string{base}, parts...)...)) //nolint:gosec // see readDiskCounters
			if err != nil {
				return 0, false
			}
			v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
			return v, err == nil
		}
		stat := func(name string) float64 { v, _ := read("statistics", name); return v }
		out[e.Name()] = netCounters{
			errors: uint64(stat("rx_errors") + stat("tx_errors")),
			drops:  uint64(stat("rx_dropped") + stat("tx_dropped")),
		}
		if v, ok := read("statistics", "rx_bytes"); ok {
			rx = addTo(rx, v)
		}
		if v, ok := read("statistics", "tx_bytes"); ok {
			tx = addTo(tx, v)
		}
		// speed is -1 or unreadable for virtual NICs and links that are down.
		if v, ok := read("speed"); ok && v > 0 && (link == nil || v < *link) {
			link = &v
		}
	}
	return out, link, rx, tx
}

func addTo(sum *float64, v float64) *float64 {
	if sum != nil {
		v += *sum
	}
	return &v
}

// HostIOSamples builds the node series for one reading, leaving unknown values out.
func HostIOSamples(resourceID string, at time.Time, io HostIO) []Sample {
	var out []Sample
	add := func(metric string, v *float64) {
		if v != nil {
			out = append(out, Sample{ResourceID: resourceID, Metric: metric, Timestamp: at, Value: *v})
		}
	}
	add(MetricHostDiskBusyPercent, io.DiskBusyPercent)
	add(MetricHostDiskLatencyMS, io.DiskLatencyMS)
	add(MetricHostNetLinkMbps, io.LinkMbps)
	add(MetricHostNetErrorsPerSec, io.NetErrorsPerSec)
	add(MetricHostNetDropsPerSec, io.NetDropsPerSec)
	add(MetricHostNetRxBytes, io.RxBytes)
	add(MetricHostNetTxBytes, io.TxBytes)
	return out
}

// HostIOCollector writes this host's disk and interface series.
type HostIOCollector struct {
	resourceID string
	store      *DB
	interval   time.Duration
	logger     *slog.Logger
	sampler    HostIOSampler
}

// NewHostIOCollector builds a collector. logger defaults to slog.Default.
func NewHostIOCollector(resourceID string, store *DB, interval time.Duration, logger *slog.Logger) *HostIOCollector {
	if logger == nil {
		logger = slog.Default()
	}
	return &HostIOCollector{resourceID: resourceID, store: store, interval: interval, logger: logger}
}

// CollectOnce writes whatever is known this tick.
func (c *HostIOCollector) CollectOnce(ctx context.Context) error {
	now := time.Now()
	samples := HostIOSamples(c.resourceID, now, c.sampler.Sample(now))
	if len(samples) == 0 {
		return nil
	}
	return c.store.WriteSamples(ctx, samples)
}

// Run schedules CollectOnce every interval until ctx is done and returns at once.
func (c *HostIOCollector) Run(ctx context.Context) error {
	footprint.After(ctx, c.interval, c.interval, func(ctx context.Context) {
		if err := c.CollectOnce(ctx); err != nil {
			c.logger.Warn("telemetry: host io collection tick failed", slog.String("error", err.Error()))
		}
	})
	return nil
}
