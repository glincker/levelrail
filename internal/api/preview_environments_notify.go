package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

// previewStatusContext is the provider-agnostic "context"/"name"/"key"
// string every provider's preview commit status is grouped under,
// distinct from any CI status a repo's own pipeline already posts for
// the same commit.
const previewStatusContext = "levelrail/preview"

// truncateStatusDescription caps s at limit characters, appending "..."
// when it's cut, matching a provider's own documented hard limit for a
// commit/build status description field (GitHub: 140, GitLab: 255).
func truncateStatusDescription(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return s[:limit-3] + "..."
}

// notifyPreviewPending fans out a pending commit-status notification to
// every provider gs might be hosted on. Each provider's own
// notifyPreviewPending<Provider> is a no-op unless gs.RepoURL actually
// matches that provider's connected instance, so exactly one of these
// calls ever does real work for a given git source.
func (rt *Router) notifyPreviewPending(ctx context.Context, appName string, gs store.GitSource, headSHA, description string) {
	rt.notifyPreviewPendingGitHub(ctx, appName, gs, headSHA, description)
	rt.notifyPreviewPendingGitLab(ctx, appName, gs, headSHA, description)
	rt.notifyPreviewPendingBitbucket(ctx, appName, gs, headSHA, description)
	rt.notifyPreviewPendingGitea(ctx, appName, gs, headSHA, description)
	rt.notifyPreviewAzure(ctx, appName, gs, headSHA, previewStatePending, "", description)
}

// notifyPreviewSuccess fans out a success commit status, the same
// "exactly one provider matches" shape notifyPreviewPending's own doc
// comment describes.
func (rt *Router) notifyPreviewSuccess(ctx context.Context, appName string, gs store.GitSource, headSHA, previewURL string) {
	rt.notifyPreviewSuccessGitHub(ctx, appName, gs, headSHA, previewURL)
	rt.notifyPreviewSuccessGitLab(ctx, appName, gs, headSHA, previewURL)
	rt.notifyPreviewSuccessBitbucket(ctx, appName, gs, headSHA, previewURL)
	rt.notifyPreviewSuccessGitea(ctx, appName, gs, headSHA, previewURL)
	rt.notifyPreviewSuccessAzure(ctx, appName, gs, headSHA, previewURL)
}

// notifyPreviewFailure fans out a failure commit-status notification,
// the same "exactly one provider matches" shape notifyPreviewPending's
// own doc comment describes.
func (rt *Router) notifyPreviewFailure(ctx context.Context, appName string, gs store.GitSource, headSHA, reason string) {
	rt.notifyPreviewFailureGitHub(ctx, appName, gs, headSHA, reason)
	rt.notifyPreviewFailureGitLab(ctx, appName, gs, headSHA, reason)
	rt.notifyPreviewFailureBitbucket(ctx, appName, gs, headSHA, reason)
	rt.notifyPreviewFailureGitea(ctx, appName, gs, headSHA, reason)
	rt.notifyPreviewAzure(ctx, appName, gs, headSHA, previewStateFailure, "", reason)
}

// notifyPreviewRemoved edits the pull request's status comment to say the
// preview is gone and why.
func (rt *Router) notifyPreviewRemoved(ctx context.Context, preview store.PreviewEnvironment, reason string) {
	gs, err := rt.gitSources.GetGitSource(ctx, preview.AppName)
	if err != nil {
		return
	}
	rt.upsertPreviewComment(ctx, *gs, &preview, previewCommentRemoved, reason)
}

// Status texts are public on the git host, so they are fixed strings and never carry error output.
const (
	previewStatusDeployingText        = "Deploying preview environment..."
	previewStatusAwaitingApprovalText = "Waiting for a maintainer to approve this preview"
	previewStatusSupersededText       = "Superseded by a newer commit"
	previewStatusRemovedText          = "Preview removed before it finished deploying"
	previewStatusUnapprovedText       = "Preview closed before it was approved"
	previewStatusLimitText            = "Preview not deployed: preview limit reached"
	previewStatusInterruptedText      = "Preview deploy was interrupted, push a new commit to retry"
	previewStatusNotSavedText         = "Preview result could not be saved"
	previewStatusNeverStartedText     = "Preview deployed but its container did not start"
)

const previewNeverStartedMessage = "the preview container did not start"

// publicPreviewFailure reduces a stored failure reason, which may hold host paths or build output.
func publicPreviewFailure(reason string) string {
	for prefix, text := range map[string]string{
		"no preview host could be assigned": "No preview host could be assigned",
		"resolve deploy token":              "Could not get a deploy token",
		"fetch source":                      "Could not fetch the source",
		"preview not published":             "Preview could not be published",
	} {
		if strings.HasPrefix(reason, prefix) {
			return text + ", see the dashboard"
		}
	}
	return "Preview deploy failed, see the dashboard"
}

// previewStatusUnresolved reports whether p's commit may still show pending.
func previewStatusUnresolved(p store.PreviewEnvironment) bool {
	switch p.Status {
	case store.PreviewStatusDeploying, store.PreviewStatusAwaitingApproval:
		return true
	case store.PreviewStatusActive:
		return strings.HasPrefix(p.StatusReason, previewNotRunningMessage)
	}
	return false
}

