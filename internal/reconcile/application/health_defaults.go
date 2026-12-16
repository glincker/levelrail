package application

import "time"

// HealthDefaults are the platform-wide probe timings an app's own spec
// overrides. A zero field falls back to the built-in constant.
type HealthDefaults struct {
	ReadyBudget      time.Duration
	LivenessInterval time.Duration
	LivenessFailures int
	StartupInterval  time.Duration
	StartupFailures  int
	// SelfHealOffByDefault is inverted so the zero value keeps repairs on.
	SelfHealOffByDefault bool
	// ProbeHistory is how many probe results are kept per app.
	ProbeHistory int
	// ProbePersistInterval is how often an unchanged probe result is written again.
	ProbePersistInterval time.Duration
}

// WithHealthDefaults reads the platform probe defaults live on every use, so
// a runtime setting change applies without a restart. A budget set through
// WithReadyBudget still wins.
func WithHealthDefaults(fn func() HealthDefaults) Option {
	// ref: 29ea1567adbc
	return func(ctrl *Controller) { ctrl.healthDefaults = fn }
}

// health resolves the current defaults, filling gaps with the constants.
func (c *Controller) health() HealthDefaults {
	var d HealthDefaults
	if c.healthDefaults != nil {
		d = c.healthDefaults()
	}
	if d.LivenessInterval <= 0 {
		d.LivenessInterval = defaultLivenessInterval
	}
	if d.LivenessFailures <= 0 {
		d.LivenessFailures = defaultLivenessFailures
	}
	if d.StartupInterval <= 0 {
		d.StartupInterval = defaultStartupInterval
	}
	if d.StartupFailures <= 0 {
		d.StartupFailures = defaultStartupFailures
	}
	if d.ProbeHistory <= 0 {
		d.ProbeHistory = defaultProbeHistory
	}
	if d.ProbePersistInterval <= 0 {
		d.ProbePersistInterval = defaultProbePersistInterval
	}
	if c.readyBudgetPinned || d.ReadyBudget <= 0 {
		d.ReadyBudget = c.readyBudget
	}
	return d
}
