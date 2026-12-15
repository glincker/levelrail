package ingress

import (
	"context"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/staticroutes"
	"github.com/glincker/levelrail/internal/store"
)

// staticDeployRoutes serves each retained deploy of a site on its own
// immutable host, so a past deploy can be opened before it is promoted. A
// gated site's deploy hosts carry the same credential as the site itself.
func (c *Controller) staticDeployRoutes(ctx context.Context, site store.StaticSite, fallbackHost string, auth *ingress.BasicAuthAccount, claimed map[string]string) []ingress.StaticRoute {
	if fallbackHost == "" || site.RootDir == "" {
		return nil
	}
	svcDir := filepath.Dir(filepath.Clean(site.RootDir))
	if filepath.Base(svcDir) != site.Name {
		return nil
	}
	retained, ok := c.retainedStaticDeploys(ctx, site.Name, svcDir)
	if !ok {
		return nil
	}
	var routes []ingress.StaticRoute
	for _, d := range retained {
		host := staticroutes.DeployHost(fallbackHost, d.Attempt.ID)
		if host == "" {
			continue
		}
		if _, taken := claimed[host]; taken {
			continue
		}
		claimed[host] = site.Name
		rules, _ := staticroutes.LoadSidecar(d.Dir)
		routes = append(routes, ingress.StaticRoute{Hosts: []string{host}, RootDir: d.Dir, Rules: rules.WithoutProxy(), BasicAuth: auth})
	}
	return routes
}

// staticCandidateLister is the bounded store read that returns only the
// attempts retention can keep, so a long history is never loaded whole.
type staticCandidateLister interface {
	ListStaticRetentionCandidates(ctx context.Context, serviceName string, after *store.DeployAttemptKey, limit int) ([]store.DeployAttempt, error)
}

// retainedStaticDeploys pages candidates until enough have a directory on disk
// or the history ends; stores without the bounded read use the full list.
func (c *Controller) retainedStaticDeploys(ctx context.Context, name, svcDir string) ([]staticroutes.RetainedDeploy, bool) {
	l, bounded := c.store.(staticCandidateLister)
	if !bounded {
		attempts, ok := c.deployAttempts(ctx, name)
		if !ok {
			return nil, false
		}
		return staticroutes.RetainedDeploys(attempts, svcDir), true
	}
	keep := staticroutes.KeepDeploys()
	pageSize := keep * 4
	var all []store.DeployAttempt
	var after *store.DeployAttemptKey
	for {
		page, err := l.ListStaticRetentionCandidates(ctx, name, after, pageSize)
		if err != nil {
			c.logger.WarnContext(ctx, "ingress: list static candidates failed",
				slog.String("service", name), slog.String("error", err.Error()))
			return nil, false
		}
		all = append(all, page...)
		retained := staticroutes.RetainedDeploys(all, svcDir)
		if len(retained) >= keep || len(page) < pageSize {
			return retained, true
		}
		last := page[len(page)-1]
		after = &store.DeployAttemptKey{StartedAt: last.StartedAt.UTC().Format(time.RFC3339Nano), ID: last.ID}
	}
}
