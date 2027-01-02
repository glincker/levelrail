package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/azuredevops"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/giteaapp"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

// Fetches repoURL at an exact commit sha into a directory, authenticated with token when set.
// The token is what makes private repos cloneable here.
type gitSourceFetchFunc func(ctx context.Context, repoURL, sha, token string) (dir string, cleanup func(), err error)

const (
	envWebhookWorkTimeout     = "APP_WEBHOOK_WORK_TIMEOUT"
	defaultWebhookWorkTimeout = time.Hour
)

// Multi-app webhook handler for POST /api/v1/webhooks/github/{name}. Unauthenticated by design: GitHub and GitLab cannot present a session,
// so the per-app secret checked by verifyGitPushWebhookAuth stands in for auth. The URL still says github for already-configured webhooks.
// An app with no git source gets the same 401 as a bad signature; 501 is reserved for control-plane-wide gaps.
func (rt *Router) handleGitPushWebhook(w http.ResponseWriter, r *http.Request) {
	// Explicit text/plain stops clients from sniffing success bodies, which embed pusher-controlled fields, as HTML.
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")

	name := r.PathValue("name")

	// Rate limit runs first, before the 501 and any DB or secret work, so abusive clients are cheap to reject.
	if rt.webhookIPRateLimit != nil {
		// Keyed on the client address alone: an attacker picks the app name, so a per-name key never fills.
		if allowed, retryAfter := rt.webhookIPRateLimit.allow(clientIP(r)); !allowed {
			rt.logger.Warn("api: git push webhook: client rate limited", slog.String("remote_addr", r.RemoteAddr))
			writeRateLimited(w, retryAfter)
			return
		}
	}
	if rt.webhookRateLimit != nil {
		key := clientIP(r) + "|" + name
		if allowed, retryAfter := rt.webhookRateLimit.allow(key); !allowed {
			rt.logger.Warn("api: git push webhook: rate limited", slog.String("name", name), slog.String("remote_addr", r.RemoteAddr))
			writeRateLimited(w, retryAfter)
			return
		}
	}

	if rt.gitSourceSecrets == nil {
		writeError(w, http.StatusNotImplemented, "git sources are not configured on this control plane (no master key set)")
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, webhook.MaxPayloadBytes+1))
	if err != nil {
		rt.logger.Warn("api: git push webhook: read request body failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusBadRequest, "cannot read request body")
		return
	}
	if len(body) > webhook.MaxPayloadBytes {
		rt.logger.Warn("api: git push webhook: request body exceeds max payload size", slog.String("name", name), slog.Int("max_bytes", webhook.MaxPayloadBytes))
		writeError(w, http.StatusBadRequest, "request body too large")
		return
	}

	provider, eventType, headerFields := detectWebhookProviderAndEvent(r.Header)
	if provider == webhookProviderUnknown {
		if t := azuredevops.EventType(body); t != "" {
			provider, eventType = gitProviderAzureDevOps, t
		}
	}

	gs, err := rt.gitSources.GetGitSource(r.Context(), name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		// Same answer and no stored row as a bad signature, so the endpoint does not reveal which apps exist or grow the table.
		verifyGitPushWebhookAuth("unknown-app-placeholder-secret", body, r.Header)
		rt.logger.Warn("api: git push webhook: no git source for the requested app", slog.String("remote_addr", r.RemoteAddr))
		writeError(w, http.StatusUnauthorized, "invalid signature")
		return
	}
	if err != nil {
		rt.internalError(w, "api: git push webhook: load git source failed", err, slog.String("name", name))
		return
	}

	secretsKey := store.GitSourceSecretsKey(name)
	secret, err := rt.gitSourceSecrets.Resolve(r.Context(), secretsKey, gitSourceSecretKey)
	if err != nil {
		rt.internalError(w, "api: git push webhook: resolve webhook secret failed", err, slog.String("name", name))
		return
	}

	authHeader := r.Header
	if !rt.sharedTokenAccepted(r.Context(), *gs) {
		authHeader = r.Header.Clone()
		authHeader.Del(webhook.HeaderGitLabToken)
	}
	verified, usedOld, graceUntil := rt.verifyWebhookWithGrace(r.Context(), name, secret, body, authHeader)
	if !verified {
		rt.logger.Warn("api: git push webhook: signature verification failed", slog.String("name", name), slog.String("remote_addr", r.RemoteAddr))
		rt.saveWebhookDelivery(r.Context(), name, provider, eventType, headerFields, false, http.StatusUnauthorized, body, "invalid signature", "")
		writeError(w, http.StatusUnauthorized, "invalid signature")
		return
	}

	deliveryID := webhookDeliveryID(r.Header)
	if dup := rt.duplicateWebhookDelivery(r.Context(), name, deliveryID); dup != nil {
		rt.saveWebhookDeliveryIDs(r.Context(), name, provider, eventType, headerFields, true, dup.StatusCode, body, "", withOldSecretNote(webhookNoteDuplicate, usedOld), deliveryID, "")
		// 200 so the provider stops retrying; the original outcome stays in the log.
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, "%s ignored\n", webhookNoteDuplicate)
		return
	}

	// The id claim stops two concurrent identical deliveries from both deploying; it is released with the body claim.
	idKey := ""
	if deliveryID != "" {
		idKey = "git-delivery|" + name + "|" + deliveryID
		if !rt.webhookBodies.claim(idKey, time.Now(), rt.webhookReplayWindow(r.Context())) {
			rt.saveWebhookDeliveryIDs(r.Context(), name, provider, eventType, headerFields, true, http.StatusOK, body, "", withOldSecretNote(webhookNoteDuplicate, usedOld), deliveryID, "")
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, "%s ignored\n", webhookNoteDuplicate)
			return
		}
	}
	// Only signed input goes into the key: provider and event headers are the sender's choice.
	bodyKey := webhookBodyKey("git", name, body)
	if rt.webhookBodyReplayed(r.Context(), name, bodyKey, body) {
		rt.webhookBodies.release(idKey)
		rt.logger.Warn("api: git push webhook: replayed body ignored", slog.String("name", name), slog.String("provider", provider))
		rt.saveWebhookDeliveryIDs(r.Context(), name, provider, eventType, headerFields, true, http.StatusOK, body, "", withOldSecretNote(webhookNoteReplayedBody, usedOld), deliveryID, "")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, "%s\n", webhookNoteReplayedBody)
		return
	}

	// Held claims cannot expire under a long build. A panic releases them so the delivery stays retryable.
	rt.webhookBodies.hold(idKey)
	rt.webhookBodies.hold(bodyKey)
	settled := false
	defer func() {
		if !settled {
			rt.webhookBodies.release(bodyKey)
			rt.webhookBodies.release(idKey)
		}
	}()

	// The forge hangs up long before a build ends, so the work must outlive the request. The claims above stop a redelivery.
	base := context.WithoutCancel(r.Context())
	if usedOld {
		rt.noteOldSecretUsed(base, r, name, graceUntil)
	}
	wctx, cancel := context.WithTimeout(base, rt.webhookWorkTimeout(base, name, *gs))
	defer cancel()
	pctx, outcome := withWebhookOutcome(wctx)
	pctx, gated := withCIGateMark(pctx)
	status, message := rt.processGitPushWebhookPayload(pctx, name, *gs, body, r.Header)
	// Only a delivery that started a deploy keeps its claim; rejected or ignored ones stay retryable.
	if (status >= http.StatusBadRequest || outcome.AttemptID == "") && !gated.Load() {
		rt.webhookBodies.release(bodyKey)
		rt.webhookBodies.release(idKey)
	} else {
		rt.webhookBodies.finish(bodyKey, time.Now())
		rt.webhookBodies.finish(idKey, time.Now())
	}
	settled = true
	deliveryErr, deliveryNote := "", ""
	if status >= http.StatusBadRequest {
		deliveryErr = message
	} else {
		deliveryNote = webhookDeliveryNote(message)
	}
	rt.saveWebhookDeliveryIDs(base, name, provider, eventType, headerFields, true, status, body, deliveryErr, withOldSecretNote(deliveryNote, usedOld), deliveryID, outcome.AttemptID)
	if outcome.AttemptID != "" {
		rt.kickDeployQueue(base)
	}

	w.WriteHeader(status)
	if _, err := fmt.Fprint(w, message); err != nil { //nolint:gosec // gosec's taint check can't see the text/plain Content-Type set above this function's entry, which is the actual mitigation for a client ever interpreting message's webhook-payload-derived fields as markup
		rt.logger.Warn("api: git push webhook: failed to write response body", slog.String("error", err.Error()), slog.String("name", name))
	}
}

