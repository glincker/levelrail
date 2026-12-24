package api

import (
	"context"
	"errors"
	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"net/url"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/glincker/levelrail/internal/gitsshkey"
	"github.com/glincker/levelrail/internal/gitwriteback"
	"github.com/glincker/levelrail/internal/store"
)

// sshOwnerRepo reads owner and repo from an ssh or scp style remote URL.
func sshOwnerRepo(repoURL string) (owner, repo string, ok bool) {
	// ref: a6f0310ae975
	ep, err := transport.NewEndpoint(strings.TrimSpace(repoURL))
	if err != nil || ep.Protocol != "ssh" {
		return "", "", false
	}
	p, _ := url.PathUnescape(ep.Path)
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], strings.TrimSuffix(parts[1], ".git"), true
}

// sshWritebackProvider finds an app whose source is this repository over ssh
// with a stored deploy key and returns a provider that pushes with it. It is
// the fallback when the GitHub App is absent or has no write access.
func (rt *Router) sshWritebackProvider(ctx context.Context, owner, repo string) (gitwriteback.Provider, bool) {
	if rt.gitSources == nil || rt.gitSourceSecrets == nil {
		return nil, false
	}
	sources, err := rt.gitSources.ListGitSources(ctx)
	if err != nil {
		return nil, false
	}
	for _, s := range sources {
		o, r, ok := sshOwnerRepo(s.RepoURL)
		if !ok || !strings.EqualFold(o, owner) || !strings.EqualFold(r, repo) {
			continue
		}
		if prov, ok := rt.sshSourceProvider(ctx, s.ServiceName, s.RepoURL); ok {
			return prov, true
		}
	}
	return nil, false
}

// sshSourceProvider pushes to one app's ssh source with that app's own deploy key.
func (rt *Router) sshSourceProvider(ctx context.Context, serviceName, repoURL string) (gitwriteback.Provider, bool) {
	if rt.gitSourceSecrets == nil {
		return nil, false
	}
	auth, err := gitsshkey.DeployKeyAuth(ctx, rt.gitSourceSecrets, store.GitSourceSecretsKey(serviceName))
	if err != nil {
		return nil, false
	}
	if pk, ok := auth.(*gitssh.PublicKeys); ok {
		pk.User = gitsshkey.User(repoURL)
	}
	return &gitwriteback.SSH{URL: repoURL, Auth: auth}, true
}

// appUnavailable is true when GitHub App access cannot serve the request at all.
func appUnavailable(err error) bool {
	return errors.Is(err, errGitHubAppNotConnected) || errors.Is(err, errGitHubAppNotInstalled)
}
