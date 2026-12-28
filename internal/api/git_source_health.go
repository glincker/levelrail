package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/gitsshkey"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/store"
)

// Causes a git source can be broken for. The poller stores one in its error text.
const (
	gitCauseRepoNotFound   = "repo_not_found"
	gitCauseBranchMissing  = "branch_missing"
	gitCauseLoginRefused   = "login_refused"
	gitCauseUnreachable    = "unreachable"
	gitCauseWebhookMissing = "webhook_missing"
	gitCauseMoved          = "repo_moved"

	gitSuggestRedirect = "redirect"
	gitSuggestDefault  = "default_branch"
	gitSuggestSameName = "same_name"

	defaultGitSourceHealthCache = 5 * time.Minute
)

// gitRemoteRefs is what one ref listing of a repository says.
type gitRemoteRefs struct {
	Branches map[string]string
	Tags     map[string]bool
	Default  string
}

func (g gitRemoteRefs) hasCommit(sha string) bool {
	// ref: 1652ad9c2798
	if g.Tags[sha] {
		return true
	}
	for _, h := range g.Branches {
		if h == sha {
			return true
		}
	}
	return false
}

type listRemoteRefsFunc func(ctx context.Context, repoURL, token string) (gitRemoteRefs, error)

func listRemoteRefsUnchecked(ctx context.Context, repoURL, token string) (gitRemoteRefs, error) {
	out := gitRemoteRefs{Branches: map[string]string{}, Tags: map[string]bool{}}
	remote := git.NewRemote(memory.NewStorage(), &config.RemoteConfig{Name: "origin", URLs: []string{repoURL}})
	auth, err := sourcecache.RemoteAuth(ctx, repoURL, token)
	if err != nil {
		return out, fmt.Errorf("api: list refs: %w", err)
	}
	refs, err := remote.ListContext(ctx, &git.ListOptions{Auth: auth})
	if errors.Is(err, transport.ErrEmptyRemoteRepository) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("api: list refs: %w", err)
	}
	for _, ref := range refs {
		switch {
		case ref.Name() == plumbing.HEAD && ref.Type() == plumbing.SymbolicReference:
			out.Default = ref.Target().Short()
		case ref.Name().IsBranch():
			out.Branches[ref.Name().Short()] = ref.Hash().String()
		case ref.Name().IsTag():
			out.Tags[ref.Hash().String()] = true
		}
	}
	return out, nil
}

type gitLookup struct {
	at   time.Time
	refs gitRemoteRefs
	err  error
	// info is empty when the forge API was not asked or did not answer.
	info gitprovider.RepoInfo
}

// gitHealthCache holds one lookup per repository and credential. The zero value is ready.
type gitHealthCache struct {
	mu      sync.Mutex
	entries map[string]gitLookup
	hashKey []byte
}

// digest names a credential in a cache key without holding it.
func (c *gitHealthCache) digest(identity string) string {
	c.mu.Lock()
	if c.hashKey == nil {
		c.hashKey = []byte(rand.Text())
	}
	mac := hmac.New(sha256.New, c.hashKey)
	c.mu.Unlock()
	mac.Write([]byte(identity))
	return hex.EncodeToString(mac.Sum(nil))
}

func (c *gitHealthCache) get(key string, ttl time.Duration, now time.Time) (gitLookup, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.entries[key]
	if !ok || now.Sub(l.at) >= ttl {
		return gitLookup{}, false
	}
	return l, true
}

func (c *gitHealthCache) put(key string, ttl time.Duration, l gitLookup) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]gitLookup{}
	}
	for k, e := range c.entries {
		if l.at.Sub(e.at) >= ttl {
			delete(c.entries, k)
		}
	}
	c.entries[key] = l
}

func (c *gitHealthCache) forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = nil
}

func (rt *Router) gitHealthTTL(ctx context.Context) time.Duration {
	if rt.runtimeSettings == nil {
		return defaultGitSourceHealthCache
	}
	return rt.runtimeSettings.Duration(ctx, runtimesettings.KeyGitSourceHealthCache)
}

// gitRepoKey groups the spellings of one repository address, without credentials.
func gitRepoKey(repoURL string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(redactURLCredentials(repoURL), "/"), ".git"))
}

