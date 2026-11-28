package main

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/buildrunners"
)

// demandRingCap is an internal memory bound on remembered demands, not a user setting.
const demandRingCap = 256

// demandFallbackAge applies only before the settings service is bound.
const demandFallbackAge = 10 * time.Minute

// demandRing keeps the most recent build demands in memory for the elastic preview.
type demandRing struct {
	mu      sync.Mutex
	items   []build.Demand
	maxAge  func(context.Context) time.Duration
	nowFunc func() time.Time
}

var buildDemands = &demandRing{maxAge: func(context.Context) time.Duration { return demandFallbackAge }, nowFunc: time.Now}

func (d *demandRing) record(in build.Demand) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.items) >= demandRingCap {
		d.items = append(d.items[:0], d.items[1:]...)
	}
	d.items = append(d.items, in)
}

// ClearElasticDemand drops the remembered demands for arch once a runner was created for them.
func (d *demandRing) ClearElasticDemand(arch string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	kept := d.items[:0]
	for _, it := range d.items {
		if it.Arch != arch {
			kept = append(kept, it)
		}
	}
	d.items = kept
}

// ElasticDemands returns the demands younger than the wait window, so a stale build never asks for a runner.
func (d *demandRing) ElasticDemands(ctx context.Context) []buildrunners.Demand {
	age := d.maxAge(ctx)
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []buildrunners.Demand{}
	now := d.nowFunc()
	for _, it := range d.items {
		if now.Sub(it.At) > age {
			continue
		}
		kind := buildrunners.KindCapacity
		if it.Kind == build.FallbackPlatformMissing {
			kind = buildrunners.KindPlatform
		}
		out = append(out, buildrunners.Demand{App: it.App, Arch: it.Arch, Kind: kind})
	}
	return out
}

// platformWaitFor is the bounded wait a build gets for a missing platform; zero until the settings bind and whenever the module is off.
var platformWaitFor atomic.Pointer[func(context.Context) time.Duration]

// buildDemandOption feeds the build router's fallbacks into the ring and lets a build wait for a runner.
func buildDemandOption() build.RouterOption {
	return func(r *build.Router) {
		r.SetDemandHook(buildDemands.record)
		build.WithRouterPlatformWait(func(ctx context.Context) time.Duration {
			if f := platformWaitFor.Load(); f != nil {
				return (*f)(ctx)
			}
			return 0
		})(r)
	}
}

// bindBuildDemand shows the ring in the elastic preview and reads the wait window from settings.
func bindBuildDemand(router *api.Router) {
	if rs := router.RuntimeSettings(); rs != nil {
		buildDemands.maxAge = func(ctx context.Context) time.Duration {
			if s := rs.Int(ctx, api.KeyElasticRunnersMaxWait); s > 0 {
				return time.Duration(s) * time.Second
			}
			return demandFallbackAge
		}
		wait := func(ctx context.Context) time.Duration {
			if !rs.Bool(ctx, api.KeyElasticRunnersEnabled) {
				return 0
			}
			return time.Duration(rs.Int(ctx, api.KeyElasticRunnersMaxWait)) * time.Second
		}
		platformWaitFor.Store(&wait)
	}
	router.SetElasticRunnerSources(buildDemands, nil)
}
