package spec

import (
	"fmt"

	"github.com/glincker/levelrail/internal/rolloutpolicy"
)

// Rollout is a service's rolling deploy and disruption budget settings.
// Each value is an int ("2") or a percent of replicas ("25%"); unset
// fields fall back to the APP_ROLLOUT_* env defaults.
type Rollout struct {
	MaxSurge       string `yaml:"max_surge,omitempty"`
	MaxUnavailable string `yaml:"max_unavailable,omitempty"`
	MinAvailable   string `yaml:"min_available,omitempty"`
	// ProgressDeadline stops a rollout that has not finished in this long,
	// leaving the previous release serving; MinReady keeps a new wave ready this long before the next.
	ProgressDeadline string `yaml:"progress_deadline,omitempty"`
	MinReady         string `yaml:"min_ready,omitempty"`
	// DrainDelay keeps a replaced replica running this long after it leaves the load balancer.
	DrainDelay string `yaml:"drain_delay,omitempty"`
}

// Policy converts the block to its rolloutpolicy form; nil is empty.
func (r *Rollout) Policy() rolloutpolicy.Policy {
	if r == nil {
		return rolloutpolicy.Policy{}
	}
	return rolloutpolicy.Policy{
		MaxSurge: r.MaxSurge, MaxUnavailable: r.MaxUnavailable, MinAvailable: r.MinAvailable,
		ProgressDeadline: r.ProgressDeadline, MinReady: r.MinReady, DrainDelay: r.DrainDelay,
	}
}

// Validate checks the block's values; nil is valid.
func (r *Rollout) Validate(name string) error {
	if r == nil {
		return nil
	}
	if err := r.Policy().Validate(); err != nil {
		return fmt.Errorf("spec: service %q: %w", name, err)
	}
	return nil
}
