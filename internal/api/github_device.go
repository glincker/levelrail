package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/repolist"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Quick connect: sign in to a shared public GitHub App with the device flow.
// The accounts are ordinary "github" git connections with no client secret.

const (
	githubDeviceHost = "github.com"
	githubDeviceURL  = "https://" + githubDeviceHost
	// slow_down asks for this much longer between polls (OAuth device grant).
	deviceSlowDownStep = 5 * time.Second

	githubConnectPending   = "pending"
	githubConnectConnected = "connected"
	githubConnectExpired   = "expired"
	githubConnectDenied    = "denied"

	errGitHubConnectOff = "quick connect is not configured: set " + runtimesettings.KeyGitHubSharedClientID
)

// errSignInRefresh marks any failed refresh of a sign in token: only signing in again fixes it.
var errSignInRefresh = errors.New("sign in refresh failed")

// A token GitHub issued without an expiry is recorded as good until then.
var githubNoExpiry = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

// GitHubUserClient is the surface internal/api needs for user access tokens.
type GitHubUserClient interface {
	RequestDeviceCode(ctx context.Context, clientID string) (githubapp.DeviceCode, error)
	PollDeviceToken(ctx context.Context, clientID, deviceCode string) (githubapp.UserToken, error)
	RefreshUserToken(ctx context.Context, clientID, refreshToken string) (githubapp.UserToken, error)
	CurrentUser(ctx context.Context, instanceURL, token string) (githubapp.User, error)
	ListUserRepos(ctx context.Context, instanceURL, token string, opts gitprovider.ListOptions) ([]githubapp.UserRepo, bool, error)
	GetRepo(ctx context.Context, instanceURL, token, owner, repo string) (githubapp.Repo, error)
	ListBranches(ctx context.Context, instanceURL, token, owner, repo string) ([]githubapp.Branch, error)
	CreateRepoWebhook(ctx context.Context, instanceURL, token, owner, repo, hookURL, secret string) error
}

type githubDeviceFlow struct {
	clientID   string
	deviceCode string
	createdBy  string
	expires    time.Time
	nextPoll   time.Time
	interval   time.Duration
	lifetime   time.Duration
	// token is held until it is saved: GitHub issues it only once.
	token *githubapp.UserToken
}

// githubDeviceFlows holds started sign ins in memory; the device code never leaves the server.
type githubDeviceFlows struct {
	mu    sync.Mutex
	flows map[string]githubDeviceFlow
}

func (f *githubDeviceFlows) add(id string, flow githubDeviceFlow, now time.Time) {
	// ref: 004018e60716
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.flows == nil {
		f.flows = map[string]githubDeviceFlow{}
	}
	for k, v := range f.flows {
		if now.After(v.expires) {
			delete(f.flows, k)
		}
	}
	f.flows[id] = flow
}

// claim returns the flow and whether GitHub may be asked now; it books the
// next slot so concurrent polls cannot hit GitHub early.
func (f *githubDeviceFlows) claim(id string, now time.Time) (flow githubDeviceFlow, due, ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	flow, ok = f.flows[id]
	if !ok {
		return flow, false, false
	}
	if now.Before(flow.nextPoll) {
		return flow, false, true
	}
	flow.nextPoll = now.Add(flow.interval)
	f.flows[id] = flow
	return flow, true, true
}

func (f *githubDeviceFlows) slowDown(id string, now time.Time) time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	flow := f.flows[id]
	flow.interval += deviceSlowDownStep
	flow.nextPoll = now.Add(flow.interval)
	f.flows[id] = flow
	return flow.interval
}

// hold keeps an issued token on the flow, with a fresh window to save it.
func (f *githubDeviceFlows) hold(id string, token githubapp.UserToken, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if flow, ok := f.flows[id]; ok {
		flow.token, flow.expires = &token, now.Add(flow.lifetime)
		f.flows[id] = flow
	}
}

func (f *githubDeviceFlows) drop(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.flows, id)
}

type githubConnectStatusResource struct {
	// Available is false while no shared client id is set; the option stays hidden.
	Available   bool                    `json:"available"`
	InstallURL  string                  `json:"install_url,omitempty"`
	Connections []gitConnectionResource `json:"connections"`
}