// webhookWorkTimeout is the env bound, raised to cover every service's build plus the rollout allowance.
func (rt *Router) webhookWorkTimeout(ctx context.Context, name string, gs store.GitSource) time.Duration {
	allowance := time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDeployRolloutAllowanceSeconds)) * time.Second
	builds := rt.appBuildTimeout(ctx, name) * time.Duration(1+len(gs.AdditionalServices))
	return max(envDuration(envWebhookWorkTimeout, defaultWebhookWorkTimeout), builds+allowance)
}

// Runs push and pull-request handling on an already signature-verified body.
// Shared with handleReplayWebhookDelivery so replays take the identical path.
func (rt *Router) processGitPushWebhookPayload(ctx context.Context, name string, gs store.GitSource, body []byte, header http.Header) (status int, message string) {
	if webhook.IsPullRequestEvent(header) {
		prEv, err := webhook.ParsePullRequestEventForProvider(body, header)
		if errors.Is(err, webhook.ErrPullRequestActionIgnored) {
			return http.StatusOK, "ignored: this pull request action needs no preview change\n"
		}
		if err != nil {
			rt.logger.Warn("api: git push webhook: malformed pull request payload", slog.String("error", err.Error()), slog.String("name", name))
			return http.StatusBadRequest, "malformed payload"
		}
		return rt.processPullRequestEvent(ctx, name, gs, prEv)
	}

	if webhook.IsMergeGroupEvent(header) {
		mg, err := webhook.ParseMergeGroupEvent(body)
		if err != nil {
			rt.logger.Warn("api: git push webhook: malformed merge_group payload", slog.String("error", err.Error()), slog.String("name", name))
			return http.StatusBadRequest, "malformed payload"
		}
		rt.firePipelineMergeGroup(ctx, name, mg)
		return http.StatusOK, "merge_group event handled\n"
	}

	// Before the GitHub check: Gitea sends X-GitHub-Event: release too.
	if webhook.IsForgeReleaseEvent(header) {
		return rt.processForgeReleaseEvent(ctx, name, gs, webhook.ForgeProvider(header), body)
	}

	if isGitHubReleaseEvent(header) {
		return rt.processGitHubReleaseWebhookEvent(ctx, name, gs, body)
	}

	if isGitHubPingEvent(header) {
		return http.StatusOK, "ping event acknowledged\n"
	}

	if provider := webhook.CommentProvider(header); provider != "" {
		return rt.handleIssueCommentWebhook(ctx, name, gs, provider, body)
	}

	if webhook.IsCheckEvent(header) {
		return rt.handleCheckWebhook(ctx, name, gs, body)
	}

	// Azure DevOps sends no event header, so this runs once every header named event is ruled out.
	if azuredevops.IsPullRequestPayload(body) {
		return rt.processAzurePullRequest(ctx, name, gs, body)
	}

	ev, err := parseProviderPushEvent(body, header)
	if err != nil {
		rt.logger.Warn("api: git push webhook: malformed payload", slog.String("error", err.Error()), slog.String("name", name))
		return http.StatusBadRequest, "malformed payload"
	}
	if ok, pushed := pushRepoMatches(ev, gs.RepoURL); !ok {
		rt.logger.Info("api: git push webhook: push is for another repository", slog.String("name", name), slog.String("pushed_repo", pushed))
		return http.StatusOK, fmt.Sprintf("ignored: push is for %s, this app tracks %s\n", pushed, repoIdentity(gs.RepoURL))
	}

	ev = releaseModeTagPush(gs, body, ev)
	status, message = rt.processPushEvent(ctx, name, gs, body, ev)
	if ev.TagPush == nil {
		return status, message
	}
	// Report the half this source deploys from, or whichever half failed.
	tagStatus, tagMessage := rt.processPushEvent(ctx, name, gs, body, *ev.TagPush)
	release := effectiveGitSourceTriggerMode(gs.TriggerMode) == spec.TriggerModeRelease
	if tagStatus >= http.StatusBadRequest || (release && status < http.StatusBadRequest) {
		return tagStatus, tagMessage
	}
	return status, message
}

// processPullRequestEvent runs pipelines and the preview for one pull request event.
func (rt *Router) processPullRequestEvent(ctx context.Context, name string, gs store.GitSource, ev webhook.PullRequestEvent) (status int, message string) {
	rt.firePipelinePullRequest(ctx, name, ev)
	if rt.buildOnlyApp(ctx, name) {
		return http.StatusOK, buildOnlyWebhookMessage
	}
	return rt.handlePullRequestWebhookEvent(ctx, name, gs, ev)
}

// processPushEvent runs pipelines and the deploy trigger for one pushed ref.
func (rt *Router) processPushEvent(ctx context.Context, name string, gs store.GitSource, body []byte, ev webhook.PushEvent) (status int, message string) {
	if msg := rt.unsignedPushRefusal(ctx, name, ev); msg != "" {
		return http.StatusOK, msg
	}
	rt.firePipelinePushEvent(ctx, name, ev)
	if rt.buildOnlyApp(ctx, name) {
		return http.StatusOK, buildOnlyWebhookMessage
	}
	if strings.HasPrefix(ev.Ref, "refs/tags/") && (ev.Deleted || ev.After == zeroGitSHA) {
		return http.StatusOK, "ignored: the tag was deleted, nothing to deploy\n"
	}
	ctx = withPushCommitMeta(ctx, ev)
	rt.recordPushAuthor(ctx, name, ev)

	if status, msg, handled := rt.handleBranchDeployPush(ctx, name, gs, ev); handled {
		return status, msg
	}

	triggered, ignoredMsg := gitSourceTriggerMatchesPushMax(gs, ev.Ref, rt.runtimeSettings.Limit(ctx, runtimesettings.KeyGitTriggerRefMaxBytes))
	if !triggered {
		rt.logger.Info("api: git push webhook: ignoring push", slog.String("name", name), slog.String("ref", truncatedRef(ev.Ref)), slog.String("trigger_mode", effectiveGitSourceTriggerMode(gs.TriggerMode)))
		return http.StatusOK, ignoredMsg
	}
	if msg := skipPushForMarker(ev.HeadMessage); msg != "" && !isWebhookReplay(ctx) {
		rt.logger.Info("api: git push webhook: push skipped by commit marker", slog.String("name", name), slog.String("ref", ev.Ref))
		return http.StatusOK, msg
	}
	if msg := rt.skipPushForPaths(ctx, name, gs, ev.Ref, ev.Before, ev.After, ev.Forced, ev.Changed); msg != "" {
		rt.logger.Info("api: git push webhook: push skipped by path filter", slog.String("name", name), slog.String("ref", ev.Ref))
		// Otherwise the poller sees an unknown head and deploys what was just skipped.
		if ev.Ref == gateRef(gs.Branch) {
			rt.noteGitHead(ctx, name, ev.After)
		}
		return http.StatusOK, msg
	}

	if gs.WaitForCI && (ev.Deleted || ev.After == zeroGitSHA) {
		return http.StatusOK, "ignored: the ref was deleted, nothing to gate or deploy\n"
	}
	prevHead := rt.lastSeenHead(ctx, name)
	// Only the configured branch's head is the poller's last seen head.
	if ev.Ref == gateRef(gs.Branch) {
		rt.noteGitHead(ctx, name, ev.After)
	}
	gateSHA := gateCommitSHA(body, ev)
	if gs.WaitForCI && gateSHA == "" && strings.HasPrefix(ev.Ref, "refs/tags/") {
		status, msg := rt.startGatedTagResolve(ctx, name, gs, ev)
		rt.settleRefusedPush(ctx, name, gs, ev, prevHead, status, msg)
		return status, msg
	}
	if ciGateApplies(gs, gateSHA) {
		gev := gatedPushEvent(ev, gateSHA)
		if status, msg, handled := rt.admitGitPushCheck(ctx, name, gev); handled {
			rt.settleRefusedPush(ctx, name, gs, gev, prevHead, status, msg)
			return status, msg
		}
		status, msg := rt.startGatedPush(ctx, name, gs, gev, gateSHA, prevHead)
		rt.settleRefusedPush(ctx, name, gs, gev, prevHead, status, msg)
		return status, msg
	}
	if status, msg, handled := rt.admitGitPush(ctx, name, ev); handled {
		rt.settleRefusedPush(ctx, name, gs, ev, prevHead, status, msg)
		return status, msg
	}
	handled, status, msg, release := rt.queueIfBusy(ctx, name, gs, deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: ev.After, CommitLabel: ev.After, CommitSHA: ev.After, Before: ev.Before, CommitAt: ev.HeadCommitAt, Branch: strings.TrimPrefix(ev.Ref, "refs/heads/")}, name+":"+ev.After)
	defer release()
	if handled {
		rt.settleRefusedPush(ctx, name, gs, ev, prevHead, status, msg)
		return status, msg
	}
	return rt.deployFromGitSource(withStartRelease(ctx, release), name, gs, ev.After, ev.After, rt.nextOrder(ctx, name, ev.After, ev.Before, ev.HeadCommitAt))
}

