package agent

import (
	"context"
	"math"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/hwhealth"
)

// SMART reads are slow and wake disks, so they are cached and time bounded.
const (
	envSMARTInterval     = "APP_AGENT_SMART_INTERVAL"
	envSMARTTimeout      = "APP_AGENT_SMART_TIMEOUT"
	minSMARTInterval     = time.Hour
	defaultSMARTInterval = minSMARTInterval
	defaultSMARTTimeout  = 30 * time.Second
)

type hardwareReader struct {
	goos              string
	now               func() time.Time
	collect           func(root string) hwhealth.Report
	smart             func(ctx context.Context) hwhealth.SMART
	interval, timeout time.Duration

	mu     sync.Mutex
	readAt time.Time
	cached hwhealth.SMART
}

func newHardwareReader() *hardwareReader {
	// ref: 74a52775acb5
	return &hardwareReader{
		goos: runtime.GOOS, now: time.Now, collect: hwhealth.Collect, smart: hwhealth.CollectSMART,
		interval: max(smartDuration(envSMARTInterval, defaultSMARTInterval), minSMARTInterval),
		timeout:  smartDuration(envSMARTTimeout, defaultSMARTTimeout),
	}
}

func smartDuration(env string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(os.Getenv(env)); err == nil && d > 0 {
		return d
	}
	return def
}

// read returns nil where hardware cannot be read, which the control plane shows as not reported.
func (h *hardwareReader) read(ctx context.Context) *hwhealth.Report {
	if h.goos != "linux" {
		return nil
	}
	r := h.collect("/")
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.readAt.IsZero() || h.now().Sub(h.readAt) >= h.interval {
		bounded, cancel := context.WithTimeout(ctx, h.timeout)
		defer cancel()
		got := h.smart(bounded)
		// A session ending mid read must not be cached for an hour.
		if ctx.Err() == nil {
			h.cached, h.readAt = got, h.now()
		}
	}
	r.SMART = h.cached
	r.LimitIfContained("/")
	return &r
}

func count32(n int) uint32 {
	return uint32(min(max(n, 0), math.MaxInt32)) //nolint:gosec // clamped
}

func hardwareToPB(r *hwhealth.Report) *agentpb.HardwareReport {
	if r == nil {
		return nil
	}
	// A mount path or device name that is not UTF-8 would fail the marshal and drop the session.
	clean := r.Sanitized()
	r = &clean
	out := &agentpb.HardwareReport{
		Sources: count32(r.Sources), DegradedArrays: r.DegradedArrays, ReadOnlyMounts: r.ReadOnlyMounts,
		UncorrectedMemoryErrors: count32(r.UncorrectedMem), CorrectedMemoryErrors: count32(r.CorrectedMem),
		TemperatureRead: r.TemperatureRead, HottestZone: r.HottestZone.Name, HottestCelsius: r.HottestZone.Celsius,
		SmartUnavailable: r.SMART.Unavailable,
	}
	for _, d := range r.SMART.Disks {
		out.Disks = append(out.Disks, &agentpb.DiskHealth{
			Name: d.Name, Passed: d.Passed, ReallocatedSectors: d.Reallocated, PendingSectors: d.Pending,
			MediaErrors: d.MediaErrors, PercentUsed: d.PercentUsed, Celsius: d.Celsius, Unavailable: d.Unavailable,
		})
	}
	return out
}

func hardwareFromPB(p *agentpb.HardwareReport) *hwhealth.Report {
	if p == nil {
		return nil
	}
	r := hwhealth.Report{
		Sources: int(p.GetSources()), DegradedArrays: p.GetDegradedArrays(), ReadOnlyMounts: p.GetReadOnlyMounts(),
		UncorrectedMem: int(p.GetUncorrectedMemoryErrors()), CorrectedMem: int(p.GetCorrectedMemoryErrors()),
		TemperatureRead: p.GetTemperatureRead(),
		HottestZone:     hwhealth.Zone{Name: p.GetHottestZone(), Celsius: p.GetHottestCelsius()},
		SMART:           hwhealth.SMART{Unavailable: p.GetSmartUnavailable()},
	}
	for _, d := range p.GetDisks() {
		r.SMART.Disks = append(r.SMART.Disks, hwhealth.Disk{
			Name: d.GetName(), Passed: d.Passed, Reallocated: d.ReallocatedSectors, Pending: d.PendingSectors,
			MediaErrors: d.MediaErrors, PercentUsed: d.PercentUsed, Celsius: d.Celsius, Unavailable: d.GetUnavailable(),
		})
	}
	r = r.Sanitized()
	return &r
}