// gitRepoLabel is host/path, the name shown for a repository.
func gitRepoLabel(repoURL string) string {
	host, path := repoHostAndPath(repoURL)
	if host == "" {
		return redactURLCredentials(repoURL)
	}
	return host + "/" + path
}

// pollCausePrefix tags the stored poll error with its cause code.
func pollCausePrefix(err error, hasToken bool) string {
	cred := gitAuthNone
	if hasToken {
		cred = gitAuthDeployToken
	}
	return "[" + gitCauseOf(classifyGitAccessError(err, cred)) + "] "
}

func gitCauseOf(accessCode string) string {
	switch accessCode {
	case gitFixBranchMissing:
		return gitCauseBranchMissing
	case gitFixAuthDenied:
		return gitCauseLoginRefused
	case gitFixRepoNotFound, gitFixNoAuth:
		return gitCauseRepoNotFound
	}
	return gitCauseUnreachable
}

func pollCause(pollErr string) string {
	rest, ok := strings.CutPrefix(pollErr, "[")
	if !ok {
		return ""
	}
	code, _, ok := strings.Cut(rest, "]")
	if !ok {
		return ""
	}
	return code
}

// gitStoredCause reads what the poller and webhook registration already recorded.
func (rt *Router) gitStoredCause(ctx context.Context, name string) (cause string, webhookFailed bool) {
	if rt.gitRel == nil {
		return "", false
	}
	rel, err := rt.gitRel.GetGitSourceReliability(ctx, name)
	if err != nil {
		rt.logger.Warn("api: git source health: load poll state failed", slog.String("name", name), slog.String("error", err.Error()))
		return "", false
	}
	return pollCause(rel.PollError), rel.WebhookState == store.GitWebhookFailed
}

// onGitInstance reports whether repoURL is on exactly the scheme, host and port of instanceURL.
func onGitInstance(repoURL, instanceURL string) bool {
	repo, errRepo := url.Parse(repoURL)
	inst, errInst := url.Parse(instanceURL)
	return errRepo == nil && errInst == nil && repo.Scheme == inst.Scheme &&
		onConnectionHost(repoURL, store.GitConnection{InstanceURL: instanceURL})
}

// gitFlavorFor names the forge API that serves repoURL, empty when unknown.
func (rt *Router) gitFlavorFor(ctx context.Context, repoURL, connectionID string) (flavor, apiBase string) {
	if !strings.HasPrefix(strings.ToLower(repoURL), "https://") {
		return "", ""
	}
	if connectionID != "" && rt.gitConns != nil {
		conn, err := rt.gitConns.GetGitConnection(ctx, connectionID)
		base := strings.TrimRight(conn.InstanceURL, "/")
		switch {
		case errors.Is(err, store.ErrGitConnectionNotFound):
			// A removed account says nothing; the public hosts below still match exactly.
		case err != nil || !onGitInstance(repoURL, conn.InstanceURL):
			return "", ""
		case conn.Provider == gitProviderGitLab:
			return gitprovider.FlavorGitLab, base + "/api/v4"
		case conn.Provider == gitProviderGitea || conn.Provider == gitProviderForgejo:
			return gitprovider.FlavorGitea, base + "/api/v1"
		default:
			return "", ""
		}
	}
	switch {
	case onGitInstance(repoURL, "https://gitlab.com"):
		return gitprovider.FlavorGitLab, "https://gitlab.com/api/v4"
	case onGitInstance(repoURL, "https://codeberg.org"):
		return gitprovider.FlavorGitea, "https://codeberg.org/api/v1"
	case onGitInstance(repoURL, "https://github.com"):
		return gitprovider.FlavorGitHub, "https://api.github.com"
	case rt.githubApp == nil:
		return "", ""
	}
	app, err := rt.githubApp.GetGitHubAppConnection(ctx)
	if err != nil || !onGitInstance(repoURL, app.InstanceURL) {
		return "", ""
	}
	return gitprovider.FlavorGitHub, strings.TrimRight(app.InstanceURL, "/") + "/api/v3"
}

func (rt *Router) lookupRepoInfo(ctx context.Context, t gitprovider.RepoTarget) (gitprovider.RepoInfo, error) {
	if rt.lookupRepo != nil {
		return rt.lookupRepo(ctx, t)
	}
	return gitprovider.LookupRepo(ctx, gitprovider.NewGuardedClient(), t)
}

