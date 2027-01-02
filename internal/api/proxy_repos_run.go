package api

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/proxyrepo"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/store"
)

const (
	proxyRepoTickMax      = 30 * time.Second
	proxyStatusMax        = 140
	proxyStatusNamePrefix = "levelrail/proxy-check/"
)

// StartProxyRepos checks connected repositories on the configured interval.
func (rt *Router) StartProxyRepos(ctx context.Context) {
	// ref: a525a0aa3674
	if rt.proxyRepos().store == nil {
		return
	}
	safego.Go("proxy repository checks", func() {
		t := time.NewTicker(proxyRepoTickMax)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				rt.checkDueProxyRepos(ctx, time.Now())
			}
		}
	})
}

// checkDueProxyRepos checks every due repository, a few at a time and the one
// that waited longest first. A repository that cannot be fetched waits longer.
func (rt *Router) checkDueProxyRepos(ctx context.Context, now time.Time) {
	st := rt.proxyRepos()
	if !st.enter() {
		return
	}
	defer st.wg.Done()
	repos, err := st.store.ListProxyRepos(ctx)
	if err != nil {
		rt.logger.Warn("api: list proxy repositories failed", slog.String("error", err.Error()))
		return
	}
	every := time.Duration(rt.proxyRepoInt(ctx, runtimesettings.KeyProxyRepoIntervalSecs, 300)) * time.Second
	limit := time.Duration(rt.proxyRepoInt(ctx, runtimesettings.KeyProxyRepoMaxBackoffSecs, 3600)) * time.Second
	isDue := func(repo proxyrepo.Repo) bool {
		return repo.Enabled && now.Sub(repo.LastCheckedAt) >= st.service.RetryWait(repo.ID, every, limit)
	}
	repos = slices.DeleteFunc(repos, func(repo proxyrepo.Repo) bool { return !isDue(repo) })
	slices.SortFunc(repos, func(a, b proxyrepo.Repo) int { return a.LastCheckedAt.Compare(b.LastCheckedAt) })
	due := make(chan string, len(repos))
	for _, repo := range repos {
		due <- repo.ID
	}
	close(due)
	var workers sync.WaitGroup
	for range min(len(repos), max(1, rt.proxyRepoInt(ctx, runtimesettings.KeyProxyRepoMaxParallel, 2))) {
		workers.Add(1)
		safego.Go("proxy repository check", func() {
			defer workers.Done()
			for id := range due {
				if ctx.Err() != nil {
					return
				}
				rt.checkDueProxyRepo(ctx, st, id, isDue)
			}
		})
	}
	workers.Wait()
}

// checkDueProxyRepo checks one repository. One that is busy or no longer due is
// left for a later tick.
func (rt *Router) checkDueProxyRepo(ctx context.Context, st *proxyRepoState, id string, isDue func(proxyrepo.Repo) bool) {
	slot, err := st.reserveCheck(ctx, id)
	if err != nil {
		return
	}
	defer slot.done()
	if isDue(slot.repo) {
		_, _ = rt.syncProxyRepo(slot.ctx, slot.repo, proxyrepo.TriggerInterval, proxyrepo.Push{}) // logged inside
	}
}

// ShutdownProxyRepos ends running checks, refuses new ones and waits for them,
// so none writes after the database closes. It reports whether all ended by ctx.
func (rt *Router) ShutdownProxyRepos(ctx context.Context) bool {
	st := rt.proxyRepos()
	st.mu.Lock()
	st.closed = true
	st.mu.Unlock()
	st.stop()
	done := make(chan struct{})
	go func() {
		st.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

// proxyReleaseStatus maps a verdict to a commit status. A check that could not
// run stays pending, never success.
func proxyReleaseStatus(rel proxyrepo.Release) (state, desc string) {
	switch rel.Verdict {
	case proxyrepo.VerdictPassed:
		return "success", "proxy configuration is valid"
	case proxyrepo.VerdictFailed:
		state, desc = "failure", "proxy configuration was rejected"
	default:
		state, desc = "pending", "proxy configuration could not be checked"
	}
	if len(rel.Findings) > 0 {
		desc += ": " + rel.Findings[0].Message
	}
	return state, desc
}

// reportProxyRelease posts a commit status. It writes nothing to the repository
// content and never affects the check.
func (rt *Router) reportProxyRelease(ctx context.Context, repo proxyrepo.Repo, rel proxyrepo.Release) {
	if !gitStatusEnabled() || rt.gitSources == nil {
		return
	}
	f, err := rt.resolveStatusForge(ctx, &store.GitSource{RepoURL: repo.RepoURL, ConnectionID: repo.ConnectionID, AppAuth: true})
	if errors.Is(err, errNoForge) {
		return
	}
	if err == nil {
		state, desc := proxyReleaseStatus(rel)
		err = f.postStatus(ctx, rel.Commit, state, rt.dashboardLink(ctx, "/network/proxy-repos"), truncateStatusDescription(desc, proxyStatusMax), proxyStatusNamePrefix+repo.Name)
	}
	if err != nil {
		rt.logger.Warn("api: proxy commit status not posted", slog.String("repo", repo.Name), slog.String("error", describeForgeError(err)))
	}
}
