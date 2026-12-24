package api

import (
	"context"
	"errors"
	"log/slog"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/giteaapp"
	"github.com/glincker/levelrail/internal/store"
)

const (
	gitWebhookStateRegistering = "registering"
	webhookAutoRegisterWorkers = 3
	webhookAutoRegisterTimeout = 30 * time.Second
)

type webhookJob struct {
	rt   *Router
	name string
}

// webhookInFlight keeps the background retry and the manual button from registering one source
// twice. The value is true when the public URL may have changed while the job ran.
var webhookInFlight = struct {
	sync.Mutex
	jobs map[webhookJob]bool
}{jobs: map[webhookJob]bool{}}

// claimWebhookRegistration takes the source, or asks the job that holds it to look again.
// release reports whether somebody asked for that.
func (rt *Router) claimWebhookRegistration(name string) (release func() (again bool), ok bool) {
	// ref: da3b3b25d0a6
	key := webhookJob{rt, name}
	webhookInFlight.Lock()
	defer webhookInFlight.Unlock()
	if _, busy := webhookInFlight.jobs[key]; busy {
		webhookInFlight.jobs[key] = true
		return nil, false
	}
	webhookInFlight.jobs[key] = false
	return func() bool {
		webhookInFlight.Lock()
		defer webhookInFlight.Unlock()
		again := webhookInFlight.jobs[key]
		delete(webhookInFlight.jobs, key)
		return again
	}, true
}

// nudgeWebhookRegistration makes a running job check the public URL once more; false when none runs.
func (rt *Router) nudgeWebhookRegistration(name string) bool {
	webhookInFlight.Lock()
	defer webhookInFlight.Unlock()
	key := webhookJob{rt, name}
	_, busy := webhookInFlight.jobs[key]
	if busy {
		webhookInFlight.jobs[key] = true
	}
	return busy
}

func (rt *Router) webhookRegistrationRunning(name string) bool {
	webhookInFlight.Lock()
	defer webhookInFlight.Unlock()
	_, ok := webhookInFlight.jobs[webhookJob{rt, name}]
	return ok
}

// autoRegisterWebhooks corrects, in the background, the sources that failed only for lack of a
// public URL or whose webhook points at an earlier one. The returned channel closes when done.
func (rt *Router) autoRegisterWebhooks(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	// Keeps the caller's identity for connection permission checks, not its deadline.
	ctx = context.WithoutCancel(ctx)
	jobs := rt.claimPendingWebhooks(ctx)
	if len(jobs) == 0 {
		close(done)
		return done
	}
	go func() {
		defer close(done)
		var wg sync.WaitGroup
		slots := make(chan struct{}, webhookAutoRegisterWorkers)
		for name, release := range jobs {
			slots <- struct{}{}
			wg.Add(1)
			go func() {
				defer func() { <-slots; wg.Done() }()
				rt.runWebhookJob(ctx, name, release)
			}()
		}
		wg.Wait()
	}()
	return done
}

// runWebhookJob repeats while the public URL changed during the previous round.
func (rt *Router) runWebhookJob(ctx context.Context, name string, release func() bool) {
	for ok := true; ok; release, ok = rt.claimWebhookRegistration(name) {
		rt.autoRegisterWebhook(ctx, name)
		if again := release(); !again {
			return
		}
	}
}

// autoWebhookBase is stricter than the manual button: only a public https origin counts, unless
// the operator allowed private webhook URLs.
func (rt *Router) autoWebhookBase(ctx context.Context) (string, bool) {
	if base, _, err := rt.controlPlaneBase(ctx); err == nil {
		return base, true
	}
	if !allowPrivateWebhookURL() {
		return "", false
	}
	base, _, warning := rt.gitWebhookBase(ctx, false)
	return base, base != "" && warning == ""
}

// claimPendingWebhooks claims before returning, so the next read already shows "registering".
func (rt *Router) claimPendingWebhooks(ctx context.Context) map[string]func() bool {
	if rt.gitRel == nil || rt.gitSources == nil || rt.gitSourceSecrets == nil {
		return nil
	}
	base, ok := rt.autoWebhookBase(ctx)
	if !ok {
		return nil
	}
	sources, err := rt.gitSources.ListGitSources(ctx)
	if err != nil {
		rt.logger.Warn("api: webhook auto-register: list git sources failed", slog.String("error", err.Error()))
		return nil
	}
	jobs := map[string]func() bool{}
	for _, s := range sources {
		// Nudge first: the stored state of a source being registered is about to change.
		if rt.nudgeWebhookRegistration(s.ServiceName) {
			continue
		}
		if need, _ := rt.webhookNeedFor(ctx, s.ServiceName, base); need == webhookSettled {
			continue
		}
		if release, ok := rt.claimWebhookRegistration(s.ServiceName); ok {
			jobs[s.ServiceName] = release
		}
	}
	return jobs
}