func (rt *Router) remoteRefs(ctx context.Context, repoURL, token string) (gitRemoteRefs, error) {
	if rt.listRemoteRefs != nil {
		return rt.listRemoteRefs(ctx, repoURL, token)
	}
	return listRemoteRefsUnchecked(ctx, repoURL, token)
}

// gitCredentialIdentity changes whenever the credential of gs does, so a cached answer never outlives it.
func (rt *Router) gitCredentialIdentity(ctx context.Context, gs store.GitSource, cred, token string) string {
	if gitsshkey.IsSSHURL(gs.RepoURL) {
		id := gs.ServiceName
		if rt.gitSourceSecrets == nil {
			return id
		}
		for _, k := range []string{gitSSHPrivateKey, gitSSHHostKey} {
			// An unreadable key fails the lookup itself; it only needs its own entry here.
			v, _ := rt.gitSourceSecrets.Resolve(ctx, store.GitSourceSecretsKey(gs.ServiceName), k)
			id += "\x00" + v
		}
		return id
	}
	id := token
	if cred == gitAuthGitHubApp && rt.githubApp != nil {
		// The token is minted anew for every call, so the installation stands for it.
		if app, err := rt.githubApp.GetGitHubAppConnection(ctx); err == nil {
			installation := int64(0)
			if app.InstallationID != nil {
				installation = *app.InstallationID
			}
			id = fmt.Sprintf("%d/%d/%s", app.AppID, installation, app.CreatedAt)
		}
	}
	if u, err := url.Parse(gs.RepoURL); err == nil && u.User != nil {
		id += "\x00" + u.User.String()
	}
	return id
}

// gitSourceLookup is the cached lookup of one app's repository with the credential that app uses.
func (rt *Router) gitSourceLookup(ctx context.Context, gs store.GitSource) (gitLookup, string) {
	token, cred := rt.gitAccessCredential(ctx, gs.ServiceName, gs.RepoURL)
	// The caller may have more access than the app; the finding is about the app.
	if !gs.AppAuth && cred != gitAuthDeployToken {
		token, cred = "", gitAuthNone
	}
	key := gitRepoKey(gs.RepoURL) + "|" + cred + "|" + rt.gitHealth.digest(rt.gitCredentialIdentity(ctx, gs, cred, token))
	ttl, now := rt.gitHealthTTL(ctx), time.Now()
	if l, ok := rt.gitHealth.get(key, ttl, now); ok {
		return l, cred
	}
	hctx, cancel := context.WithTimeout(ctx, gitAccessTimeout)
	defer cancel()
	l := gitLookup{at: now}
	l.refs, l.err = rt.remoteRefs(rt.gitAuthCtx(hctx, gs.ServiceName, gs.RepoURL), gs.RepoURL, token)
	connID := ""
	if cred == gitAuthConnection {
		connID = gs.ConnectionID
	}
	if flavor, base := rt.gitFlavorFor(hctx, gs.RepoURL, connID); flavor != "" {
		_, path := repoHostAndPath(gs.RepoURL)
		info, err := rt.lookupRepoInfo(hctx, gitprovider.RepoTarget{Flavor: flavor, APIBase: base, Path: path, Token: token})
		if err == nil {
			l.info = info
		}
	}
	// A canceled request says nothing about the repository.
	if ctx.Err() == nil {
		rt.gitHealth.put(key, ttl, l)
	}
	return l, cred
}

// gitSourceFinding is why one app's source is broken; Cause is empty when it is fine.
type gitSourceFinding struct {
	source          store.GitSource
	cause           string
	branch          string
	suggestedURL    string
	suggestedBranch string
	suggestion      string
}

