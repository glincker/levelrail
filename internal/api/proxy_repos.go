package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/glincker/levelrail/internal/proxyrepo"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/store"
)

const (
	auditProxyRepoCreate = "proxy_repo.connected"
	auditProxyRepoDelete = "proxy_repo.disconnected"
	auditProxyRepoCheck  = "proxy_repo.checked"
	proxyReleaseListMax  = 100
)

// proxyRepoStore is the config repository slice of the store; nil disables the routes.
type proxyRepoStore interface {
	proxyrepo.Store
	InsertProxyRepo(ctx context.Context, r proxyrepo.Repo) error
	GetProxyRepo(ctx context.Context, idOrName string) (proxyrepo.Repo, bool, error)
	ListProxyRepos(ctx context.Context) ([]proxyrepo.Repo, error)
	DeleteProxyRepo(ctx context.Context, id string) error
	ListProxyReleases(ctx context.Context, repoID string, limit int) ([]proxyrepo.Release, error)
	ClaimProxyDelivery(ctx context.Context, repoID, deliveryID string, now, forgetBefore time.Time) (bool, error)
}

// proxyRepoStates holds one service per router, kept off the Router struct.
var proxyRepoStates sync.Map

type proxyRepoState struct {
	store   proxyRepoStore
	service *proxyrepo.Service
	// wg counts the checks still running. root ends them at shutdown, and closed
	// (under mu) refuses a new one once shutdown waits.
	wg     sync.WaitGroup
	mu     sync.Mutex
	closed bool
	root   context.Context
	stop   context.CancelFunc
}

var (
	errProxyRepoGone     = errors.New("proxy repository not found")
	errProxyRepoShutdown = errors.New("the control plane is shutting down")
)

// enter counts one unit of background work until leave is called. It reports
// false once shutdown began.
func (st *proxyRepoState) enter() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.closed {
		return false
	}
	st.wg.Add(1)
	return true
}

// proxyCheckSlot is a reserved check: the repository as it is now, and a context
// that outlives the request but not the control plane.
type proxyCheckSlot struct {
	ctx  context.Context
	repo proxyrepo.Repo
	done func()
}

// reserveCheck is the only way to start a check. The repository is read again
// under the reservation, so the cooldown sees a check that has just finished.
func (st *proxyRepoState) reserveCheck(ctx context.Context, repoID string) (*proxyCheckSlot, error) {
	if !st.enter() {
		return nil, errProxyRepoShutdown
	}
	release, err := st.service.Reserve(ctx, repoID)
	if err != nil {
		st.wg.Done()
		return nil, err
	}
	run, cancel := context.WithCancel(context.WithoutCancel(ctx))
	unlink := context.AfterFunc(st.root, cancel)
	done := func() {
		unlink()
		cancel()
		release()
		st.wg.Done()
	}
	repo, found, err := st.store.GetProxyRepo(ctx, repoID)
	if err == nil && (!found || repo.ID != repoID) {
		err = errProxyRepoGone
	}
	if err != nil {
		done()
		return nil, err
	}
	return &proxyCheckSlot{ctx: run, repo: repo, done: done}, nil
}

func (rt *Router) proxyRepos() *proxyRepoState {
	// ref: 8b96def8ba7d
	if v, ok := proxyRepoStates.Load(rt); ok {
		return v.(*proxyRepoState)
	}
	st := &proxyRepoState{}
	st.root, st.stop = context.WithCancel(context.Background())
	s, ok := rt.apps.(proxyRepoStore)
	if !ok {
		s, ok = rt.policies.(proxyRepoStore)
	}
	if ok {
		st.store = s
		st.service = &proxyrepo.Service{
			Store: s, Fetch: rt.proxyRepoFetch, Settings: rt.proxyRepoSettings, NewID: newProxyID,
			Runtime: func() proxyrepo.Runtime {
				if d, ok := rt.localDockerRuntime(); ok {
					return d
				}
				return nil
			},
		}
	}
	v, _ := proxyRepoStates.LoadOrStore(rt, st)
	return v.(*proxyRepoState)
}

