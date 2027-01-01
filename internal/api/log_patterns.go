package api

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/logpattern"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/telemetry"
)

const logPatternFeedCache = 5 * time.Minute

// LogPatternStore keeps mutes and reads deploy times.
type LogPatternStore interface {
	logpattern.Mutes
	LatestSuccessfulDeploys(ctx context.Context, services []string) (map[string]time.Time, error)
}

type logPatternState struct {
	store LogPatternStore

	mu     sync.Mutex
	at     time.Time
	counts map[string]int
}

// WithLogPatterns enables new error pattern detection after deploys.
func WithLogPatterns(s LogPatternStore) Option {
	// ref: c96a58176c4c
	return func(rt *Router) { rt.logPatterns = &logPatternState{store: s} }
}

type logPatternsResource struct {
	DeployedAt *time.Time            `json:"deployed_at,omitempty"`
	Patterns   []telemetry.Signature `json:"patterns"`
	Muted      int                   `json:"muted"`
}

func (rt *Router) registerLogPatternRoutes(mux *http.ServeMux) {
	// Error patterns first seen after the app's last successful deploy.
	mux.HandleFunc("GET /api/v1/apps/{name}/log-patterns", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleLogPatterns))
	// Silences one pattern of the app.
	mux.HandleFunc("PUT /api/v1/apps/{name}/log-patterns/{id}/mute", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleMuteLogPattern))
	// Lifts the silence.
	mux.HandleFunc("DELETE /api/v1/apps/{name}/log-patterns/{id}/mute", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleMuteLogPattern))
}

func (rt *Router) newLogPatterns(ctx context.Context, app, resourceID string, deployedAt time.Time) (logpattern.Result, error) {
	muted, err := rt.logPatterns.store.ListLogPatternMutes(ctx, app)
	if err != nil {
		return logpattern.Result{}, err
	}
	return logpattern.NewSince(ctx, rt.telemetry, resourceID, muted, deployedAt, time.Now())
}

func (rt *Router) handleLogPatterns(w http.ResponseWriter, r *http.Request) {
	if rt.logPatterns == nil || rt.telemetry == nil {
		writeError(w, http.StatusNotImplemented, "log patterns are not configured on this control plane")
		return
	}
	name := r.PathValue("name")
	resourceID, found, err := rt.lookupAppResource(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: log patterns: load app", err, slog.String("name", name))
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	res := logPatternsResource{Patterns: []telemetry.Signature{}}
	deploys, err := rt.logPatterns.store.LatestSuccessfulDeploys(r.Context(), []string{name})
	if err != nil {
		rt.internalError(w, "api: log patterns: load deploys", err, slog.String("name", name))
		return
	}
	if at, ok := deploys[name]; ok {
		res.DeployedAt = &at
		found, err := rt.newLogPatterns(r.Context(), name, resourceID, at)
		if err != nil {
			rt.internalError(w, "api: log patterns: compare", err, slog.String("name", name))
			return
		}
		res.Muted = found.Muted
		res.Patterns = append(res.Patterns, found.Patterns...)
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) handleMuteLogPattern(w http.ResponseWriter, r *http.Request) {
	if rt.logPatterns == nil {
		writeError(w, http.StatusNotImplemented, "log patterns are not configured on this control plane")
		return
	}
	name, id := r.PathValue("name"), r.PathValue("id")
	if len(id) > 128 {
		writeError(w, http.StatusBadRequest, "pattern id is too long")
		return
	}
	if err := rt.logPatterns.store.SetLogPatternMute(r.Context(), name, id, time.Now().UTC().Format(time.RFC3339), r.Method == http.MethodPut); err != nil {
		rt.internalError(w, "api: log patterns: mute", err, slog.String("name", name))
		return
	}
	rt.logPatterns.mu.Lock()
	rt.logPatterns.at = time.Time{}
	rt.logPatterns.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"muted": r.Method == http.MethodPut})
}

// logPatternCounts counts new patterns of recently deployed apps, cached since it reads their logs.
func (rt *Router) logPatternCounts(ctx context.Context) (map[string]int, error) {
	st := rt.logPatterns
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.at.IsZero() && time.Since(st.at) < logPatternFeedCache {
		return st.counts, nil
	}
	window := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyLogPatternWatch)
	counts := map[string]int{}
	if window > 0 {
		svcs, err := rt.apps.ListDesiredServices(ctx)
		if err != nil {
			return nil, err
		}
		names := make([]string, len(svcs))
		for i, s := range svcs {
			names[i] = s.Name
		}
		deploys, err := st.store.LatestSuccessfulDeploys(ctx, names)
		if err != nil {
			return nil, err
		}
		for name, at := range deploys {
			if time.Since(at) > window {
				continue
			}
			res, err := rt.newLogPatterns(ctx, name, resourceIDForApp(name), at)
			if err != nil {
				rt.logger.Warn("api: log patterns: app skipped", slog.String("name", name), slog.String("error", err.Error()))
				continue
			}
			if len(res.Patterns) > 0 {
				counts[name] = len(res.Patterns)
			}
		}
	}
	st.at, st.counts = time.Now(), counts
	return counts, nil
}

// logPatternAttentionItems raises apps with new error patterns the caller can read.
func (rt *Router) logPatternAttentionItems(r *http.Request) []attention.Item {
	if rt.logPatterns == nil || rt.telemetry == nil || rt.runtimeSettings == nil {
		return nil
	}
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	counts, err := rt.logPatternCounts(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: log patterns failed", slog.String("error", err.Error()))
		return nil
	}
	var apps []string
	for app := range counts {
		if canRead(app) {
			apps = append(apps, app)
		}
	}
	slices.Sort(apps)
	items := make([]attention.Item, 0, len(apps))
	for _, app := range apps {
		items = append(items, feedItem(attention.Warning, attention.KindLogPatternNew, app,
			strconv.Itoa(counts[app])+" new error pattern(s) since the last deploy.", map[string]string{"app": app}))
	}
	return items
}
