package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

const (
	previewStateRunning       = "running"
	previewStateNotRunning    = "not_running"
	previewStateAsleep        = "asleep"
	previewStateStopped       = "stopped"
	previewStateExpiring      = "expiring"
	previewStateRemoving      = "removing"
	previewStateRemovalFailed = "removal_failed"
)

// previewState reduces a preview to the one state shown everywhere, "" when it cannot be told.
// reason is its current reason, so a container that came up meanwhile reads as running.
func (rt *Router) previewState(ctx context.Context, p store.PreviewEnvironment, reason string, services []store.DesiredService, known, expiring bool) string {
	// ref: 1465dcaa5fc7
	switch {
	case previewRemovalPending(p):
		if reason == "" {
			return previewStateRemoving
		}
		return previewStateRemovalFailed
	case p.Status != store.PreviewStatusActive:
		return p.Status
	case expiring:
		return previewStateExpiring
	case !known:
		return ""
	}
	// The mail catcher stays up while the app sleeps, so it does not count.
	apps := make([]store.DesiredService, 0, len(services))
	for _, s := range services {
		if !isPreviewMail(s) {
			apps = append(apps, s)
		}
	}
	if allSuspended(apps) {
		if rt.anyAsleep(ctx, apps) {
			return previewStateAsleep
		}
		return previewStateStopped
	}
	if strings.HasPrefix(reason, previewNotRunningMessage) || strings.HasPrefix(reason, previewNeverStartedMessage) {
		return previewStateNotRunning
	}
	return previewStateRunning
}

func (rt *Router) anyAsleep(ctx context.Context, services []store.DesiredService) bool {
	if rt.appSleep == nil || len(services) == 0 {
		return false
	}
	rows, err := rt.appSleep.ListAppSleep(ctx)
	if err != nil {
		rt.logger.Warn("api: preview state: read sleep failed", slog.String("error", err.Error()))
		return false
	}
	return slices.ContainsFunc(rows, func(row store.AppSleep) bool {
		return row.Sleeping && slices.ContainsFunc(services, func(s store.DesiredService) bool { return s.Name == row.ServiceName })
	})
}

// previewIdleRemoval is when a preview with a pending idle notice is removed. A deploy or an
// extension after the notice cancels it, as previewIdleDecision does.
func (rt *Router) previewIdleRemoval(ctx context.Context, p store.PreviewEnvironment) (time.Time, bool) {
	previewIdleNotices.Lock()
	notified := previewIdleNotices.at[p.ID]
	previewIdleNotices.Unlock()
	if notified.IsZero() || rt.runtimeSettings == nil {
		return time.Time{}, false
	}
	idle := time.Duration(rt.runtimeSettings.Int(ctx, KeyPreviewIdleDays)) * 24 * time.Hour
	if idle <= 0 {
		return time.Time{}, false
	}
	// With no grace the rule answers delete exactly while the notice still applies.
	if previewIdleDecision(p, idle, 0, time.Now(), notified) != previewIdleDelete {
		return time.Time{}, false
	}
	grace := time.Duration(max(rt.runtimeSettings.Int(ctx, KeyPreviewIdleGraceHours), 1)) * time.Hour
	return notified.Add(grace), true
}

// previewMailReader is the caller's read check for the mail link. A failed lookup hides the link.
func (rt *Router) previewMailReader(r *http.Request) func(string) bool {
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.logger.Warn("api: preview mail link: resolve caller failed", slog.String("error", err.Error()))
		return func(string) bool { return false }
	}
	return canRead
}

// previewMailURLFor is the dashboard page of the preview's own mail catcher. Without a public host
// there is no inbox to open. The page shows the inbox address, which keeps its password gate.
func previewMailURLFor(services []store.DesiredService, canRead func(string) bool) string {
	for _, s := range services {
		if isPreviewMail(s) && len(s.Domains) > 0 && canRead(s.Name) {
			return "/apps/" + url.PathEscape(s.Name)
		}
	}
	return ""
}

type previewPullFunc func(ctx context.Context, number int) (githubapp.PullRequest, error)

// previewPullSource is where one app's pull requests live. pull is nil when they cannot be read.
type previewPullSource struct {
	gs       store.GitSource
	host     string
	resolved bool
	pull     previewPullFunc
}

// previewPullLookups is one sweep's memory of the git hosts it asked.
type previewPullLookups struct {
	apps map[string]*previewPullSource
	// down holds the hosts that failed once, which are not asked again this sweep.
	down map[string]bool
	// left counts the remaining host calls, unless capped is false.
	left   int
	capped bool
	// last is the preview asked about most recently, where the next sweep goes on after the cap.
	last string
}

