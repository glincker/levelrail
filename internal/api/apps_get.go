package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/deploytrace"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// handleGetApp handles GET /api/v1/apps/{name}.
func (rt *Router) handleGetApp(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		rt.writeAppNotFound(r.Context(), w, name)
		return
	}
	if err != nil {
		rt.internalError(w, "api: get app failed", err, slog.String("name", name))
		return
	}
	resource := rt.appOut(r.Context(), *svc)
	tagNames, err := rt.appTagNames(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: get app: load tags failed", err, slog.String("name", name))
		return
	}
	resource.Tags = tagNames
	if t, ok := rt.appK8sTargetOf(r.Context(), name); ok {
		resource.Target = &appTarget{Kind: appTargetKindK8s, Cluster: t.Cluster, Namespace: t.Namespace}
	}
	resource.EnvVersion = rt.envVersionOf(r.Context(), name)
	resource.AppKind, resource.KindSource = classifyApp(kindInputFor(*svc, rt.appHasJobs(r.Context(), name)))
	rt.attachSecretPolicy(r.Context(), &resource, *svc)
	pendingImage := ""
	if serving, ok := rt.lastServingImage(r.Context(), *svc); ok {
		pendingImage, resource.Image = resource.Image, serving
	}
	notes := rt.templateNotesFor(r.Context(), *svc)
	helpers, helpersNote := rt.appHelpers(r.Context(), svc)
	writeJSON(w, http.StatusOK, appWithRequests{
		appResource:              resource,
		Status:                   rt.appStatusOf(r.Context(), *svc),
		Helpers:                  helpers,
		HelpersNote:              helpersNote,
		ManagedByStack:           rt.loadStackOwners(r.Context()).of("App", "App/"+name),
		PendingImage:             pendingImage,
		Requests:                 rt.requestSummaryFor(r, name),
		PreviousReleaseHeldUntil: rt.previousReleaseHeldUntil(r.Context(), name),
		FallbackURL:              rt.fallbackURLFor(r.Context(), *svc),
		StrategyReason:           notes.strategyReason,
		MemoryFromTemplate:       notes.memoryFromTemplate,
		ReplicaSpread:            rt.replicaSpreadNoteFor(r.Context(), *svc),
		DeployPause:              rt.deployPauseFor(r.Context(), *svc),
		InstantUndo:              rt.instantUndoFor(r.Context(), *svc),
	})
}

// previousReleaseHeldUntil is when the held previous release is due for
// removal, nil when none is held or the hold has already lapsed.
func (rt *Router) previousReleaseHeldUntil(ctx context.Context, name string) *time.Time {
	events := rt.appEvents()
	if events == nil {
		return nil
	}
	applied, err := events.GetAppliedConfig(ctx, name)
	if err != nil || applied == nil || !applied.HeldUntil.After(time.Now()) {
		return nil
	}
	until := applied.HeldUntil.UTC()
	return &until
}

// appWithRequests is GET /api/v1/apps/{name}'s body: the app plus its recent
// ingress request summary (rate, error rate, p95), omitted without telemetry.
type appWithRequests struct {
	appResource
	// Status is the same summary the app list shows, omitted when it could not be read.
	Status *appStatusSummary `json:"status,omitempty"`
	// Helpers is the live state of each init step and sidecar instance.
	Helpers        []appHelperResource       `json:"helpers,omitempty"`
	HelpersNote    string                    `json:"helpers_note,omitempty"`
	ManagedByStack string                    `json:"managed_by_stack,omitempty"`
	Requests       *telemetry.RequestSummary `json:"requests,omitempty"`
	// PendingImage is the desired image while a rollout to it is in progress
	// or failed, with Image then the last image confirmed serving.
	PendingImage string `json:"pending_image,omitempty"`
	// PreviousReleaseHeldUntil is when the kept previous release, an instant
	// rollback target, is removed. Omitted when none is held.
	PreviousReleaseHeldUntil *time.Time `json:"previous_release_held_until,omitempty"`
	// FallbackURL is the automatic sslip.io URL the app is routed under, also
	// beside its own domains. Omitted when none is routed.
	FallbackURL string `json:"fallback_url,omitempty"`
	// StrategyReason is why a template pinned the current strategy, shown only while the strategy still matches.
	StrategyReason string `json:"strategy_reason,omitempty"`
	// MemoryFromTemplate is true while the memory limit is the one the template recommended.
	MemoryFromTemplate bool `json:"memory_from_template,omitempty"`
	// ReplicaSpread says why several replicas share one server and what to change.
	ReplicaSpread *replicaSpreadNote `json:"replica_spread,omitempty"`
	// DeployPause is set only when the next deploy will interrupt the app.
	DeployPause *deployPause `json:"deploy_pause,omitempty"`
	// InstantUndo says whether a rollback only has to start the parked release.
	InstantUndo *application.InstantUndoStatus `json:"instant_undo,omitempty"`
}

