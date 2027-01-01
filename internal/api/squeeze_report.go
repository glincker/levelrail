package api

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/appsleep"
	"github.com/glincker/levelrail/internal/squeeze"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

type activeDeployLister interface {
	ServicesWithActiveDeploy(ctx context.Context) (map[string]bool, error)
}

// handleSqueezeReport handles GET /api/v1/sleep/reclaimable, a dry run over the
// caller's readable apps on this server. It never pauses or reclaims anything.
func (rt *Router) handleSqueezeReport(w http.ResponseWriter, r *http.Request) {
	// ref: 9231b4aab9a7
	canRead, err := rt.scopedAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: squeeze report: resolve caller", err)
		return
	}
	report, err := rt.squeezeReportFor(r.Context(), rt.withoutDeployCopies(r.Context(), canRead), time.Now())
	if err != nil {
		rt.internalError(w, "api: squeeze report: read apps", err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// squeezeReportFor builds the dry run report over the apps canRead accepts.
func (rt *Router) squeezeReportFor(ctx context.Context, canRead func(string) bool, now time.Time) (squeeze.Report, error) {
	cfg := squeeze.ConfigFromEnv(nil)
	in := squeeze.Input{Now: now}
	apps, err := rt.squeezeApps(ctx, canRead, now, cfg.MaxSampleAge)
	if err != nil {
		return squeeze.Report{}, err
	}
	in.Apps = apps
	known := false
	if rt.hostPressure != nil {
		st := rt.hostPressure.Status()
		in.State, in.Host, known = st.State, st.Sample, st.Source != "unavailable"
	}
	report := squeeze.BuildReport(cfg, in, known)
	if err := rt.addAppliedLimits(ctx, &report, canRead); err != nil {
		return squeeze.Report{}, fmt.Errorf("add applied limits: %w", err)
	}
	return report, nil
}

// squeezeApps gathers planner facts. A fact that cannot be read stays zero,
// which makes the planner leave the app out.
func (rt *Router) squeezeApps(ctx context.Context, canRead func(string) bool, now time.Time, maxAge time.Duration) ([]squeeze.App, error) {
	fleet, err := rt.sleepFleet(ctx)
	if err != nil {
		return nil, fmt.Errorf("load fleet: %w", err)
	}
	rows, err := rt.appSleep.ListAppSleep(ctx)
	if err != nil {
		return nil, fmt.Errorf("list sleep settings: %w", err)
	}
	settings := make(map[string]store.AppSleep, len(rows))
	for _, a := range rows {
		settings[a.ServiceName] = a
	}
	var ops map[string]bool
	lister, opsKnown := rt.appSleep.(activeDeployLister)
	if opsKnown {
		if ops, err = lister.ServicesWithActiveDeploy(ctx); err != nil {
			return nil, fmt.Errorf("list active deploys: %w", err)
		}
	}
	memory := map[string]telemetry.Sample{}
	if rt.telemetry != nil {
		samples, err := rt.telemetry.LatestByMetric(ctx, appsleep.MetricUsageMemory)
		if err != nil {
			return nil, fmt.Errorf("read memory metrics: %w", err)
		}
		for _, s := range samples {
			memory[s.ResourceID] = s
		}
	}
	var out []squeeze.App
	for name, svc := range fleet.Services {
		// A stopped app holds no memory; another server's memory is not this host's.
		if !canRead(name) || svc.Suspended || !rt.isLocalNode(svc.NodeID) {
			continue
		}
		setting := settings[name]
		facts := fleet.Facts(&svc, setting, rt.sleepPortWake)
		a := squeeze.App{
			Name:            name,
			Database:        facts.IsManagedDatabase || facts.StatefulImage,
			OptedIn:         setting.IdleMinutes > 0,
			WakeOnRequest:   squeezeCanWake(facts),
			AwakeDependents: len(fleet.AwakeDependents(name)) > 0,
			CanaryTarget:    facts.CanaryTarget,
			LastWake:        setting.Since,
		}
		a.OperationInFlight = ops[name]
		if opsKnown && rt.sleepActivity != nil {
			if snap, ok := rt.sleepActivity.Snapshot(name); ok && snap.HeldBy == "" {
				d := snap.Decision
				a.OpenConnections = snap.OpenConnections
				// An old decision may predate traffic, so it counts as unknown.
				if !d.LastActivity.IsZero() && now.Sub(d.LastActivity.Add(d.IdleFor)) <= maxAge {
					a.LastActivity = d.LastActivity
				}
			}
		}
		if s, ok := memory[resourceIDForApp(name)]; ok {
			if u := appsleep.UsageFromSamples([]telemetry.Sample{s}, nil, svc.Replicas); u.MemoryBytes != nil {
				a.MemoryBytes, a.SampledAt = *u.MemoryBytes, s.Timestamp
			}
		}
		out = append(out, a)
	}
	return out, nil
}

// squeezeCanWake says a request can bring the app back. Database and canary
// blockers have their own planner reasons.
func squeezeCanWake(f appsleep.Facts) bool {
	for _, b := range appsleep.Evaluate(f).Blockers {
		if b.Code != appsleep.CodeDatabase && b.Code != appsleep.CodeCanaryTarget {
			return false
		}
	}
	return f.HasDomain || (len(f.PinnedPorts) > 0 && f.PortWakeEnabled && f.PortWakeSupported)
}