// newPreviewPullLookups allows limit host calls. A limit of zero means unlimited, as for previews.
func newPreviewPullLookups(limit int) *previewPullLookups {
	return &previewPullLookups{apps: map[string]*previewPullSource{}, down: map[string]bool{}, left: limit, capped: limit > 0}
}

func (l *previewPullLookups) spent() bool { return l.capped && l.left <= 0 }

// failed records a host error. A refusal is about this app's access only, anything else is about
// the host.
func (l *previewPullLookups) failed(src *previewPullSource, err error) {
	var apiErr *gitprovider.APIError
	if errors.As(err, &apiErr) && !apiErr.RateLimited && apiErr.StatusCode < http.StatusInternalServerError {
		src.pull = nil
		return
	}
	l.down[src.host] = true
}

// previewPullClosed asks the git host whether p's pull request is closed. Only a clear yes for the
// same pull request counts: an error, an unknown host or a mismatch keeps the preview.
func (rt *Router) previewPullClosed(ctx context.Context, l *previewPullLookups, p store.PreviewEnvironment) bool {
	if p.Status == store.PreviewStatusDeploying || p.Branch == "" || isImagePreview(p) || rt.gitSources == nil || l.spent() {
		return false
	}
	src, seen := l.apps[p.AppName]
	if !seen {
		src = &previewPullSource{}
		if gs, err := rt.gitSources.GetGitSource(ctx, p.AppName); err == nil {
			src.gs = *gs
			src.host, _ = repoHostAndPath(gs.RepoURL)
		}
		l.apps[p.AppName] = src
	}
	if src.host == "" || l.down[src.host] {
		return false
	}
	if !src.resolved {
		src.resolved = true
		if err := rt.resolvePreviewPulls(ctx, l, p.AppName, src); err != nil {
			l.last = p.ID
			l.failed(src, err)
			rt.logger.Warn("api: preview sweep: git access failed", slog.String("error", err.Error()), slog.String("app_name", p.AppName))
			return false
		}
	}
	if src.pull == nil {
		return false
	}
	l.left--
	l.last = p.ID
	pr, err := src.pull(ctx, p.PRNumber)
	if err != nil {
		// A missing pull request is an answer about that one only.
		var apiErr *gitprovider.APIError
		if !errors.As(err, &apiErr) || (apiErr.StatusCode != http.StatusNotFound && apiErr.StatusCode != http.StatusGone) {
			l.failed(src, err)
		}
		rt.logger.Warn("api: preview sweep: pull request lookup failed", slog.String("error", err.Error()), slog.String("app_name", p.AppName), slog.Int("pr_number", p.PRNumber))
		return false
	}
	if pr.Number != p.PRNumber || pr.HeadRef != p.Branch {
		return false
	}
	if pr.HeadRepoFullName != "" && p.HeadRepo != "" && !strings.EqualFold(pr.HeadRepoFullName, p.HeadRepo) {
		return false
	}
	return pr.Merged || pr.State == "closed" || pr.State == "merged"
}

// resolvePreviewPulls sets src.pull from the app's connected git host and leaves it nil when there is
// none. A GitHub token is minted per app, so it counts as a host call.
func (rt *Router) resolvePreviewPulls(ctx context.Context, l *previewPullLookups, appName string, src *previewPullSource) error {
	host, path := repoHostAndPath(src.gs.RepoURL)
	r, matched, err := rt.githubAppRepoFor(ctx, host, path)
	if matched {
		l.left--
		if err != nil {
			return err
		}
		src.pull = func(ctx context.Context, number int) (githubapp.PullRequest, error) {
			return rt.githubAppClient.GetPullRequest(ctx, r.instanceURL, r.token, r.owner, r.repo, number)
		}
		return nil
	}
	if rt.gitConnSecrets == nil {
		return nil
	}
	for _, c := range []struct{ connection, forge string }{
		{gitProviderGitLab, webhook.CommentProviderGitLab},
		{gitProviderGitea, webhook.CommentProviderGitea},
		{gitProviderForgejo, webhook.CommentProviderGitea},
	} {
		// Asked first because the forge lookup hides why a token could not be had.
		_, _, err := rt.gitTokenForRepo(ctx, c.connection, src.gs.RepoURL, src.gs.ConnectionID)
		if errors.Is(err, errGitConnNone) || errors.Is(err, errGitConnNotAuthorized) || errors.Is(err, store.ErrGitConnectionNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if f, ok := rt.prCommandForgeFor(ctx, appName, src.gs, c.forge); ok {
			src.pull = f.pull
			return nil
		}
	}
	return nil
}