type webhookNeed int

const (
	webhookSettled webhookNeed = iota
	// webhookUnregistered failed only because there was no public URL.
	webhookUnregistered
	// webhookMoved was registered under another base.
	webhookMoved
	// webhookBack was reported as moved, but its base is current again.
	webhookBack
)

var errWebhookBaseChanged = errors.New("the public URL changed: register this webhook again and remove the old one on the git host")

func (rt *Router) webhookNeedFor(ctx context.Context, name, base string) (webhookNeed, store.GitSourceReliability) {
	rel, err := rt.gitRel.GetGitSourceReliability(ctx, name)
	if err != nil {
		rt.logger.Warn("api: webhook auto-register: load state failed", slog.String("name", name), slog.String("error", err.Error()))
		return webhookSettled, rel
	}
	if rel.WebhookState == "" {
		return webhookSettled, rel
	}
	failedWith := func(e error) bool {
		return rel.WebhookState == store.GitWebhookFailed && rel.WebhookError == e.Error()
	}
	old := rt.rememberedWebhookBase(ctx, name)
	switch {
	case old != "" && old != base:
		return webhookMoved, rel
	case failedWith(errWebhookNoPublicURL):
		return webhookUnregistered, rel
	case failedWith(errWebhookBaseChanged):
		return webhookBack, rel
	}
	return webhookSettled, rel
}

func (rt *Router) autoRegisterWebhook(ctx context.Context, name string) {
	defer func() {
		if r := recover(); r != nil {
			rt.logger.Error("api: webhook auto-register panicked", slog.String("name", name), slog.Any("panic", r), slog.String("stack", string(debug.Stack())))
		}
	}()
	callCtx, cancel := context.WithTimeout(ctx, webhookAutoRegisterTimeout)
	defer cancel()
	// Read again under the claim: the URL or the state may have changed since.
	base, ok := rt.autoWebhookBase(callCtx)
	if !ok {
		return
	}
	need, rel := rt.webhookNeedFor(callCtx, name, base)
	if need == webhookSettled {
		return
	}
	// A delivery since the failure means a hook added by hand already works.
	if need == webhookBack || need == webhookUnregistered && rel.LastWebhookAt.After(rel.WebhookChangedAt) {
		rt.recordWebhookRegistration(ctx, name, nil)
		return
	}
	gs, err := rt.gitSources.GetGitSource(callCtx, name)
	if err != nil {
		rt.logger.Warn("api: webhook auto-register: load git source failed", slog.String("name", name), slog.String("error", err.Error()))
		return
	}
	provider, ok := rt.webhookProvider(callCtx, *gs)
	if need == webhookMoved && (!ok || !rt.webhookIsReplaceable(provider)) {
		rt.recordWebhookRegistration(ctx, name, errWebhookBaseChanged)
		return
	}
	if need == webhookUnregistered && (!ok || !webhookCreateIsRepeatSafe(provider)) {
		return
	}
	regErr := rt.registerGitSourceWebhookAt(callCtx, name, *gs, base)
	rt.recordWebhookRegistration(ctx, name, regErr)
	if regErr != nil {
		rt.logger.Warn("api: webhook auto-register failed", slog.String("name", name), slog.String("error", regErr.Error()))
	}
}

// webhookCreateIsRepeatSafe is false for providers that would stack a second hook beside one
// added by hand; those sources keep the manual button. Empty means the GitHub App.
func webhookCreateIsRepeatSafe(provider string) bool {
	return provider == "" || provider == gitProviderGitHub || provider == gitProviderGitea
}

// webhookIsReplaceable is true when the hook at the old URL can be removed.
func (rt *Router) webhookIsReplaceable(provider string) bool {
	if provider == "" {
		return true
	}
	adapter, ok := rt.gitAdapter(provider)
	return ok && adapter.deleteWebhook != nil
}

// webhookProvider names the connected provider of gs, "" when only the GitHub App can serve it.
func (rt *Router) webhookProvider(ctx context.Context, gs store.GitSource) (string, bool) {
	if gs.ConnectionID != "" {
		if rt.gitConns == nil {
			return "", false
		}
		conn, err := rt.gitConns.GetGitConnection(ctx, gs.ConnectionID)
		return conn.Provider, err == nil
	}
	for _, provider := range connectionGitProviders {
		if _, err := rt.gitConnForRepo(ctx, provider, gs.RepoURL, ""); err == nil {
			return provider, true
		}
	}
	return "", true
}

// gitSourceWebhookBaseKey sits in the git source's encrypted namespace, next to its webhook secret.
const gitSourceWebhookBaseKey = "webhook_base"

