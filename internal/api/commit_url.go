package api

import (
	"context"
	"log/slog"
	"net"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
)

var (
	commitLinkSHAPattern = lazyre.New(`^[0-9a-fA-F]{7,64}$`)
	repoHostPattern      = lazyre.New(`^[A-Za-z0-9.-]+(:[0-9]+)?$`)
	// scpRemotePattern is git's host:path form, with an optional user.
	scpRemotePattern = lazyre.New(`^(?:[^@/\s]+@)?([A-Za-z0-9.-]+):([^/\\\s][^\\\s]*)$`)
)

// repoWebBase turns a git remote into its web address with no credentials,
// query or fragment. It returns false for anything that is not a hosted repo.
func repoWebBase(remote string) (*url.URL, bool) {
	// ref: 0e98a5e601d5
	remote = strings.TrimSpace(remote)
	if !strings.Contains(remote, "://") {
		m := scpRemotePattern.FindStringSubmatch(remote)
		if m == nil {
			return nil, false
		}
		remote = "ssh://" + m[1] + "/" + m[2]
	}
	u, err := url.Parse(remote)
	if err != nil {
		return nil, false
	}
	scheme, host := "https", u.Host
	switch u.Scheme {
	case "http":
		scheme = "http"
	case "https":
	case "ssh", "git":
		// The SSH port is not the web port.
		if h, _, serr := net.SplitHostPort(host); serr == nil {
			host = h
		}
	default:
		return nil, false
	}
	path := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	if !repoHostPattern.MatchString(host) || !strings.Contains(path, "/") {
		return nil, false
	}
	return &url.URL{Scheme: scheme, Host: host, Path: "/" + path}, true
}

// commitURL is the commit's page on the forge, or "" when the forge kind, the
// remote or the SHA is not something a link can be built from.
func commitURL(kind, remote, sha string) string {
	base, ok := repoWebBase(remote)
	if !ok || kind == "" || !commitLinkSHAPattern.MatchString(sha) {
		return ""
	}
	return forgeCommitURL(kind, base.String(), sha)
}

// forgeHosts maps each known host to its forge kind, without minting tokens.
func (rt *Router) forgeHosts(ctx context.Context) map[string]string {
	hosts := map[string]string{"github.com": forgeGitHub, "gitlab.com": forgeGitLab, "bitbucket.org": forgeBitbucket}
	add := func(instanceURL, kind string) {
		if u, err := url.Parse(instanceURL); err == nil && u.Hostname() != "" {
			hosts[strings.ToLower(u.Hostname())] = kind
		}
	}
	if rt.githubApp != nil {
		if conn, err := rt.githubApp.GetGitHubAppConnection(ctx); err == nil {
			add(conn.InstanceURL, forgeGitHub)
		}
	}
	if rt.gitConns == nil {
		return hosts
	}
	for provider, kind := range map[string]string{gitProviderGitLab: forgeGitLab, gitProviderGitea: forgeGitea, gitProviderForgejo: forgeGitea} {
		conns, err := rt.gitConns.ListGitConnections(ctx, provider)
		if err != nil {
			rt.logger.Warn("api: commit links: list git connections failed", slog.String("provider", provider), slog.String("error", err.Error()))
			continue
		}
		for _, c := range conns {
			add(c.InstanceURL, kind)
		}
	}
	return hosts
}

// appRemote is the repository the app builds from; a sibling service of a
// multi-service app uses its parent's.
func (rt *Router) appRemote(ctx context.Context, app string) string {
	if gs, err := rt.gitSources.GetGitSource(ctx, app); err == nil {
		return gs.RepoURL
	}
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil || svc.AppID == "" || svc.AppID == app {
		return ""
	}
	if gs, err := rt.gitSources.GetGitSource(ctx, svc.AppID); err == nil {
		return gs.RepoURL
	}
	return ""
}

// attachCommitURLs fills commit_url with one git source lookup per app on the page.
func (rt *Router) attachCommitURLs(ctx context.Context, items []deploymentResource) {
	if rt.gitSources == nil {
		return
	}
	var hosts map[string]string
	remotes := map[string]string{}
	for i := range items {
		if items[i].CommitSHA == "" {
			continue
		}
		remote, seen := remotes[items[i].App]
		if !seen {
			remote = rt.appRemote(ctx, items[i].App)
			remotes[items[i].App] = remote
		}
		base, ok := repoWebBase(remote)
		if !ok {
			continue
		}
		if hosts == nil {
			hosts = rt.forgeHosts(ctx)
		}
		items[i].CommitURL = commitURL(hosts[strings.ToLower(base.Hostname())], remote, items[i].CommitSHA)
	}
}
