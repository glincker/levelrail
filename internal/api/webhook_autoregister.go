package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/giteaapp"
	"github.com/glincker/levelrail/internal/gitprovider"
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
	delivered := rel.LastWebhookAt.After(rel.WebhookChangedAt)
	if need == webhookBack && !delivered && rt.webhookAddedByHand(callCtx, name, base) {
		rt.setWebhookState(ctx, name, store.GitWebhookFound, "")
		return
	}
	if need == webhookBack || need == webhookUnregistered && delivered {
		rt.recordWebhookRegistration(ctx, name, nil)
		return
	}
	gs, err := rt.gitSources.GetGitSource(callCtx, name)
	if err != nil {
		rt.logger.Warn("api: webhook auto-register: load git source failed", slog.String("name", name), slog.String("error", err.Error()))
		return
	}
	provider, ok := rt.webhookProvider(callCtx, *gs)
	if need == webhookMoved && (!ok || !rt.webhookIsReplaceable(provider) || rt.webhookAddedByHand(callCtx, name, rt.rememberedWebhookBase(callCtx, name))) {
		rt.recordWebhookRegistration(ctx, name, errWebhookBaseChanged)
		return
	}
	if !ok {
		return
	}
	exists, regErr := rt.webhookAlreadyExists(callCtx, provider, *gs, base+gitSourceWebhookPath(name))
	switch {
	case regErr != nil:
	case exists:
		if regErr = rt.ensureAdoptedHook(callCtx, provider, name, *gs, base+gitSourceWebhookPath(name)); regErr != nil {
			break
		}
		rt.adoptWebhook(callCtx, name, *gs, base)
		if owner, err := rt.webhookOwner(callCtx, name); err != nil || owner != webhookOwnerSelf+base {
			// Not ours, so its secret may be another one.
			rt.setWebhookState(ctx, name, store.GitWebhookFound, "")
			return
		}
	default:
		regErr = rt.registerGitSourceWebhookAt(callCtx, name, *gs, base)
	}
	rt.recordWebhookRegistration(ctx, name, regErr)
	if regErr != nil {
		rt.logger.Warn("api: webhook auto-register failed", slog.String("name", name), slog.String("error", regErr.Error()))
	}
}

// webhookTarget is the connection, token and provider side name of a source's repository.
type webhookTarget struct {
	adapter gitProviderAdapter
	conn    store.GitConnection
	token   string
	repo    string
}

func (rt *Router) webhookTargetFor(ctx context.Context, provider string, gs store.GitSource, path string) (webhookTarget, error) {
	adapter, ok := rt.gitAdapter(provider)
	if !ok || !gs.AppAuth {
		return webhookTarget{}, errWebhookNoProvider
	}
	conn, token, err := rt.gitTokenForRepo(ctx, provider, gs.RepoURL, gs.ConnectionID)
	if err != nil {
		return webhookTarget{}, fmt.Errorf("register webhook: %w", err)
	}
	host, _ := repoHostAndPath(gs.RepoURL)
	repo := providerRepoPath(provider, host, path)
	if provider == gitProviderGitLab {
		if repo, err = rt.gitlabProjectIDFor(ctx, conn, path); err != nil {
			return webhookTarget{}, fmt.Errorf("register webhook: %w", err)
		}
	}
	return webhookTarget{adapter: adapter, conn: conn, token: token, repo: repo}, nil
}

// providerRepoPath turns a clone URL path into the name the provider's API uses.
func providerRepoPath(provider, host, path string) string {
	segs := strings.Split(path, "/")
	switch provider {
	case gitProviderBitbucketServer:
		// Clone paths are [context/]scm/PROJECT/slug.
		if len(segs) > 2 {
			return strings.Join(segs[len(segs)-2:], "/")
		}
	case gitProviderAzureDevOps:
		i := slices.Index(segs, azureGitSegment)
		if i < 0 || i != len(segs)-2 {
			return path
		}
		short := i == 0 || i == 1 && host == azureCloudHost || i == 1 && strings.EqualFold(segs[0], "DefaultCollection")
		// The short form leaves the project out when it is named like its repository.
		if short {
			return segs[i+1] + "/" + segs[i+1]
		}
		return segs[i-1] + "/" + segs[i+1]
	}
	return path
}

