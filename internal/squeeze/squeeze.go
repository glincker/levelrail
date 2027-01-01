package squeeze

import (
	"cmp"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/hostpressure"
)

// Action is what may be done to a candidate.
type Action string

// Actions. Pausing alone frees nothing, so both end in a reclaim to swap.
const (
	ActionPauseReclaim Action = "pause_reclaim"
	ActionReclaim      Action = "reclaim"
)

// Reason says why a whole pass or one app was left alone.
type Reason string

// Pass level reasons.
const (
	ReasonDisabled   Reason = "disabled"
	ReasonNoPressure Reason = "no_pressure"
	ReasonNoSwap     Reason = "no_swap"
)

// App level reasons.
const (
	ReasonDatabase    Reason = "database"
	ReasonNotOptedIn  Reason = "not_opted_in"
	ReasonNoWake      Reason = "no_wake_path"
	ReasonBusy        Reason = "operation_in_flight"
	ReasonConnections Reason = "open_connections"
	ReasonDependents  Reason = "awake_dependents"
	ReasonCanary      Reason = "canary_target"
	ReasonUnknown     Reason = "activity_unknown"
	ReasonActive      Reason = "recent_activity"
	ReasonCooldown    Reason = "wake_cooldown"
	ReasonStale       Reason = "no_fresh_sample"
	ReasonSmall       Reason = "too_small"
	ReasonSqueezed    Reason = "already_reclaimed"
	ReasonNotNeeded   Reason = "target_met"
)

// App is one local app's state and latest memory sample, gathered by the caller.
type App struct {
	Name string
	// Database covers managed databases and known database images.
	Database bool
	// OptedIn is the per app "may be squeezed" mark.
	OptedIn bool
	// WakeOnRequest says something unpauses the app when traffic arrives.
	WakeOnRequest     bool
	Paused            bool
	Reclaimed         bool
	OperationInFlight bool
	OpenConnections   int
	AwakeDependents   bool
	CanaryTarget      bool
	// LastActivity is the newest real request or network use; zero means unknown.
	LastActivity time.Time
	LastWake     time.Time
	MemoryBytes  int64
	SampledAt    time.Time
}

// Input is everything Decide needs.
type Input struct {
	Now   time.Time
	State hostpressure.State
	Host  hostpressure.Sample
	Apps  []App
}

// Candidate is one app to squeeze. ExpectedBytes is an upper bound, not a promise.
type Candidate struct {
	App           string `json:"app"`
	Action        Action `json:"action"`
	MemoryBytes   int64  `json:"memory_bytes"`
	ExpectedBytes int64  `json:"expected_bytes"`
	// Applied is set while a reclaim limit can be reverted.
	Applied *AppliedLimit `json:"applied,omitempty"`
}

// AppliedLimit is the reclaim limit in place on an app; 0 previous bytes means it had none.
type AppliedLimit struct {
	PreviousMemoryBytes int64     `json:"previous_memory_bytes"`
	MemoryBytes         int64     `json:"memory_bytes"`
	AppliedAt           time.Time `json:"applied_at"`
}

// Skip is one app left alone and why.
type Skip struct {
	App    string `json:"app"`
	Reason Reason `json:"reason"`
	// Applied is set while a reclaim limit can be reverted.
	Applied *AppliedLimit `json:"applied,omitempty"`
}

// Plan is the decision for one pass. Blocked is set when no app was considered.
type Plan struct {
	Blocked       Reason      `json:"blocked,omitempty"`
	TargetBytes   int64       `json:"target_bytes"`
	ExpectedBytes int64       `json:"expected_bytes"`
	Candidates    []Candidate `json:"candidates"`
	Skipped       []Skip      `json:"skipped"`
}

// Decide picks the least recently used eligible apps until the memory target is
// expected to be met. It is pure, and anything unknown leaves the app alone.
func Decide(c Config, in Input) Plan {
	// ref: 404ec4d28c63
	if !c.Enabled {
		return Plan{Blocked: ReasonDisabled}
	}
	c = c.Normalized()
	if in.State.Rank() < c.MinState.Rank() {
		return Plan{Blocked: ReasonNoPressure}
	}
	if in.Host.SwapFree <= 0 {
		return Plan{Blocked: ReasonNoSwap}
	}
	var p Plan
	p.TargetBytes = max(int64(float64(in.Host.MemTotal)*c.TargetAvailPercent/100)-in.Host.MemAvailable, 0)
	if p.TargetBytes == 0 {
		p.Blocked = ReasonNoPressure
		return p
	}

	apps := slices.Clone(in.Apps)
	slices.SortFunc(apps, func(a, b App) int {
		return cmp.Or(a.LastActivity.Compare(b.LastActivity), cmp.Compare(b.MemoryBytes, a.MemoryBytes), cmp.Compare(a.Name, b.Name))
	})
	swap := in.Host.SwapFree
	for _, a := range apps {
		reason := exclude(c, a, in.Now)
		if reason == "" {
			switch {
			case p.ExpectedBytes >= p.TargetBytes || len(p.Candidates) >= c.MaxPerPass:
				reason = ReasonNotNeeded
			case swap < c.MinBytes:
				reason = ReasonNoSwap
			}
		}
		if reason != "" {
			p.Skipped = append(p.Skipped, Skip{App: a.Name, Reason: reason})
			continue
		}
		action := ActionPauseReclaim
		if a.Paused {
			action = ActionReclaim
		}
		expected := min(a.MemoryBytes, swap)
		swap -= expected
		p.ExpectedBytes += expected
		p.Candidates = append(p.Candidates, Candidate{App: a.Name, Action: action, MemoryBytes: a.MemoryBytes, ExpectedBytes: expected})
	}
	return p
}

// exclude returns why a may not be touched, "" when it may.
func exclude(c Config, a App, now time.Time) Reason {
	switch {
	case a.Database:
		return ReasonDatabase
	case !a.OptedIn:
		return ReasonNotOptedIn
	case !a.WakeOnRequest:
		return ReasonNoWake
	case a.OperationInFlight:
		return ReasonBusy
	case a.OpenConnections > 0:
		return ReasonConnections
	case a.AwakeDependents:
		return ReasonDependents
	case a.CanaryTarget:
		return ReasonCanary
	case a.LastActivity.IsZero():
		return ReasonUnknown
	case now.Sub(a.LastActivity) < c.Idle:
		return ReasonActive
	case !a.LastWake.IsZero() && now.Sub(a.LastWake) < c.Cooldown:
		return ReasonCooldown
	case a.Paused && a.Reclaimed:
		return ReasonSqueezed
	case a.SampledAt.IsZero() || now.Sub(a.SampledAt) > c.MaxSampleAge:
		return ReasonStale
	case a.MemoryBytes < c.MinBytes:
		return ReasonSmall
	}
	return ""
}
