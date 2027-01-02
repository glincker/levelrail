package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/changeguard"
	"github.com/glincker/levelrail/internal/configrev"
	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// appChangeGuardResource is the verdict on an app's last config change.
type appChangeGuardResource struct {
	App              string     `json:"app"`
	Revision         int        `json:"revision"`
	PreviousRevision int        `json:"previous_revision"`
	SavedAt          *time.Time `json:"saved_at,omitempty"`
	AppliedAt        *time.Time `json:"applied_at,omitempty"`
	// Changes names what differs; env values are always masked.
	Changes []configrev.FieldChange `json:"changes"`
	changeguard.Result
}

// handleGetAppChangeGuard handles GET /api/v1/apps/{name}/change-guard: whether
// the last config change broke the app. It reads stored samples and changes nothing.
func (rt *Router) handleGetAppChangeGuard(w http.ResponseWriter, r *http.Request) {
	// ref: 42932d1f5e8b
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: change guard: load app failed", err, slog.String("name", name))
		return
	}
	out, err := rt.appChangeGuard(r.Context(), *svc, time.Now())
	if err != nil {
		rt.internalError(w, "api: change guard failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) appChangeGuard(ctx context.Context, svc store.DesiredService, now time.Time) (appChangeGuardResource, error) {
	out := appChangeGuardResource{App: svc.Name, Changes: []configrev.FieldChange{}}
	unknown := func(msg string) (appChangeGuardResource, error) {
		out.Result = changeguard.Result{Verdict: changeguard.VerdictCannotTell, Final: true, Message: msg}
		return out, nil
	}
	revs := rt.configRevisions()
	if revs == nil {
		return unknown("config history is not available")
	}
	list, err := revs.ListAppConfigRevisions(ctx, svc.Name, 1)
	if err != nil {
		return out, fmt.Errorf("list config revisions: %w", err)
	}
	if len(list) == 0 {
		return unknown("no config change has been recorded")
	}
	rev := toConfigRevision(list[0])
	if len(rev.Changes) == 0 {
		return unknown("no config change has been recorded")
	}
	saved := rev.At
	out.Revision, out.PreviousRevision, out.SavedAt = rev.N, rev.N-1, &saved
	out.Changes = maskEnvChanges(rev.Changes)

	cfg, err := rt.changeGuardSettings(ctx, svc.Name)
	if err != nil {
		return out, err
	}
	applied, err := rt.changeAppliedAt(ctx, svc, saved)
	if err != nil {
		return out, err
	}
	var before, after []changeguard.Sample
	if !applied.IsZero() {
		out.AppliedAt = &applied
		if before, after, err = rt.changeSamples(ctx, svc.Name, saved, applied, now, cfg.WatchWindow); err != nil {
			return out, err
		}
	}
	out.Result = changeguard.Judge(changeguard.Change{
		App: svc.Name, Revision: rev.N, PreviousRevision: rev.N - 1, AppliedAt: applied, Changes: out.Changes,
	}, before, after, cfg)
	if out.Verdict == changeguard.VerdictSuspect && rt.deployedBetween(ctx, svc.Name, saved, applied.Add(cfg.WatchWindow)) {
		out.Verdict, out.Reason = changeguard.VerdictCannotTell, ""
		out.Message = "the app failed, but a deploy ran in the same period, so the config change cannot be singled out"
	}
	return out, nil
}

func maskEnvChanges(in []configrev.FieldChange) []configrev.FieldChange {
	out := slices.Clone(in)
	for i := range out {
		if out[i].Kind != configrev.KindEnv {
			continue
		}
		if out[i].From != "" {
			out[i].From = configrev.MaskedValue
		}
		if out[i].To != "" {
			out[i].To = configrev.MaskedValue
		}
	}
	return out
}

func (rt *Router) changeGuardSettings(ctx context.Context, name string) (deploysafety.Effective, error) {
	if rt.deployGate == nil {
		return deploysafety.BuiltinDefaults(), nil
	}
	_, cfg, err := rt.effectiveSafety(ctx, name)
	if err != nil {
		return cfg, fmt.Errorf("load deploy safety settings: %w", err)
	}
	return cfg, nil
}

// changeAppliedAt is the first sign that a container newer than the saved
// change exists, zero when there is none. The save time is never used instead.
func (rt *Router) changeAppliedAt(ctx context.Context, svc store.DesiredService, saved time.Time) (time.Time, error) {
	var applied time.Time
	earlier := func(t time.Time) {
		if t.After(saved) && (applied.IsZero() || t.Before(applied)) {
			applied = t
		}
	}
	if s := rt.appEvents(); s != nil {
		snap, err := s.GetAppliedConfig(ctx, svc.Name)
		if err != nil {
			return applied, fmt.Errorf("load applied config: %w", err)
		}
		if snap != nil {
			earlier(snap.AppliedAt)
		}
	}
	// A release that never became ready has no applied record, only containers.
	if rt.containers != nil && rt.isLocalNode(svc.NodeID) {
		states, err := rt.containers.ListByPrefix(ctx, svc.Name+"-")
		if err != nil {
			rt.logger.Warn("api: change guard: list containers failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
			return applied, nil
		}
		for _, c := range states {
			if application.OwnsContainer(svc.Name, c.Name) {
				earlier(c.Created)
			}
		}
	}
	return applied, nil
}

// changeSamples builds the samples on both sides of the change from stored
// metrics and restart events. Anything between save and apply is left out.
func (rt *Router) changeSamples(ctx context.Context, name string, saved, applied, now time.Time, window time.Duration) (before, after []changeguard.Sample, err error) {
	end := applied.Add(window)
	add := func(s changeguard.Sample) {
		switch {
		case !s.At.After(saved):
			before = append(before, s)
		case s.At.After(applied):
			after = append(after, s)
		}
	}
	if rt.telemetry != nil {
		resourceID := resourceIDForApp(name)
		byTime := map[int64]*changeguard.Sample{}
		// cpu_percent marks that the app was observed even with no traffic.
		for _, metric := range []string{"cpu_percent", telemetry.MetricHTTPRequests, telemetry.MetricHTTPResponses5xx} {
			points, err := rt.telemetry.QueryMetrics(ctx, resourceID, metric, saved.Add(-window), now)
			if err != nil {
				return nil, nil, fmt.Errorf("query %s: %w", metric, err)
			}
			for _, p := range points {
				s := byTime[p.Timestamp.UnixNano()]
				if s == nil {
					s = &changeguard.Sample{At: p.Timestamp}
					byTime[p.Timestamp.UnixNano()] = s
				}
				switch metric {
				case telemetry.MetricHTTPRequests:
					s.Requests += p.Value
				case telemetry.MetricHTTPResponses5xx:
					s.Errors5xx += p.Value
				}
			}
		}
		for _, s := range byTime {
			add(*s)
		}
	}
	if lister, ok := rt.apps.(restartEventLister); ok {
		events, err := lister.ListRestartEvents(ctx, name, rt.RuntimeSettings().Int(ctx, runtimesettings.KeyRestartHistoryKeep))
		if err != nil {
			return nil, nil, fmt.Errorf("list restarts: %w", err)
		}
		for _, e := range events {
			if !e.At.Before(saved.Add(-window)) {
				add(changeguard.Sample{At: e.At, Restarts: 1, OOMKilled: e.OOMKilled})
			}
		}
	}
	// An empty sample past the window tells Judge that it has closed.
	if !now.Before(end) {
		after = append(after, changeguard.Sample{At: now})
	}
	return before, after, nil
}

func (rt *Router) deployedBetween(ctx context.Context, name string, from, to time.Time) bool {
	if rt.deployAttempts == nil {
		return false
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
	if err != nil {
		rt.logger.Warn("api: change guard: list deploys failed", slog.String("name", name), slog.String("error", err.Error()))
		return true
	}
	return slices.ContainsFunc(attempts, func(a store.DeployAttempt) bool {
		return a.StartedAt.After(from) && !a.StartedAt.After(to)
	})
}