const (
	azureCloudHost  = "dev.azure.com"
	azureGitSegment = "_git"
)

// azureRepoHostAndPath reads Azure DevOps URLs whose project or repository name has spaces,
// which the shared parser refuses.
func azureRepoHostAndPath(repoURL string) (host, path string) {
	u, err := url.Parse(strings.TrimSpace(repoURL))
	if err != nil || u.Scheme != "https" && u.Scheme != "http" {
		return "", ""
	}
	path = strings.Trim(u.Path, "/")
	segs := strings.Split(path, "/")
	if !slices.Contains(segs, azureGitSegment) || slices.Contains(segs, "..") || slices.Contains(segs, ".") || strings.Contains(path, "\\") {
		return "", ""
	}
	return strings.ToLower(u.Hostname()), path
}

// webhookAlreadyExists is false without a hook lookup; a GitHub App source looks in registerHookGitHub.
func (rt *Router) webhookAlreadyExists(ctx context.Context, provider string, gs store.GitSource, hookURL string) (bool, error) {
	if adapter, ok := rt.gitAdapter(provider); !ok || adapter.hookExists == nil {
		return false, nil
	}
	_, path := repoHostAndPath(gs.RepoURL)
	t, err := rt.webhookTargetFor(ctx, provider, gs, path)
	if err != nil {
		return false, err
	}
	exists, err := t.adapter.hookExists(ctx, t.conn, t.token, t.repo, hookURL)
	if err != nil {
		return false, fmt.Errorf("look up webhooks: %w", webhookPermissionError(t.adapter, err))
	}
	return exists, nil
}

// ensureAdoptedHook resets the secret and events of an adopted GitHub hook; other providers are left alone.
func (rt *Router) ensureAdoptedHook(ctx context.Context, provider, name string, gs store.GitSource, hookURL string) error {
	e, ok := rt.githubUser.(repoWebhookEventEnsurer)
	if provider != gitProviderGitHub || !ok {
		return nil
	}
	if rt.gitSourceSecrets == nil {
		return errors.New("git sources are not configured on this control plane (no master key set)")
	}
	secret, err := rt.gitSourceSecrets.Resolve(ctx, store.GitSourceSecretsKey(name), gitSourceSecretKey)
	if err != nil {
		return fmt.Errorf("resolve webhook secret: %w", err)
	}
	_, path := repoHostAndPath(gs.RepoURL)
	t, err := rt.webhookTargetFor(ctx, provider, gs, path)
	if err != nil {
		return err
	}
	owner, repo, err := splitGitHubRepo(t.repo)
	if err != nil {
		return err
	}
	if _, err := e.EnsureRepoWebhookEvents(ctx, t.conn.InstanceURL, t.token, owner, repo, hookURL, secret); err != nil {
		return fmt.Errorf("update webhook: %w", webhookPermissionError(t.adapter, err))
	}
	return nil
}

// webhookPermissions names what the connected account needs, in the provider's own words.
var webhookPermissions = map[string]string{
	gitProviderGitLab:          "api scope and the Maintainer role on the project",
	gitProviderBitbucket:       "Webhooks: Read and write, and admin access to the repository",
	gitProviderBitbucketServer: "Repository admin",
	gitProviderAzureDevOps:     "Edit subscriptions on the project's service hooks",
}

func webhookPermissionText(perm string) string {
	return "account cannot manage webhooks on this repository (needs " + perm + ")"
}

