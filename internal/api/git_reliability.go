package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitprovider/reporef"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envGitWebhookAllowPrivate = "APP_GIT_WEBHOOK_ALLOW_PRIVATE"

	webhookWarnPrivate  = "private_address"
	webhookWarnNoPublic = "no_public_url"

	webhookSourcePrimary   = "primary_domain"
	webhookSourceDashboard = "dashboard_url"
	webhookSourceOrigin    = "request_origin"
	webhookSourceRelative  = "relative"

	webhookErrorLimit = 300
)

// gitReliabilityStore persists webhook registration and poll bookkeeping; *store.DB satisfies it.
type gitReliabilityStore interface {
	GetGitSourceReliability(ctx context.Context, name string) (store.GitSourceReliability, error)
	SetGitSourceWebhookState(ctx context.Context, name, state, errMsg string, at time.Time) error
	NoteGitSourceHead(ctx context.Context, name, head string, at time.Time, webhook bool) error
	SetGitSourcePollResult(ctx context.Context, name string, at time.Time, pollErr string) error
}

func (rt *Router) attachGitReliability(s Store) {
	if gs, ok := any(s).(gitReliabilityStore); ok {
		rt.gitRel = gs
	}
}

type webhookURLStatus struct {
	URL     string
	Source  string
	Warning string
}

// isPrivateWebhookHost reports whether a git host on the internet could not
// reach host: localhost, loopback, private, link-local or CGNAT addresses and
// local-only names.
func isPrivateWebhookHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") || strings.HasSuffix(h, ".lan") || !strings.Contains(h, ".") {
		if _, err := netip.ParseAddr(h); err != nil {
			return true
		}
	}
	addr, err := netip.ParseAddr(h)
	if err != nil {
		return false
	}
	cgnat := netip.MustParsePrefix("100.64.0.0/10")
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsUnspecified() || cgnat.Contains(addr)
}

func urlIsPrivate(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return true
	}
	host := u.Hostname()
	if host == "" {
		host, _, _ = net.SplitHostPort(u.Host)
	}
	return isPrivateWebhookHost(host)
}

func allowPrivateWebhookURL() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(envGitWebhookAllowPrivate)))
	return v == "1" || v == "true"
}

// gitWebhookBase resolves the public origin git hosts should call: the
// primary domain, else the dashboard URL, else (when allowed) the origin of
// the request being served. A localhost or private result is flagged.
func (rt *Router) gitWebhookBase(ctx context.Context, withOrigin bool) (base, source, warning string) {
	if b, src, err := rt.controlPlaneBase(ctx); err == nil {
		return b, src, ""
	}
	if u, err := rt.effectiveDashboardURL(ctx); err == nil && u != "" {
		return u, webhookSourceDashboard, rt.privateWarning(u)
	}
	if withOrigin {
		if o := requestOriginFrom(ctx); o != "" {
			return o, webhookSourceOrigin, rt.privateWarning(o)
		}
	}
	return "", webhookSourceRelative, webhookWarnNoPublic
}

func (rt *Router) privateWarning(base string) string {
	if allowPrivateWebhookURL() || !urlIsPrivate(base) {
		return ""
	}
	return webhookWarnPrivate
}

func (rt *Router) gitSourceWebhookStatus(ctx context.Context, name string) webhookURLStatus {
	base, source, warning := rt.gitWebhookBase(ctx, true)
	return webhookURLStatus{URL: base + gitSourceWebhookPath(name), Source: source, Warning: warning}
}

type gitWebhookRegistrationResource struct {
	// State is registered, found (already there, no valid delivery yet), registering, missing (never attempted) or failed.
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	// MissingPermission names the provider permission to grant when the failure is a permission one.
	MissingPermission string     `json:"missing_permission,omitempty"`
	ChangedAt         *time.Time `json:"changed_at,omitempty"`
}

type gitPollStatusResource struct {
	Enabled       bool       `json:"enabled"`
	LastPolledAt  *time.Time `json:"last_polled_at,omitempty"`
	LastWebhookAt *time.Time `json:"last_webhook_at,omitempty"`
	LastSeenHead  string     `json:"last_seen_head,omitempty"`
	Error         string     `json:"error,omitempty"`
}

