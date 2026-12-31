package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/healthpreset"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// Explain states, worst last.
const (
	healthExplainHealthy  = "healthy"
	healthExplainDegraded = "degraded"
	healthExplainFailing  = "failing"
)

// Next step kinds the CLI and dashboard switch on.
const (
	nextStepApplyPreset = "apply_preset"
	nextStepRollback    = "rollback"
	nextStepViewLogs    = "view_logs"
	nextStepNone        = "none"
)

// explainLogMaxRunes keeps the log line to one readable row.
const explainLogMaxRunes = 240

type healthExplainCheck struct {
	Target     string    `json:"target"`
	Error      string    `json:"error,omitempty"`
	StatusCode int       `json:"status_code,omitempty"`
	Since      time.Time `json:"since"`
	LastProbed time.Time `json:"last_probed"`
}

type healthExplainDeploy struct {
	ID        string    `json:"id"`
	Image     string    `json:"image"`
	Status    string    `json:"status"`
	StartedAt time.Time `json:"started_at"`
	Error     string    `json:"error,omitempty"`
}

type healthExplainNextStep struct {
	Kind    string `json:"kind"`
	Preset  string `json:"preset,omitempty"`
	Command string `json:"command,omitempty"`
}

// appHealthExplainResource answers "why is this red or amber" from signals the router already holds.
type appHealthExplainResource struct {
	AppName      string                `json:"app_name"`
	State        string                `json:"state"`
	FailingCheck *healthExplainCheck   `json:"failing_check,omitempty"`
	Restarts     *int                  `json:"restarts,omitempty"`
	Crashloop    bool                  `json:"crashloop"`
	LastDeploy   *healthExplainDeploy  `json:"last_deploy,omitempty"`
	LogError     string                `json:"log_error,omitempty"`
	NextStep     healthExplainNextStep `json:"next_step"`
	ComputedAt   time.Time             `json:"computed_at"`
}

// handleGetAppHealthExplain handles GET /api/v1/apps/{name}/health-explain, computed fresh per call.
func (rt *Router) handleGetAppHealthExplain(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ctx := r.Context()
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: health explain: load app", err)
		return
	}
	out := appHealthExplainResource{AppName: name, ComputedAt: time.Now().UTC()}

	live, liveOK := rt.liveRestarts(ctx, *svc, rt.summaryInstanceID(ctx))
	tracked, counted, looping := rt.crashView(ctx, name, time.Now())
	if liveOK || counted {
		n := max(live, tracked)
		out.Restarts = &n
	}
	out.Crashloop = looping

	var latest store.DeployAttempt
	found := false
	if rt.deployAttempts != nil {
		latest, found, err = rt.latestAttempt(ctx, name)
		if err != nil {
			rt.logger.Warn("api: health explain: list deploys failed", slog.String("app", name), slog.String("error", err.Error()))
			found = false
		}
	}
	if found {
		out.LastDeploy = &healthExplainDeploy{ID: latest.ID, Image: latest.Image, Status: latest.Status, StartedAt: latest.StartedAt, Error: secretmask.Mask(latest.Error)}
		out.FailingCheck = rt.explainFailingCheck(r, name)
	}
	out.LogError = rt.explainLogError(r, name)

	deployFailed := out.LastDeploy != nil && out.LastDeploy.Status == store.DeployAttemptStatusFailed
	switch {
	case out.Crashloop || out.FailingCheck != nil || deployFailed:
		out.State = healthExplainFailing
	case (out.Restarts != nil && *out.Restarts > 0) || out.LogError != "":
		out.State = healthExplainDegraded
	default:
		out.State = healthExplainHealthy
	}
	goodBefore := false
	if deployFailed {
		goodBefore = rt.succeededBefore(ctx, name, latest.ID)
	}
	out.NextStep = explainNextStep(name, svc, out, goodBefore)
	writeJSON(w, http.StatusOK, out)
}