// webhookPermissionError replaces a refusal with what to grant and the way to do it by hand.
func webhookPermissionError(a gitProviderAdapter, err error) error {
	perm, known := webhookPermissions[a.provider]
	var apiErr *gitprovider.APIError
	if !known || !errors.As(err, &apiErr) {
		return err
	}
	// Token connections answer 401 for a missing scope too; an OAuth 401 means signing in again.
	if apiErr.StatusCode != http.StatusForbidden && (apiErr.StatusCode != http.StatusUnauthorized || !a.patAuth) {
		return err
	}
	return errors.New("the connected " + a.label + " " + webhookPermissionText(perm) + "; grant it, or add the webhook by hand with this source's webhook URL and secret")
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

// gitSourceWebhookOwnerKey records who added the hook at a base, so a hook added by hand is never removed.
const (
	gitSourceWebhookOwnerKey = "webhook_owner"
	webhookOwnerSelf         = "self "
	webhookOwnerOther        = "other "
)

func (rt *Router) webhookOwner(ctx context.Context, name string) (string, error) {
	ns := store.GitSourceSecretsKey(name)
	if has, err := rt.gitSourceSecrets.Exists(ctx, ns, gitSourceWebhookOwnerKey); err != nil || !has {
		return "", err
	}
	return rt.gitSourceSecrets.Resolve(ctx, ns, gitSourceWebhookOwnerKey)
}

func (rt *Router) setWebhookOwner(ctx context.Context, name, owner string) error {
	return rt.gitSourceSecrets.SetValue(ctx, store.GitSourceSecretsKey(name), gitSourceWebhookOwnerKey, owner)
}

// webhookAddedByHand is also true when the owner cannot be read, so nothing is removed on a guess.
func (rt *Router) webhookAddedByHand(ctx context.Context, name, base string) bool {
	owner, err := rt.webhookOwner(ctx, name)
	return err != nil || owner == webhookOwnerOther+base
}

// adoptWebhook accepts a hook that is already at base without changing it. It counts as added
// by hand unless an earlier pass created it.
func (rt *Router) adoptWebhook(ctx context.Context, name string, gs store.GitSource, base string) {
	if owner, err := rt.webhookOwner(ctx, name); err != nil || owner != webhookOwnerSelf+base {
		if err := rt.setWebhookOwner(ctx, name, webhookOwnerOther+base); err != nil {
			// Without the mark a later URL change would remove a hook that is not ours.
			rt.logger.Warn("api: remember webhook owner failed", slog.String("name", name), slog.String("error", err.Error()))
			return
		}
	}
	rt.settleWebhookBase(ctx, name, gs, base)
}

// settleWebhookBase removes the hook at the earlier base, then remembers the new one. When the
// removal fails the old base stays remembered, so the next pass tries again.
func (rt *Router) settleWebhookBase(ctx context.Context, name string, gs store.GitSource, base string) {
	old := rt.rememberedWebhookBase(ctx, name)
	owner, err := rt.webhookOwner(ctx, name)
	if err != nil {
		rt.logger.Warn("api: load webhook owner failed", slog.String("name", name), slog.String("error", err.Error()))
		return
	}
	if owner != webhookOwnerOther+base && owner != webhookOwnerSelf+base {
		if err := rt.setWebhookOwner(ctx, name, webhookOwnerSelf+base); err != nil {
			rt.logger.Warn("api: remember webhook owner failed", slog.String("name", name), slog.String("error", err.Error()))
		}
	}
	if old == base {
		return
	}
	if old != "" && owner != webhookOwnerOther+old {
		if err := rt.removeGitSourceHook(ctx, gs, old+gitSourceWebhookPath(name)); err != nil {
			rt.logger.Warn("api: remove the webhook at the old url failed", slog.String("name", name), slog.String("error", err.Error()))
			return
		}
	}
	rt.rememberWebhookBase(ctx, name, base)
}

// removeGitSourceHook is a no-op when the hook is gone, the provider cannot remove hooks or the
// source may not use a connected account.
func (rt *Router) removeGitSourceHook(ctx context.Context, gs store.GitSource, hookURL string) error {
	_, err := rt.removeGitSourceHookChecked(ctx, gs, hookURL)
	return err
}

// removeGitSourceHookChecked also reports whether anything connected could remove hooks at all.
func (rt *Router) removeGitSourceHookChecked(ctx context.Context, gs store.GitSource, hookURL string) (supported bool, err error) {
	if !gs.AppAuth {
		return false, nil
	}
	host, path := repoHostAndPath(gs.RepoURL)
	if gs.ConnectionID == "" {
		if r, matched, err := rt.githubAppRepoFor(ctx, host, path); matched {
			if err != nil {
				return true, err
			}
			return true, deleteGitHubHook(ctx, rt.githubAppClient, r.instanceURL, r.token, r.owner, r.repo, hookURL)
		}
	}
	provider, ok := rt.webhookProvider(ctx, gs)
	adapter, known := rt.gitAdapter(provider)
	if !ok || !known || adapter.deleteWebhook == nil {
		return false, nil
	}
	t, err := rt.webhookTargetFor(ctx, provider, gs, path)
	if err != nil {
		return true, err
	}
	return true, t.adapter.deleteWebhook(ctx, t.conn, t.token, t.repo, hookURL)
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

// The lookups below are optional on the clients for the same reason.
type serverHookFinder interface {
	HasRepoWebhook(ctx context.Context, instanceURL, token, repo, hookURL string) (bool, error)
}

type gitlabHookManager interface {
	HasProjectWebhook(ctx context.Context, instanceURL, accessToken string, projectID int64, hookURL string) (bool, error)
	DeleteProjectWebhook(ctx context.Context, instanceURL, accessToken string, projectID int64, hookURL string) error
}

type bitbucketHookManager interface {
	HasRepoWebhook(ctx context.Context, accessToken, fullName, hookURL string) (bool, error)
	DeleteRepoWebhook(ctx context.Context, accessToken, fullName, hookURL string) error
}

var errWebhookLookupUnsupported = errors.New("this git client cannot look up webhooks")

func serverHookExists(ctx context.Context, client any, instanceURL, token, repo, hookURL string) (bool, error) {
	c, ok := client.(serverHookFinder)
	if !ok {
		return false, errWebhookLookupUnsupported
	}
	return c.HasRepoWebhook(ctx, instanceURL, token, repo, hookURL)
}

func gitlabHookExists(ctx context.Context, client any, instanceURL, token, repo, hookURL string) (bool, error) {
	c, ok := client.(gitlabHookManager)
	if !ok {
		return false, errWebhookLookupUnsupported
	}
	id, err := gitlabProjectID(repo)
	if err != nil {
		return false, err
	}
	return c.HasProjectWebhook(ctx, instanceURL, token, id, hookURL)
}

func deleteGitLabHook(ctx context.Context, client any, instanceURL, token, repo, hookURL string) error {
	c, ok := client.(gitlabHookManager)
	if !ok {
		return errWebhookLookupUnsupported
	}
	id, err := gitlabProjectID(repo)
	if err != nil {
		return err
	}
	return c.DeleteProjectWebhook(ctx, instanceURL, token, id, hookURL)
}

func bitbucketHookExists(ctx context.Context, client any, token, repo, hookURL string) (bool, error) {
	c, ok := client.(bitbucketHookManager)
	if !ok {
		return false, errWebhookLookupUnsupported
	}
	return c.HasRepoWebhook(ctx, token, repo, hookURL)
}

func deleteBitbucketHook(ctx context.Context, client any, token, repo, hookURL string) error {
	c, ok := client.(bitbucketHookManager)
	if !ok {
		return errWebhookLookupUnsupported
	}
	return c.DeleteRepoWebhook(ctx, token, repo, hookURL)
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

func giteaHookExists(ctx context.Context, client any, instanceURL, token, fullName, hookURL string) (bool, error) {
	c, ok := client.(giteaHookRemover)
	if !ok {
		return false, errWebhookLookupUnsupported
	}
	hooks, err := c.ListRepoWebhooks(ctx, instanceURL, token, fullName)
	return slices.ContainsFunc(hooks, func(h giteaapp.Webhook) bool { return h.URL == hookURL }), err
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