// settleRefusedPush keeps a refused push from getting lost, because forges do not redeliver a 5xx:
// the poller takes it again from the restored head, and a push no poller covers is recorded as failed.
func (rt *Router) settleRefusedPush(ctx context.Context, name string, gs store.GitSource, ev webhook.PushEvent, prevHead string, status int, msg string) {
	if status < http.StatusBadRequest {
		return
	}
	undo := rt.headRollback(name, gs, ev.Ref, ev.After, prevHead)
	if undo == nil || !rt.gitPollConfig(ctx).Enabled {
		commit := ev.After
		if commit == "" {
			commit = dockerSafeTag(strings.TrimPrefix(ev.Ref, "refs/tags/"))
		}
		rt.recordRefusedPush(ctx, name, commit, msg)
	}
	if undo != nil {
		undo()
	}
}

// recordRefusedPush adds a failed attempt that says why a webhook deploy did not start.
func (rt *Router) recordRefusedPush(ctx context.Context, name, commit, msg string) {
	rt.recordUndeployedCommit(ctx, name, commit, "not deployed: "+gatedRefusalReason(msg), store.DeployAttemptSourceWebhook)
}

// Routes GitHub's release event before ParsePushEventForProvider, since its payload is neither a push nor a pull_request.
func isGitHubReleaseEvent(header http.Header) bool {
	return header.Get(webhook.HeaderGitHubEvent) == "release"
}

// Routes GitHub's ping before ParsePushEventForProvider, or the first delivery of every new source shows a 400.
func isGitHubPingEvent(header http.Header) bool {
	return header.Get(webhook.HeaderGitHubEvent) == "ping"
}

// Push mode matches only the configured branch. Release mode matches only tag pushes, on any branch.
// GitHub release events are handled separately, before this function is reached.
func gitSourceTriggerMatchesPush(gs store.GitSource, ref string) (bool, string) {
	return gitSourceTriggerMatchesPushMax(gs, ref, runtimesettings.ClampLimit(runtimesettings.KeyGitTriggerRefMaxBytes, 0))
}

// gitSourceTriggerMatchesPushMax applies the trigger patterns before any clone.
// A branch pattern replaces the single branch match but only ever admits
// refs/heads/ refs of the source's own repository, never pull or note refs.
func gitSourceTriggerMatchesPushMax(gs store.GitSource, ref string, maxRefBytes int) (bool, string) {
	if effectiveGitSourceTriggerMode(gs.TriggerMode) == spec.TriggerModeManual {
		return false, fmt.Sprintf("ignored: push to %q, trigger mode is %q which only deploys on request\n", truncatedRef(ref), spec.TriggerModeManual)
	}
	if effectiveGitSourceTriggerMode(gs.TriggerMode) == spec.TriggerModeRelease {
		if !strings.HasPrefix(ref, "refs/tags/") {
			return false, fmt.Sprintf("ignored: push to %q, trigger mode is %q which only deploys on a tag push or a published release\n", truncatedRef(ref), spec.TriggerModeRelease)
		}
		if gs.TagPattern == "" {
			return true, ""
		}
		tag, kind, ok := spec.ShortRefName(ref, maxRefBytes)
		if !ok || kind != spec.RefKindTag || !spec.MatchRefPatterns(gs.TagPattern, tag) {
			return false, fmt.Sprintf("ignored: tag %q does not match the tag pattern\n", truncatedRef(ref))
		}
		return true, ""
	}
	if gs.BranchPattern != "" {
		branch, kind, ok := spec.ShortRefName(ref, maxRefBytes)
		if !ok || kind != spec.RefKindBranch || !spec.MatchRefPatterns(gs.BranchPattern, branch) {
			return false, fmt.Sprintf("ignored: push to %q does not match the branch pattern\n", truncatedRef(ref))
		}
		return true, ""
	}
	targetCfg := webhook.Config{Branch: gs.Branch}
	if ref == targetCfg.TargetRef() {
		return true, ""
	}
	return false, fmt.Sprintf("ignored: push to %q, deploys trigger on %q only\n", truncatedRef(ref), targetCfg.TargetRef())
}

// truncatedRef bounds a payload ref before it is echoed into a delivery note or log.
func truncatedRef(ref string) string {
	const keep = 120
	if len(ref) <= keep {
		return ref
	}
	cut := keep
	for cut > 0 && !utf8.RuneStart(ref[cut]) {
		cut--
	}
	return ref[:cut] + "..."
}

// releaseTagAllowed applies the tag pattern to a GitHub release event's tag name.
func (rt *Router) releaseTagAllowed(ctx context.Context, gs store.GitSource, tag string) bool {
	if gs.TagPattern == "" {
		return true
	}
	name, _, ok := spec.ShortRefName("refs/tags/"+tag, rt.runtimeSettings.Limit(ctx, runtimesettings.KeyGitTriggerRefMaxBytes))
	return ok && spec.MatchRefPatterns(gs.TagPattern, name)
}

// githubReleaseEvent is the subset of GitHub's release webhook payload
// this package needs: https://docs.github.com/en/webhooks/webhook-events-and-payloads#release.
type githubReleaseEvent struct {
	Action  string
	TagName string
}

