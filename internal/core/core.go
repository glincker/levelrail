// Package core is the seam where pluggable deciders are registered; built-in defaults apply until one is set.
package core

import (
	"sync/atomic"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/core/builtin"
)

var current atomic.Pointer[api.Deciders]

// Get returns the active deciders, never nil-valued.
func Get() api.Deciders {
	// ref: 89f5979bb1dd
	if d := current.Load(); d != nil {
		return *d
	}
	return builtin.New()
}

// Set installs deciders; missing members fall back to the built-in one so callers never nil-check.
func Set(d api.Deciders) {
	c := builtin.New()
	if d.Placement == nil {
		d.Placement = c.Placement
	}
	if d.Failover == nil {
		d.Failover = c.Failover
	}
	if d.Mesh == nil {
		d.Mesh = c.Mesh
	}
	if d.Diagnosis == nil {
		d.Diagnosis = c.Diagnosis
	}
	if d.Mobile == nil {
		d.Mobile = c.Mobile
	}
	if d.Trust == nil {
		d.Trust = c.Trust
	}
	if d.Posture == nil {
		d.Posture = c.Posture
	}
	if d.Rollout == nil {
		d.Rollout = c.Rollout
	}
	if d.Sleep == nil {
		d.Sleep = c.Sleep
	}
	if d.Source == "" {
		d.Source = api.SourceBuiltin
	}
	current.Store(&d)
}

// Reset restores built-in defaults.
func Reset() { current.Store(nil) }