// previewStatusSource loads the git source to post p's status with. Image previews never post:
// their SHA is caller supplied and unverified.
func (rt *Router) previewStatusSource(ctx context.Context, p store.PreviewEnvironment) (store.GitSource, bool) {
	if p.HeadSHA == "" || isImagePreview(p) || rt.gitSources == nil {
		return store.GitSource{}, false
	}
	gs, err := rt.gitSources.GetGitSource(ctx, p.AppName)
	if err != nil {
		if !errors.Is(err, store.ErrGitSourceNotFound) {
			rt.logger.Warn("api: preview status: load git source failed", slog.String("error", err.Error()), slog.String("app_name", p.AppName))
		}
		return store.GitSource{}, false
	}
	return *gs, true
}

// previewContainerState reports whether svc's container is up. known is false when that cannot be
// told (stopped by the user, unreachable node, inspect error), so callers give no verdict.
func (rt *Router) previewContainerState(ctx context.Context, svc *store.DesiredService) (running, known bool) {
	if rt.execRuntime == nil || svc.Suspended {
		return false, false
	}
	runtime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		return false, false
	}
	ictx, cancel := context.WithTimeout(ctx, dockerInspectTimeout)
	defer cancel()
	st, err := runtime.InspectByName(ictx, application.ContainerName(svc.Name, application.NameImage(*svc), svc.RestartNonce))
	if err != nil {
		return false, false
	}
	return st != nil && st.Running, true
}

// previewServing reports whether p is deployed and its container is confirmed up.
func (rt *Router) previewServing(ctx context.Context, p store.PreviewEnvironment) bool {
	if p.Status != store.PreviewStatusActive || rt.apps == nil {
		return false
	}
	svc, err := rt.apps.GetDesiredService(ctx, p.PreviewAppID)
	if err != nil || svc == nil {
		return false
	}
	running, known := rt.previewContainerState(ctx, svc)
	return known && running
}

// closePreviewStatus gives a preview that is going away a final status, if it still needs one.
func (rt *Router) closePreviewStatus(ctx context.Context, p store.PreviewEnvironment) {
	if !previewStatusUnresolved(p) {
		return
	}
	text := previewStatusRemovedText
	if p.Status == store.PreviewStatusAwaitingApproval {
		text = previewStatusUnapprovedText
	}
	gs, ok := rt.previewStatusSource(ctx, p)
	if !ok {
		return
	}
	if rt.previewServing(ctx, p) {
		rt.notifyPreviewSuccess(ctx, p.AppName, gs, p.HeadSHA, p.Domain)
		return
	}
	rt.notifyPreviewFailure(ctx, p.AppName, gs, p.HeadSHA, text)
}

// supersedePreviewStatus finishes the status of the row a new event is replacing. sameSHA is the
// text when the commit is unchanged, "" when a later post for that commit will follow.
func (rt *Router) supersedePreviewStatus(ctx context.Context, gs store.GitSource, prior *store.PreviewEnvironment, nextSHA, sameSHA string) {
	if prior == nil || prior.HeadSHA == "" || isImagePreview(*prior) || !previewStatusUnresolved(*prior) {
		return
	}
	// An unchanged commit with a later post coming needs nothing here.
	if (prior.HeadSHA != nextSHA || sameSHA != "") && rt.previewServing(ctx, *prior) {
		rt.notifyPreviewSuccess(ctx, prior.AppName, gs, prior.HeadSHA, prior.Domain)
		return
	}
	text := sameSHA
	if prior.HeadSHA != nextSHA {
		text = previewStatusSupersededText
	}
	if text != "" {
		rt.notifyPreviewFailure(ctx, prior.AppName, gs, prior.HeadSHA, text)
	}
}

// reportSupersededPreview finishes the status of a deploy that stopped because its row moved on.
func (rt *Router) reportSupersededPreview(ctx context.Context, gs store.GitSource, p store.PreviewEnvironment) {
	// A pending teardown waits on this deploy's lock and posts the final status itself.
	if _, closing := rt.previewClosing.Load(p.ID); closing {
		return
	}
	cur, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, p.AppName, p.PRNumber)
	switch {
	case errors.Is(err, store.ErrPreviewEnvironmentNotFound):
		rt.notifyPreviewFailure(ctx, p.AppName, gs, p.HeadSHA, previewStatusRemovedText)
	case err != nil:
		// Unknown state: stay pending, the sweep settles the row.
		rt.logger.Warn("api: preview status: reload failed", slog.String("error", err.Error()), slog.String("preview_id", p.ID))
	case cur.HeadSHA != p.HeadSHA:
		rt.notifyPreviewFailure(ctx, p.AppName, gs, p.HeadSHA, previewStatusSupersededText)
	case cur.Status == store.PreviewStatusAwaitingApproval:
		rt.notifyPreviewPending(ctx, p.AppName, gs, p.HeadSHA, previewStatusAwaitingApprovalText)
	}
}

