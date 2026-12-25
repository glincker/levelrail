package api

import (
	"context"
	"log/slog"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/store"
)

// githubStatusDescriptionMax is GitHub's own documented limit for a
// commit status's description field.
const githubStatusDescriptionMax = 140

// previewGitHubTarget resolves what CreateIssueComment/CreateCommitStatus
// need to notify GitHub about gs's preview: an installation token and
// gs's own owner/repo. ok is false, and every caller here treats that as
// a silent no-op, whenever gs.PostPRComments is off, no GitHub App
// installation is usable, or gs.RepoURL isn't actually hosted on that
// installation's own instance (a GitLab/Bitbucket/Gitea source, or a
// repo added before an App was ever connected): posting a comment or
// status is cosmetic to the preview it annotates, never a precondition
// for the preview itself, the same "logged, not fatal" shape
// saveWebhookDelivery (git_webhook.go) already establishes for a
// different non-critical side effect of the same webhook path.
func (rt *Router) previewGitHubTarget(ctx context.Context, appName string, gs store.GitSource) (instanceURL, token, owner, repo string, ok bool) {
	if !gs.PostPRComments {
		return "", "", "", "", false
	}
	return rt.githubTargetFor(ctx, appName, gs)
}

// githubTargetFor is previewGitHubTarget without the PostPRComments opt-in,
// for callers that carry their own opt-in (PR comment commands).
func (rt *Router) githubTargetFor(ctx context.Context, appName string, gs store.GitSource) (instanceURL, token, owner, repo string, ok bool) {
	if rt.githubAppSecrets == nil || !connectionForgeAllowed(ctx, &gs) {
		return "", "", "", "", false
	}
	conn, err := rt.githubApp.GetGitHubAppConnection(ctx)
	if err != nil {
		rt.logger.Info("api: preview github notification skipped: no github app connection",
			slog.String("app_name", appName), slog.String("error", err.Error()))
		return "", "", "", "", false
	}
	connInstanceURL := conn.InstanceURL
	if connInstanceURL == "" {
		connInstanceURL = "https://github.com"
	}
	owner, repo, ok = githubOwnerRepoFromURL(gs.RepoURL, connInstanceURL)
	if !ok {
		rt.logger.Info("api: preview github notification skipped: repo_url is not on the connected github instance",
			slog.String("app_name", appName), slog.String("repo_url", redactURLCredentials(gs.RepoURL)))
		return "", "", "", "", false
	}
	instanceURL, token, err = rt.mintGitHubAppInstallationTokenForOwner(ctx, owner)
	if err != nil {
		rt.logger.Info("api: preview github notification skipped: no usable github app installation",
			slog.String("app_name", appName), slog.String("error", err.Error()))
		return "", "", "", "", false
	}
	return instanceURL, token, owner, repo, true
}

// githubOwnerRepoFromURL extracts owner/repo from repoURL, valid only
// when it's an https URL on instanceURL's own host and shaped exactly
// like ".../<owner>/<repo>[.git]": the same shape isGitHubHTTPSRepoURL
// (builds.go) already validates for the git-clone path, reused here so a
// GitLab/Bitbucket/Gitea repo_url, or a malformed one, is never mistaken
// for a GitHub one.
func githubOwnerRepoFromURL(repoURL, instanceURL string) (owner, repo string, ok bool) {
	inst, err := url.Parse(instanceURL)
	if err != nil {
		return "", "", false
	}
	u, err := url.Parse(repoURL)
	if err != nil || u.Scheme != "https" || u.Host != inst.Host {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], strings.TrimSuffix(parts[1], ".git"), true
}

// notifyPreviewPendingGitHub sets a pending commit status on headSHA
// right before a preview deploy/redeploy actually starts building.
// Best-effort and logged only: a failed status post must never fail the
// preview deploy it's merely annotating.
func (rt *Router) notifyPreviewPendingGitHub(ctx context.Context, appName string, gs store.GitSource, headSHA, description string) {
	instanceURL, token, owner, repo, ok := rt.previewGitHubTarget(ctx, appName, gs)
	if !ok {
		return
	}
	err := rt.githubAppClient.CreateCommitStatus(ctx, instanceURL, token, owner, repo, headSHA,
		githubapp.CommitStatusPending, "", description, previewStatusContext)
	rt.recordPreviewStatus(ctx, appName, forgeGitHub, headSHA, previewStatePending, "", description, err)
	if err != nil {
		rt.logger.Warn("api: post preview pending commit status failed", slog.String("error", err.Error()), slog.String("app_name", appName))
	}
}

// notifyPreviewSuccessGitHub sets a success commit status pointing at the live
// preview URL. The PR comment is upserted separately (upsertPreviewComment).
func (rt *Router) notifyPreviewSuccessGitHub(ctx context.Context, appName string, gs store.GitSource, headSHA, previewURL string) {
	instanceURL, token, owner, repo, ok := rt.previewGitHubTarget(ctx, appName, gs)
	if !ok {
		return
	}

	description := "Preview deployed"
	targetURL := ""
	if previewURL != "" {
		targetURL = rt.publicHTTPSURL(ctx, previewURL)
		description = "Preview deployed: " + previewURL
	}

	err := rt.githubAppClient.CreateCommitStatus(ctx, instanceURL, token, owner, repo, headSHA,
		githubapp.CommitStatusSuccess, targetURL, description, previewStatusContext)
	rt.recordPreviewStatus(ctx, appName, forgeGitHub, headSHA, previewStateSuccess, targetURL, description, err)
	if err != nil {
		rt.logger.Warn("api: post preview success commit status failed", slog.String("error", err.Error()), slog.String("app_name", appName))
	}
}

// notifyPreviewFailureGitHub sets a failure commit status. The failure reason
// also lands in the single PR comment (upsertPreviewComment).
func (rt *Router) notifyPreviewFailureGitHub(ctx context.Context, appName string, gs store.GitSource, headSHA, reason string) {
	instanceURL, token, owner, repo, ok := rt.previewGitHubTarget(ctx, appName, gs)
	if !ok {
		return
	}
	err := rt.githubAppClient.CreateCommitStatus(ctx, instanceURL, token, owner, repo, headSHA,
		githubapp.CommitStatusFailure, "", truncateStatusDescription(reason, githubStatusDescriptionMax), previewStatusContext)
	rt.recordPreviewStatus(ctx, appName, forgeGitHub, headSHA, previewStateFailure, "", truncateStatusDescription(reason, githubStatusDescriptionMax), err)
	if err != nil {
		rt.logger.Warn("api: post preview failure commit status failed", slog.String("error", err.Error()), slog.String("app_name", appName))
	}
}
