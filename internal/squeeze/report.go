package squeeze

import "github.com/glincker/levelrail/internal/hostpressure"

// ReasonHostUnknown blocks a report when the host gives no memory reading.
const ReasonHostUnknown Reason = "host_unknown"

// ReasonLimitApplied lists an app with a reclaim limit that the report would otherwise not name.
const ReasonLimitApplied Reason = "limit_applied"

// reportTargetPercent asks Decide for every eligible app rather than one pass.
const reportTargetPercent = 99.999999

// Report is a dry run: what could be reclaimed. Nothing is paused or reclaimed.
type Report struct {
	HostState         hostpressure.State `json:"host_state,omitempty"`
	HostTotalBytes    int64              `json:"host_total_bytes"`
	HostAvailable     int64              `json:"host_available_bytes"`
	HostSwapFreeBytes int64              `json:"host_swap_free_bytes"`
	Blocked           Reason             `json:"blocked,omitempty"`
	// ExpectedBytes is an upper bound, not a promise.
	ExpectedBytes int64       `json:"expected_bytes"`
	Candidates    []Candidate `json:"candidates"`
	Skipped       []Skip      `json:"skipped"`
}

// BuildReport lists every app Decide would accept, whatever the pressure is now.
// hostKnown false means the host sample cannot be trusted.
func BuildReport(c Config, in Input, hostKnown bool) Report {
	// ref: b0fcb393a104
	r := Report{Candidates: []Candidate{}, Skipped: []Skip{}}
	if !hostKnown || in.Host.MemTotal <= 0 {
		r.Blocked = ReasonHostUnknown
		return r
	}
	r.HostState = in.State
	r.HostTotalBytes, r.HostAvailable, r.HostSwapFreeBytes = in.Host.MemTotal, in.Host.MemAvailable, in.Host.SwapFree
	c.Enabled, c.Act = true, false
	c.MaxPerPass, c.TargetAvailPercent = max(len(in.Apps), 1), reportTargetPercent
	in.State = hostpressure.StateCritical
	p := Decide(c, in)
	r.Blocked, r.ExpectedBytes = p.Blocked, p.ExpectedBytes
	r.Candidates = append(r.Candidates, p.Candidates...)
	r.Skipped = append(r.Skipped, p.Skipped...)
	return r
}
