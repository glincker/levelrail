package api

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/gitprovider/forgepreset"
	"github.com/glincker/levelrail/internal/gitwriteback"
	"github.com/glincker/levelrail/internal/store"
)

const defaultGitLabInstance = "https://gitlab.com"

// repoFixTarget is the repository a fix is written to and the host that serves it.
type repoFixTarget struct {
	instance string
	repo     gitwriteback.Repo
	// provider is empty for GitHub, else gitlab, gitea or forgejo.
	provider string
}

// repoFixTargetOf finds the host of an app's own source. A self-hosted instance is known only
// through a saved connection, so a token is never sent to a host guessed from the repository URL.
func (rt *Router) repoFixTargetOf(ctx context.Context, gs store.GitSource) (repoFixTarget, bool, error) {
	if instance, repo, ok := rt.repoFixRepo(ctx, gs.RepoURL); ok {
		return repoFixTarget{instance: instance, repo: repo}, true, nil
	}
	hosts := []store.GitConnection{{Provider: gitProviderGitLab, InstanceURL: defaultGitLabInstance}}
	for _, p := range forgepreset.All() {
		hosts = append(hosts, store.GitConnection{Provider: p.Kind, InstanceURL: p.InstanceURL})
	}
	if rt.gitConns != nil {
		conns, err := rt.gitConns.ListGitConnections(ctx, "")
		if err != nil {
			return repoFixTarget{}, false, fmt.Errorf("list git connections: %w", err)
		}
		// The connection the app selected decides before any other on the same host.
		for _, c := range conns {
			if c.ID == gs.ConnectionID {
				hosts = append([]store.GitConnection{c}, hosts...)
			} else {
				hosts = append(hosts, c)
			}
		}
	}
	for _, h := range hosts {
		if !onConnectionHost(gs.RepoURL, h) {
			continue
		}
		if repo, ok := forgeRepoFromURL(gs.RepoURL, h); ok {
			return repoFixTarget{instance: h.InstanceURL, repo: repo, provider: h.Provider}, true, nil
		}
	}
	return repoFixTarget{}, false, nil
}

// forgeRepoFromURL reads owner and name below the instance's own path. Only GitLab nests groups.
func forgeRepoFromURL(repoURL string, conn store.GitConnection) (gitwriteback.Repo, bool) {
	switch conn.Provider {
	case gitProviderGitLab, gitProviderGitea, gitProviderForgejo:
	default:
		return gitwriteback.Repo{}, false
	}
	u, err := url.Parse(repoURL)
	if err != nil {
		return gitwriteback.Repo{}, false
	}
	inst, err := url.Parse(conn.InstanceURL)
	// An https source must never have its token sent to an http instance.
	if err != nil || inst.Scheme != u.Scheme {
		return gitwriteback.Repo{}, false
	}
	p := strings.Trim(u.Path, "/")
	if prefix := strings.Trim(inst.Path, "/"); prefix != "" {
		rest, found := strings.CutPrefix(p, prefix+"/")
		if !found {
			return gitwriteback.Repo{}, false
		}
		p = rest
	}
	segments := strings.Split(strings.TrimSuffix(p, ".git"), "/")
	if len(segments) < 2 || (len(segments) > 2 && conn.Provider != gitProviderGitLab) {
		return gitwriteback.Repo{}, false
	}
	for _, s := range segments {
		if s == "" || s == "." || s == ".." {
			return gitwriteback.Repo{}, false
		}
	}
	last := len(segments) - 1
	return gitwriteback.Repo{Owner: strings.Join(segments[:last], "/"), Name: segments[last]}, true
}