// deployPause is why the next deploy stops the running release first.
type deployPause struct {
	// Cause is "volume", "port" or "recreate".
	Cause string `json:"cause"`
	// LastStartSeconds is the last successful start, create to ready; 0 when unmeasured.
	LastStartSeconds int `json:"last_start_seconds,omitempty"`
	// HoldSeconds is how long domain requests wait during the pause; 0 when not held.
	HoldSeconds int `json:"hold_seconds,omitempty"`
}

// deployPauseFor is nil when releases overlap, nothing was ever released, or
// the rollout budget would refuse the stop.
func (rt *Router) deployPauseFor(ctx context.Context, svc store.DesiredService) *deployPause {
	if svc.Suspended || svc.Replicas == 0 || svc.RunsToCompletion() {
		return nil
	}
	cause := application.StopFirstCause(&svc, rt.runtimeSettings.Bool(ctx, runtimesettings.KeyDeployStopFirstDefault))
	if cause == "" {
		return nil
	}
	if src, ok := rt.apps.(application.RolloutPolicySource); ok && cause != application.StopFirstRecreate {
		if p, found, err := src.GetRolloutPolicy(ctx, svc.Name); err == nil && found && application.RolloutFloor(p) > 0 {
			return nil
		}
	}
	last, ok := rt.lastSucceededAttempt(ctx, svc.Name)
	if !ok {
		return nil
	}
	out := &deployPause{Cause: cause, LastStartSeconds: startSeconds(rt.traceRows(ctx, last.ID))}
	routed := ingress.ServesHTTP(svc) && (len(svc.Domains) > 0 || rt.fallbackURLFor(ctx, svc) != "")
	if routed && svc.Replicas <= 1 && !store.IsCanaryService(svc.Name) {
		window, _ := rt.runtimeSettings.DeployHold(ctx)
		out.HoldSeconds = int(window / time.Second)
	}
	return out
}

// lastSucceededAttempt looks at the newest page of attempts only.
func (rt *Router) lastSucceededAttempt(ctx context.Context, name string) (store.DeployAttempt, bool) {
	if rt.deployAttempts == nil {
		return store.DeployAttempt{}, false
	}
	rows, err := rt.newestAttempts(ctx, name)
	if err != nil {
		rt.logger.Warn("api: deploy pause: list deploy attempts failed", slog.String("name", name), slog.String("error", err.Error()))
		return store.DeployAttempt{}, false
	}
	for _, a := range rows {
		if a.Status == store.DeployAttemptStatusSucceeded {
			return a, true
		}
	}
	return store.DeployAttempt{}, false
}

// newestAttempts returns name's newest page of deploy attempts.
func (rt *Router) newestAttempts(ctx context.Context, name string) ([]store.DeployAttempt, error) {
	if p, ok := rt.deployAttempts.(deployAttemptPager); ok {
		return p.ListDeployAttemptsPage(ctx, name, nil, lastServingPage)
	}
	return rt.deployAttempts.ListDeployAttempts(ctx, name)
}

// inheritCommit gives a restart or start the commit of the image it runs again, since its row becomes
// the live one. A newer succeeded attempt with another image ends the search.
func (rt *Router) inheritCommit(ctx context.Context, a *store.DeployAttempt) {
	if a.Source != store.DeployAttemptSourceRestart && a.Source != store.DeployAttemptSourceStart {
		return
	}
	rows, err := rt.newestAttempts(ctx, a.ServiceName)
	if err != nil {
		rt.logger.Warn("api: record deploy attempt: read commit failed", slog.String("error", err.Error()), slog.String("name", a.ServiceName))
		return
	}
	for _, prev := range rows {
		if prev.Status != store.DeployAttemptStatusSucceeded {
			continue
		}
		if prev.Image != a.Image {
			return
		}
		if prev.CommitSHA != "" {
			a.CommitSHA, a.Branch, a.CommitMessage, a.Author = prev.CommitSHA, prev.Branch, prev.CommitMessage, prev.Author
			return
		}
	}
}

