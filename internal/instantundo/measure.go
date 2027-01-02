package instantundo

import "time"

// Probe is one response seen through the ingress.
type Probe struct {
	At      time.Time
	Release string
	OK      bool
}

// Timing is the measured result of one rollback.
type Timing struct {
	// Seconds runs from the request to the first good response of the old release.
	Seconds float64
	// HeldMiB and ReclaimedMiB describe the memory the parked release cost.
	HeldMiB      float64
	ReclaimedMiB float64
}

// Measure reports false when no probe showed the target serving, so a number
// is never invented.
func Measure(requested time.Time, r Release, probes []Probe) (Timing, bool) {
	// ref: f37f262c656e
	var first time.Time
	for _, p := range probes {
		if p.OK && p.Release == r.ID && !p.At.Before(requested) && (first.IsZero() || p.At.Before(first)) {
			first = p.At
		}
	}
	if first.IsZero() {
		return Timing{}, false
	}
	const mib = float64(1 << 20)
	return Timing{
		Seconds:      first.Sub(requested).Seconds(),
		HeldMiB:      float64(r.Resident) / mib,
		ReclaimedMiB: float64(max(r.Footprint-r.Resident, 0)) / mib,
	}, true
}