func newProxyID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand never fails on supported platforms
	return hex.EncodeToString(b)
}

func (rt *Router) proxyRepoInt(ctx context.Context, key string, fallback int) int {
	if rt.runtimeSettings == nil {
		return fallback
	}
	return rt.runtimeSettings.Int(ctx, key)
}

func (rt *Router) proxyRepoString(ctx context.Context, key, fallback string) string {
	if rt.runtimeSettings == nil {
		return fallback
	}
	return rt.runtimeSettings.String(ctx, key)
}

func (rt *Router) proxyRepoSettings(ctx context.Context) proxyrepo.Settings {
	return proxyrepo.Settings{
		Tree: proxyrepo.TreeLimits{
			MaxFiles: rt.proxyRepoInt(ctx, runtimesettings.KeyProxyRepoMaxFiles, 200),
			MaxBytes: int64(rt.proxyRepoInt(ctx, runtimesettings.KeyProxyRepoMaxKB, 2048)) << 10,
		},
		Check: proxyrepo.CheckConfig{
			Images: map[proxyrepo.Engine]string{
				proxyrepo.EngineNginx:   rt.proxyRepoString(ctx, runtimesettings.KeyProxyCheckImageNginx, "nginx:1.27-alpine"),
				proxyrepo.EngineHAProxy: rt.proxyRepoString(ctx, runtimesettings.KeyProxyCheckImageHAProxy, "haproxy:3.0-alpine"),
			},
			MemoryBytes: int64(rt.proxyRepoInt(ctx, runtimesettings.KeyProxyCheckMemoryMB, 256)) << 20,
			NanoCPUs:    int64(rt.proxyRepoInt(ctx, runtimesettings.KeyProxyCheckCPUMillis, 1000)) * 1e6,
			Timeout:     time.Duration(rt.proxyRepoInt(ctx, runtimesettings.KeyProxyCheckTimeoutSecs, 60)) * time.Second,
		},
		Keep: rt.proxyRepoInt(ctx, runtimesettings.KeyProxyReleasesKeep, 50),

		MaxParallel: rt.proxyRepoInt(ctx, runtimesettings.KeyProxyRepoMaxParallel, 2),
	}
}

// proxyRepoFetch uses only the connection saved on the repository, and only
// while the address is still on that connection's host.
func (rt *Router) proxyRepoFetch(ctx context.Context, repo proxyrepo.Repo) (proxyrepo.Checkout, error) {
	if rt.sourceCache == nil {
		return proxyrepo.Checkout{}, errors.New("git fetches are not configured")
	}
	token := ""
	if repo.ConnectionID != "" {
		if rt.gitConns == nil {
			return proxyrepo.Checkout{}, proxyrepo.ErrCredential
		}
		conn, t, err := rt.gitConnToken(ctx, repo.ConnectionID)
		if err != nil || !onConnectionHost(repo.RepoURL, conn) {
			return proxyrepo.Checkout{}, proxyrepo.ErrCredential
		}
		token = t
	}
	set := rt.proxyRepoSettings(ctx)
	fctx := sourcecache.WithScope(ctx, "proxyrepo:"+repo.ID)
	fctx = sourcecache.WithMaxMirrorBytes(fctx, int64(rt.proxyRepoInt(ctx, runtimesettings.KeyStackSyncMaxRepoMB, 50))<<20)
	// The tree reader refuses links, so it has to see them.
	fctx = sourcecache.WithKeptSymlinks(fctx)
	fctx, cancel := context.WithTimeout(fctx, set.Check.Timeout+time.Duration(rt.proxyRepoInt(ctx, runtimesettings.KeyStackSyncFetchTimeout, 120))*time.Second)
	defer cancel()
	dir, commit, cleanup, err := rt.gitCheckout(fctx, repo.RepoURL, repo.Branch, token)
	if err != nil {
		return proxyrepo.Checkout{}, proxyFetchError(err)
	}
	return proxyrepo.Checkout{Dir: dir, Commit: commit, Cleanup: cleanup}, nil
}

