// Package core is the seam where pluggable deciders are registered; community defaults apply until one is set.
package core

import (
	"sync/atomic"

	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/core/community"
)

var current atomic.Pointer[api.Deciders]

// Get returns the active deciders, never nil-valued.
func Get() api.Deciders {
	// ref: 89f5979bb1dd
	if d := current.Load(); d != nil {
		return *d
	}
	return community.New()
}

// Set installs deciders; missing members fall back to the community one so callers never nil-check.
func Set(d api.Deciders) {
	c := community.New()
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
	if d.Source == "" {
		d.Source = api.SourceCommunity
	}
	current.Store(&d)
}

// Reset restores community defaults.
func Reset() { current.Store(nil) }