type githubConnectStartResource struct {
	FlowID          string `json:"flow_id"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

type githubConnectPollRequest struct {
	FlowID string `json:"flow_id"`
}

type githubConnectPollResource struct {
	Status     string                 `json:"status"`
	Interval   int                    `json:"interval,omitempty"`
	Connection *gitConnectionResource `json:"connection,omitempty"`
}

func (rt *Router) githubSharedClientID(ctx context.Context) string {
	return strings.TrimSpace(rt.runtimeSettings.String(ctx, runtimesettings.KeyGitHubSharedClientID))
}

// handleGitHubConnectStatus reports whether quick connect is offered and who is signed in.
func (rt *Router) handleGitHubConnectStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	res := githubConnectStatusResource{Available: rt.gitConnSecrets != nil && rt.githubSharedClientID(ctx) != "", Connections: []gitConnectionResource{}}
	if slug := strings.TrimSpace(rt.runtimeSettings.String(ctx, runtimesettings.KeyGitHubSharedAppSlug)); res.Available && slug != "" {
		res.InstallURL = githubDeviceURL + "/apps/" + slug + "/installations/new"
	}
	conns, err := rt.gitConns.ListGitConnections(ctx, gitProviderGitHub)
	if err != nil {
		rt.internalError(w, "api: list github quick connections failed", err)
		return
	}
	for _, c := range conns {
		res.Connections = append(res.Connections, rt.gitConnectionResourceFor(ctx, c))
	}
	writeJSON(w, http.StatusOK, res)
}

// handleGitHubConnectStart starts a GitHub sign in and returns the code to type on GitHub.
func (rt *Router) handleGitHubConnectStart(w http.ResponseWriter, r *http.Request) {
	if rt.gitConnSecrets == nil {
		writeError(w, http.StatusNotImplemented, errGitMasterKeyRequired)
		return
	}
	ctx := r.Context()
	clientID := rt.githubSharedClientID(ctx)
	if clientID == "" {
		writeError(w, http.StatusConflict, errGitHubConnectOff)
		return
	}
	code, err := rt.githubUser.RequestDeviceCode(ctx, clientID)
	if err != nil {
		rt.logger.Error("api: start github device flow failed", slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "GitHub did not start the sign in; check the client ID and that device flow is enabled on the App")
		return
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		rt.internalError(w, "api: generate github device flow id failed", err)
		return
	}
	id := hex.EncodeToString(raw)
	now := time.Now()
	flow := githubDeviceFlow{
		clientID: clientID, deviceCode: code.DeviceCode,
		lifetime: time.Duration(code.ExpiresIn) * time.Second,
		expires:  now.Add(time.Duration(code.ExpiresIn) * time.Second), interval: time.Duration(code.Interval) * time.Second,
	}
	flow.nextPoll = now.Add(flow.interval)
	if _, _, name, ok := rt.currentActor(r); ok {
		flow.createdBy = name
	}
	rt.githubDeviceFlows.add(id, flow, now)
	writeJSON(w, http.StatusOK, githubConnectStartResource{
		FlowID: id, UserCode: code.UserCode, VerificationURI: code.VerificationURI, ExpiresIn: code.ExpiresIn, Interval: code.Interval,
	})
}

// handleGitHubConnectPoll checks a started sign in, asking GitHub at most once per interval.
func (rt *Router) handleGitHubConnectPoll(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[githubConnectPollRequest](w, r, 1<<12, decodeMessage("flow_id is required"))
	if !ok {
		return
	}
	if req.FlowID == "" {
		writeError(w, http.StatusBadRequest, "flow_id is required")
		return
	}
	if rt.gitConnSecrets == nil {
		writeError(w, http.StatusNotImplemented, errGitMasterKeyRequired)
		return
	}
	ctx := r.Context()
	now := time.Now()
	flow, due, ok := rt.githubDeviceFlows.claim(req.FlowID, now)
	if !ok {
		writeError(w, http.StatusNotFound, "no such sign in, start again")
		return
	}
	if now.After(flow.expires) {
		rt.githubDeviceFlows.drop(req.FlowID)
		writeJSON(w, http.StatusOK, githubConnectPollResource{Status: githubConnectExpired})
		return
	}
	pending := githubConnectPollResource{Status: githubConnectPending, Interval: int(flow.interval / time.Second)}
	if !due {
		writeJSON(w, http.StatusOK, pending)
		return
	}
	if flow.token != nil {
		rt.finishGitHubConnect(w, r, req.FlowID, flow, *flow.token)
		return
	}
	token, err := rt.githubUser.PollDeviceToken(ctx, flow.clientID, flow.deviceCode)
	switch {
	case errors.Is(err, githubapp.ErrAuthorizationPending):
		writeJSON(w, http.StatusOK, pending)
	case errors.Is(err, githubapp.ErrSlowDown):
		pending.Interval = int(rt.githubDeviceFlows.slowDown(req.FlowID, now) / time.Second)
		writeJSON(w, http.StatusOK, pending)
	case errors.Is(err, githubapp.ErrDeviceCodeExpired), errors.Is(err, githubapp.ErrAccessDenied):
		rt.githubDeviceFlows.drop(req.FlowID)
		status := githubConnectExpired
		if errors.Is(err, githubapp.ErrAccessDenied) {
			status = githubConnectDenied
		}
		writeJSON(w, http.StatusOK, githubConnectPollResource{Status: status})
	case err != nil:
		rt.logger.Error("api: poll github device flow failed", slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "GitHub did not answer the sign in check")
	default:
		rt.githubDeviceFlows.hold(req.FlowID, token, now)
		rt.finishGitHubConnect(w, r, req.FlowID, flow, token)
	}
}

// finishGitHubConnect saves the issued token. A failed save answers pending so
// the next poll retries it.
func (rt *Router) finishGitHubConnect(w http.ResponseWriter, r *http.Request, flowID string, flow githubDeviceFlow, token githubapp.UserToken) {
	ctx := r.Context()
	conn, err := rt.saveGitHubDeviceConnection(ctx, flow, token)
	if err != nil {
		rt.logger.Error("api: save github quick connection failed, will retry", slog.String("error", err.Error()))
		writeJSON(w, http.StatusOK, githubConnectPollResource{Status: githubConnectPending, Interval: int(flow.interval / time.Second)})
		return
	}
	rt.githubDeviceFlows.drop(flowID)
	rt.auditGitConn(ctx, r, "git_connection.authorized", conn.ID)
	rt.invalidateGitRepoCache(ctx, gitRepoCacheKey(gitProviderGitHub, conn.ID))
	rt.markGitConnOK(ctx, conn.ID)
	res := rt.gitConnectionResourceFor(ctx, conn)
	writeJSON(w, http.StatusOK, githubConnectPollResource{Status: githubConnectConnected, Connection: &res})
}

// saveGitHubDeviceConnection stores the tokens on the account's existing
// connection, or on a new one.
func (rt *Router) saveGitHubDeviceConnection(ctx context.Context, flow githubDeviceFlow, token githubapp.UserToken) (store.GitConnection, error) {
	user, err := rt.githubUser.CurrentUser(ctx, githubDeviceURL, token.AccessToken)
	if err != nil {
		return store.GitConnection{}, fmt.Errorf("look up github user: %w", err)
	}
	acct := gitAccountInfo{ID: strconv.FormatInt(user.ID, 10), Login: user.Login}
	// One find-or-create at a time per account, or two sign ins make two connections.
	defer rt.gitOAuthLocks.lock("github-account:" + acct.ID)()
	conn, found, err := rt.gitConns.FindGitConnectionByAccount(ctx, gitProviderGitHub, githubDeviceHost, acct.ID, flow.clientID, "")
	if err != nil {
		return store.GitConnection{}, fmt.Errorf("find github connection: %w", err)
	}
	if !found {
		id, err := store.NewGitConnectionID()
		if err != nil {
			return store.GitConnection{}, fmt.Errorf("generate connection id: %w", err)
		}
		conn = store.GitConnection{
			ID: id, Provider: gitProviderGitHub, Label: gitConnDefaultLabel(gitProviderGitHub, githubDeviceHost, ""), Host: githubDeviceHost,
			InstanceURL: githubDeviceURL, ClientID: flow.clientID, SecretsKey: store.GitConnectionSecretsKey(id),
			CreatedBy: flow.createdBy, CreatedAt: time.Now().UTC().Format(time.RFC3339),
		}
		if err := rt.gitConns.CreateGitConnection(ctx, conn); err != nil {
			return store.GitConnection{}, fmt.Errorf("create github connection: %w", err)
		}
	}
	if err := rt.saveGitTokens(ctx, conn, githubUserTokens(token)); err != nil {
		return store.GitConnection{}, err
	}
	rt.recordGitAccount(ctx, rt.githubDeviceAdapter(), &conn, acct)
	if !found {
		if _, err := rt.gitConns.RelinkOrphanedGitSources(ctx, conn.Host, conn.ID); err != nil {
			rt.logger.Warn("api: relink orphaned git sources failed", slog.String("connection", conn.ID), slog.String("error", err.Error()))
		}
	}
	saved, err := rt.gitConns.GetGitConnection(ctx, conn.ID)
	if err != nil {
		return store.GitConnection{}, fmt.Errorf("reload github connection: %w", err)
	}
	return saved, nil
}

func githubUserTokens(t githubapp.UserToken) gitOAuthTokens {
	expires := t.ExpiresAt
	if expires.IsZero() {
		expires = githubNoExpiry
	}
	return gitOAuthTokens{Access: t.AccessToken, Refresh: t.RefreshToken, Expires: expires}
}

// gitClientSecret is empty for public clients, which refresh without one.
func (rt *Router) gitClientSecret(ctx context.Context, adapter gitProviderAdapter, conn store.GitConnection) (string, error) {
	if adapter.publicClient {
		return "", nil
	}
	secret, err := rt.gitConnSecrets.Resolve(ctx, conn.SecretsKey, adapter.secretKey)
	if err != nil {
		return "", fmt.Errorf("resolve client secret: %w", err)
	}
	return secret, nil
}

func splitGitHubRepo(repo string) (owner, name string, err error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", "", fmt.Errorf("repo must be owner/name: %q", repo)
	}
	return owner, name, nil
}

func (rt *Router) githubDeviceAdapter() gitProviderAdapter {
	c := rt.githubUser
	return gitProviderAdapter{
		provider: gitProviderGitHub, label: "GitHub", publicClient: true,
		revokeNote: "Revoke it yourself on GitHub under Settings, Applications, Authorized GitHub Apps.",
		refresh: func(ctx context.Context, conn store.GitConnection, _, refresh string) (gitOAuthTokens, error) {
			t, err := c.RefreshUserToken(ctx, conn.ClientID, refresh)
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return gitOAuthTokens{}, err
				}
				return gitOAuthTokens{}, fmt.Errorf("%w: %w", errSignInRefresh, err)
			}
			return githubUserTokens(t), nil
		},
		account: func(ctx context.Context, conn store.GitConnection, token string) (gitAccountInfo, error) {
			u, err := c.CurrentUser(ctx, conn.InstanceURL, token)
			return gitAccountInfo{ID: strconv.FormatInt(u.ID, 10), Login: u.Login}, err
		},
		lookup: func(ctx context.Context, conn store.GitConnection, token, repo string) (gitRepoInfo, error) {
			owner, name, err := splitGitHubRepo(repo)
			if err != nil {
				return gitRepoInfo{}, err
			}
			r, err := c.GetRepo(ctx, conn.InstanceURL, token, owner, name)
			return gitRepoInfo{CloneURL: conn.InstanceURL + "/" + r.FullName + ".git", DefaultBranch: r.DefaultBranch}, err
		},
		branches: func(ctx context.Context, conn store.GitConnection, token, repo string) ([]gitBranchInfo, error) {
			owner, name, err := splitGitHubRepo(repo)
			if err != nil {
				return nil, err
			}
			bs, err := c.ListBranches(ctx, conn.InstanceURL, token, owner, name)
			out := make([]gitBranchInfo, 0, len(bs))
			for _, b := range bs {
				out = append(out, gitBranchInfo{Name: b.Name, CommitSHA: b.CommitSHA})
			}
			return out, err
		},
		webhook: func(ctx context.Context, conn store.GitConnection, token, repo, hookURL, secret string) error {
			owner, name, err := splitGitHubRepo(repo)
			if err != nil {
				return err
			}
			if e, ok := c.(repoWebhookEventEnsurer); ok {
				if found, err := e.EnsureRepoWebhookEvents(ctx, conn.InstanceURL, token, owner, name, hookURL, secret); err != nil || found {
					return err
				}
			}
			return c.CreateRepoWebhook(ctx, conn.InstanceURL, token, owner, name, hookURL, secret)
		},
		hookExists: func(ctx context.Context, conn store.GitConnection, token, repo, hookURL string) (bool, error) {
			l, ok := c.(repoWebhookLister)
			if !ok {
				return false, errWebhookLookupUnsupported
			}
			owner, name, err := splitGitHubRepo(repo)
			if err != nil {
				return false, err
			}
			hooks, err := l.ListRepoWebhooks(ctx, conn.InstanceURL, token, owner, name)
			return slices.ContainsFunc(hooks, func(h githubapp.RepoWebhook) bool { return h.Config.URL == hookURL }), err
		},
		deleteWebhook: func(ctx context.Context, conn store.GitConnection, token, repo, hookURL string) error {
			owner, name, err := splitGitHubRepo(repo)
			if err != nil {
				return err
			}
			return deleteGitHubHook(ctx, c, conn.InstanceURL, token, owner, name, hookURL)
		},
	}
}

func (rt *Router) githubDeviceRepos(ctx context.Context, conn store.GitConnection, token string) ([]repolist.Repo, gitprovider.ListResult, error) {
	list, truncated, err := rt.githubUser.ListUserRepos(ctx, conn.InstanceURL, token, rt.repoListOptions())
	out := make([]repolist.Repo, 0, len(list))
	for _, r := range list {
		out = append(out, repolist.Repo{
			Key: r.FullName, FullName: r.FullName, Name: r.Name, Owner: r.OwnerLogin, Private: r.Private,
			Archived: r.Archived, Fork: r.Fork, DefaultBranch: r.DefaultBranch,
			CloneURL: conn.InstanceURL + "/" + r.FullName + ".git", WebURL: r.HTMLURL,
			Language: r.Language, PushedAt: r.PushedAt, AccountType: r.AccountType,
		})
	}
	return out, gitprovider.ListResult{Truncated: truncated}, err
}

// loadListRepos is loadGitRepos plus, for GitHub, the quick connect accounts.
// The App's own repository list stays what it was.
func (rt *Router) loadListRepos(ctx context.Context, provider string, refresh bool) ([]repoListAccount, error) {
	var got []repoListAccount
	var err error
	if provider != gitProviderGitHub || rt.githubAppSecrets != nil {
		got, err = rt.loadGitRepos(ctx, provider, refresh)
	}
	if provider != gitProviderGitHub || rt.gitConnSecrets == nil || !gitHubAppTokenAllowed(ctx) {
		return got, err
	}
	conns, listErr := rt.gitConns.ListGitConnections(ctx, gitProviderGitHub)
	if listErr != nil || len(conns) == 0 {
		return got, err
	}
	var connErr *repoListConnError
	if err != nil && !errors.As(err, &connErr) {
		return nil, err
	}
	for _, c := range conns {
		got = append(got, rt.loadConnectionRepos(ctx, c, refresh))
	}
	return got, nil
}

// githubDeviceForge reports statuses through the quick connect account the
// source records. No host match, and never for a team scoped source.
func (rt *Router) githubDeviceForge(ctx context.Context, gs *store.GitSource) (*forge, bool) {
	client, ok := rt.githubUser.(githubForgeClient)
	if !ok || gs.ConnectionID == "" || !connectionForgeAllowed(ctx, gs) {
		return nil, false
	}
	conn, token, err := rt.gitTokenForRepo(ctx, gitProviderGitHub, gs.RepoURL, gs.ConnectionID)
	if err != nil {
		return nil, false
	}
	owner, name, ok := githubOwnerRepoFromURL(gs.RepoURL, conn.InstanceURL)
	if !ok {
		return nil, false
	}
	return &forge{kind: forgeGitHub, instanceURL: conn.InstanceURL, token: token, repo: owner + "/" + name, github: client}, true
}
