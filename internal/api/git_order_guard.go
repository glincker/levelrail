package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

// staleGitDelivery says why a push for sha must not deploy because a newer
// commit was already deployed or queued for name, or "" when it may. Order is
// proven from the push's own parent link or the host's commit timestamps; when
// neither shows the delivery is older it proceeds (a force push, for one), and
// the deploy-time ordering guard still applies. An error means order could not be checked.
func (rt *Router) staleGitDelivery(ctx context.Context, name, sha, before string, commitAt time.Time) (string, error) {
	if sha == "" || rt.deploySafety == nil {
		return "", nil
	}
	heads, listErr := rt.knownGitHeads(ctx, name)
	for _, known := range heads {
		if known.sha == "" || known.sha == sha {
			continue
		}
		o := store.DeployOrder{Automatic: true, CommitSHA: sha, Before: before, CommitAt: commitAt}
		c := store.DeployCursor{CommitSHA: known.sha, Before: known.before, CommitAt: known.at}
		if err := deploy.CheckOrder(c, o); err != nil {
			return err.Error(), nil
		}
	}
	return "", listErr
}

type knownGitHead struct {
	sha    string
	before string
	at     time.Time
}

// knownGitHeads lists the commits already applied, running or queued for name:
// the ones a late delivery must not overwrite. The applied head is returned even with an error.
func (rt *Router) knownGitHeads(ctx context.Context, name string) ([]knownGitHead, error) {
	var out []knownGitHead
	if rt.deployAttempts == nil {
		return out, nil
	}
	appliedSeen := false
	if cur, ok := rt.deploySafety.(interface {
		GetDeployCursor(ctx context.Context, serviceName string) (store.DeployCursor, error)
	}); ok {
		if c, err := cur.GetDeployCursor(ctx, name); err == nil && c.CommitSHA != "" {
			out = append(out, knownGitHead{sha: c.CommitSHA, before: c.Before, at: c.CommitAt})
			appliedSeen = true
		}
	}
	var attempts []store.DeployAttempt
	err := rt.retryHistoryRead(ctx, func() (err error) {
		attempts, err = store.AttemptHistory(ctx, rt.deployAttempts, name)
		return err
	})
	if err != nil {
		return out, fmt.Errorf("list deploy attempts for %q: %w", name, err)
	}
	for _, a := range attempts {
		switch a.Status {
		case store.DeployAttemptStatusQueued, store.DeployAttemptStatusRunning:
			h := knownGitHead{sha: a.CommitSHA}
			if hr, ok := queuedRequest(a); ok {
				h.before, h.at = hr.Before, hr.CommitAt
			}
			out = append(out, h)
		case store.DeployAttemptStatusSucceeded:
			if appliedSeen {
				continue
			}
			appliedSeen = true
			out = append(out, knownGitHead{sha: a.CommitSHA})
		}
	}
	return out, nil
}

const orderCheckFailedPrefix = "deferred: the deploy history could not be read"

const (
	defaultGitHistoryReadAttempts = 3
	defaultGitHistoryReadDelay    = 100 * time.Millisecond
)

// retryHistoryRead retries read briefly: tag, release and first-push deliveries are not redelivered.
func (rt *Router) retryHistoryRead(ctx context.Context, read func() error) error {
	attempts, delay := defaultGitHistoryReadAttempts, defaultGitHistoryReadDelay
	if rt.runtimeSettings != nil {
		attempts = rt.runtimeSettings.Int(ctx, runtimesettings.KeyGitHistoryReadAttempts)
		delay = rt.runtimeSettings.Duration(ctx, runtimesettings.KeyGitHistoryReadDelay)
	}
	err := read()
	for i := 1; err != nil && i < attempts; i++ {
		select {
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		case <-time.After(delay):
		}
		err = read()
	}
	return err
}

func (rt *Router) orderCheckDeferred(name string, err error) (int, string) {
	rt.logger.Warn("api: git push webhook: order check failed", slog.String("name", name), slog.String("error", err.Error()))
	return http.StatusServiceUnavailable, orderCheckFailedPrefix + ", retry later\n"
}

func staleDeliveryMessage(sha, reason string) string {
	return fmt.Sprintf("ignored: commit %s is older than what is already deployed or queued (%s)\n", webhookShortSHA(sha), reason)
}

// noteGitHead remembers the newest head a webhook delivered, so the poller
// knows a webhook arrived and does not queue the same commit again.
func (rt *Router) noteGitHead(ctx context.Context, name, head string) {
	if rt.gitRel == nil || head == "" || isWebhookReplay(ctx) {
		return
	}
	if err := rt.gitRel.NoteGitSourceHead(ctx, name, head, time.Now(), true); err != nil {
		rt.logger.Warn("api: git push webhook: remember head failed", slog.String("name", name), slog.String("error", err.Error()))
	}
}