// lockSettledPreview takes p's deploy lock without waiting and confirms the row did not change.
// A settle keeps UpdatedAt, so StatusReason tells a stale copy apart and no status is posted twice.
func (rt *Router) lockSettledPreview(ctx context.Context, p store.PreviewEnvironment) (unlock func(), ok bool) {
	unlock, ok = rt.previewDeployLocks.tryLock(p.PreviewAppID)
	if !ok {
		return nil, false
	}
	cur, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, p.AppName, p.PRNumber)
	if err != nil || cur.ID != p.ID || cur.HeadSHA != p.HeadSHA || cur.UpdatedAt != p.UpdatedAt || cur.StatusReason != p.StatusReason {
		unlock()
		return nil, false
	}
	return unlock, true
}

// failStuckPreview marks a deploying row no running deploy owns as failed and finishes its status.
func (rt *Router) failStuckPreview(ctx context.Context, p store.PreviewEnvironment, now time.Time) (bool, error) {
	if p.Status != store.PreviewStatusDeploying {
		return false, nil
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, p.UpdatedAt)
	if err != nil || now.Sub(updatedAt) <= rt.effectivePreviewStuckAfter() {
		return false, nil
	}
	unlock, ok := rt.lockSettledPreview(ctx, p)
	if !ok {
		return false, nil
	}
	defer unlock()
	p.Status = store.PreviewStatusFailed
	p.StatusReason = "The control plane stopped while this preview was deploying. Push a new commit to retry."
	p.UpdatedAt = now.Format(time.RFC3339Nano)
	if err := rt.previewEnvironments.UpdatePreviewEnvironment(ctx, p); err != nil {
		return false, fmt.Errorf("mark stuck preview %q failed: %w", p.ID, err)
	}
	if gs, ok := rt.previewStatusSource(ctx, p); ok {
		rt.notifyPreviewFailure(ctx, p.AppName, gs, p.HeadSHA, previewStatusInterruptedText)
	}
	return true, nil
}

const (
	// The check window is this share of the stuck timeout (1 minute by default).
	previewSettleWindowShare = 30
	previewSettleChecks      = 12
)

// settlePreviewSoon checks a just deployed preview for a short while, so a healthy one does not
// show pending until the next sweep, which still covers anything slower.
func (rt *Router) settlePreviewSoon(ctx context.Context, appName string, prNumber int) {
	every := max(rt.effectivePreviewStuckAfter()/previewSettleWindowShare/previewSettleChecks, time.Millisecond)
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for range previewSettleChecks {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		p, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, appName, prNumber)
		if err != nil || !strings.HasPrefix(p.StatusReason, previewNotRunningMessage) {
			return
		}
		if err := rt.settleStartingPreview(ctx, *p, time.Now()); err != nil {
			rt.logger.Warn("api: preview status: settle failed", slog.String("error", err.Error()), slog.String("preview_id", p.ID))
			return
		}
	}
}

// settleStartingPreview posts the status held back while a deployed preview's container was down.
func (rt *Router) settleStartingPreview(ctx context.Context, p store.PreviewEnvironment, now time.Time) error {
	rest, waiting := strings.CutPrefix(p.StatusReason, previewNotRunningMessage)
	gaveUp := false
	if !waiting {
		rest, gaveUp = strings.CutPrefix(p.StatusReason, previewNeverStartedMessage)
	}
	if p.Status != store.PreviewStatusActive || isImagePreview(p) || (!waiting && !gaveUp) || rt.execRuntime == nil {
		return nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, p.PreviewAppID)
	if err != nil || svc == nil || svc.Suspended {
		return nil
	}
	unlock, ok := rt.lockSettledPreview(ctx, p)
	if !ok {
		return nil
	}
	defer unlock()
	running, known := rt.previewContainerState(ctx, svc)
	// The inspect takes time: a row rewritten meanwhile must not be overwritten with this stale copy.
	if !known || !rt.previewUnchanged(ctx, p) {
		return nil
	}
	if running {
		p.StatusReason = strings.TrimPrefix(rest, "; ")
	} else {
		updatedAt, err := time.Parse(time.RFC3339Nano, p.UpdatedAt)
		if gaveUp || err != nil || now.Sub(updatedAt) <= rt.effectivePreviewStuckAfter() {
			return nil
		}
		p.StatusReason = previewNeverStartedMessage + rest
	}
	// UpdatedAt is kept so this bookkeeping does not extend the preview's lifetime.
	if err := rt.previewEnvironments.UpdatePreviewEnvironment(ctx, p); err != nil {
		return fmt.Errorf("settle preview %q: %w", p.ID, err)
	}
	gs, ok := rt.previewStatusSource(ctx, p)
	if !ok {
		return nil
	}
	if running {
		rt.notifyPreviewSuccess(ctx, p.AppName, gs, p.HeadSHA, p.Domain)
	} else {
		rt.notifyPreviewFailure(ctx, p.AppName, gs, p.HeadSHA, previewStatusNeverStartedText)
	}
	return nil
}