func (rt *Router) gitSourceFindingFor(ctx context.Context, gs store.GitSource, live bool) gitSourceFinding {
	f := gitSourceFinding{source: gs, branch: gitSourceBranch(gs)}
	stored, webhookFailed := rt.gitStoredCause(ctx, gs.ServiceName)
	if live {
		_, limited := rt.gitPollProviderRateLimited(ctx, gs)
		live = !limited
	}
	if !live {
		f.cause = stored
		if f.cause == "" && webhookFailed {
			f.cause = gitCauseWebhookMissing
		}
		return f
	}
	l, cred := rt.gitSourceLookup(ctx, gs)
	_, path := repoHostAndPath(gs.RepoURL)
	if l.info.Path != "" && !strings.EqualFold(l.info.Path, path) {
		if u, ok := gitURLWithPath(gs.RepoURL, l.info.Path); ok {
			f.suggestedURL, f.suggestion = u, gitSuggestRedirect
		}
	}
	switch {
	case l.err != nil:
		f.cause = gitCauseOf(classifyGitAccessError(l.err, cred))
	case gs.BranchPattern == "" && l.refs.Branches[f.branch] == "":
		f.cause = gitCauseBranchMissing
		def := l.refs.Default
		if def == "" {
			def = l.info.DefaultBranch
		}
		if def != "" && def != f.branch {
			f.suggestedBranch = def
			if f.suggestion == "" {
				f.suggestion = gitSuggestDefault
			}
		}
	case f.suggestedURL != "":
		f.cause = gitCauseMoved
	case webhookFailed:
		f.cause = gitCauseWebhookMissing
	}
	return f
}

// gitURLWithPath swaps the repository path of an https address, keeping the origin.
func gitURLWithPath(repoURL, path string) (string, bool) {
	rest, ok := strings.CutPrefix(redactURLCredentials(repoURL), "https://")
	if !ok || path == "" || strings.Contains(path, "..") {
		return "", false
	}
	host, _, ok := strings.Cut(rest, "/")
	if !ok || strings.Contains(host, "@") {
		return "", false
	}
	suffix := ""
	if strings.HasSuffix(repoURL, ".git") {
		suffix = ".git"
	}
	return "https://" + host + "/" + path + suffix, true
}

type gitHealthApp struct {
	Name   string `json:"name"`
	Branch string `json:"branch"`
}

type gitHealthGroup struct {
	Repo             string         `json:"repo"`
	RepoURL          string         `json:"repo_url"`
	Cause            string         `json:"cause"`
	Branch           string         `json:"branch,omitempty"`
	Apps             []gitHealthApp `json:"apps"`
	HiddenApps       int            `json:"hidden_apps"`
	SuggestedURL     string         `json:"suggested_url,omitempty"`
	SuggestedBranch  string         `json:"suggested_branch,omitempty"`
	SuggestionSource string         `json:"suggestion_source,omitempty"`
	// ownAccessOnly is set when a listed app may not use the connected accounts.
	ownAccessOnly bool
}

type gitHealthStack struct {
	Name    string `json:"name"`
	RepoURL string `json:"repo_url"`
	Branch  string `json:"branch"`
	Code    string `json:"code"`
}

type gitHealthResponse struct {
	Groups []gitHealthGroup `json:"groups"`
	Stacks []gitHealthStack `json:"stacks"`
}

type gitSourceBatchReader interface {
	ListFullGitSources(ctx context.Context) ([]store.GitSource, error)
}

var _ gitSourceBatchReader = (*store.DB)(nil)

func (rt *Router) loadGitSources(ctx context.Context) ([]store.GitSource, error) {
	if b, ok := rt.gitSources.(gitSourceBatchReader); ok {
		all, err := b.ListFullGitSources(ctx)
		if err != nil {
			return nil, fmt.Errorf("list git sources: %w", err)
		}
		sort.Slice(all, func(i, j int) bool { return all[i].ServiceName < all[j].ServiceName })
		return all, nil
	}
	list, err := rt.gitSources.ListGitSources(ctx)
	if err != nil {
		return nil, fmt.Errorf("list git sources: %w", err)
	}
	out := make([]store.GitSource, 0, len(list))
	for _, s := range list {
		gs, err := rt.gitSources.GetGitSource(ctx, s.ServiceName)
		if errors.Is(err, store.ErrGitSourceNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("load git source %q: %w", s.ServiceName, err)
		}
		out = append(out, *gs)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ServiceName < out[j].ServiceName })
	return out, nil
}

