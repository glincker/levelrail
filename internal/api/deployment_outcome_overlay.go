package api

import (
	"context"
	"log/slog"
	"slices"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// newestAttemptStore is the optional batched lookup of each app's newest attempt id.
type newestAttemptStore interface {
	NewestDeployAttemptIDs(ctx context.Context, services []string) (map[string]string, error)
}

// overlayRolloutOutcome flips a stored "ready" row to "failed" when the app's
// newest attempt hit a rollout failure. The pipeline stores succeeded once the
// deploy request is accepted, so list surfaces would otherwise disagree with
// the single-deploy page. Rows still rolling out keep their status.
func (rt *Router) overlayRolloutOutcome(ctx context.Context, rows []store.Deployment) {
	var apps []string
	for _, d := range rows {
		if rolloutOverlayCandidate(d) && !slices.Contains(apps, d.Attempt.ServiceName) {
			apps = append(apps, d.Attempt.ServiceName)
		}
	}
	if len(apps) == 0 {
		return
	}
	newest, conds := rt.overlaySignals(ctx, apps)
	if newest == nil {
		return
	}
	for i := range rows {
		d := &rows[i]
		if !rolloutOverlayCandidate(*d) {
			continue
		}
		app := d.Attempt.ServiceName
		if computeDeployOutcome(d.Attempt, newest[app] == d.Attempt.ID, conds[applicationControllerName(app)]) == OutcomeFailed {
			d.Status = store.DeploymentFailed
			d.IsLive = false
		}
	}
}

// overlaySignals loads the newest attempt ids and rollout conditions for apps; nil newest means unavailable.
func (rt *Router) overlaySignals(ctx context.Context, apps []string) (map[string]string, map[string][]reconcile.Condition) {
	ns, ok := rt.deployAttempts.(newestAttemptStore)
	if !ok || rt.deploys == nil {
		return nil, nil
	}
	names := make([]string, len(apps))
	for i, a := range apps {
		names[i] = applicationControllerName(a)
	}
	conds, err := rt.deploys.GetConditionsForControllers(ctx, names)
	if err != nil {
		rt.logger.Warn("api: overlay rollout outcome: load conditions failed", slog.String("error", err.Error()))
		return nil, nil
	}
	newest, err := ns.NewestDeployAttemptIDs(ctx, apps)
	if err != nil {
		rt.logger.Warn("api: overlay rollout outcome: load newest attempts failed", slog.String("error", err.Error()))
		return nil, nil
	}
	return newest, conds
}

func rolloutOverlayCandidate(d store.Deployment) bool {
	return d.Status == store.DeploymentReady && d.Attempt.Status == store.DeployAttemptStatusSucceeded &&
		d.Attempt.RolloutState != store.RolloutStateServing
}

// overlayStatusFilter widens a status filter so stored ready rows that may overlay to failed are fetched too.
func overlayStatusFilter(statuses []string) []string {
	if len(statuses) == 0 || !slices.Contains(statuses, store.DeploymentFailed) || slices.Contains(statuses, store.DeploymentReady) {
		return statuses
	}
	return append(slices.Clone(statuses), store.DeploymentReady)
}

// listDeploymentsOverlaid pages ListDeployments, overlays rollout failures and
// applies the caller's status filter to the overlaid status, so the filter, the
// rows and the cursor agree.
func (rt *Router) listDeploymentsOverlaid(ctx context.Context, ds deploymentStore, f store.DeploymentFilter) ([]store.Deployment, string, error) {
	want := f.Statuses
	if len(want) == 0 {
		rows, next, err := ds.ListDeployments(ctx, f)
		rt.overlayRolloutOutcome(ctx, rows)
		return rows, next, err
	}
	limit := f.Limit
	if limit <= 0 {
		limit = deploymentsDefaultLimit
	}
	f.Statuses = overlayStatusFilter(want)
	var out []store.Deployment
	for batch := 0; batch < overviewMaxBatches; batch++ {
		page, next, err := ds.ListDeployments(ctx, f)
		if err != nil {
			return nil, "", err
		}
		rt.overlayRolloutOutcome(ctx, page)
		for _, d := range page {
			if !slices.Contains(want, d.Status) {
				continue
			}
			out = append(out, d)
			if len(out) == limit {
				last := d.Attempt
				cursor := store.EncodeDeploymentCursor(last.StartedAt, last.ID)
				if last.ID == page[len(page)-1].Attempt.ID {
					cursor = next
				}
				return out, cursor, nil
			}
		}
		if next == "" {
			return out, "", nil
		}
		f.Cursor = next
	}
	return out, f.Cursor, nil
}

// overlayBriefs returns briefs with failed rollouts of each app's newest attempt shown as failed.
func (rt *Router) overlayBriefs(ctx context.Context, briefs []store.DeploymentBrief) []store.DeploymentBrief {
	newestStart := map[string]int{}
	for i, b := range briefs {
		if j, ok := newestStart[b.Service]; !ok || b.StartedAt.After(briefs[j].StartedAt) {
			newestStart[b.Service] = i
		}
	}
	var apps []string
	for _, i := range newestStart {
		if b := briefs[i]; b.Status == store.DeploymentReady && b.RolloutState != store.RolloutStateServing && b.FinishedAt != nil {
			apps = append(apps, b.Service)
		}
	}
	if len(apps) == 0 || rt.deploys == nil {
		return briefs
	}
	names := make([]string, len(apps))
	for i, a := range apps {
		names[i] = applicationControllerName(a)
	}
	conds, err := rt.deploys.GetConditionsForControllers(ctx, names)
	if err != nil {
		return briefs
	}
	out := slices.Clone(briefs)
	for _, app := range apps {
		b := &out[newestStart[app]]
		a := store.DeployAttempt{Status: store.DeployAttemptStatusSucceeded, FinishedAt: b.FinishedAt, RolloutState: b.RolloutState}
		if computeDeployOutcome(a, true, conds[applicationControllerName(app)]) == OutcomeFailed {
			b.Status, b.IsLive = store.DeploymentFailed, false
		}
	}
	return out
}
