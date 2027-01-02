// Package willitfit says whether new services fit on one server, from declared limits and
// measured usage. It is pure and advisory: it places, schedules and changes nothing.
package willitfit

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/placement"
)

// Verdicts. The fits, does_not_fit and unknown strings match the iac plan estimate.
const (
	Fits       = "fits"
	Tight      = "tight"
	DoesNotFit = "does_not_fit"
	Unknown    = "unknown"
)

// Environment variables read by FromEnv.
const (
	EnvTightPercent = "APP_FIT_TIGHT_PERCENT"
	EnvMaxPercent   = "APP_FIT_MAX_PERCENT"
)

// Thresholds are shares of server capacity: above TightPercent is tight, and
// memory above MaxPercent does not fit.
type Thresholds struct {
	TightPercent int `json:"tight_percent"`
	MaxPercent   int `json:"max_percent"`
}

// DefaultThresholds warns above 80 percent and never overcommits memory.
func DefaultThresholds() Thresholds { return Thresholds{TightPercent: 80, MaxPercent: 100} }

// FromEnv overlays the environment on the defaults and rejects unusable values.
func FromEnv(lookup func(string) (string, bool)) (Thresholds, error) {
	// ref: cc2bfb376b11
	t := DefaultThresholds()
	for _, v := range []struct {
		name string
		dst  *int
	}{{EnvTightPercent, &t.TightPercent}, {EnvMaxPercent, &t.MaxPercent}} {
		raw, ok := lookup(v.name)
		if !ok || strings.TrimSpace(raw) == "" {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || n < 1 || n > 1000 {
			return Thresholds{}, fmt.Errorf("%s must be a whole percent from 1 to 1000, got %q", v.name, raw)
		}
		*v.dst = n
	}
	if t.TightPercent > t.MaxPercent {
		return Thresholds{}, fmt.Errorf("%s (%d) must not exceed %s (%d)", EnvTightPercent, t.TightPercent, EnvMaxPercent, t.MaxPercent)
	}
	return t, nil
}

// Server is the one machine. Committed is the sum of limits already declared there,
// and both it and the usage must leave out any app this deploy replaces.
type Server struct {
	CPUMilli             placement.Amount
	MemoryBytes          placement.Amount
	UsedCPUMilli         placement.Amount
	UsedMemoryBytes      placement.Amount
	CommittedCPUMilli    int64
	CommittedMemoryBytes int64
}

// Service is one app or compose service; figures are per replica and zero means
// not declared or never measured. Replicas below 1 count as 1.
type Service struct {
	Name                string
	Replicas            int
	CPULimitMilli       int64
	MemoryLimitBytes    int64
	MeasuredCPUMilli    int64
	MeasuredMemoryBytes int64
}

// Dimension is the arithmetic for one resource, in millicores or bytes.
type Dimension struct {
	Verdict string `json:"verdict"`
	// Capacity and InUse are nil when the server did not report them.
	Capacity *int64 `json:"capacity"`
	InUse    *int64 `json:"in_use"`
	// Baseline is the larger of measured use and committed limits.
	Baseline int64  `json:"baseline"`
	Need     int64  `json:"need"`
	Message  string `json:"message"`
}

// Result is the overall verdict, the numbers behind it and the services with no figures.
type Result struct {
	Verdict string    `json:"verdict"`
	Memory  Dimension `json:"memory"`
	CPU     Dimension `json:"cpu"`
	// Unsized declare no limit and have no measurement at all.
	Unsized []string `json:"unsized,omitempty"`
}

type spec struct {
	capacity, used  placement.Amount
	committed       int64
	limit, measured func(Service) int64
	format          func(int64) string
	// hard means going over MaxPercent fails rather than only slowing things down.
	hard bool
}

// Check judges adding services to the server. The overall verdict is the worst of
// does_not_fit, unknown, tight and fits.
func Check(server Server, services []Service, t Thresholds) Result {
	var r Result
	for _, s := range services {
		if s.CPULimitMilli <= 0 && s.MemoryLimitBytes <= 0 && s.MeasuredCPUMilli <= 0 && s.MeasuredMemoryBytes <= 0 {
			r.Unsized = append(r.Unsized, s.Name)
		}
	}
	r.Memory = judge(spec{
		capacity: server.MemoryBytes, used: server.UsedMemoryBytes, committed: server.CommittedMemoryBytes,
		limit:    func(s Service) int64 { return s.MemoryLimitBytes },
		measured: func(s Service) int64 { return s.MeasuredMemoryBytes },
		format:   placement.FormatBytes, hard: true,
	}, services, t)
	r.CPU = judge(spec{
		capacity: server.CPUMilli, used: server.UsedCPUMilli, committed: server.CommittedCPUMilli,
		limit:    func(s Service) int64 { return s.CPULimitMilli },
		measured: func(s Service) int64 { return s.MeasuredCPUMilli },
		format:   placement.FormatCPU,
	}, services, t)

	r.Verdict = worst(r.Memory.Verdict, r.CPU.Verdict)
	// A missing CPU figure alone is not fatal: CPU is shared, so memory decides.
	if r.CPU.Verdict == Unknown && r.Memory.Verdict != Unknown && server.CPUMilli.Known && server.UsedCPUMilli.Known {
		r.Verdict = r.Memory.Verdict
	}
	if len(r.Unsized) > 0 {
		r.Verdict = worst(r.Verdict, Unknown)
	}
	return r
}

func judge(sp spec, services []Service, t Thresholds) Dimension {
	d := Dimension{Baseline: max(sp.committed, 0)}
	if sp.used.Known {
		used := sp.used.Value
		d.InUse = &used
		d.Baseline = max(d.Baseline, used)
	}
	missing, oversized := 0, ""
	for _, s := range services {
		each := sp.limit(s)
		// Docker refuses a CPU limit above the host's cores, and memory cannot be shared.
		if sp.capacity.Known && each > sp.capacity.Value && oversized == "" {
			oversized = fmt.Sprintf("%s declares %s, more than the server's %s", s.Name, sp.format(each), sp.format(sp.capacity.Value))
		}
		if each <= 0 {
			each = sp.measured(s)
		}
		if each <= 0 {
			missing++
			continue
		}
		d.Need += each * int64(max(s.Replicas, 1))
	}
	if !sp.capacity.Known {
		d.Verdict, d.Message = Unknown, "server capacity is not reported"
		return d
	}
	capacity := sp.capacity.Value
	d.Capacity = &capacity
	total := d.Baseline + d.Need
	sum := fmt.Sprintf("%s in use or committed plus %s needed is %s of %s",
		sp.format(d.Baseline), sp.format(d.Need), sp.format(total), sp.format(capacity))
	over := total > capacity*int64(t.MaxPercent)/100
	switch {
	case oversized != "":
		d.Verdict, d.Message = DoesNotFit, oversized
	case over && sp.hard && d.Need > 0:
		d.Verdict, d.Message = DoesNotFit, sum
	case !sp.used.Known:
		d.Verdict, d.Message = Unknown, "current usage is not measured; "+sum
	case missing > 0:
		d.Verdict, d.Message = Unknown, fmt.Sprintf("%d of %d services have no figure; %s at least", missing, len(services), sum)
	case total > capacity*int64(t.TightPercent)/100:
		d.Verdict, d.Message = Tight, sum
	default:
		d.Verdict, d.Message = Fits, sum
	}
	return d
}

func worst(a, b string) string {
	rank := map[string]int{Fits: 0, Tight: 1, Unknown: 2, DoesNotFit: 3}
	if rank[b] > rank[a] {
		return b
	}
	return a
}
