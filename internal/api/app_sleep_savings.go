package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/appsleep"
	"github.com/glincker/levelrail/internal/resourceadvisor"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// sleepSavingsResource is measured use times real asleep time; a null figure is unknown.
type sleepSavingsResource struct {
	AsleepSeconds   int64    `json:"asleep_seconds"`
	MeasuredSeconds int64    `json:"measured_seconds"`
	MemoryGiBHours  *float64 `json:"memory_gib_hours"`
	CPUCoreHours    *float64 `json:"cpu_core_hours"`
}

const secondsPerHour = 3600

func toSleepSavingsResource(s store.SleepSavings) sleepSavingsResource {
	// ref: 4f555a0b80b5
	out := sleepSavingsResource{AsleepSeconds: s.AsleepSeconds, MeasuredSeconds: s.MeasuredSeconds}
	if s.MemoryByteSeconds != nil {
		v := *s.MemoryByteSeconds / bytesPerGiB / secondsPerHour
		out.MemoryGiBHours = &v
	}
	if s.CPUPercentSeconds != nil {
		v := *s.CPUPercentSeconds / 100 / secondsPerHour
		out.CPUCoreHours = &v
	}
	return out
}

// sleepSuggestionResource proposes sleep for an app the idle rule found unused.
type sleepSuggestionResource struct {
	WindowSeconds int64 `json:"window_seconds"`
	// MemoryBytes is what the app held over the window (p95), measured.
	MemoryBytes int64 `json:"memory_bytes"`
	IdleMinutes int   `json:"idle_minutes"`
}

// measureSleepUsage reads name's use just before a manual sleep removes its container.
func (rt *Router) measureSleepUsage(ctx context.Context, name string, replicas int, now time.Time) appsleep.Usage {
	if rt.telemetry == nil {
		return appsleep.Usage{}
	}
	window := appsleep.DefaultUsageWindow
	if rt.runtimeSettings != nil {
		window = time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAppSleepUsageWindowMinutes)) * time.Minute
	}
	read := func(metric string) []telemetry.Sample {
		s, err := rt.telemetry.QueryMetrics(ctx, resourceIDForApp(name), metric, now.Add(-window), now)
		if err != nil {
			rt.logger.Warn("api: read usage before sleep failed", slog.String("app", name), slog.String("error", err.Error()))
			return nil
		}
		return s
	}
	return appsleep.UsageFromSamples(read(appsleep.MetricUsageMemory), read(appsleep.MetricUsageCPU), replicas)
}

// sleepSuggestion returns nil unless sleep is off, allowed and the app sat idle
// for the whole advisor window. It never turns anything on.
func (rt *Router) sleepSuggestion(ctx context.Context, svc *store.DesiredService, res appSleepResource, now time.Time) *sleepSuggestionResource {
	if res.Enabled || !res.Eligible || svc.Suspended || rt.telemetry == nil || store.IsCanaryService(svc.Name) {
		return nil
	}
	// A database image is allowed to sleep but should never be proposed.
	for _, w := range res.Warnings {
		if w.Code == appsleep.CodeStatefulImage {
			return nil
		}
	}
	owners, err := rt.domainOwners(ctx)
	if err != nil {
		rt.logger.Warn("api: sleep suggestion: domain owners", slog.String("error", err.Error()))
		return nil
	}
	routed := false
	for _, apps := range owners {
		for _, a := range apps {
			routed = routed || a == svc.Name
		}
	}
	if !routed {
		return nil
	}
	th := rt.advisorThresholds()
	r := resourceadvisor.Resource{Ref: resourceadvisor.Ref{Kind: resourceadvisor.ResourceApp, Name: svc.Name}, ServesTraffic: true}
	read := func(metric string) ([]resourceadvisor.Sample, bool) {
		s, err := rt.telemetry.QueryMetrics(ctx, resourceIDForApp(svc.Name), metric, now.Add(-th.IdleWindow), now)
		if err != nil {
			rt.logger.Warn("api: sleep suggestion: query metric", slog.String("app", svc.Name), slog.String("error", err.Error()))
			return nil, false
		}
		return toAdvisorSamples(s), true
	}
	var memOK, reqOK bool
	r.Memory, memOK = read(appsleep.MetricUsageMemory)
	r.Requests, reqOK = read(telemetry.MetricHTTPRequests)
	// A failed request read would look like silence.
	if !memOK || !reqOK {
		return nil
	}
	f, ok := resourceadvisor.IdleApp(r, th, now)
	if !ok {
		return nil
	}
	lo, hi := sleepIdleBounds()
	return &sleepSuggestionResource{
		WindowSeconds: f.Evidence.WindowSeconds,
		MemoryBytes:   f.Impact.SavingMemoryBytes * int64(max(svc.Replicas, 1)),
		IdleMinutes:   min(max(int(th.SleepIdleMinutes), lo), hi),
	}
}