func webhookURLBase(name, hookURL string) string {
	return strings.TrimSuffix(hookURL, gitSourceWebhookPath(name))
}

// rememberedWebhookBase is the base the source's webhook was registered under, "" when unknown.
func (rt *Router) rememberedWebhookBase(ctx context.Context, name string) string {
	ns := store.GitSourceSecretsKey(name)
	if has, err := rt.gitSourceSecrets.Exists(ctx, ns, gitSourceWebhookBaseKey); err != nil || !has {
		return ""
	}
	base, err := rt.gitSourceSecrets.Resolve(ctx, ns, gitSourceWebhookBaseKey)
	if err != nil {
		rt.logger.Warn("api: load webhook base failed", slog.String("name", name), slog.String("error", err.Error()))
		return ""
	}
	return base
}

func (rt *Router) rememberWebhookBase(ctx context.Context, name, base string) {
	if err := rt.gitSourceSecrets.SetValue(ctx, store.GitSourceSecretsKey(name), gitSourceWebhookBaseKey, base); err != nil {
		rt.logger.Warn("api: remember webhook base failed", slog.String("name", name), slog.String("error", err.Error()))
	}
}

// settleWebhookBase removes the hook at the earlier base, then remembers the new one. When the
// removal fails the old base stays remembered, so the next pass tries again.
func (rt *Router) settleWebhookBase(ctx context.Context, name string, gs store.GitSource, base string) {
	old := rt.rememberedWebhookBase(ctx, name)
	if old == base {
		return
	}
	if old != "" {
		if err := rt.removeGitSourceHook(ctx, gs, old+gitSourceWebhookPath(name)); err != nil {
			rt.logger.Warn("api: remove the webhook at the old url failed", slog.String("name", name), slog.String("error", err.Error()))
			return
		}
	}
	rt.rememberWebhookBase(ctx, name, base)
}

// removeGitSourceHook is a no-op when the hook is gone or the provider cannot remove hooks.
func (rt *Router) removeGitSourceHook(ctx context.Context, gs store.GitSource, hookURL string) error {
	host, path := repoHostAndPath(gs.RepoURL)
	if gs.ConnectionID == "" {
		if r, matched, err := rt.githubAppRepoFor(ctx, host, path); matched {
			if err != nil {
				return err
			}
			return deleteGitHubHook(ctx, rt.githubAppClient, r.instanceURL, r.token, r.owner, r.repo, hookURL)
		}
	}
	provider, ok := rt.webhookProvider(ctx, gs)
	adapter, known := rt.gitAdapter(provider)
	if !ok || !known || adapter.deleteWebhook == nil {
		return nil
	}
	conn, token, err := rt.gitTokenForRepo(ctx, provider, gs.RepoURL, gs.ConnectionID)
	if err != nil {
		return err
	}
	return adapter.deleteWebhook(ctx, conn, token, path, hookURL)
}

// githubHookRemover and giteaHookRemover are optional on the clients so fakes without them keep compiling.
type githubHookRemover interface {
	repoWebhookLister
	DeleteRepoWebhook(ctx context.Context, instanceURL, token, owner, repo string, hookID int64) error
}

type giteaHookRemover interface {
	ListRepoWebhooks(ctx context.Context, instanceURL, accessToken, fullName string) ([]giteaapp.Webhook, error)
	DeleteRepoWebhook(ctx context.Context, instanceURL, accessToken, fullName string, hookID int64) error
}

func deleteGitHubHook(ctx context.Context, client any, instanceURL, token, owner, repo, hookURL string) error {
	c, ok := client.(githubHookRemover)
	if !ok {
		return errors.New("this github client cannot remove webhooks")
	}
	hooks, err := c.ListRepoWebhooks(ctx, instanceURL, token, owner, repo)
	if err != nil {
		return err
	}
	for _, h := range hooks {
		if h.Config.URL != hookURL {
			continue
		}
		if err := c.DeleteRepoWebhook(ctx, instanceURL, token, owner, repo, h.ID); err != nil {
			return err
		}
	}
	return nil
}

func deleteGiteaHook(ctx context.Context, client any, instanceURL, token, fullName, hookURL string) error {
	c, ok := client.(giteaHookRemover)
	if !ok {
		return errors.New("this gitea client cannot remove webhooks")
	}
	hooks, err := c.ListRepoWebhooks(ctx, instanceURL, token, fullName)
	if err != nil {
		return err
	}
	for _, h := range hooks {
		if h.URL != hookURL {
			continue
		}
		if err := c.DeleteRepoWebhook(ctx, instanceURL, token, fullName, h.ID); err != nil {
			return err
		}
	}
	return nil
}
