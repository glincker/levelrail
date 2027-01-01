package instantundo

import (
	"slices"
	"time"
)

// Release is one release of an app other than the serving one.
type Release struct {
	ID string
	// RetiredAt is when traffic left it.
	RetiredAt time.Time
	// ParkedAt is zero until it was paused for undo.
	ParkedAt time.Time
	// Replicas is how many exist and are usable; Wanted is how many it needs.
	Replicas int
	Wanted   int
	Paused   bool
	Drained  bool
	// Fingerprint hashes the resolved config the containers were created with.
	Fingerprint string
	// Footprint is the memory held before reclaim, Resident what is held now.
	Footprint int64
	Resident  int64
}

// Previous picks the only release that may be parked: the one retired last.
// Every other one is returned for removal, since just one is ever kept.
func Previous(serving string, releases []Release) (*Release, []Release) {
	// ref: 46078c9a15eb
	rest := slices.DeleteFunc(slices.Clone(releases), func(r Release) bool { return r.ID == serving })
	if len(rest) == 0 {
		return nil, nil
	}
	slices.SortStableFunc(rest, func(a, b Release) int { return b.RetiredAt.Compare(a.RetiredAt) })
	return &rest[0], rest[1:]
}

// ExpiresAt is when a parked release is given up.
func (c Config) ExpiresAt(r Release) time.Time { return r.ParkedAt.Add(c.Window) }

// Expired is true from the end of the window, and for a release never parked.
func (c Config) Expired(r Release, now time.Time) bool {
	return r.ParkedAt.IsZero() || !now.Before(c.ExpiresAt(r))
}

// CheckPark returns why r may not be parked; none means pause it.
func CheckPark(c Config, a App, d Data, r *Release, m Memory) []Refusal {
	if !c.Enabled {
		return []Refusal{{CodeDisabled, "instant undo is off"}}
	}
	if r == nil {
		return []Refusal{{CodeNoRelease, "there is no previous release"}}
	}
	out := append(appRefusals(a), dataRefusals(d, false)...)
	if !r.Drained {
		// A frozen process can hold database locks and connections.
		out = append(out, Refusal{CodeNotDrained, "the old release is still serving requests"})
	}
	if r.Wanted <= 0 || r.Replicas < r.Wanted {
		out = append(out, Refusal{CodeIncomplete, "a replica of the old release is missing"})
	}
	return append(out, ParkHeadroom(c, m, r.Resident)...)
}

// Rollback is one request to return to an older release.
type Rollback struct {
	// Target is the release asked for; Fingerprint is the config it must match.
	Target      string
	Fingerprint string
}

// CheckSwap returns why the parked release may not be thawed; none means
// unpause, health check and switch the route. Otherwise roll back normally.
func CheckSwap(c Config, a App, d Data, r *Release, want Rollback, m Memory, now time.Time) []Refusal {
	if !c.Enabled {
		return []Refusal{{CodeDisabled, "instant undo is off"}}
	}
	if r == nil {
		return []Refusal{{CodeNoRelease, "there is no parked release"}}
	}
	out := append(appRefusals(a), dataRefusals(d, true)...)
	add := func(bad bool, code Code, msg string) {
		if bad {
			out = append(out, Refusal{code, msg})
		}
	}
	add(want.Target != r.ID, CodeOtherTarget, "a different release was asked for")
	add(want.Fingerprint == "" || want.Fingerprint != r.Fingerprint, CodeConfigChanged, "the configuration changed since it was parked")
	add(!r.Paused, CodeNotPaused, "the old release is not paused")
	add(r.Wanted <= 0 || r.Replicas < r.Wanted, CodeIncomplete, "a replica of the old release is missing")
	add(c.Expired(*r, now), CodeExpired, "the undo window has passed")
	return append(out, ThawHeadroom(c, m, r.Footprint, r.Resident)...)
}

// CheckKeep returns why a parked release should be removed now; none means
// leave it. newDeploy is true once a later release has started deploying.
func CheckKeep(c Config, r Release, m Memory, newDeploy bool, now time.Time) []Refusal {
	var out []Refusal
	add := func(bad bool, code Code, msg string) {
		if bad {
			out = append(out, Refusal{code, msg})
		}
	}
	add(!c.Enabled, CodeDisabled, "instant undo is off")
	add(newDeploy, CodeSuperseded, "a newer deploy replaces it")
	add(c.Expired(r, now), CodeExpired, "the undo window has passed")
	add(m.Total > 0 && m.Available < c.Floor(m.Total), CodeLowMemory, "the host is low on memory")
	return out
}