// explainFailingCheck reads the newest attempt that recorded probes and reports a trailing
// run of failures, since the first failure of that run is when the check went bad.
func (rt *Router) explainFailingCheck(r *http.Request, name string) *healthExplainCheck {
	if rt.probeAttempts == nil {
		return nil
	}
	var check *healthExplainCheck
	err := rt.walkDeployAttempts(r.Context(), name, func(a store.DeployAttempt) bool {
		probes, err := rt.probeAttempts.ListProbeAttempts(r.Context(), a.ID)
		if err != nil {
			rt.logger.Warn("api: health explain: list probes failed", slog.String("deploy", a.ID), slog.String("error", err.Error()))
			return true
		}
		if len(probes) == 0 {
			return false
		}
		last := probes[0]
		for _, p := range probes {
			if p.ProbedAt.After(last.ProbedAt) {
				last = p
			}
		}
		if last.Success {
			return true
		}
		since := last.ProbedAt
		for _, p := range probes {
			if !p.Success && p.ProbedAt.Before(since) {
				since = p.ProbedAt
			}
		}
		check = &healthExplainCheck{Target: last.Target, Error: secretmask.Mask(last.Error), StatusCode: last.StatusCode, Since: since, LastProbed: last.ProbedAt}
		return true
	})
	if err != nil {
		rt.logger.Warn("api: health explain: list deploys failed", slog.String("app", name), slog.String("error", err.Error()))
	}
	return check
}

// succeededBefore reports whether a deploy older than the latest one succeeded.
func (rt *Router) succeededBefore(ctx context.Context, name, latestID string) bool {
	found := false
	err := rt.walkDeployAttempts(ctx, name, func(a store.DeployAttempt) bool {
		found = a.ID != latestID && a.Status == store.DeployAttemptStatusSucceeded
		return found
	})
	if err != nil {
		rt.logger.Warn("api: health explain: list deploys failed", slog.String("app", name), slog.String("error", err.Error()))
	}
	return found
}

// Browsers ask for icons unprompted, so a missing one is not an app error.
var missingIconLine = lazyre.New(`(?i)(favicon|apple-touch-icon)[^ "]*\.(ico|png|svg).*(\b404\b|not found|no such file)`)

// A web server logs a missing file as an error for every visitor that asks for it (nginx: "is not found" or
// "No such file or directory" with the client and the request), so one such line says nothing about the app.
var missingFileRequestLine = lazyre.New(`(?i)(is not found|no such file or directory\)).*, client: .*, request: "`)

// explainLogError returns the newest error level line in the diagnostic window, masked and shortened.
func (rt *Router) explainLogError(r *http.Request, name string) string {
	if rt.telemetry == nil {
		return ""
	}
	now := time.Now()
	entries, err := rt.telemetry.QueryLogs(r.Context(), resourceIDForApp(name), now.Add(-diagnosticLogWindow), now, "")
	if err != nil {
		return ""
	}
	isError := func(e telemetry.LogEntry) bool {
		return classifyLogLevel(e) == "error" && !missingIconLine.MatchString(e.Message)
	}
	missing := 0
	for _, e := range entries {
		if isError(e) && missingFileRequestLine.MatchString(e.Message) {
			missing++
		}
	}
	limit := rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyHealthMissingFileErrors)
	missingCounts := limit > 0 && missing >= limit
	for i := len(entries) - 1; i >= 0; i-- {
		if !isError(entries[i]) || (!missingCounts && missingFileRequestLine.MatchString(entries[i].Message)) {
			continue
		}
		line := secretmask.Mask(strings.TrimSpace(entries[i].Message))
		if runes := []rune(line); len(runes) > explainLogMaxRunes {
			line = string(runes[:explainLogMaxRunes])
		}
		return line
	}
	return ""
}

// explainNextStep prefers a rollback when a good deploy exists behind a failed one, then a
// probe path fix, then the logs.
func explainNextStep(name string, svc *store.DesiredService, out appHealthExplainResource, goodBefore bool) healthExplainNextStep {
	if out.LastDeploy != nil && out.LastDeploy.Status == store.DeployAttemptStatusFailed {
		if goodBefore {
			return healthExplainNextStep{Kind: nextStepRollback, Command: fmt.Sprintf(brand.DefaultClientCommand()+" apps rollback %s", name)}
		}
	}
	if c := out.FailingCheck; c != nil && c.StatusCode == http.StatusNotFound && svc.Health != nil && svc.Health.Readiness != nil {
		for _, id := range []string{"healthz", "health", "api-health", "ping"} {
			p, ok := healthpreset.Get(id)
			if ok && p.Path != svc.Health.Readiness.Path {
				return healthExplainNextStep{Kind: nextStepApplyPreset, Preset: id,
					Command: fmt.Sprintf(brand.DefaultClientCommand()+" apps health set %s --probe readiness --preset %s", name, id)}
			}
		}
	}
	if out.Crashloop || out.LogError != "" || out.FailingCheck != nil {
		return healthExplainNextStep{Kind: nextStepViewLogs, Command: fmt.Sprintf(brand.DefaultClientCommand()+" apps logs %s", name)}
	}
	return healthExplainNextStep{Kind: nextStepNone}
}
