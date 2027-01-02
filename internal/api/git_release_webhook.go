package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

// processForgeReleaseEvent deploys a published GitLab or Gitea release. It admits
// the tag's commit like a push of it, so the tag push of the same version and this
// event deploy once, whichever arrives first.
func (rt *Router) processForgeReleaseEvent(ctx context.Context, name string, gs store.GitSource, forge string, body []byte) (status int, message string) {
	// ref: 5e98f28c0438
	if effectiveGitSourceTriggerMode(gs.TriggerMode) != spec.TriggerModeRelease {
		return http.StatusOK, "ignored: a release event only deploys when this git source's trigger_mode is \"release\"\n"
	}
	rel, err := webhook.ParseForgeReleaseEvent(body, forge)
	if err != nil {
		rt.logger.Warn("api: git push webhook: malformed release payload", slog.String("error", err.Error()), slog.String("name", name))
		return http.StatusBadRequest, "malformed payload"
	}
	if rel.Skip != "" {
		return http.StatusOK, "ignored: " + rel.Skip + "\n"
	}
	if ok, other := pushRepoMatches(webhook.PushEvent{RepoNames: rel.RepoNames, RepoURLs: rel.RepoURLs}, gs.RepoURL); !ok {
		return http.StatusOK, fmt.Sprintf("ignored: release is for %s, this app tracks %s\n", other, repoIdentity(gs.RepoURL))
	}
	if rt.buildOnlyApp(ctx, name) {
		return http.StatusOK, buildOnlyWebhookMessage
	}
	if !rt.releaseTagAllowed(ctx, gs, rel.Tag) {
		return http.StatusOK, fmt.Sprintf("ignored: release tag %q does not match the tag pattern\n", truncatedRef(rel.Tag))
	}
	ev := webhook.PushEvent{Ref: "refs/tags/" + rel.Tag}
	// A release payload reports no signature, so requiring signed commits refuses it.
	if msg := rt.unsignedPushRefusal(ctx, name, ev); msg != "" {
		return http.StatusOK, msg
	}
	refuse := func(status int, msg string) (int, string) {
		rt.settleRefusedPush(ctx, name, gs, ev, "", status, msg)
		return status, msg
	}
	sha := rel.CommitSHA
	if !gitSHAPattern.MatchString(sha) {
		// The gate resolves the tag inside its job, so a tag not visible yet is retried there.
		if gs.WaitForCI {
			return refuse(rt.startGatedTagResolve(ctx, name, gs, ev))
		}
		if sha, err = rt.pinTagSHA(ctx, name, gs.RepoURL, rel.Tag); err != nil {
			rt.logger.Warn("api: git push webhook: resolve release tag failed", slog.String("name", name), slog.String("error", err.Error()))
			return refuse(http.StatusServiceUnavailable, tagUnresolvedMessage)
		}
	}
	ev.After = sha
	if gs.WaitForCI {
		if status, msg, handled := rt.admitGitPushCheck(ctx, name, ev); handled {
			return refuse(status, msg)
		}
		return refuse(rt.startGatedPush(ctx, name, gs, ev, sha, ""))
	}
	if status, msg, handled := rt.admitGitPush(ctx, name, ev); handled {
		return refuse(status, msg)
	}
	handled, status, msg, release := rt.queueIfBusy(ctx, name, gs, deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: sha, CommitLabel: sha, CommitSHA: sha}, name+":"+sha)
	defer release()
	if handled {
		return refuse(status, msg)
	}
	return rt.deployFromGitSource(withStartRelease(ctx, release), name, gs, sha, sha, rt.nextOrder(ctx, name, sha, "", time.Time{}))
}

// releaseModeTagPush swaps an annotated tag's object id for its commit in release
// mode, so the later release event recognises what the tag push deployed.
func releaseModeTagPush(gs store.GitSource, body []byte, ev webhook.PushEvent) webhook.PushEvent {
	if effectiveGitSourceTriggerMode(gs.TriggerMode) != spec.TriggerModeRelease {
		return ev
	}
	if !strings.HasPrefix(ev.Ref, "refs/tags/") || ev.Deleted || ev.After == zeroGitSHA {
		return ev
	}
	if sha := gateCommitSHA(body, ev); sha != "" {
		return gatedPushEvent(ev, sha)
	}
	return ev
}