func timePtrUTC(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

// gitSourceResourceFor builds the wire resource with the webhook URL status,
// registration outcome and poll state filled in.
func (rt *Router) gitSourceResourceFor(ctx context.Context, g store.GitSource, hasToken bool, name string) gitSourceResource {
	st := rt.gitSourceWebhookStatus(ctx, name)
	res := toGitSourceResource(g, hasToken, st.URL)
	res.WebhookURLWarning, res.WebhookURLSource = st.Warning, st.Source
	res.WebhookSecretGraceUntil = formatGraceUntil(rt.webhookGraceUntil(ctx, name))
	res.Connection = rt.gitSourceConnectionState(ctx, g.ConnectionID)
	if rt.gitRel == nil {
		return res
	}
	rel, err := rt.gitRel.GetGitSourceReliability(ctx, name)
	if err != nil {
		rt.logger.Warn("api: load git source reliability failed", slog.String("name", name), slog.String("error", err.Error()))
		return res
	}
	if rel.WebhookState != "" {
		res.WebhookRegistration = &gitWebhookRegistrationResource{State: provenWebhookState(rel), Error: rel.WebhookError, MissingPermission: missingHookPermission(rel.WebhookError), ChangedAt: timePtrUTC(rel.WebhookChangedAt)}
	} else {
		res.WebhookRegistration = &gitWebhookRegistrationResource{State: gitWebhookStateMissing}
	}
	if rt.webhookRegistrationRunning(name) {
		res.WebhookRegistration = &gitWebhookRegistrationResource{State: gitWebhookStateRegistering}
	}
	res.Poll = &gitPollStatusResource{
		Enabled:      rt.gitPollConfig(ctx).Enabled && effectiveGitSourceTriggerMode(g.TriggerMode) != "release",
		LastPolledAt: timePtrUTC(rel.LastPolledAt), LastWebhookAt: timePtrUTC(rel.LastWebhookAt), LastSeenHead: rel.LastSeenHead, Error: rel.PollError,
	}
	return res
}

// provenWebhookState turns a found webhook into a registered one once a signed delivery arrived.
func provenWebhookState(rel store.GitSourceReliability) string {
	if rel.WebhookState == store.GitWebhookFound && rel.LastWebhookAt.After(rel.WebhookChangedAt) {
		return store.GitWebhookRegistered
	}
	return rel.WebhookState
}

func clipError(err error) string {
	msg := err.Error()
	if len(msg) > webhookErrorLimit {
		msg = msg[:webhookErrorLimit]
	}
	return msg
}

// recordWebhookRegistration stores the outcome of registering name's webhook
// so a failure stays visible on the source instead of only in one response.
func (rt *Router) recordWebhookRegistration(ctx context.Context, name string, regErr error) {
	if rt.gitRel == nil {
		return
	}
	state, msg := store.GitWebhookRegistered, ""
	if regErr != nil {
		state, msg = store.GitWebhookFailed, clipError(regErr)
	}
	rt.setWebhookState(ctx, name, state, msg)
}

func (rt *Router) setWebhookState(ctx context.Context, name, state, msg string) {
	if err := rt.gitRel.SetGitSourceWebhookState(ctx, name, state, msg, time.Now()); err != nil {
		rt.logger.Warn("api: record webhook registration failed", slog.String("name", name), slog.String("error", err.Error()))
	}
}

const (
	gitWebhookStateMissing = "missing"
	errHooksPermissionText = "this github app installation lacks the repository hooks permission; reinstall the app to grant it"
	// hooksPermissionName is the GitHub App permission to grant, as the app settings page labels it.
	hooksPermissionName = "Repository webhooks: Read and write"
)

func missingHookPermission(errText string) string {
	if strings.Contains(errText, "lacks the repository hooks permission") {
		return hooksPermissionName
	}
	for _, perm := range webhookPermissions {
		if strings.Contains(errText, webhookPermissionText(perm)) {
			return perm
		}
	}
	return ""
}

// repoWebhookLister is optional on the GitHub client so fakes without it keep compiling.
type repoWebhookLister interface {
	ListRepoWebhooks(ctx context.Context, instanceURL, token, owner, repo string) ([]githubapp.RepoWebhook, error)
}

// repoWebhookEventEnsurer is optional too; it finds the hook and resets its secret, state and events.
type repoWebhookEventEnsurer interface {
	EnsureRepoWebhookEvents(ctx context.Context, instanceURL, token, owner, repo, hookURL, secret string) (bool, error)
}

func (rt *Router) githubHookExists(ctx context.Context, instanceURL, token, owner, repo, hookURL, secret string) (bool, error) {
	if e, ok := rt.githubAppClient.(repoWebhookEventEnsurer); ok {
		return e.EnsureRepoWebhookEvents(ctx, instanceURL, token, owner, repo, hookURL, secret)
	}
	l, ok := rt.githubAppClient.(repoWebhookLister)
	if !ok {
		return false, nil
	}
	hooks, err := l.ListRepoWebhooks(ctx, instanceURL, token, owner, repo)
	if err != nil {
		return false, err
	}
	for _, h := range hooks {
		if h.Config.URL == hookURL {
			return true, nil
		}
	}
	return false, nil
}

var (
	errWebhookNoPublicURL = errors.New("set the public URL first: this control plane has no address a git host can reach")
	errWebhookNoProvider  = errors.New("no connected git provider matches this repository's host")
)

// registerGitSourceWebhook registers name's push webhook on the provider that
// hosts its repository, using the connected provider app.
func (rt *Router) registerGitSourceWebhook(ctx context.Context, name string, gs store.GitSource) error {
	st := rt.gitSourceWebhookStatus(ctx, name)
	if st.Warning != "" {
		return errWebhookNoPublicURL
	}
	return rt.registerGitSourceWebhookAt(ctx, name, gs, webhookURLBase(name, st.URL))
}

// registerGitSourceWebhookAt registers the webhook under base and drops the one left at an earlier base.
func (rt *Router) registerGitSourceWebhookAt(ctx context.Context, name string, gs store.GitSource, base string) error {
	if rt.gitSourceSecrets == nil {
		return errors.New("git sources are not configured on this control plane (no master key set)")
	}
	secret, err := rt.gitSourceSecrets.Resolve(ctx, store.GitSourceSecretsKey(name), gitSourceSecretKey)
	if err != nil {
		return fmt.Errorf("resolve webhook secret: %w", err)
	}
	host, path := repoHostAndPath(gs.RepoURL)
	if host == "" || path == "" {
		return fmt.Errorf("cannot read host and path from %q", maskRepoURL(gs.RepoURL))
	}
	if err := rt.createGitSourceHook(ctx, gs, host, path, base+gitSourceWebhookPath(name), secret); err != nil {
		return err
	}
	rt.settleWebhookBase(ctx, name, gs, base)
	return nil
}

func (rt *Router) createGitSourceHook(ctx context.Context, gs store.GitSource, host, path, hookURL, secret string) error {
	if !gs.AppAuth {
		return errWebhookNoProvider
	}
	if gs.ConnectionID != "" {
		return rt.registerHookOnConnection(ctx, gs, path, hookURL, secret)
	}
	if matched, err := rt.registerHookGitHub(ctx, host, path, hookURL, secret); matched {
		if err != nil {
			return fmt.Errorf("register webhook: %w", err)
		}
		return nil
	}
	for _, provider := range connectionGitProviders {
		if _, err := rt.gitConnForRepo(ctx, provider, gs.RepoURL, ""); err != nil {
			continue
		}
		return rt.registerHookOnProvider(ctx, provider, gs, path, hookURL, secret)
	}
	return errWebhookNoProvider
}

func repoHostAndPath(repoURL string) (host, path string) {
	r, err := reporef.Parse(repoURL)
	if err != nil {
		return azureRepoHostAndPath(repoURL)
	}
	return r.Host, r.Path()
}

func repoURLHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

type githubAppRepo struct{ instanceURL, token, owner, repo string }

// githubAppRepoFor mints access to the repository; matched is false when the GitHub App does not serve host.
func (rt *Router) githubAppRepoFor(ctx context.Context, host, path string) (r githubAppRepo, matched bool, err error) {
	if rt.githubAppSecrets == nil {
		return r, false, nil
	}
	conn, err := rt.githubApp.GetGitHubAppConnection(ctx)
	if err != nil || conn.InstallationID == nil {
		return r, false, nil
	}
	instance := conn.InstanceURL
	if instance == "" {
		instance = "https://github.com"
	}
	if repoURLHost(instance) != host {
		return r, false, nil
	}
	owner, repo, ok := strings.Cut(path, "/")
	if !ok {
		return r, false, nil
	}
	instanceURL, token, err := rt.mintGitHubAppInstallationTokenForOwner(ctx, owner)
	return githubAppRepo{instanceURL: instanceURL, token: token, owner: owner, repo: repo}, true, err
}

func (rt *Router) registerHookGitHub(ctx context.Context, host, path, hookURL, secret string) (bool, error) {
	r, matched, err := rt.githubAppRepoFor(ctx, host, path)
	if !matched || err != nil {
		return matched, err
	}
	exists, err := rt.githubHookExists(ctx, r.instanceURL, r.token, r.owner, r.repo, hookURL, secret)
	if err != nil {
		if errors.Is(err, githubapp.ErrPermissionDenied) {
			return true, errors.New(errHooksPermissionText)
		}
		return true, err
	}
	if exists {
		return true, nil
	}
	if err := rt.githubAppClient.CreateRepoWebhook(ctx, r.instanceURL, r.token, r.owner, r.repo, hookURL, secret); err != nil {
		if errors.Is(err, githubapp.ErrPermissionDenied) {
			return true, errors.New(errHooksPermissionText)
		}
		return true, err
	}
	return true, nil
}

// registerHookOnConnection registers the webhook through the connection the
// source recorded, so a repository picked from one account is never hooked
// with another account's token.
func (rt *Router) registerHookOnConnection(ctx context.Context, gs store.GitSource, path, hookURL, secret string) error {
	conn, err := rt.gitConns.GetGitConnection(ctx, gs.ConnectionID)
	if err != nil {
		return fmt.Errorf("the connection this source was picked from is gone; connect the account again: %w", err)
	}
	return rt.registerHookOnProvider(ctx, conn.Provider, gs, path, hookURL, secret)
}

func (rt *Router) registerHookOnProvider(ctx context.Context, provider string, gs store.GitSource, path, hookURL, secret string) error {
	t, err := rt.webhookTargetFor(ctx, provider, gs, path)
	if err != nil {
		return err
	}
	if err := t.adapter.webhook(ctx, t.conn, t.token, t.repo, hookURL, secret); err != nil {
		return fmt.Errorf("register webhook: %w", webhookPermissionError(t.adapter, err))
	}
	return nil
}

// gitlabProjectIDFor finds the numeric project id behind a namespaced path
// among the projects the connection can see.
func (rt *Router) gitlabProjectIDFor(ctx context.Context, conn store.GitConnection, path string) (string, error) {
	acct := rt.loadConnectionRepos(ctx, conn, false)
	if acct.Err != nil {
		return "", acct.Err
	}
	for _, r := range acct.Result.Repos {
		if strings.EqualFold(r.FullName, path) {
			return strconv.FormatInt(r.ProjectID, 10), nil
		}
	}
	return "", fmt.Errorf("project %q is not visible to the connected gitlab account", path)
}

// registerWebhookNow does nothing while a background registration of the same source runs.
func (rt *Router) registerWebhookNow(ctx context.Context, name string, gs store.GitSource) {
	release, ok := rt.claimWebhookRegistration(name)
	if !ok {
		return
	}
	defer func() {
		if again := release(); again {
			rt.autoRegisterWebhooks(ctx)
		}
	}()
	found, regErr := rt.adoptExistingWebhook(ctx, name, gs)
	if found {
		return
	}
	if regErr == nil {
		regErr = rt.registerGitSourceWebhook(ctx, name, gs)
	}
	rt.recordWebhookRegistration(ctx, name, regErr)
	if regErr != nil {
		rt.logger.Warn("api: re-register git source webhook failed", slog.String("name", name), slog.String("error", regErr.Error()))
	}
}

// adoptExistingWebhook records a hook the provider already has, so a repair never adds a second one.
// Only providers whose create path neither checks nor updates an existing hook; the rest look for themselves.
func (rt *Router) adoptExistingWebhook(ctx context.Context, name string, gs store.GitSource) (bool, error) {
	st := rt.gitSourceWebhookStatus(ctx, name)
	provider, ok := rt.webhookProvider(ctx, gs)
	if st.Warning != "" || !ok {
		return false, nil
	}
	switch provider {
	case gitProviderGitHub, gitProviderGitLab, gitProviderBitbucket, gitProviderBitbucketServer, gitProviderAzureDevOps:
	default:
		return false, nil
	}
	base := webhookURLBase(name, st.URL)
	exists, err := rt.webhookAlreadyExists(ctx, provider, gs, base+gitSourceWebhookPath(name))
	if err != nil || !exists {
		return false, err
	}
	if err := rt.ensureAdoptedHook(ctx, provider, name, gs, base+gitSourceWebhookPath(name)); err != nil {
		return false, err
	}
	rt.adoptWebhook(ctx, name, gs, base)
	// No delivery has proven it yet, so it is never recorded as registered.
	rt.setWebhookState(ctx, name, store.GitWebhookFound, "")
	return true, nil
}

// handleRegisterGitSourceWebhook handles POST /api/v1/apps/{name}/git-source/webhook/register:
// registers the webhook on the provider again and returns the source with the new outcome.
func (rt *Router) handleRegisterGitSourceWebhook(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ctx := withRequestOrigin(r.Context(), r)
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		writeError(w, http.StatusNotFound, "no git source is connected for this app")
		return
	}
	if err != nil {
		rt.internalError(w, "api: load git source for webhook registration failed", err, slog.String("name", name))
		return
	}
	rt.registerWebhookNow(ctx, name, *gs)
	hasToken, _ := rt.gitSourceSecrets.Exists(ctx, store.GitSourceSecretsKey(name), gitSourceTokenKey)
	writeJSON(w, http.StatusOK, rt.gitSourceResourceFor(ctx, *gs, hasToken, name))
}

