package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/failsummary"
	"github.com/glincker/levelrail/internal/lognorm"
	"github.com/glincker/levelrail/internal/store"
)

// DeployAISummaries reads and builds AI summaries of failed deploys. *failsummary.Service satisfies it.
type DeployAISummaries interface {
	Availability(ctx context.Context) failsummary.Availability
	Get(ctx context.Context, deployID string) (*store.DeployAISummary, error)
	Summarize(ctx context.Context, in failsummary.Input) (failsummary.Result, error)
}

// WithDeployAISummaries enables the deploy AI summary routes; without one they return 501.
func WithDeployAISummaries(s DeployAISummaries) Option {
	return func(rt *Router) { rt.deployAISummaries = s }
}

// deployAISummaryResponse is the body of both deploy AI summary routes.
type deployAISummaryResponse struct {
	DeployID   string                 `json:"deploy_id"`
	Enabled    bool                   `json:"enabled"`
	Configured bool                   `json:"configured"`
	Failed     bool                   `json:"failed"`
	State      string                 `json:"state"`
	Summary    *store.DeployAISummary `json:"summary"`
}

// handleGetDeployAISummary returns the stored AI summary of a failed deploy and whether one can be made.
func (rt *Router) handleGetDeployAISummary(w http.ResponseWriter, r *http.Request) {
	if rt.deployAISummaries == nil {
		writeError(w, http.StatusNotImplemented, "AI failure summaries are not available on this control plane")
		return
	}
	a, ok := rt.timelineAttempt(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	ctx := r.Context()
	sum, err := rt.deployAISummaries.Get(ctx, a.ID)
	if err != nil {
		rt.internalError(w, "api: deploy ai summary: load failed", err, slog.String("deploy_id", a.ID))
		return
	}
	resp := rt.deployAISummaryBody(ctx, a, sum)
	resp.State = deployAISummaryState(resp, sum, "")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, resp)
}

// handleCreateDeployAISummary summarizes a failed deploy now with the configured AI provider, replacing any earlier summary.
func (rt *Router) handleCreateDeployAISummary(w http.ResponseWriter, r *http.Request) {
	if rt.deployAISummaries == nil {
		writeError(w, http.StatusNotImplemented, "AI failure summaries are not available on this control plane")
		return
	}
	a, ok := rt.timelineAttempt(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	// The route only checks the global ability; a deny on this app must still apply.
	if !rt.authorizeRefs(w, r, AbilityDeploy, notFoundAs(http.StatusForbidden, "summarizing needs deploy access on the app"), appRef(a.ServiceName)) {
		return
	}
	ctx := r.Context()
	res, err := rt.deployAISummaries.Summarize(ctx, failsummary.Input{
		DeployID: a.ID, AppName: a.ServiceName, Error: a.Error, Failed: deployAttemptFailed(a),
		LogLines: rt.deployAISummaryLines(ctx, a), Force: true,
	})
	if err != nil {
		rt.internalError(w, "api: deploy ai summary: summarize failed", err, slog.String("deploy_id", a.ID))
		return
	}
	resp := rt.deployAISummaryBody(ctx, a, res.Summary)
	resp.State = deployAISummaryState(resp, res.Summary, res.Reason)
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) deployAISummaryBody(ctx context.Context, a store.DeployAttempt, sum *store.DeployAISummary) deployAISummaryResponse {
	av := rt.deployAISummaries.Availability(ctx)
	return deployAISummaryResponse{DeployID: a.ID, Enabled: av.Enabled, Configured: av.Configured, Failed: deployAttemptFailed(a), Summary: sum}
}

// deployAISummaryState is the stored status when a summary exists, else why there is none.
func deployAISummaryState(resp deployAISummaryResponse, sum *store.DeployAISummary, reason string) string {
	switch {
	case reason != "" && reason != core.FailureSummaryRun && reason != core.FailureSummaryExists:
		return reason
	case sum != nil:
		return sum.Status
	case !resp.Enabled:
		return core.FailureSummaryDisabled
	case !resp.Configured:
		return core.FailureSummaryNoProvider
	case !resp.Failed:
		return core.FailureSummaryNotFailed
	}
	return "none"
}

func deployAttemptFailed(a store.DeployAttempt) bool {
	return a.Status == store.DeployAttemptStatusFailed || a.Status == store.DeployAttemptStatusRefused
}

// deployAISummaryLines is the build log of the deploy, or its runtime tail when the build left none.
func (rt *Router) deployAISummaryLines(ctx context.Context, a store.DeployAttempt) []string {
	if rt.deployLogStore != nil {
		if entries, err := rt.deployLogStore.QueryDeployLog(ctx, a.ID); err == nil && len(entries) > 0 {
			out := make([]string, 0, len(entries))
			for _, e := range entries {
				out = append(out, lognorm.Scrub(e.Message))
			}
			return out
		}
	}
	return rt.whyTailLines(ctx, a)
}