// gitFindings checks the sources, one repository at a time per worker so the cache is shared.
// Only apps in live are looked up at their git host; the rest report their stored cause.
func (rt *Router) gitFindings(ctx context.Context, sources []store.GitSource, live map[string]bool) []gitSourceFinding {
	out := make([]gitSourceFinding, len(sources))
	byRepo := map[string][]int{}
	for i, gs := range sources {
		k := gitRepoKey(gs.RepoURL)
		byRepo[k] = append(byRepo[k], i)
	}
	sem := make(chan struct{}, max(rt.gitPollConfig(ctx).Concurrency, 1))
	var wg sync.WaitGroup
	for _, idx := range byRepo {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			for _, i := range idx {
				out[i] = rt.gitSourceFindingFor(ctx, sources[i], live[sources[i].ServiceName])
			}
		}()
	}
	wg.Wait()
	return out
}

// groupGitFindings merges findings by repository, cause and missing branch; hidden apps are only counted.
func groupGitFindings(findings []gitSourceFinding, canSee func(string) bool) []gitHealthGroup {
	byKey := map[string]*gitHealthGroup{}
	hidden := map[string]int{}
	var order []string
	for _, f := range findings {
		if f.cause == "" {
			continue
		}
		key := gitRepoKey(f.source.RepoURL) + "|" + f.cause
		if f.cause == gitCauseBranchMissing {
			key += "|" + f.branch
		}
		if !canSee(f.source.ServiceName) {
			hidden[key]++
			continue
		}
		g := byKey[key]
		if g == nil {
			g = &gitHealthGroup{Repo: gitRepoLabel(f.source.RepoURL), RepoURL: redactURLCredentials(f.source.RepoURL), Cause: f.cause}
			if f.cause == gitCauseBranchMissing {
				g.Branch = f.branch
			}
			byKey[key] = g
			order = append(order, key)
		}
		if g.SuggestedURL == "" && g.SuggestedBranch == "" {
			g.SuggestedURL, g.SuggestedBranch, g.SuggestionSource = f.suggestedURL, f.suggestedBranch, f.suggestion
		}
		g.ownAccessOnly = g.ownAccessOnly || !f.source.AppAuth
		g.Apps = append(g.Apps, gitHealthApp{Name: f.source.ServiceName, Branch: f.branch})
	}
	sort.Strings(order)
	out := make([]gitHealthGroup, 0, len(order))
	for _, k := range order {
		byKey[k].HiddenApps = hidden[k]
		out = append(out, *byKey[k])
	}
	return out
}

// suggestSameName looks for the same repository name in the connected accounts. A guess, never proof.
func (rt *Router) suggestSameName(ctx context.Context, groups []gitHealthGroup) {
	var repos []string
	loaded := false
	for i := range groups {
		g := &groups[i]
		if g.SuggestedURL != "" || g.ownAccessOnly || (g.Cause != gitCauseRepoNotFound && g.Cause != gitCauseLoginRefused) {
			continue
		}
		if !loaded {
			loaded = true
			repos = rt.connectedCloneURLs(ctx)
		}
		_, path := repoHostAndPath(g.RepoURL)
		name := path[strings.LastIndex(path, "/")+1:]
		var matches []string
		for _, u := range repos {
			_, p := repoHostAndPath(u)
			if name != "" && strings.EqualFold(p[strings.LastIndex(p, "/")+1:], name) && gitRepoKey(u) != gitRepoKey(g.RepoURL) {
				matches = append(matches, u)
			}
		}
		// Two candidates are a choice for the user, not a suggestion.
		if len(slices.Compact(slices.Sorted(slices.Values(matches)))) == 1 {
			g.SuggestedURL, g.SuggestionSource = matches[0], gitSuggestSameName
		}
	}
}

func (rt *Router) connectedCloneURLs(ctx context.Context) []string {
	if rt.gitConns == nil || rt.repoCache == nil {
		return nil
	}
	var out []string
	for _, p := range connectionGitProviders {
		conns, err := rt.gitConns.ListGitConnections(ctx, p)
		if err != nil {
			rt.logger.Warn("api: git source health: list connections failed", slog.String("provider", p), slog.String("error", err.Error()))
			continue
		}
		for _, c := range conns {
			acct := rt.loadConnectionRepos(ctx, c, false)
			if acct.Err != nil {
				continue
			}
			for _, r := range acct.Result.Repos {
				out = append(out, r.CloneURL)
			}
		}
	}
	return out
}