// startSeconds spans the create path (image pull included) to the last ready
// or cutover mark, rounded up; 0 when the trace lacks either end.
func startSeconds(trace []store.DeployTraceStep) int {
	var from, to time.Time
	started := false
	for _, s := range trace {
		switch s.Step {
		case deploytrace.StepConfigValidate:
			if from.IsZero() || s.StartedAt.Before(from) {
				from = s.StartedAt
			}
		case deploytrace.StepContainerStart, deploytrace.StepReadinessGate, deploytrace.StepCutover:
			if s.Status != store.TraceStatusDone {
				continue
			}
			started = started || s.Step == deploytrace.StepContainerStart
			for _, at := range []time.Time{s.StartedAt, s.EndedAt} {
				if at.After(to) {
					to = at
				}
			}
		}
	}
	if !started || from.IsZero() || !to.After(from) {
		return 0
	}
	return int((to.Sub(from) + time.Second - 1) / time.Second)
}

// fallbackURLFor returns the automatic https URL svc answers on, or "" when
// the ingress routes none (see servedAutoHost).
func (rt *Router) fallbackURLFor(ctx context.Context, svc store.DesiredService) string {
	if !ingress.ServesHTTP(svc) {
		return ""
	}
	// The name first: an app that can have none costs no further reads.
	host, ok := rt.autoHost(ctx, svc.Name)
	if !ok {
		return ""
	}
	s, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil || !rt.servesAutoHost(ctx, s, svc, host) {
		return ""
	}
	return rt.ingressHTTPSURL(s, host)
}

// ingressHTTPSURL is "https://host" with the port clients actually use: the
// public HTTPS port setting when set (or 443 behind an upstream TLS proxy),
// else the ingress listen port, so a link reaches this ingress and not
// whatever owns 443 on the host.
func (rt *Router) ingressHTTPSURL(s store.IngressSettings, host string) string {
	if u, ok := rt.localAppURL(host); ok {
		return u
	}
	return httpsURL(host, rt.publicLinkPort(s))
}

// publicHTTPSURL is "https://host" for a hostname served by this platform,
// carrying the explicit public port only when one is configured.
func (rt *Router) publicHTTPSURL(ctx context.Context, host string) string {
	if u, ok := rt.localAppURL(host); ok {
		return u
	}
	s, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return httpsURL(host, 0)
	}
	return rt.ingressHTTPSURL(s, host)
}

// publicURLFunc binds publicHTTPSURL for compose SERVICE_URL variables.
func (rt *Router) publicURLFunc(ctx context.Context) func(host string) string {
	return func(host string) string { return rt.publicHTTPSURL(ctx, host) }
}

// previewURLFor is publicHTTPSURL for a possibly empty preview domain.
func (rt *Router) previewURLFor(ctx context.Context, domain string) string {
	if domain == "" {
		return ""
	}
	return rt.publicHTTPSURL(ctx, domain)
}

// httpsURL omits the port when it is unset or the scheme default.
func httpsURL(host string, port int) string {
	if port == 0 || port == defaultDoctorHTTPSPort {
		return "https://" + host
	}
	return "https://" + host + ":" + strconv.Itoa(port)
}

// linkHTTPSPort is the port a link must carry to reach this ingress: the live
// bound port when the configured one is ephemeral (0), else the configured one.
func (rt *Router) linkHTTPSPort() int {
	if rt.doctorHTTPSPort == 0 && rt.ingressBoundPorts != nil {
		if _, https := rt.ingressBoundPorts(); https > 0 {
			return https
		}
	}
	return rt.doctorHTTPSPort
}

// linkHTTPPort is linkHTTPSPort for plain http.
func (rt *Router) linkHTTPPort() int {
	if rt.doctorHTTPPort == 0 && rt.ingressBoundPorts != nil {
		if http, _ := rt.ingressBoundPorts(); http > 0 {
			return http
		}
	}
	return rt.doctorHTTPPort
}

// appHasJobs is one indexed lookup on the detail path only; the list batches it instead.
func (rt *Router) appHasJobs(ctx context.Context, name string) bool {
	n, err := rt.scheduledTasks.CountScheduledTasksForService(ctx, name)
	return err == nil && n > 0
}
