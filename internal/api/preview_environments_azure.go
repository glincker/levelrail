package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/azuredevops"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

type azurePullRequestClient interface {
	GetPullRequest(ctx context.Context, instanceURL, token, repo string, id int) (azuredevops.PullRequest, error)
	ListPullRequestComments(ctx context.Context, instanceURL, token, repo string, id int) ([]gitprovider.Comment, error)
	CreatePullRequestComment(ctx context.Context, instanceURL, token, repo string, id int, body string) (int64, error)
	UpdatePullRequestComment(ctx context.Context, instanceURL, token, repo string, id int, threadID int64, body string) error
}

var errAzureCallerNotAllowed = errors.New("this caller may not use the instance connection")

// azurePullRequestForge resolves the connected organization behind gs, errNoForge for a
// team scoped source or caller, which must never borrow an instance connection.
func (rt *Router) azurePullRequestForge(ctx context.Context, gs store.GitSource) (*forge, azurePullRequestClient, error) {
	// ref: 2ee484057915
	c, ok := rt.azureDevOpsClient.(azurePullRequestClient)
	if !ok || !connectionForgeAllowed(ctx, &gs) {
		return nil, nil, errNoForge
	}
	f, err := rt.azureStatusForge(ctx, &gs)
	return f, c, err
}

// optionalAzurePullRequestForge is azurePullRequestForge for best effort reporting.
func (rt *Router) optionalAzurePullRequestForge(ctx context.Context, gs store.GitSource) (*forge, azurePullRequestClient, bool) {
	f, c, err := rt.azurePullRequestForge(ctx, gs)
	if err != nil && !errors.Is(err, errNoForge) {
		rt.logger.Warn("api: azure devops connection unavailable", slog.String("error", err.Error()))
	}
	return f, c, err == nil
}

// processAzurePullRequest handles a pull request service hook whose secret was already verified.
func (rt *Router) processAzurePullRequest(ctx context.Context, name string, gs store.GitSource, body []byte) (status int, message string) {
	ev, err := azuredevops.ParsePullRequestEvent(body)
	if err != nil {
		rt.logger.Warn("api: git push webhook: malformed pull request payload", slog.String("error", err.Error()), slog.String("name", name))
		return http.StatusBadRequest, "malformed payload"
	}
	host, path := repoHostAndPath(gs.RepoURL)
	if tracked := providerRepoPath(gitProviderAzureDevOps, host, path); !strings.EqualFold(tracked, ev.BaseRepoFullName) {
		return http.StatusOK, fmt.Sprintf("ignored: pull request is for %s, this app tracks %s\n", ev.BaseRepoFullName, tracked)
	}
	if ev.Action != webhook.PullRequestClosed {
		ev, err = rt.verifiedAzurePullRequest(ctx, gs, ev)
		if errors.Is(err, errAzureCallerNotAllowed) {
			return http.StatusForbidden, "this pull request needs the instance connection, which your team scoped access cannot use\n"
		}
		if err != nil {
			// Refused rather than held as a fork, which would remove a running preview over a network error.
			rt.logger.Warn("api: git push webhook: look up azure devops pull request failed", slog.String("error", err.Error()), slog.String("name", name))
			return http.StatusBadGateway, "could not read the pull request from Azure DevOps, replay this delivery to try again\n"
		}
	}
	return rt.processPullRequestEvent(ctx, name, gs, ev)
}

// verifiedAzurePullRequest replaces ev with what the API says now, the only place that reliably
// names a fork. Without a connection ev keeps no source repository and is held as a fork.
func (rt *Router) verifiedAzurePullRequest(ctx context.Context, gs store.GitSource, ev webhook.PullRequestEvent) (webhook.PullRequestEvent, error) {
	if gs.AppAuth && !gitHubAppTokenAllowed(ctx) {
		return ev, errAzureCallerNotAllowed
	}
	f, c, err := rt.azurePullRequestForge(ctx, gs)
	if errors.Is(err, errNoForge) {
		return ev, nil
	}
	if err != nil {
		return ev, err
	}
	pr, err := c.GetPullRequest(ctx, f.instanceURL, f.token, f.repo, ev.Number)
	if err != nil {
		return ev, errors.New(describeForgeError(err))
	}
	return pr.Event(ev.Action)
}

// notifyPreviewAzure posts the preview status on the commit and its pull requests.
func (rt *Router) notifyPreviewAzure(ctx context.Context, appName string, gs store.GitSource, headSHA, state, targetURL, description string) {
	if !gs.PostPRComments {
		return
	}
	f, _, ok := rt.optionalAzurePullRequestForge(ctx, gs)
	if !ok {
		return
	}
	err := f.postStatus(ctx, headSHA, state, targetURL, description, previewStatusContext)
	rt.recordPreviewStatus(ctx, appName, forgeAzureDevOps, headSHA, state, targetURL, description, err)
	if err != nil {
		rt.logger.Warn("api: post preview azure devops status failed", slog.String("error", err.Error()), slog.String("app_name", appName), slog.String("state", state))
	}
}

func (rt *Router) notifyPreviewSuccessAzure(ctx context.Context, appName string, gs store.GitSource, headSHA, previewURL string) {
	targetURL, description := "", "Preview deployed"
	if previewURL != "" {
		targetURL = rt.publicHTTPSURL(ctx, previewURL)
		description += ": " + previewURL
	}
	rt.notifyPreviewAzure(ctx, appName, gs, headSHA, previewStateSuccess, targetURL, description)
}

func (rt *Router) azurePreviewCommenter(ctx context.Context, gs store.GitSource, n int) *prCommenter {
	if !gs.PostPRComments {
		return nil
	}
	f, c, ok := rt.optionalAzurePullRequestForge(ctx, gs)
	if !ok {
		return nil
	}
	return &prCommenter{
		list: func(ctx context.Context) ([]gitprovider.Comment, error) {
			return c.ListPullRequestComments(ctx, f.instanceURL, f.token, f.repo, n)
		},
		create: func(ctx context.Context, body string) (int64, error) {
			return c.CreatePullRequestComment(ctx, f.instanceURL, f.token, f.repo, n, body)
		},
		update: func(ctx context.Context, id int64, body string) error {
			return c.UpdatePullRequestComment(ctx, f.instanceURL, f.token, f.repo, n, id, body)
		},
	}
}
