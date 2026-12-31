package api

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	cloudflareWorkersBodyLimit      = 1 << 12
	cloudflareWorkersRollbackReason = "rolls a live Cloudflare deployment back"
	// Fallbacks for a router built without runtime settings; the registered defaults match.
	defaultWorkersListMaxScripts = 200
	defaultHubReadCacheSecs      = 60
)

var cloudflareWorkersNameRE = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

type workersListEntry struct {
	list    cloudflareWorkersList
	expires time.Time
}

// workersListCache reuses the account list for the read-cache window and merges identical in-flight reads.
type workersListCache struct {
	mu sync.Mutex
	m  map[string]workersListEntry
	sf singleflight.Group
}

func (c *workersListCache) get(key string) (cloudflareWorkersList, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok || time.Now().After(e.expires) {
		delete(c.m, key)
		return cloudflareWorkersList{}, false
	}
	return e.list, true
}

func (c *workersListCache) put(key string, l cloudflareWorkersList, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]workersListEntry{}
	}
	c.m[key] = workersListEntry{list: l, expires: time.Now().Add(ttl)}
}

func (c *workersListCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m = nil
}

// workersListReads is shared by all routers; the key carries the API base and account so they never mix.
var workersListReads workersListCache

type workersListResult struct {
	list      cloudflareWorkersList
	cacheable bool
}

func (rt *Router) workersReadCacheTTL(ctx context.Context) time.Duration {
	secs := defaultHubReadCacheSecs
	if rt.runtimeSettings != nil {
		secs = rt.runtimeSettings.Int(ctx, runtimesettings.KeyCloudflareHubReadCacheSecs)
	}
	return time.Duration(max(secs, 0)) * time.Second
}

func cloudflareWorkersScope(*http.Request) store.CloudflareScope {
	// ref: bac8d2dcf825
	return store.CloudflareScope{Area: "workers"}
}

type cloudflareWorkerLatest struct {
	ID        string `json:"id"`
	CreatedAt string `json:"created_at"`
	Author    string `json:"author"`
	Message   string `json:"message"`
}

type cloudflareWorkerView struct {
	Name         string                       `json:"name"`
	ModifiedAt   string                       `json:"modified_at"`
	UsageModel   string                       `json:"usage_model"`
	Routes       []cloudflarehub.WorkerRoute  `json:"routes"`
	CustomDomain []cloudflarehub.WorkerDomain `json:"custom_domains"`
	Latest       *cloudflareWorkerLatest      `json:"latest"`
}