// handleGitSourceHealth handles GET /api/v1/git-sources/health. It writes nothing.
func (rt *Router) handleGitSourceHealth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: git source health: resolve caller failed", err)
		return
	}
	canDeploy, _, err := rt.callerAppAccess(r, AbilityDeploy)
	if err != nil {
		rt.internalError(w, "api: git source health: resolve caller failed", err)
		return
	}
	sources, err := rt.loadGitSources(ctx)
	if err != nil {
		rt.internalError(w, "api: git source health failed", err)
		return
	}
	if app := r.URL.Query().Get("app"); app != "" {
		sources = gitSourcesSharingRepo(sources, app, canSee)
	}
	// Reaching out with an app's stored credential takes deploy on that app.
	live := map[string]bool{}
	for _, gs := range sources {
		live[gs.ServiceName] = canSee(gs.ServiceName) && canDeploy(gs.ServiceName)
	}
	groups := groupGitFindings(rt.gitFindings(ctx, sources, live), canSee)
	if rt.callerHasAbility(r, AbilityWriteSensitive) && gitHubAppTokenAllowed(ctx) {
		rt.suggestSameName(ctx, groups)
	}
	writeJSON(w, http.StatusOK, gitHealthResponse{Groups: groups, Stacks: rt.gitHealthStacks(r)})
}

// gitSourcesSharingRepo narrows to the repository of one visible app, for its git card.
func gitSourcesSharingRepo(sources []store.GitSource, app string, canSee func(string) bool) []store.GitSource {
	key := ""
	for _, s := range sources {
		if s.ServiceName == app && canSee(app) {
			key = gitRepoKey(s.RepoURL)
		}
	}
	return slices.DeleteFunc(sources, func(s store.GitSource) bool { return key == "" || gitRepoKey(s.RepoURL) != key })
}

// gitHealthStacks lists git backed stacks whose last sync failed. Read only.
func (rt *Router) gitHealthStacks(r *http.Request) []gitHealthStack {
	out := []gitHealthStack{}
	ss := rt.stackSyncStore()
	if ss == nil {
		return out
	}
	syncs, err := ss.ListEnabledStackSyncs(r.Context())
	if err != nil {
		rt.logger.Warn("api: git source health: list stack syncs failed", slog.String("error", err.Error()))
		return out
	}
	for _, s := range syncs {
		if s.Status.Code == "" || !rt.stillAuthorized(r.Context(), r, AbilityRead, "stack:"+s.StackName) {
			continue
		}
		out = append(out, gitHealthStack{Name: s.StackName, RepoURL: redactURLCredentials(s.Config.RepoURL), Branch: s.Config.Branch, Code: s.Status.Code})
	}
	return out
}

var gitCauseSentences = map[string]string{
	gitCauseRepoNotFound:   "the repository is gone or not visible",
	gitCauseBranchMissing:  "the branch no longer exists",
	gitCauseLoginRefused:   "the git host refused the login",
	gitCauseUnreachable:    "the git host cannot be reached",
	gitCauseWebhookMissing: "the push webhook could not be registered",
	gitCauseMoved:          "the repository has a new address",
}

// gitSourceAttentionItems reports broken sources from stored state only; the feed makes no lookups.
func (rt *Router) gitSourceAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if rt.gitSources == nil || rt.gitRel == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	// The page this item opens is closed to members of other teams.
	if scope, ok := callerTeamScope(r.Context()); ok && scope != nil && !scope.instance {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: git source visibility failed", slog.String("error", err.Error()))
		return nil
	}
	sources, err := rt.loadGitSources(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list git sources failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	seen := map[string]bool{}
	for _, g := range groupGitFindings(rt.gitFindings(r.Context(), sources, nil), canSee) {
		// An unreachable host has its own item, and one item per repository is enough.
		if g.Cause == gitCauseUnreachable || seen[g.Repo] {
			continue
		}
		seen[g.Repo] = true
		detail := fmt.Sprintf("%d app(s) are affected: %s", len(g.Apps), gitCauseSentences[g.Cause])
		items = append(items, feedItem(attention.Warning, attention.KindGitSourceBroken, g.Repo, detail,
			map[string]string{"repo": g.Repo, "cause": g.Cause, "count": strconv.Itoa(len(g.Apps))}))
	}
	return items
}