// proxyFetchError names the part of the setup a failed fetch points at.
func proxyFetchError(err error) error {
	var kind error
	switch {
	case errors.Is(err, sourcecache.ErrCommitNotFound):
		kind = proxyrepo.ErrBranchNotFound
	case errors.Is(err, transport.ErrAuthenticationRequired), errors.Is(err, transport.ErrAuthorizationFailed):
		kind = proxyrepo.ErrAccessDenied
	case errors.Is(err, transport.ErrRepositoryNotFound):
		kind = proxyrepo.ErrRepoNotFound
	default:
		return err
	}
	return fmt.Errorf("%w: %w", kind, err)
}

// syncProxyRepo checks the branch head and posts a commit status for a new release.
func (rt *Router) syncProxyRepo(ctx context.Context, repo proxyrepo.Repo, trigger string, push proxyrepo.Push) (proxyrepo.Release, error) {
	rel, isNew, err := rt.proxyRepos().service.Sync(ctx, repo, trigger, push)
	if isNew {
		rt.reportProxyRelease(ctx, repo, rel)
	}
	if err != nil {
		// A fetch error can carry the address the host answered with: code only.
		rt.logger.Warn("api: proxy repository check failed", slog.String("repo", repo.Name), slog.Bool("credential", errors.Is(err, proxyrepo.ErrCredential)))
	}
	return rel, err
}

type proxyRepoView struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	RepoURL       string            `json:"repo_url"`
	Branch        string            `json:"branch"`
	Path          string            `json:"path"`
	Engine        string            `json:"engine"`
	Target        string            `json:"target"`
	ConnectionID  string            `json:"connection_id"`
	Mode          string            `json:"mode"`
	Enabled       bool              `json:"enabled"`
	CreatedBy     string            `json:"created_by"`
	CreatedAt     time.Time         `json:"created_at"`
	LastCheckedAt *time.Time        `json:"last_checked_at,omitempty"`
	LastError     string            `json:"last_error"`
	LastCommit    string            `json:"last_commit"`
	Latest        *proxyReleaseView `json:"latest,omitempty"`
}

type proxyReleaseView struct {
	ID        string              `json:"id"`
	Commit    string              `json:"commit"`
	Author    string              `json:"author"`
	Trigger   string              `json:"trigger"`
	State     string              `json:"state"`
	Verdict   string              `json:"verdict"`
	FileHash  string              `json:"file_hash"`
	Image     string              `json:"image"`
	Findings  []proxyrepo.Finding `json:"findings"`
	Output    string              `json:"output"`
	CreatedAt time.Time           `json:"created_at"`
}

func toProxyReleaseView(r proxyrepo.Release) proxyReleaseView {
	findings := r.Findings
	if findings == nil {
		findings = []proxyrepo.Finding{}
	}
	return proxyReleaseView{
		ID: r.ID, Commit: r.Commit, Author: r.Author, Trigger: r.Trigger, State: r.State, Verdict: string(r.Verdict),
		FileHash: r.FileHash, Image: r.Image, Findings: findings, Output: r.Output, CreatedAt: r.CreatedAt,
	}
}

func (rt *Router) proxyRepoView(ctx context.Context, st *proxyRepoState, r proxyrepo.Repo) (proxyRepoView, error) {
	v := proxyRepoView{
		ID: r.ID, Name: r.Name, RepoURL: r.RepoURL, Branch: r.Branch, Path: r.Path, Engine: string(r.Engine), Target: r.Target,
		ConnectionID: r.ConnectionID, Mode: r.Mode, Enabled: r.Enabled, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt,
		LastError: r.LastError, LastCommit: r.LastCommit,
	}
	if !r.LastCheckedAt.IsZero() {
		v.LastCheckedAt = &r.LastCheckedAt
	}
	latest, found, err := st.store.LatestProxyRelease(ctx, r.ID)
	if found {
		lv := toProxyReleaseView(latest)
		v.Latest = &lv
	}
	return v, err
}

