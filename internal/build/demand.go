package build

import (
	"log/slog"
	"sync/atomic"
	"time"
)

// FallbackKind says why a build ran on the control plane instead of a runner.
type FallbackKind string

// Fallback kinds. Only the first four set below mean a runner could have helped; the rest are choices or faults.
const (
	FallbackNone             FallbackKind = ""
	FallbackNoBuildNodes     FallbackKind = "no_build_nodes"
	FallbackNoNodeOnline     FallbackKind = "no_node_online"
	FallbackPlatformMissing  FallbackKind = "platform_missing"
	FallbackCapacity         FallbackKind = "capacity"
	FallbackLabelMissing     FallbackKind = "label_missing"
	FallbackPinned           FallbackKind = "pinned_unusable"
	FallbackTrustBlocked     FallbackKind = "trust_blocked"
	FallbackControlPlaneMode FallbackKind = "control_plane_mode"
	FallbackUnconfigured     FallbackKind = "unconfigured"
	// FallbackPlacementOrder is a build the placement order sent to the control plane on purpose.
	FallbackPlacementOrder FallbackKind = "placement_order"
	// FallbackControlPlaneBlocked is a build with no usable runner that the policy never forbids the control plane to take.
	FallbackControlPlaneBlocked FallbackKind = "control_plane_blocked"
	// FallbackDriverMissing is a build whose driver no usable runner offers.
	FallbackDriverMissing FallbackKind = "driver_missing"
	// FallbackNotGoModule is a build the ko driver refused because the app is not a Go module or ships a Dockerfile.
	FallbackNotGoModule FallbackKind = "not_go_module"
)

// wantsRunner reports whether a new runner could have taken the build.
func (k FallbackKind) wantsRunner() bool {
	switch k {
	case FallbackNoBuildNodes, FallbackNoNodeOnline, FallbackPlatformMissing, FallbackCapacity, FallbackControlPlaneBlocked, FallbackDriverMissing:
		return true
	}
	return false
}

// Demand is one build that fell back to the control plane when a runner would have served it.
type Demand struct {
	App string
	// Arch is the "os/arch" the build targets, empty when unknown.
	Arch string
	Kind FallbackKind
	At   time.Time
}

// demandSink holds the optional hook; the zero value drops every demand.
type demandSink struct {
	hook atomic.Pointer[func(Demand)]
}

// SetDemandHook registers f to hear about builds a runner could have served; nil clears it.
// The hook runs inline on the build path, so it must return quickly.
func (r *Router) SetDemandHook(f func(Demand)) {
	if f == nil {
		r.demand.hook.Store(nil)
		return
	}
	r.demand.hook.Store(&f)
}

// emit reports d to the hook. A panic is logged and never reaches the build.
func (s *demandSink) emit(logger *slog.Logger, app string, d Decision) {
	if d.Node != "" || !d.Kind.wantsRunner() {
		return
	}
	hp := s.hook.Load()
	if hp == nil {
		return
	}
	defer func() {
		if p := recover(); p != nil && logger != nil {
			logger.Error("build demand hook panicked", slog.Any("panic", p))
		}
	}()
	(*hp)(Demand{App: app, Arch: d.Arch, Kind: d.Kind, At: time.Now()})
}