// parseGitHubReleaseEvent decodes body as a GitHub release event
// payload, requiring a non-empty action (tag_name is validated by the
// caller, since it's only required once action is actually "published").
func parseGitHubReleaseEvent(body []byte) (githubReleaseEvent, error) {
	var payload struct {
		Action  string `json:"action"`
		Release struct {
			TagName string `json:"tag_name"`
		} `json:"release"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return githubReleaseEvent{}, fmt.Errorf("api: malformed github release payload: %w", err)
	}
	if payload.Action == "" {
		return githubReleaseEvent{}, errors.New("api: github release payload missing action")
	}
	return githubReleaseEvent{Action: payload.Action, TagName: payload.Release.TagName}, nil
}

// Deploys only on a published release, not a draft or other action.
// The tag name is sanitized for Docker image tags, since git tags may contain '/'.
func (rt *Router) processGitHubReleaseWebhookEvent(ctx context.Context, name string, gs store.GitSource, body []byte) (status int, message string) {
	if effectiveGitSourceTriggerMode(gs.TriggerMode) != spec.TriggerModeRelease {
		return http.StatusOK, "ignored: a github release event only deploys when this git source's trigger_mode is \"release\"\n"
	}

	rel, err := parseGitHubReleaseEvent(body)
	if err != nil {
		rt.logger.Warn("api: git push webhook: malformed release payload", slog.String("error", err.Error()), slog.String("name", name))
		return http.StatusBadRequest, "malformed payload"
	}
	if rel.Action != "published" {
		return http.StatusOK, fmt.Sprintf("ignored: release action %q, deploys trigger on \"published\" only\n", rel.Action)
	}
	if rel.TagName == "" {
		return http.StatusBadRequest, "malformed payload"
	}
	if !rt.releaseTagAllowed(ctx, gs, rel.TagName) {
		return http.StatusOK, fmt.Sprintf("ignored: release tag %q does not match the tag pattern\n", truncatedRef(rel.TagName))
	}
	// A release payload reports no signature, so requiring signed commits refuses it.
	if msg := rt.unsignedPushRefusal(ctx, name, webhook.PushEvent{Ref: "refs/tags/" + rel.TagName}); msg != "" {
		return http.StatusOK, msg
	}

	if gs.WaitForCI {
		// The tag is resolved inside the job and retried within the wait budget, so the
		// forge gets its 202 at once and a tag that is not visible yet is not lost.
		var pinned string
		status, msg := rt.startGatedJob(ctx, ciGateJob{
			name: name, gs: gs, tag: rel.TagName, sha: "tag:" + rel.TagName, label: rel.TagName, ref: "refs/tags/" + rel.TagName,
			resolve: rt.tagPinner(name, gs, rel.TagName, &pinned),
			run: func(c context.Context) {
				if status, msg := rt.deployReleaseTag(c, name, gs, rel.TagName, pinned); status >= http.StatusBadRequest {
					rt.logger.Warn("api: ci gate: gated release not deployed", slog.String("name", name), slog.Int("status", status), slog.String("message", strings.TrimSpace(msg)))
				}
			},
		})
		rt.settleRefusedPush(ctx, name, gs, webhook.PushEvent{Ref: "refs/tags/" + rel.TagName}, "", status, msg)
		return status, msg
	}
	// The commit is what a tag push of this release records, so both deploy once. A tag that cannot be
	// resolved still deploys by name, because GitHub does not redeliver a failed delivery.
	pinned, err := rt.pinTagSHA(ctx, name, gs.RepoURL, rel.TagName)
	if err != nil {
		rt.logger.Warn("api: git push webhook: resolve release tag failed", slog.String("name", name), slog.String("error", err.Error()))
		pinned = ""
	}
	return rt.deployReleaseTag(ctx, name, gs, rel.TagName, pinned)
}

// resolveReleaseTagSHA is a variable so tests can pin a tag without a git remote.
var resolveReleaseTagSHA = resolveTagSHA

const tagUnresolvedMessage = "deferred: the release tag could not be resolved, retry later\n"

// deployReleaseTag deploys a published release. pinned, when set, is the tag's commit (the one
// the CI gate approved, if gated) and is checked out instead of the movable tag.
func (rt *Router) deployReleaseTag(ctx context.Context, name string, gs store.GitSource, tag, pinned string) (int, string) {
	label := dockerSafeTag(tag)
	ref, commit := "refs/tags/"+tag, label
	if pinned != "" {
		ref, commit = pinned, pinned
	}
	// No poller covers a tag, so a visible failed attempt is the retry cue.
	refuse := func(status int, msg string) (int, string) {
		if status >= http.StatusBadRequest {
			rt.recordRefusedPush(ctx, name, commit, msg)
		}
		return status, msg
	}
	// A tag push and the release event of one annotated tag gate the same commit; the second must not deploy it again.
	if pinned != "" {
		rt.gitEnqueueMu.Lock()
		state, err := rt.commitDeployState(ctx, name, pinned)
		rt.gitEnqueueMu.Unlock()
		if err != nil {
			return refuse(rt.orderCheckDeferred(name, err))
		}
		if state != "" {
			return http.StatusOK, fmt.Sprintf("ignored: commit %s is already %s\n", webhookShortSHA(pinned), state)
		}
	}
	if held, msg := rt.holdIfFrozen(ctx, name, deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: ref, CommitLabel: label}, name+":"+label, store.DeployAttemptSourceWebhook); held {
		if holdCheckFailed(msg) {
			return refuse(http.StatusServiceUnavailable, msg)
		}
		return http.StatusAccepted, msg
	}
	tagReq := deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: ref, CommitLabel: label}
	_, protected, err := rt.protectedEnvironmentOf(ctx, name)
	if err != nil {
		rt.logger.Error("api: check environment protection failed", slog.String("name", name), slog.String("error", err.Error()))
		return refuse(http.StatusServiceUnavailable, protectionUnreadableMessage)
	}
	if protected && pinned == "" {
		sha, err := rt.pinTagSHA(ctx, name, gs.RepoURL, tag)
		if err != nil {
			rt.logger.Warn("api: git push webhook: resolve release tag failed", slog.String("name", name), slog.String("error", err.Error()))
			return refuse(http.StatusServiceUnavailable, tagUnresolvedMessage)
		}
		tagReq.CheckoutRef = sha
	}
	if handled, status, hmsg := rt.holdIfProtected(ctx, name, tagReq, name+":"+label, store.DeployAttemptSourceWebhook, SystemApprovalActor); handled {
		return refuse(status, hmsg)
	}
	handled, status, msg, release := rt.queueIfBusy(ctx, name, gs, deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: ref, CommitLabel: label, CommitSHA: pinned}, name+":"+label)
	defer release()
	if handled {
		return refuse(status, msg)
	}
	return rt.deployFromGitSource(withStartRelease(ctx, release), name, gs, ref, label, rt.nextOrder(ctx, name, "", "", time.Time{}))
}

// dockerSafeTag makes tagName safe to use as a Docker image tag
// (ImageRepo + ":" + tag, internal/deploy.Request.CommitSHA): a git tag
// may contain "/", which Docker's own tag grammar rejects.
func dockerSafeTag(tagName string) string {
	return strings.ReplaceAll(tagName, "/", "-")
}

// Shared by push and release paths so both use the identical services and AdditionalServices routing.
func (rt *Router) deployFromGitSource(ctx context.Context, name string, gs store.GitSource, checkoutRef, commitLabel string, order *store.DeployOrder) (status int, message string) {
	return rt.deployFromGitSourceAs(ctx, name, gs, checkoutRef, commitLabel, order, store.DeployAttemptSourceWebhook)
}

// Sets the deploy attempt source, so scheduled redeploys are distinguishable from git pushes in deploy history.
func (rt *Router) deployFromGitSourceAs(ctx context.Context, name string, gs store.GitSource, checkoutRef, commitLabel string, order *store.DeployOrder, source string) (status int, message string) {
	// A compose call that only enqueues reports nothing to the forge; the queued run does.
	if _, adopted := adoptedAttemptID(ctx); gs.ComposePath != "" && !adopted && rt.deploySafety != nil {
		return rt.deployComposeFromGitSource(ctx, name, gs, checkoutRef, commitLabel, order, source)
	}
	dep := rt.beginForgeDeployment(ctx, name, gs, checkoutRef, forgeEnvProduction, forgeEnvProduction, "")
	status, message = rt.deployFromGitSourceInner(ctx, name, gs, checkoutRef, commitLabel, order, source)
	if id, _ := ctx.Value(replayAttemptKey{}).(string); status == http.StatusOK {
		// A partial fan-out answers 207 and stays unmarked, so a restart replays it.
		rt.markReplayDone(context.WithoutCancel(ctx), id)
	}
	dep.finish(ctx, deploymentStateFor(status, message), strings.TrimSpace(message))
	return status, message
}

func (rt *Router) deployFromGitSourceInner(ctx context.Context, name string, gs store.GitSource, checkoutRef, commitLabel string, order *store.DeployOrder, source string) (status int, message string) {
	// Messages reach deploy records and the forge, so no other app is named in them.
	ctx = withAppViewer(ctx, nil)
	existing, loadErr := rt.apps.GetDesiredService(ctx, name)
	if loadErr == nil && existing.BuildOnly() {
		rt.recordRefusedDeploy(ctx, name, commitLabel, existing, source, buildOnlyDeployMessage)
		return http.StatusConflict, buildOnlyDeployMessage
	}
	if loadErr == nil {
		if st, msg := rt.gitDeployContractGate(ctx, existing, gs, commitLabel, source); st != 0 {
			return st, msg
		}
	}
	// A compose source never builds: every gate above already ran, so it only swaps the file.
	if gs.ComposePath != "" {
		return rt.deployComposeFromGitSource(ctx, name, gs, checkoutRef, commitLabel, order, source)
	}
	if rt.builder == nil {
		const msg = "git push deploys are not configured on this control plane"
		if loadErr == nil {
			rt.recordRefusedDeploy(ctx, name, commitLabel, existing, source, msg)
		}
		return http.StatusNotImplemented, msg
	}

	err := loadErr
	if errors.Is(err, store.ErrServiceNotFound) {
		return http.StatusNotFound, "app not found"
	}
	if err != nil {
		rt.logger.Error("api: git push webhook: load app failed", slog.String("error", err.Error()), slog.String("name", name))
		return http.StatusInternalServerError, "internal error"
	}
	if why := rt.nodeBlockReason(ctx, existing.NodeID); why != "" {
		msg := "this node is out of room (" + why + ")"
		// A queued replay already has its row, so that one is finished instead of adding a second.
		if _, adopted := adoptedAttemptID(ctx); adopted {
			rt.recordRefusedDeploy(ctx, name, commitLabel, existing, source, msg)
		} else {
			rt.recordRefusedAttempt(ctx, *existing, rt.ownImageRepo(ctx, name, existing.Image)+":"+commitLabel, source, msg)
		}
		return http.StatusInsufficientStorage, nodeFullMessage(why) + "\n"
	}

	token, scope, err := rt.deployCredentialAt(ctx, name, gs.RepoURL)
	if errors.Is(err, errGitSourceMoved) {
		rt.recordRefusedDeploy(ctx, name, commitLabel, existing, source, err.Error())
		return http.StatusConflict, err.Error() + "\n"
	}
	if err != nil {
		rt.logger.Error("api: git push webhook: resolve deploy token failed", slog.String("error", err.Error()), slog.String("name", name))
		rt.recordRefusedDeploy(ctx, name, commitLabel, existing, source, "resolve deploy token: "+gitErrorText(err, gs.RepoURL, ""))
		return http.StatusInternalServerError, "internal error"
	}
	sourceDir, cleanup, err := rt.gitSourceFetch(withCommitSigningApp(rt.withFetchExtras(sourcecache.WithScope(ctx, scope), gs), name), gs.RepoURL, checkoutRef, token)
	if err != nil {
		rt.logger.Error("api: git push webhook: fetch source failed", slog.String("error", err.Error()), slog.String("name", name), slog.String("checkout_ref", checkoutRef))
		if _, adopted := adoptedAttemptID(ctx); errors.Is(err, errGitCommitNotFound) && !adopted {
			return http.StatusUnprocessableEntity, "commit not found"
		}
		// Record a failed attempt even when the fetch fails, so the Deploys page shows the real cause.
		// The response stays generic.
		_, _, finishFetchAttempt, _ := rt.beginBuildDeployAttempt(ctx, deploy.Request{
			ServiceName: name,
			CommitSHA:   commitLabel,
			ImageRepo:   rt.ownImageRepo(ctx, name, existing.Image),
		}, *existing, source, "")
		finishFetchAttempt(fmt.Errorf("fetch source: %w", err))
		if errors.Is(err, errGitCommitNotFound) {
			return http.StatusUnprocessableEntity, "commit not found"
		}
		if errors.Is(err, sourcecache.ErrHostUnreachable) {
			rt.noteGitHostBlocked(gs.RepoURL, name, err)
			return http.StatusServiceUnavailable, sourcecache.ErrHostUnreachable.Error()
		}
		return http.StatusInternalServerError, "deploy failed"
	}
	defer cleanup()
	if order != nil && order.Automatic && order.Before == "" && order.CommitAt.IsZero() {
		// A replayed deploy has no push payload, so read the commit ordering from the checkout.
		o := *order
		o.Before, o.CommitAt = checkoutCommitOrder(sourceDir, checkoutRef)
		order = &o
	}

	// Services fan out via DeploySpec. validateGitSourceServices makes them mutually exclusive with AdditionalServices, so this is the one decision point.
	// A never-deployed app whose repo has only a Procfile fans out too; a deployed app keeps its single-service route.
	if len(gs.Services) > 0 || rt.procfileFanout(ctx, existing, gs, sourceDir) {
		appName := existing.AppID
		if appName == "" {
			appName = name
		}
		if reason := rt.siblingRefusal(ctx, name, appName, existing.EnvironmentID, gs, sourceDir); reason != "" {
			rt.logger.Warn("api: git push webhook: services deploy refused", slog.String("name", name), slog.String("reason", reason))
			rt.recordRefusedDeploy(ctx, name, commitLabel, existing, source, reason)
			return http.StatusConflict, reason + "\n"
		}
		// The services deploy one by one with no common save, so a cancel is refused from the first one on.
		if err := rt.commitDeploy(ctx, ""); err != nil {
			return http.StatusOK, "not deployed: deploy canceled\n"
		}
		failed, warnings, refusal := rt.deployServicesSpecFanout(ctx, name, appName, existing.EnvironmentID, gs, sourceDir, commitLabel, source)
		if refusal != "" {
			rt.recordRefusedDeploy(ctx, name, commitLabel, existing, source, refusal)
			return http.StatusConflict, refusal + "\n"
		}
		status := http.StatusOK
		if failed > 0 {
			status = http.StatusMultiStatus
		}
		msg := fmt.Sprintf("services deploy triggered for app %q (%d service(s) failed)\n", appName, failed)
		for _, w := range warnings {
			msg += "warning: " + w + "\n"
		}
		return status, msg
	}

	gitBuild, err := gs.SpecBuild()
	if err != nil {
		rt.logger.Error("api: git push webhook: invalid build settings", slog.String("error", err.Error()), slog.String("name", name))
		rt.recordRefusedDeploy(ctx, name, commitLabel, existing, source, "invalid build settings: "+err.Error())
		return http.StatusUnprocessableEntity, "invalid build settings: " + err.Error()
	}
	svcSpec := specServiceFromDesired(*existing, gitBuild)
	svcSpec.Static = gs.StaticOptions()
	svcSpec.Build.Args = mergeBuildArgs(svcSpec.Build.Args, extraBuildArgsFrom(ctx))

	if st, msg := rt.checkFinalImageRepo(ctx, name, rt.ownImageRepo(ctx, name, existing.Image), true); st != 0 {
		rt.recordRefusedDeploy(ctx, name, commitLabel, existing, source, msg)
		return st, msg
	}
	buildReq := deploy.Request{
		ServiceName: name,
		Service:     svcSpec,
		Stored:      existing,
		SourceDir:   sourceDir,
		CommitSHA:   commitLabel,
		ImageRepo:   rt.ownImageRepo(ctx, name, existing.Image),
		Order:       order,
	}
	rt.applyAppBuildSettings(ctx, name, &buildReq)
	buildReq.ProxyAuthorizer = rt.proxyScopeAuthorizer(name)

	attemptID, progress, finishAttempt, _ := rt.beginBuildDeployAttempt(ctx, buildReq, *existing, source, "")
	buildReq.AttemptID = attemptID
	buildReq.RefreshDesired = rt.keepStoredDomains
	buildReq.Commit = func() error { return rt.commitDeploy(ctx, attemptID) }
	buildCtx := ctx
	if attemptID != "" {
		buildCtx = rt.cancels.Bind(ctx, attemptID)
	}
	tag, err := rt.buildAndDeploy(buildCtx, buildReq, progress)
	if err != nil {
		rt.cancelWithReplay(ctx, attemptID)
	}
	_, canceled := rt.cancels.Canceled(attemptID)
	// A queued row stays running until its additional services are done, so a restart replays them too.
	_, queued := adoptedAttemptID(ctx)
	finishAfterSiblings := queued && err == nil && len(gs.AdditionalServices) > 0
	if finishAfterSiblings {
		// The row now covers every sibling's build too, so the reaper must allow for them.
		defer rt.reaper.setBound(attemptID, rt.appBuildTimeout(ctx, name)*time.Duration(1+len(gs.AdditionalServices)))()
	} else {
		finishAttempt(err)
	}
	if canceled && err != nil {
		return http.StatusOK, "not deployed: deploy canceled\n"
	}
	if errors.Is(err, deploy.ErrSuperseded) {
		rt.logger.Info("api: git push webhook: deploy superseded", slog.String("name", name), slog.String("commit", commitLabel), slog.String("reason", err.Error()))
		return http.StatusOK, "not deployed: " + err.Error() + "\n"
	}
	if err != nil {
		rt.logger.Error("api: git push webhook: deploy failed", slog.String("error", err.Error()), slog.String("name", name), slog.String("commit", commitLabel))
		if msg, ok := snapshotRefusal(err); ok {
			return http.StatusConflict, msg + "\n"
		}
		if errors.Is(err, deploy.ErrGainedMounts) {
			return http.StatusConflict, deploy.GainedMountsFor(name).Error() + "\n"
		}
		return http.StatusInternalServerError, "deploy failed"
	}
	rt.logger.Info("api: git push webhook: deploy triggered", slog.String("name", name), slog.String("commit", commitLabel), slog.String("tag", tag))

	// Siblings mint their own rows instead of adopting the queued one.
	additionalFailed, refused := rt.deployAdditionalServices(withAdoptedAttempt(ctx, ""), gs.AdditionalServices, sourceDir, commitLabel, source)
	if finishAfterSiblings {
		finishAttempt(nil)
	}

	status = http.StatusOK
	if additionalFailed > 0 {
		status = http.StatusMultiStatus
	}
	msg := fmt.Sprintf("deploy triggered: %s (%d additional service(s) failed)\n", tag, additionalFailed)
	for _, line := range refused {
		msg += line + "\n"
	}
	return status, msg
}

// gitDeployContractGate refuses a git deploy the env contract blocks. No one waits on a webhook, so the
// refusal is the failed attempt (key names, env_contract_blocked), an app event and the forge status.
// A compose source has no pipeline hook, so warn mode records here for it.
func (rt *Router) gitDeployContractGate(ctx context.Context, svc *store.DesiredService, gs store.GitSource, commitLabel, source string) (int, string) {
	if gerr := rt.envContractBuildRefusal(ctx, svc, appEventActorSystem); gerr != nil {
		_, _, finish, _ := rt.beginBuildDeployAttempt(ctx, deploy.Request{
			ServiceName: svc.Name, CommitSHA: commitLabel, ImageRepo: rt.ownImageRepo(ctx, svc.Name, svc.Image),
		}, *svc, source, "")
		finish(gerr)
		return http.StatusConflict, gerr.Error() + "\n"
	}
	if gs.ComposePath != "" {
		if _, v, err := rt.envContractNow(ctx, svc); err == nil {
			rt.recordEnvContractWarn(ctx, svc.Name, appEventActorSystem, v)
		}
	}
	return 0, ""
}

const webhookProviderUnknown = "unknown"

// Identifies provider and event from headers, for delivery records only.
// GHE sends the same headers as github.com, so both report as github.
func detectWebhookProviderAndEvent(header http.Header) (provider, eventType string, headerFields map[string]string) {
	headerFields = map[string]string{
		webhook.HeaderGitHubEvent:       header.Get(webhook.HeaderGitHubEvent),
		webhook.HeaderGitLabEvent:       header.Get(webhook.HeaderGitLabEvent),
		webhook.HeaderBitbucketEventKey: header.Get(webhook.HeaderBitbucketEventKey),
		webhook.HeaderGiteaEventType:    header.Get(webhook.HeaderGiteaEventType),
	}
	// Some Forgejo builds send only their own event header; treat it as the Gitea one so routing is identical.
	if headerFields[webhook.HeaderGiteaEventType] == "" {
		headerFields[webhook.HeaderGiteaEventType] = header.Get("X-Forgejo-Event-Type")
	}
	switch {
	case headerFields[webhook.HeaderGitLabEvent] != "":
		return "gitlab", headerFields[webhook.HeaderGitLabEvent], headerFields
	case headerFields[webhook.HeaderGiteaEventType] != "":
		// Checked before X-GitHub-Event, which Gitea also sends; GitHub never sends the Gitea header.
		if header.Get("X-Forgejo-Event") != "" {
			return "forgejo", headerFields[webhook.HeaderGiteaEventType], headerFields
		}
		return "gitea", headerFields[webhook.HeaderGiteaEventType], headerFields
	case headerFields[webhook.HeaderGitHubEvent] != "":
		return "github", headerFields[webhook.HeaderGitHubEvent], headerFields
	case headerFields[webhook.HeaderBitbucketEventKey] != "":
		return "bitbucket", headerFields[webhook.HeaderBitbucketEventKey], headerFields
	default:
		return webhookProviderUnknown, webhookProviderUnknown, headerFields
	}
}

// Logs and swallows store errors: history tracking must never fail the webhook response.
func (rt *Router) saveWebhookDelivery(ctx context.Context, name, provider, eventType string, headerFields map[string]string, signatureValid bool, statusCode int, payload []byte, errMsg, note string) {
	rt.saveWebhookDeliveryIDs(ctx, name, provider, eventType, headerFields, signatureValid, statusCode, payload, errMsg, note, "", "")
}

func (rt *Router) saveWebhookDeliveryIDs(ctx context.Context, name, provider, eventType string, headerFields map[string]string, signatureValid bool, statusCode int, payload []byte, errMsg, note, deliveryID, attemptID string) {
	id, err := store.NewWebhookDeliveryID()
	if err != nil {
		rt.logger.Error("api: save webhook delivery: mint id failed", slog.String("error", err.Error()), slog.String("name", name))
		return
	}
	truncated := false
	if !signatureValid {
		if limit := rt.failedWebhookBodyBytes(); len(payload) > limit {
			payload, truncated = payload[:limit], true
		}
	}
	if err := rt.webhookDeliveries.SaveWebhookDelivery(ctx, store.WebhookDelivery{
		ID: id, ServiceName: name, Provider: provider, EventType: eventType,
		HeaderFields: headerFields, SignatureValid: signatureValid, Matched: true,
		StatusCode: statusCode, Payload: payload, PayloadTruncated: truncated, Error: errMsg, Note: note, ReceivedAt: time.Now(),
		DeliveryID: deliveryID, AttemptID: attemptID,
	}); err != nil {
		rt.logger.Error("api: save webhook delivery failed", slog.String("error", err.Error()), slog.String("name", name))
		return
	}
	if !signatureValid {
		if _, err := rt.webhookDeliveries.PruneFailedWebhookDeliveries(ctx, name, rt.failedWebhookKeep()); err != nil {
			rt.logger.Error("api: prune failed webhook deliveries failed", slog.String("error", err.Error()), slog.String("name", name))
		}
	}
}

const (
	defaultWebhookFailedKeep      = 20
	defaultWebhookFailedBodyBytes = 2048
)

func (rt *Router) failedWebhookKeep() int {
	if rt.webhookFailedKeep > 0 {
		return rt.webhookFailedKeep
	}
	return defaultWebhookFailedKeep
}

func (rt *Router) failedWebhookBodyBytes() int {
	if rt.webhookFailedBodyBytes > 0 {
		return rt.webhookFailedBodyBytes
	}
	return defaultWebhookFailedBodyBytes
}

// maxWebhookDeliveryNoteBytes caps a stored outcome note: the message can
// echo a payload-derived ref or branch name, so it is bounded like any
// other value copied out of an inbound request.
const maxWebhookDeliveryNoteBytes = 300

// webhookDeliveryNote turns a handler outcome message into the single
// trimmed line stored on the delivery row.
func webhookDeliveryNote(message string) string {
	note := strings.TrimSpace(message)
	if len(note) > maxWebhookDeliveryNoteBytes {
		note = note[:maxWebhookDeliveryNoteBytes]
	}
	return note
}

// Returns the connected source's deploy token, or empty for public repos.
// Shared with preview deploys, so private-repo credentials resolve identically.
func (rt *Router) resolveGitSourceDeployToken(ctx context.Context, name string) (string, error) {
	token, _, err := rt.resolveGitSourceDeployCredential(ctx, name)
	return token, err
}

// errGitSourceMoved ends a deploy that started before the app's repository address changed.
var errGitSourceMoved = errors.New("the repository address of this app changed, deploy again")

// deployCredentialAt is resolveGitSourceDeployCredential for a deploy that loaded its source earlier:
// it answers errGitSourceMoved when repoURL is no longer the saved address.
func (rt *Router) deployCredentialAt(ctx context.Context, name, repoURL string) (token, scope string, err error) {
	token, scope, err = rt.resolveGitSourceDeployCredential(ctx, name)
	if err != nil {
		return "", "", err
	}
	// Read after the credential, so one saved for a new address is never paired with the old one.
	cur, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		// Without a saved address no credential applies.
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("reload git source: %w", err)
	}
	if !sameRepoURL(cur.RepoURL, repoURL) {
		return "", "", errGitSourceMoved
	}
	return token, scope, nil
}

// resolveGitSourceDeployCredential also returns the mirror scope of the credential.
func (rt *Router) resolveGitSourceDeployCredential(ctx context.Context, name string) (string, string, error) {
	secretsKey := store.GitSourceSecretsKey(name)
	// Without a secrets store there is no stored token, only the connected account.
	hasToken := false
	if rt.gitSourceSecrets != nil {
		var err error
		if hasToken, err = rt.gitSourceSecrets.Exists(ctx, secretsKey, gitSourceTokenKey); err != nil {
			return "", "", fmt.Errorf("check deploy token: %w", err)
		}
	}
	if hasToken {
		token, err := rt.gitSourceSecrets.Resolve(ctx, secretsKey, gitSourceTokenKey)
		if err != nil {
			return "", "", fmt.Errorf("resolve deploy token: %w", err)
		}
		return token, "app:" + name, nil
	}
	// No deploy token: fall back to the connected GitHub App's installation token, so private repos work without a stored PAT.
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil || gs == nil {
		return "", "", nil
	}
	token, scope := rt.cloneCredential(ctx, name, gs.RepoURL, true)
	return token, scope, nil
}

// Redeploys each sibling from the same checkout. One sibling's failure does not block the others; returns the failure count and the mount refusals.
func (rt *Router) deployAdditionalServices(ctx context.Context, additional map[string]store.GitSourceBuild, sourceDir, commitSHA, source string) (int, []string) {
	failed := 0
	var refused []string
	for svcName, buildCfg := range additional {
		svc, err := rt.apps.GetDesiredService(ctx, svcName)
		if err != nil {
			rt.logger.Error("api: git push webhook: additional service: load failed", slog.String("service", svcName), slog.String("error", err.Error()))
			failed++
			continue
		}
		// The push was allowed for its own app only; a protected sibling has to be asked itself.
		if msg, locked := rt.lockedPushRefusal(ctx, svcName); locked {
			rt.logger.Warn("api: git push webhook: additional service left as is", slog.String("service", svcName), slog.String("reason", strings.TrimSpace(msg)))
			failed++
			continue
		}

		svcSpec := specServiceFromDesired(*svc, spec.Build{Type: buildCfg.BuildType, Path: buildCfg.BuildPath})
		req := deploy.Request{
			ServiceName:     svcName,
			Service:         svcSpec,
			Stored:          svc,
			SourceDir:       sourceDir,
			CommitSHA:       commitSHA,
			ImageRepo:       svcName,
			ProxyAuthorizer: rt.proxyScopeAuthorizer(svcName),
		}

		id, progress, finishAttempt, _ := rt.beginBuildDeployAttempt(ctx, req, *svc, source, "")
		tag, err := rt.buildAndDeploy(build.WithAttempt(ctx, id), req, progress)
		finishAttempt(err)
		if err != nil {
			rt.logger.Error("api: git push webhook: additional service: deploy failed", slog.String("service", svcName), slog.String("error", err.Error()))
			if errors.Is(err, deploy.ErrGainedMounts) {
				refused = append(refused, deploy.GainedMountsFor(svcName).Error())
			}
			failed++
			continue
		}
		rt.logger.Info("api: git push webhook: additional service: deploy triggered", slog.String("service", svcName), slog.String("tag", tag))
	}
	return failed, refused
}

// procfileFanout reports whether a push should take the DeploySpec fan-out only because the checkout has a Procfile and no app spec.
func (rt *Router) procfileFanout(ctx context.Context, existing *store.DesiredService, gs store.GitSource, sourceDir string) bool {
	if existing.Image != "" || len(gs.AdditionalServices) > 0 || len(gs.Databases) > 0 {
		return false
	}
	_, _, ok, err := deploy.ProcfileServices(sourceDir, rt.procfileWebPort(ctx))
	return err == nil && ok
}

// Routes a webhook push through the same DeploySpec fan-out as the manual deploy-spec API.
// appName matches DeploySpec's default so a push reuses the existing app group. Returns the failed key count.
// A non-empty refusal means a bind mount or a sibling check refused it and nothing was deployed.
// The sibling check runs on the final names, after compose expansion, so a compose file cannot reach an unchecked service.
func (rt *Router) deployServicesSpecFanout(ctx context.Context, owner, appName, ownerEnv string, gs store.GitSource, sourceDir, commitSHA, source string) (int, []string, string) {
	progress := func(serviceKey string, ev build.ProgressEvent) {
		rt.logger.Info("api: git push webhook: services fan-out build progress", slog.String("app_name", appName), slog.String("service_key", serviceKey), slog.String("step", ev.Step), slog.Bool("completed", ev.Completed), slog.String("error", ev.Error))
	}

	var siblingReason string
	outcomes, err := rt.builder.DeploySpec(ctx, deploy.MultiRequest{
		PublicURL:      rt.publicURLFunc(ctx),
		RuntimeDomains: rt.specRuntimeDomains(ctx, appName),
		AppName:        appName,
		Services:       gs.Services,
		CheckServices: func(ctx context.Context, names []string) error {
			siblingReason = rt.siblingNamesRefusal(ctx, owner, ownerEnv, names)
			if siblingReason != "" {
				return errors.New(siblingReason)
			}
			for _, n := range names {
				// The owner's own row for this push already exists.
				if n == owner {
					continue
				}
				if err := rt.claimFanoutName(ctx, appName, n); err != nil {
					siblingReason = err.Error()
					return err
				}
			}
			return nil
		},
		SourceDir:     sourceDir,
		CommitSHA:     commitSHA,
		ImageRepoBase: appName,
		ProjectID:     rt.ownerProjectOfApp(ctx, appName),
		// Only a root save of the bind mounts sets this; any later non-root edit cleared it.
		AllowBindMounts: gs.BindMountsApproved,
		TrackService:    rt.trackFanoutService(owner, source),
	}, progress)
	if err != nil {
		rt.logger.Error("api: git push webhook: services fan-out failed", slog.String("app_name", appName), slog.String("error", err.Error()))
		if errors.Is(err, deploy.ErrServicesRefused) && siblingReason != "" {
			return 0, nil, siblingReason
		}
		if errors.Is(err, deploy.ErrBindMountRefused) || errors.Is(err, deploy.ErrBindMountPath) {
			return 0, nil, err.Error()
		}
		return max(len(gs.Services), 1), nil, ""
	}
	var warnings []string

	if len(outcomes) > 0 {
		warnings = outcomes[0].Warnings
		for _, w := range warnings {
			rt.logger.Warn("api: git push webhook: services fan-out: translation finding", slog.String("app_name", appName), slog.String("finding", w))
		}
	}
	failed := 0
	for _, o := range outcomes {
		if o.Err != nil {
			failed++
			rt.logger.Error("api: git push webhook: services fan-out: service failed", slog.String("app_name", appName), slog.String("service_key", o.ServiceKey), slog.String("error", o.Err.Error()))
			if errors.Is(o.Err, deploy.ErrGainedMounts) {
				warnings = append(slices.Clip(warnings), deploy.GainedMountsFor(o.ServiceName).Error())
			}
			continue
		}
		rt.logger.Info("api: git push webhook: services fan-out: service deployed", slog.String("app_name", appName), slog.String("service_key", o.ServiceKey), slog.String("image", o.Image))
	}
	return failed, warnings, ""
}

// trackFanoutService records each fan-out service in the deploy history. Only the owner may
// adopt a queued attempt; a sibling always gets its own row.
func (rt *Router) trackFanoutService(owner, source string) func(context.Context, deploy.Request) deploy.ServiceTrack {
	return func(ctx context.Context, req deploy.Request) deploy.ServiceTrack {
		if req.ServiceName != owner {
			ctx = withAdoptedAttempt(ctx, "")
		}
		t := rt.trackSpecService(ctx, req, source)
		finish := t.Finish
		t.Finish = func(err error) {
			if errors.Is(err, deploy.ErrGainedMounts) {
				err = deploy.GainedMountsFor(req.ServiceName)
			}
			finish(err)
		}
		return t
	}
}

// claimFanoutName refuses a sibling name held outside this app, then drops history a freed name left.
func (rt *Router) claimFanoutName(ctx context.Context, appName, name string) error {
	defer lockAppName(name)()
	row, err := rt.apps.GetDesiredService(ctx, name)
	if err == nil {
		// A service with no group yet may be relinked from the app's own project.
		if row.AppID == appName || (row.AppID == "" && (name == appName || row.ProjectID == rt.ownerProjectOfApp(ctx, appName))) {
			return nil
		}
		return fmt.Errorf("an app named %s already exists", name)
	}
	var foreign bool
	if errors.Is(err, store.ErrServiceNotFound) {
		foreign, err = rt.staticSiteForeign(ctx, appName, name)
	}
	if err == nil && !foreign && name != appName {
		foreign, err = rt.siteGroupTaken(ctx, name)
	}
	if err == nil && !foreign {
		foreign, err = rt.branchDeployNameTaken(ctx, name)
	}
	if err == nil && !foreign {
		err = rt.clearStaleDeployHistory(ctx, name)
	}
	if err != nil {
		rt.logger.Error("api: git push webhook: claim service name failed", slog.String("name", name), slog.String("error", err.Error()))
		return fmt.Errorf("service %q could not be checked before the deploy, retry later", name)
	}
	if foreign {
		return fmt.Errorf("an app named %s already exists", name)
	}
	return nil
}

// Checks a push webhook against secret using the scheme the headers indicate: GitHub and Bitbucket sign the body (HMAC),
// GitLab sends the secret verbatim (compared in constant time). Gitea uses the GitHub branch. Missing or mismatched headers fail closed.
func verifyGitPushWebhookAuth(secret string, body []byte, header http.Header) bool {
	if strings.HasPrefix(header.Get("Authorization"), "Basic ") {
		return azuredevops.VerifyBasicAuth(secret, header)
	}
	if token := header.Get(webhook.HeaderGitLabToken); token != "" {
		return secret != "" && subtle.ConstantTimeCompare([]byte(token), []byte(secret)) == 1
	}
	if sig := header.Get(webhook.HeaderHubSignature256); sig != "" {
		return webhook.VerifySignature([]byte(secret), body, sig)
	}
	// Forgejo and Gitea also send the same HMAC as bare hex in their own headers; accept it when the GitHub-style one is absent.
	for _, name := range []string{"X-Forgejo-Signature", "X-Gitea-Signature"} {
		if sig := header.Get(name); sig != "" {
			return giteaapp.VerifySignature(secret, body, sig)
		}
	}
	return webhook.VerifySignature([]byte(secret), body, header.Get(webhook.HeaderHubSignature))
}

// recordRefusedDeploy writes a failed attempt carrying the reason so the deploy history shows why a push did nothing.
func (rt *Router) recordRefusedDeploy(ctx context.Context, name, commitLabel string, existing *store.DesiredService, source, reason string) {
	_, _, finishRefused, _ := rt.beginBuildDeployAttempt(ctx, deploy.Request{
		ServiceName: name,
		CommitSHA:   commitLabel,
		ImageRepo:   rt.ownImageRepo(ctx, name, existing.Image),
	}, *existing, source, "")
	finishRefused(errors.New(reason))
}

// siblingRefusal fails closed before a services fan-out: a sibling in another
// environment or a frozen one is never covered by the owner row's gates.
func (rt *Router) siblingRefusal(ctx context.Context, owner, appName, ownerEnv string, gs store.GitSource, sourceDir string) string {
	if rt.apps == nil {
		return ""
	}
	services := gs.Services
	if len(services) == 0 {
		// A Procfile-only fan-out has no declared services, so read the keys it will create.
		if procSvcs, _, ok, err := deploy.ProcfileServices(sourceDir, rt.procfileWebPort(ctx)); err == nil && ok {
			services = procSvcs
		}
	}
	return rt.siblingNamesRefusal(ctx, owner, ownerEnv, specServiceNames(appName, "", services))
}

// siblingNamesRefusal checks resolved service names: the owner and absent rows are skipped,
// another environment, a freeze or a failed lookup refuses.
func (rt *Router) siblingNamesRefusal(ctx context.Context, owner, ownerEnv string, names []string) string {
	if rt.apps == nil {
		return ""
	}
	for _, sib := range names {
		if sib == owner {
			continue
		}
		row, err := rt.apps.GetDesiredService(ctx, sib)
		if errors.Is(err, store.ErrServiceNotFound) {
			continue
		}
		if err != nil || row == nil {
			return fmt.Sprintf("service %q could not be checked before deploying %q, retry later", sib, owner)
		}
		if row.EnvironmentID != ownerEnv {
			return fmt.Sprintf("service %q is in a different environment than %q; move them together before deploying by push", sib, owner)
		}
		if err := rt.appLockError(ctx, sib); err != nil {
			rt.releaseRefusedRebuild(ctx, owner)
			return fmt.Sprintf("service %q is deployed with %q: %s", sib, owner, err.Error())
		}
		if rt.deploySafety != nil {
			fs, err := deploy.CheckFreeze(ctx, rt.deploySafety, sib, time.Now())
			if err != nil {
				return fmt.Sprintf("service %q could not be checked for a freeze, retry later", sib)
			}
			if fs.Frozen {
				return fmt.Sprintf("service %q is frozen", sib)
			}
		}
	}
	return ""
}