// proxyRepoResourceFromPath scopes the named routes to one repository.
func proxyRepoResourceFromPath(r *http.Request) string { return "proxy-repo:" + r.PathValue("name") }

func (rt *Router) proxyRepoAvailable(w http.ResponseWriter) (*proxyRepoState, bool) {
	st := rt.proxyRepos()
	if st.store == nil {
		writeError(w, http.StatusNotImplemented, "proxy repositories need the control plane database")
		return nil, false
	}
	return st, true
}

func (rt *Router) proxyRepoTarget(w http.ResponseWriter, r *http.Request) (*proxyRepoState, proxyrepo.Repo, bool) {
	st, ok := rt.proxyRepoAvailable(w)
	if !ok {
		return nil, proxyrepo.Repo{}, false
	}
	repo, found, err := st.store.GetProxyRepo(r.Context(), r.PathValue("name"))
	if err != nil {
		rt.internalError(w, "api: load proxy repository failed", err)
		return nil, proxyrepo.Repo{}, false
	}
	if !found {
		writeError(w, http.StatusNotFound, "proxy repository not found")
		return nil, proxyrepo.Repo{}, false
	}
	return st, repo, true
}

func (rt *Router) handleListProxyRepos(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.proxyRepoAvailable(w)
	if !ok {
		return
	}
	repos, err := st.store.ListProxyRepos(r.Context())
	if err != nil {
		rt.internalError(w, "api: list proxy repositories failed", err)
		return
	}
	out := make([]proxyRepoView, 0, len(repos))
	for _, repo := range repos {
		v, err := rt.proxyRepoView(r.Context(), st, repo)
		if err != nil {
			rt.internalError(w, "api: read proxy release failed", err)
			return
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleGetProxyRepo(w http.ResponseWriter, r *http.Request) {
	st, repo, ok := rt.proxyRepoTarget(w, r)
	if !ok {
		return
	}
	v, err := rt.proxyRepoView(r.Context(), st, repo)
	if err != nil {
		rt.internalError(w, "api: read proxy release failed", err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

type proxyRepoCreateRequest struct {
	Name         string `json:"name"`
	RepoURL      string `json:"repo_url"`
	Branch       string `json:"branch"`
	Path         string `json:"path"`
	Engine       string `json:"engine"`
	Target       string `json:"target"`
	ConnectionID string `json:"connection_id"`
}

func (rt *Router) handleCreateProxyRepo(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.proxyRepoAvailable(w)
	if !ok {
		return
	}
	var req proxyRepoCreateRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	now := time.Now().UTC()
	repo := proxyrepo.Repo{
		ID: newProxyID(), Name: req.Name, RepoURL: req.RepoURL, Branch: req.Branch, Path: req.Path, Engine: proxyrepo.Engine(req.Engine),
		Target: req.Target, ConnectionID: req.ConnectionID, Enabled: true, CreatedAt: now, UpdatedAt: now,
	}
	if err := proxyrepo.Validate(&repo); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !rt.authorizeSourceConnection(w, r, repo.ConnectionID, repo.RepoURL) {
		return
	}
	caller := rt.stackCaller(r)
	repo.CreatedBy = caller.name
	if err := st.store.InsertProxyRepo(r.Context(), repo); errors.Is(err, store.ErrProxyRepoExists) {
		writeError(w, http.StatusConflict, "a proxy repository with this name exists")
		return
	} else if err != nil {
		rt.internalError(w, "api: save proxy repository failed", err)
		return
	}
	rt.auditStack(r, auditProxyRepoCreate, map[string]any{"repo": repo.Name, "repo_url": repo.RepoURL, "branch": repo.Branch, "path": repo.Path, "engine": repo.Engine})
	v, err := rt.proxyRepoView(r.Context(), st, repo)
	if err != nil {
		rt.internalError(w, "api: read proxy release failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

// handleDeleteProxyRepo answers with what was removed. It removes the record and
// its history only: the repository and the proxy are not touched.
func (rt *Router) handleDeleteProxyRepo(w http.ResponseWriter, r *http.Request) {
	st, repo, ok := rt.proxyRepoTarget(w, r)
	if !ok {
		return
	}
	v, err := rt.proxyRepoView(r.Context(), st, repo)
	if err != nil {
		rt.internalError(w, "api: read proxy release failed", err)
		return
	}
	// Secrets first: a failure keeps the repository, so the delete can be retried.
	if del, ok := rt.gitSourceSecrets.(interface {
		DeleteAll(ctx context.Context, serviceName string) error
	}); ok {
		if err := del.DeleteAll(r.Context(), proxyRepoSecretsKey(repo.ID)); err != nil {
			rt.internalError(w, "api: delete proxy repository secrets failed", err)
			return
		}
	}
	if err := st.store.DeleteProxyRepo(r.Context(), repo.ID); err != nil {
		rt.internalError(w, "api: delete proxy repository failed", err)
		return
	}
	st.service.Forget(repo.ID)
	rt.auditStack(r, auditProxyRepoDelete, map[string]any{"repo": repo.Name, "repo_url": repo.RepoURL})
	writeJSON(w, http.StatusOK, v)
}

func (rt *Router) handleCheckProxyRepo(w http.ResponseWriter, r *http.Request) {
	st, repo, ok := rt.proxyRepoTarget(w, r)
	if !ok {
		return
	}
	slot, err := st.reserveCheck(r.Context(), repo.ID)
	switch {
	case errors.Is(err, proxyrepo.ErrAlreadyRunning):
		writeError(w, http.StatusConflict, err.Error())
		return
	case errors.Is(err, proxyrepo.ErrBusy):
		writeError(w, http.StatusTooManyRequests, err.Error())
		return
	case errors.Is(err, errProxyRepoGone):
		writeError(w, http.StatusNotFound, err.Error())
		return
	case errors.Is(err, errProxyRepoShutdown):
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	case err != nil:
		rt.internalError(w, "api: start proxy check failed", err)
		return
	}
	defer slot.done()
	repo = slot.repo
	gap := time.Duration(rt.proxyRepoInt(r.Context(), runtimesettings.KeyProxyRepoMinCheckGapSecs, 10)) * time.Second
	if wait := gap - time.Since(repo.LastCheckedAt); wait > 0 {
		writeRateLimited(w, wait)
		return
	}
	rt.auditStack(r, auditProxyRepoCheck, map[string]any{"repo": repo.Name})
	// A caller that gives up must not leave a half recorded check.
	rel, err := rt.syncProxyRepo(slot.ctx, repo, proxyrepo.TriggerManual, proxyrepo.Push{})
	switch {
	case errors.Is(err, proxyrepo.ErrCredential):
		writeError(w, http.StatusBadGateway, proxyrepo.ErrCredential.Error())
	case errors.Is(err, proxyrepo.ErrBranchNotFound):
		writeError(w, http.StatusBadGateway, proxyrepo.ErrBranchNotFound.Error())
	case errors.Is(err, proxyrepo.ErrAccessDenied):
		writeError(w, http.StatusBadGateway, proxyrepo.ErrAccessDenied.Error())
	case errors.Is(err, proxyrepo.ErrRepoNotFound):
		writeError(w, http.StatusBadGateway, proxyrepo.ErrRepoNotFound.Error())
	case err != nil && rel.ID == "":
		writeError(w, http.StatusBadGateway, "the repository could not be fetched; check the address, branch and git connection")
	default:
		writeJSON(w, http.StatusOK, toProxyReleaseView(rel))
	}
}

func (rt *Router) handleListProxyReleases(w http.ResponseWriter, r *http.Request) {
	st, repo, ok := rt.proxyRepoTarget(w, r)
	if !ok {
		return
	}
	list, err := st.store.ListProxyReleases(r.Context(), repo.ID, proxyReleaseListMax)
	if err != nil {
		rt.internalError(w, "api: list proxy releases failed", err)
		return
	}
	out := make([]proxyReleaseView, 0, len(list))
	for _, rel := range list {
		out = append(out, toProxyReleaseView(rel))
	}
	writeJSON(w, http.StatusOK, out)
}