// webhookPublicURLFix lets the operator set the dashboard URL that git
// webhook URLs are built from when no primary domain is configured.
func (rt *Router) webhookPublicURLFix() fixit.Fix {
	return fixit.Fix{
		ID: "settings.webhook_url.public", CheckID: "webhook_public_url", Subject: SubjectSettings, Kind: fixit.KindAuto,
		Title: "Set a public URL for git webhooks",
		Why:   "Git hosts call this control plane's webhook URL when you push. Without an address they can reach, pushes never arrive and nothing deploys.",
		Risk:  fixit.RiskSafe, Reversible: true, Needs: "root", NoStanding: true,
		Detect: func(ctx context.Context) (fixit.Applicability, error) {
			a := fixit.Applicability{Changes: []fixit.Change{}}
			sources, err := rt.gitSources.ListGitSources(ctx)
			if err != nil || len(sources) == 0 {
				a.Detail = "no git sources are connected"
				return a, err
			}
			base, src, warn := rt.gitWebhookBase(ctx, false)
			if warn == "" {
				a.Detail = "webhook URLs use " + base + " (" + src + ")"
				return a, nil
			}
			a.Failing = true
			a.Detail = "git webhook URLs point at an address a git host cannot reach"
			if base != "" {
				a.Detail += ": " + base
			}
			a.Param = &fixit.Param{Name: "url", Free: true, Options: []fixit.Option{}}
			a.Changes = []fixit.Change{{Label: "Save the public URL as the dashboard URL", Detail: "webhook URLs are built from it"}, {Label: "Passkeys move to that host", Detail: "ones registered on another host must be added again"}}
			return a, nil
		},
		Run: func(ctx context.Context, in fixit.Input) error {
			u, err := normalizeDashboardURL(in.Params["url"])
			if err != nil {
				return err
			}
			if u == "" {
				return errors.New("a public URL is required")
			}
			if urlIsPrivate(u) && !allowPrivateWebhookURL() {
				return fmt.Errorf("%s is not reachable from a git host; use a public hostname, or set %s=true to allow it", u, envGitWebhookAllowPrivate)
			}
			if err := rt.setDashboardURLFromFix(ctx, u, in.Params); err != nil {
				return fmt.Errorf("save dashboard url: %w", err)
			}
			rt.autoRegisterWebhooks(ctx)
			return nil
		},
	}
}