type cloudflarePagesLatest struct {
	ID        string `json:"id"`
	Env       string `json:"env"`
	Branch    string `json:"branch"`
	Commit    string `json:"commit"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
	URL       string `json:"url"`
}

type cloudflarePagesView struct {
	Name             string                 `json:"name"`
	Subdomain        string                 `json:"subdomain"`
	ProductionBranch string                 `json:"production_branch"`
	Domains          []string               `json:"domains"`
	Latest           *cloudflarePagesLatest `json:"latest"`
}

type cloudflareWorkersList struct {
	Workers []cloudflareWorkerView `json:"workers"`
	Pages   []cloudflarePagesView  `json:"pages"`
	Sources map[string]string      `json:"sources"`
}

type cloudflareWorkersDeployment struct {
	ID        string `json:"id"`
	CreatedAt string `json:"created_at"`
	Author    string `json:"author,omitempty"`
	Branch    string `json:"branch,omitempty"`
	Message   string `json:"message,omitempty"`
	Commit    string `json:"commit,omitempty"`
	Status    string `json:"status,omitempty"`
	Env       string `json:"env,omitempty"`
	Active    bool   `json:"active"`
}

// workersClient returns the Workers and Pages client for a token feature, or writes the coded answer naming why there is none.
func (rt *Router) workersClient(w http.ResponseWriter, r *http.Request, feature string) (*cloudflarehub.WorkersClient, bool) {
	if rt.cloudflareHub == nil {
		writeCloudflareError(w, http.StatusNotImplemented, "not_available", "cloudflare is not configured on this control plane")
		return nil, false
	}
	tok, err := rt.cloudflareHub.TokenFor(r.Context(), feature)
	if err != nil {
		rt.internalError(w, "api: cloudflare workers token", err)
		return nil, false
	}
	if tok == "" {
		writeCloudflareError(w, http.StatusNotFound, "not_connected", "cloudflare is not connected or the token cannot use "+feature)
		return nil, false
	}
	acct := rt.cloudflareAccountID(r.Context())
	if acct == "" {
		writeCloudflareError(w, http.StatusConflict, "account_unknown", rt.cloudflareAccountHint(r.Context()))
		return nil, false
	}
	return &cloudflarehub.WorkersClient{C: rt.workersConsole(tok), AccountID: acct}, true
}

func (rt *Router) workersConsole(tok string) *cloudflarehub.Console {
	c := cloudflarehub.NewConsole(tok)
	if cloudflareConsoleBase != "" {
		c = c.WithBase(cloudflareConsoleBase)
	}
	return c
}

// workersError maps a Cloudflare failure to a coded answer; the token never reaches a message.
func (rt *Router) workersError(w http.ResponseWriter, msg string, err error) {
	var forbidden *cloudflarehub.ForbiddenError
	var apiErr *cloudflarehub.APIError
	switch {
	case errors.As(err, &forbidden):
		writeCloudflareError(w, http.StatusForbidden, "cloudflare_forbidden", forbidden.Error())
	case errors.Is(err, cloudflarehub.ErrDeploymentNotFound):
		writeCloudflareError(w, http.StatusNotFound, "deployment_not_found", "no such deployment")
	case errors.Is(err, cloudflarehub.ErrDeploymentActive):
		writeCloudflareError(w, http.StatusConflict, "already_active", err.Error())
	case errors.Is(err, cloudflarehub.ErrNotProduction):
		writeCloudflareError(w, http.StatusConflict, "not_production", err.Error())
	case errors.Is(err, cloudflarehub.ErrNotFound):
		writeCloudflareError(w, http.StatusNotFound, "not_found", "no such script or project")
	case errors.Is(err, cloudflarehub.ErrRateLimited):
		writeCloudflareError(w, http.StatusTooManyRequests, "rate_limited", err.Error())
	case errors.As(err, &apiErr):
		writeCloudflareError(w, http.StatusBadGateway, "cloudflare_error", apiErr.Error())
	case errors.Is(err, cloudflarehub.ErrUnreachable):
		writeCloudflareError(w, http.StatusBadGateway, "cloudflare_unreachable", "cloudflare could not be reached, try again later")
	default:
		rt.cloudflareHubError(w, msg, err)
	}
}

// workersFeatureState is the source state of one token feature: ok, not_connected or unavailable.
func (rt *Router) workersFeatureState(ctx context.Context, feature, acct string) (string, *cloudflarehub.WorkersClient) {
	tok, err := rt.cloudflareHub.TokenFor(ctx, feature)
	switch {
	case err != nil:
		return "unavailable", nil
	case tok == "":
		return "not_connected", nil
	case acct == "":
		return "unavailable", nil
	}
	return "ok", &cloudflarehub.WorkersClient{C: rt.workersConsole(tok), AccountID: acct}
}

func newWorkersList(state string) cloudflareWorkersList {
	return cloudflareWorkersList{Workers: []cloudflareWorkerView{}, Pages: []cloudflarePagesView{}, Sources: map[string]string{"cloudflare": state, "workers": state, "pages": state}}
}

func (rt *Router) handleListCloudflareWorkers(w http.ResponseWriter, r *http.Request) {
	if rt.cloudflareHub == nil {
		writeJSON(w, http.StatusOK, newWorkersList("not_connected"))
		return
	}
	ctx := r.Context()
	acct := rt.cloudflareAccountID(ctx)
	key := cloudflareConsoleBase + "|" + acct
	ttl := rt.workersReadCacheTTL(ctx)
	if ttl > 0 {
		if l, ok := workersListReads.get(key); ok {
			writeJSON(w, http.StatusOK, l)
			return
		}
	}
	// The shared read outlives the first caller, so it must not die with that request.
	v, _, _ := workersListReads.sf.Do(key, func() (any, error) {
		res := rt.buildWorkersList(context.WithoutCancel(ctx), acct)
		if res.cacheable && ttl > 0 {
			workersListReads.put(key, res.list, ttl)
		}
		return res, nil
	})
	writeJSON(w, http.StatusOK, v.(workersListResult).list)
}

// buildWorkersList reads both sources; only a list with no failed read may be cached.
func (rt *Router) buildWorkersList(ctx context.Context, acct string) workersListResult {
	out := newWorkersList("ok")
	cacheable := true
	wState, wc := rt.workersFeatureState(ctx, cloudflarehub.FeatureWorkers, acct)
	pState, pc := rt.workersFeatureState(ctx, cloudflarehub.FeaturePages, acct)
	if wc != nil {
		scripts, err := wc.Workers(ctx, rt.settingInt(ctx, runtimesettings.KeyCloudflareWorkersListMaxScripts, defaultWorkersListMaxScripts))
		if err != nil {
			wState = certSourceState(err)
			rt.logger.Warn("api: cloudflare workers list failed", "error", err.Error())
		}
		for _, s := range scripts {
			out.Workers = append(out.Workers, toCloudflareWorkerView(s))
		}
	}
	if pc != nil {
		projects, err := pc.Pages(ctx)
		if err != nil {
			pState = certSourceState(err)
			rt.logger.Warn("api: cloudflare pages list failed", "error", err.Error())
		}
		for _, p := range projects {
			out.Pages = append(out.Pages, toCloudflarePagesView(p))
		}
	}
	out.Sources["workers"], out.Sources["pages"] = wState, pState
	overall := "ok"
	for _, s := range []string{wState, pState} {
		if s != "ok" && overall == "ok" {
			overall = s
		}
	}
	out.Sources["cloudflare"] = overall
	if wState == "unavailable" || pState == "unavailable" {
		cacheable = false
	}
	return workersListResult{list: out, cacheable: cacheable}
}

func toCloudflareWorkerView(s cloudflarehub.Worker) cloudflareWorkerView {
	v := cloudflareWorkerView{Name: s.Name, ModifiedAt: s.ModifiedAt, UsageModel: s.UsageModel, Routes: s.Routes, CustomDomain: s.Domains}
	if v.Routes == nil {
		v.Routes = []cloudflarehub.WorkerRoute{}
	}
	if v.CustomDomain == nil {
		v.CustomDomain = []cloudflarehub.WorkerDomain{}
	}
	if s.Latest != nil {
		v.Latest = &cloudflareWorkerLatest{ID: s.Latest.ID, CreatedAt: s.Latest.CreatedAt, Author: s.Latest.Author, Message: s.Latest.Message}
	}
	return v
}

func toCloudflarePagesView(p cloudflarehub.PagesProject) cloudflarePagesView {
	v := cloudflarePagesView{Name: p.Name, Subdomain: p.Subdomain, ProductionBranch: p.ProductionBranch, Domains: p.Domains}
	if v.Domains == nil {
		v.Domains = []string{}
	}
	if l := p.Latest; l != nil {
		v.Latest = &cloudflarePagesLatest{ID: l.ID, Env: l.Env, Branch: l.Branch, Commit: l.Commit, Status: l.Status, CreatedAt: l.CreatedAt, URL: l.URL}
	}
	return v
}

func (rt *Router) handleListCloudflareWorkerDeployments(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !cloudflareWorkersNameRE.MatchString(name) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_name", "the script name is not valid")
		return
	}
	wc, ok := rt.workersClient(w, r, cloudflarehub.FeatureWorkers)
	if !ok {
		return
	}
	ds, err := wc.Deployments(r.Context(), name)
	if err != nil {
		rt.workersError(w, "api: cloudflare workers: list deployments", err)
		return
	}
	out := []cloudflareWorkersDeployment{}
	for _, d := range ds {
		if len(out) >= cloudflarehub.DeploymentListMax {
			break
		}
		out = append(out, cloudflareWorkersDeployment{ID: d.ID, CreatedAt: d.CreatedAt, Author: d.Author, Message: d.Message, Active: d.Active})
	}
	writeJSON(w, http.StatusOK, map[string]any{"deployments": out})
}

func (rt *Router) handleListCloudflarePagesDeployments(w http.ResponseWriter, r *http.Request) {
	project := r.PathValue("project")
	if !cloudflareWorkersNameRE.MatchString(project) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_name", "the project name is not valid")
		return
	}
	env := r.URL.Query().Get("env")
	if env != "" && env != "production" && env != "preview" {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_env", "env must be production or preview")
		return
	}
	pc, ok := rt.workersClient(w, r, cloudflarehub.FeaturePages)
	if !ok {
		return
	}
	ds, err := pc.PagesDeployments(r.Context(), project, env)
	if err != nil {
		rt.workersError(w, "api: cloudflare pages: list deployments", err)
		return
	}
	out := []cloudflareWorkersDeployment{}
	for _, d := range ds {
		if len(out) >= cloudflarehub.DeploymentListMax {
			break
		}
		out = append(out, cloudflareWorkersDeployment{ID: d.ID, CreatedAt: d.CreatedAt, Branch: d.Branch, Message: d.Message, Commit: d.Commit, Status: d.Status, Env: d.Env, Active: d.Active})
	}
	writeJSON(w, http.StatusOK, map[string]any{"deployments": out})
}

type cloudflareRollbackRequest struct {
	DeploymentID string `json:"deployment_id"`
	DryRun       bool   `json:"dry_run"`
}

type cloudflareRollbackRef struct {
	ID        string `json:"id"`
	CreatedAt string `json:"created_at"`
}

func rollbackPlan(target string, from, to cloudflareRollbackRef) map[string]any {
	return map[string]any{"rollback": map[string]any{"target": target, "from": from, "to": to}}
}

// requireWorkersWriteAbility checks the account ability the write needs; grants alone decide for session users.
func (rt *Router) requireWorkersWriteAbility(w http.ResponseWriter, r *http.Request) bool {
	if _, _, abilities, err := rt.callerPrincipal(r); err != nil || !hasAbility(abilities, AbilityWriteSensitive) {
		writeCloudflareError(w, http.StatusForbidden, "missing_grant", "a rollback needs the write:sensitive ability")
		return false
	}
	return true
}

// finishRollback runs the step-up gate, the call and the audit row, which is written on failure too.
func (rt *Router) finishRollback(w http.ResponseWriter, r *http.Request, action, kind, target string, from, to cloudflareRollbackRef, do func() error) {
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, true, cloudflareWorkersRollbackReason) {
		return
	}
	detail := map[string]any{"kind": kind, "target": target, "from": from.ID, "to": to.ID}
	if err := do(); err != nil {
		detail["failed"] = true
		rt.auditCloud(r, action, detail)
		rt.workersError(w, "api: cloudflare "+kind+": rollback", err)
		return
	}
	workersListReads.clear()
	rt.auditCloud(r, action, detail)
	writeJSON(w, http.StatusOK, map[string]any{"rolled_back": true, "target": target, "from": from, "to": to})
}

func (rt *Router) handleRollbackCloudflareWorker(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !cloudflareWorkersNameRE.MatchString(name) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_name", "the script name is not valid")
		return
	}
	if !rt.requireWorkersWriteAbility(w, r) {
		return
	}
	req, ok := decodeJSON[cloudflareRollbackRequest](w, r, cloudflareWorkersBodyLimit)
	if !ok {
		return
	}
	if !cloudflarehub.ValidDeploymentID(req.DeploymentID) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_request", "deployment_id is missing or invalid")
		return
	}
	wc, ok := rt.workersClient(w, r, cloudflarehub.FeatureWorkers)
	if !ok {
		return
	}
	ds, err := wc.Deployments(r.Context(), name)
	if err != nil {
		rt.workersError(w, "api: cloudflare workers: list deployments", err)
		return
	}
	var target *cloudflarehub.WorkerDeployment
	for i := range ds {
		if ds[i].ID == req.DeploymentID {
			target = &ds[i]
		}
	}
	if target == nil {
		rt.workersError(w, "", cloudflarehub.ErrDeploymentNotFound)
		return
	}
	if target.Active {
		rt.workersError(w, "", cloudflarehub.ErrDeploymentActive)
		return
	}
	from := cloudflareRollbackRef{ID: ds[0].ID, CreatedAt: ds[0].CreatedAt}
	to := cloudflareRollbackRef{ID: target.ID, CreatedAt: target.CreatedAt}
	if wantsDryRun(r, req.DryRun) {
		writeJSON(w, http.StatusOK, cloudflareRevokeDryRun{Critical: true, StepUp: &cloudflareDNSStepUp{Required: true, Reason: cloudflareWorkersRollbackReason}, Plan: rollbackPlan(name, from, to)})
		return
	}
	rt.finishRollback(w, r, "cloudflare.workers.rollback", "workers", name, from, to, func() error { return wc.Rollback(r.Context(), name, *target) })
}

func (rt *Router) handleRollbackCloudflarePages(w http.ResponseWriter, r *http.Request) {
	project := r.PathValue("project")
	if !cloudflareWorkersNameRE.MatchString(project) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_name", "the project name is not valid")
		return
	}
	if !rt.requireWorkersWriteAbility(w, r) {
		return
	}
	req, ok := decodeJSON[cloudflareRollbackRequest](w, r, cloudflareWorkersBodyLimit)
	if !ok {
		return
	}
	if !cloudflarehub.ValidDeploymentID(req.DeploymentID) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_request", "deployment_id is missing or invalid")
		return
	}
	pc, ok := rt.workersClient(w, r, cloudflarehub.FeaturePages)
	if !ok {
		return
	}
	proj, err := pc.Project(r.Context(), project)
	if err != nil {
		rt.workersError(w, "api: cloudflare pages: read project", err)
		return
	}
	target, err := pc.PagesDeployment(r.Context(), project, req.DeploymentID)
	if err != nil {
		rt.workersError(w, "api: cloudflare pages: read deployment", err)
		return
	}
	if target.ID == proj.CanonicalID {
		rt.workersError(w, "", cloudflarehub.ErrDeploymentActive)
		return
	}
	if target.Env != "production" {
		rt.workersError(w, "", cloudflarehub.ErrNotProduction)
		return
	}
	from := cloudflareRollbackRef{ID: proj.CanonicalID}
	if proj.Latest != nil && proj.Latest.ID == proj.CanonicalID {
		from.CreatedAt = proj.Latest.CreatedAt
	} else if cur, cerr := pc.PagesDeployment(r.Context(), project, proj.CanonicalID); cerr == nil {
		from.CreatedAt = cur.CreatedAt
	}
	to := cloudflareRollbackRef{ID: target.ID, CreatedAt: target.CreatedAt}
	if wantsDryRun(r, req.DryRun) {
		writeJSON(w, http.StatusOK, cloudflareRevokeDryRun{Critical: true, StepUp: &cloudflareDNSStepUp{Required: true, Reason: cloudflareWorkersRollbackReason}, Plan: rollbackPlan(project, from, to)})
		return
	}
	rt.finishRollback(w, r, "cloudflare.pages.rollback", "pages", project, from, to, func() error { return pc.PagesRollback(r.Context(), project, target.ID) })
}