// admitGitPush decides what a trigger-matching push becomes. handled is true
// when it was ignored (already deployed, in flight or older than what is
// deployed), held for a freeze, or queued; false means the caller falls back
// to the inline path of a control plane without deploy safety. The check and
// the enqueue run under one lock so a webhook and the poller never both queue a commit.
func (rt *Router) admitGitPush(ctx context.Context, name string, ev webhook.PushEvent) (int, string, bool) {
	// Outside the enqueue lock: verifying may fetch the commit from the git host.
	if code, msg := rt.commitSigningRefusal(ctx, name, ev.After); code != "" {
		return http.StatusOK, msg, true
	}
	rt.gitEnqueueMu.Lock()
	defer rt.gitEnqueueMu.Unlock()
	if status, msg, handled := rt.admitPushCheckLocked(ctx, name, ev); handled {
		return status, msg, true
	}
	return rt.admitPushHoldLocked(ctx, name, ev)
}

// admitGitPushCheck is the dedupe and stale-delivery half of admitGitPush, run
// before a CI gate wait; hold and enqueue run after the gate passes.
func (rt *Router) admitGitPushCheck(ctx context.Context, name string, ev webhook.PushEvent) (int, string, bool) {
	rt.gitEnqueueMu.Lock()
	defer rt.gitEnqueueMu.Unlock()
	return rt.admitPushCheckLocked(ctx, name, ev)
}

func (rt *Router) admitPushCheckLocked(ctx context.Context, name string, ev webhook.PushEvent) (int, string, bool) {
	if isWebhookReplay(ctx) {
		return 0, "", false
	}
	state, err := rt.commitDeployState(ctx, name, ev.After)
	if err != nil {
		status, msg := rt.orderCheckDeferred(name, err)
		return status, msg, true
	}
	switch state {
	case "deployed":
		return http.StatusOK, fmt.Sprintf("ignored: commit %s is already deployed\n", webhookShortSHA(ev.After)), true
	case "in flight":
		return http.StatusOK, fmt.Sprintf("ignored: commit %s is already in flight\n", webhookShortSHA(ev.After)), true
	}
	// A published release records the tag name, not the commit. A forced push moved the tag, so it deploys.
	if tag, ok := strings.CutPrefix(ev.Ref, "refs/tags/"); ok && !ev.Forced {
		state, err := rt.commitDeployState(ctx, name, dockerSafeTag(tag))
		if err != nil {
			status, msg := rt.orderCheckDeferred(name, err)
			return status, msg, true
		}
		if state != "" {
			return http.StatusOK, fmt.Sprintf("ignored: tag %s is already %s\n", truncatedRef(tag), state), true
		}
	}
	reason, err := rt.staleGitDelivery(ctx, name, ev.After, ev.Before, ev.HeadCommitAt)
	if err != nil {
		status, msg := rt.orderCheckDeferred(name, err)
		return status, msg, true
	}
	if reason != "" {
		rt.logger.Info("api: git push webhook: delivery older than deployed commit", slog.String("name", name), slog.String("commit", webhookShortSHA(ev.After)), slog.String("reason", reason))
		return http.StatusOK, staleDeliveryMessage(ev.After, reason), true
	}
	return 0, "", false
}

func (rt *Router) admitPushHoldLocked(ctx context.Context, name string, ev webhook.PushEvent) (int, string, bool) {
	hr := deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: ev.After, CommitLabel: ev.After, CommitSHA: ev.After, Before: ev.Before, CommitAt: ev.HeadCommitAt}
	if held, msg := rt.holdIfFrozen(ctx, name, hr, name+":"+ev.After, store.DeployAttemptSourceWebhook); held {
		// A 5xx lets the forge redeliver; the emergency lock stays a 202.
		if holdCheckFailed(msg) {
			return http.StatusServiceUnavailable, msg, true
		}
		return http.StatusAccepted, msg, true
	}
	if handled, status, msg := rt.holdIfProtected(ctx, name, hr, name+":"+ev.After, store.DeployAttemptSourceWebhook, SystemApprovalActor); handled {
		return status, msg, true
	}
	if rt.builder != nil && rt.deploySafety != nil {
		hr.Branch = strings.TrimPrefix(ev.Ref, "refs/heads/")
		if status, msg, ok := rt.enqueueGitPushDeploy(ctx, name, hr); ok {
			return status, msg, true
		}
	}
	return 0, "", false
}

// rollbackHead writes to as the remembered head only while it is still from, so a
// head the poller already moved past is never reopened.
func (rt *Router) rollbackHead(ctx context.Context, name, from, to string) {
	if rt.gitRel == nil || to == "" {
		return
	}
	rt.gitEnqueueMu.Lock()
	defer rt.gitEnqueueMu.Unlock()
	if rt.lastSeenHead(ctx, name) != from {
		return
	}
	if err := rt.gitRel.NoteGitSourceHead(ctx, name, to, time.Now(), false); err != nil {
		rt.logger.Warn("api: ci gate: restore head failed", slog.String("name", name), slog.String("error", err.Error()))
	}
}

// lastSeenHead is the head the poller last remembered for name, "" when unknown.
func (rt *Router) lastSeenHead(ctx context.Context, name string) string {
	if rt.gitRel == nil {
		return ""
	}
	rel, err := rt.gitRel.GetGitSourceReliability(ctx, name)
	if err != nil {
		return ""
	}
	return rel.LastSeenHead
}
