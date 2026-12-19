package telemetry

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
)

// MetricMemoryAvailableBytes and MetricMemoryTotalBytes are the sample
// metric names HostMemoryCollector writes, and the names internal/api
// reads back.
const (
	MetricMemoryAvailableBytes = "memory_available_bytes"
	MetricMemoryTotalBytes     = "memory_total_bytes"
	// MetricSwapUsedBytes is SwapTotal minus SwapFree, written only where
	// /proc/meminfo exists.
	MetricSwapUsedBytes = "swap_used_bytes"
)

// parseMemInfo is the pure part of a /proc/meminfo reading, split out for
// table-driven testing. Uses MemAvailable, not MemFree, since MemFree
// ignores reclaimable page cache.
func parseMemInfo(data []byte) (totalBytes, availableBytes int64, err error) {
	var total, available int64
	var haveTotal, haveAvailable bool

	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "MemTotal:"):
			total, err = parseMemInfoLineKB(line)
			if err != nil {
				return 0, 0, err
			}
			haveTotal = true
		case strings.HasPrefix(line, "MemAvailable:"):
			available, err = parseMemInfoLineKB(line)
			if err != nil {
				return 0, 0, err
			}
			haveAvailable = true
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, 0, fmt.Errorf("telemetry: scan meminfo: %w", err)
	}
	if !haveTotal {
		return 0, 0, fmt.Errorf("telemetry: meminfo has no MemTotal line")
	}
	if !haveAvailable {
		return 0, 0, fmt.Errorf("telemetry: meminfo has no MemAvailable line")
	}
	return total * 1024, available * 1024, nil
}

// parseMemInfoLineKB parses a "Label:    12345 kB" /proc/meminfo line into
// its kB value.
func parseMemInfoLineKB(line string) (int64, error) {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0, fmt.Errorf("telemetry: malformed meminfo line %q", line)
	}
	value, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("telemetry: parse meminfo value in %q: %w", line, err)
	}
	return value, nil
}

// ErrHostMemoryUnsupported means this operating system has no memory
// source the control plane knows how to read.
var ErrHostMemoryUnsupported = errors.New("telemetry: host memory is not reported on this operating system")

// HostMemoryBytes reads this host's total and available memory, the same
// read HostMemoryCollector.CollectOnce performs on a poll tick: from
// /proc/meminfo where it exists, from sysctl on macOS. Exported for a
// one-shot caller (internal/api's ram doctor check) that has no running
// collector to read back from.
func HostMemoryBytes() (totalBytes, availableBytes int64, err error) {
	if _, statErr := os.Stat("/proc/meminfo"); statErr == nil {
		return hostMemoryBytes("/proc/meminfo")
	}
	return platformHostMemory()
}

// hostMemoryBytes reads a host's total and available memory from a
// /proc/meminfo-shaped file at path.
func hostMemoryBytes(path string) (totalBytes, availableBytes int64, err error) {
	data, err := os.ReadFile(path) //nolint:gosec // path is "/proc/meminfo" in production (NewHostMemoryCollector), only overridden by this package's own tests
	if err != nil {
		return 0, 0, fmt.Errorf("telemetry: read %q: %w", path, err)
	}
	return parseMemInfo(data)
}

// HostMemoryCollector polls this host's real memory capacity on an
// interval and writes memory_total_bytes/memory_available_bytes
// samples under one resource ID, HostDiskCollector's own memory
// counterpart. Like HostDiskCollector, it reads the machine the control
// plane process itself runs on, not every node in a multi-node fleet.
type HostMemoryCollector struct {
	memInfoPath string
	resourceID  string
	store       *DB
	interval    time.Duration
	logger      *slog.Logger
}

// NewHostMemoryCollector builds a HostMemoryCollector reading the
// platform's memory source (see HostMemoryBytes). logger defaults to slog.Default() if nil.
func NewHostMemoryCollector(resourceID string, store *DB, interval time.Duration, logger *slog.Logger) *HostMemoryCollector {
	if logger == nil {
		logger = slog.Default()
	}
	return &HostMemoryCollector{resourceID: resourceID, store: store, interval: interval, logger: logger}
}

// CollectOnce reads the host's current memory capacity once and writes it.
func (c *HostMemoryCollector) CollectOnce(ctx context.Context) error {
	var total, available int64
	var err error
	if c.memInfoPath != "" {
		total, available, err = hostMemoryBytes(c.memInfoPath)
	} else {
		total, available, err = HostMemoryBytes()
	}
	if err != nil {
		return fmt.Errorf("collect host memory: %w", err)
	}
	now := time.Now()
	samples := []Sample{
		{ResourceID: c.resourceID, Metric: MetricMemoryTotalBytes, Timestamp: now, Value: float64(total)},
		{ResourceID: c.resourceID, Metric: MetricMemoryAvailableBytes, Timestamp: now, Value: float64(available)},
	}
	path := c.memInfoPath
	if path == "" {
		path = "/proc/meminfo"
	}
	if data, err := os.ReadFile(path); err == nil { //nolint:gosec // fixed /proc path, overridden only by tests
		if used, ok := parseSwapUsed(data); ok {
			samples = append(samples, Sample{ResourceID: c.resourceID, Metric: MetricSwapUsedBytes, Timestamp: now, Value: float64(used)})
		}
	}
	return c.store.WriteSamples(ctx, samples)
}

// parseSwapUsed returns SwapTotal minus SwapFree in bytes, false when either is missing.
func parseSwapUsed(data []byte) (int64, bool) {
	var total, free int64
	var haveTotal, haveFree bool
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "SwapTotal:"):
			v, err := parseMemInfoLineKB(line)
			total, haveTotal = v, err == nil
		case strings.HasPrefix(line, "SwapFree:"):
			v, err := parseMemInfoLineKB(line)
			free, haveFree = v, err == nil
		}
	}
	if !haveTotal || !haveFree || free > total {
		return 0, false
	}
	return (total - free) * 1024, true
}

// Run calls CollectOnce every interval until ctx is done, the same "log
// and keep going, one bad tick must not stop the collector" shape
// HostDiskCollector.Run already establishes. It schedules ticks on a timer and returns at once.
func (c *HostMemoryCollector) Run(ctx context.Context) error {
	footprint.After(ctx, c.interval, c.interval, func(ctx context.Context) {
		if err := c.CollectOnce(ctx); err != nil {
			c.logger.Warn("telemetry: host memory collection tick failed", slog.String("error", err.Error()))
		}
	})
	return nil
}
