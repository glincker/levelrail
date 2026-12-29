package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/projectdeploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/startorder"
	"github.com/glincker/levelrail/internal/store"
)

type projectServiceNode struct {
	Ref      string           `json:"ref"`
	Kind     string           `json:"kind"`
	Name     string           `json:"name"`
	Health   appStatusSummary `json:"health"`
	Replicas int              `json:"replicas,omitempty"`
	DNSNames []string         `json:"dns_names"`
}

type projectServiceEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
}

type projectServicesResource struct {
	Nodes []projectServiceNode `json:"nodes"`
	Edges []projectServiceEdge `json:"edges"`
}

type projectServiceSet struct {
	nodes []projectServiceNode
	edges []projectServiceEdge
	refs  []startorder.Ref
	graph startorder.Graph
	apps  map[string]store.DesiredService
}

// loadProjectServices builds the project's service graph from stored desired state:
// start-after edges plus env values that point at another service in the same project.
func (rt *Router) loadProjectServices(w http.ResponseWriter, r *http.Request) (*projectServiceSet, bool) {
	// ref: d4e918af68d9
	id := r.PathValue("id")
	if _, err := rt.projects.GetProject(r.Context(), id); errors.Is(err, store.ErrProjectNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return nil, false
	} else if err != nil {
		rt.internalError(w, "api: project services: load project failed", err, slog.String("id", id))
		return nil, false
	}
	apps, err := rt.apps.ListDesiredServicesByProject(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: project services: list apps failed", err, slog.String("id", id))
		return nil, false
	}
	dbs, err := rt.databases.ListDesiredDatabasesByProject(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: project services: list databases failed", err, slog.String("id", id))
		return nil, false
	}
	canApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: project services: visibility", err)
		return nil, false
	}
	canDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: project services: visibility", err)
		return nil, false
	}
	set := &projectServiceSet{graph: startorder.Graph{}, apps: map[string]store.DesiredService{}}
	var controllers []string
	var shown []store.DesiredService
	for _, s := range apps {
		if canApp(s.Name) {
			shown = append(shown, s)
			controllers = append(controllers, applicationControllerName(s.Name))
		}
	}
	var shownDB []store.DesiredDatabase
	for _, d := range dbs {
		if canDB(d.Name) {
			shownDB = append(shownDB, d)
			controllers = append(controllers, databaseControllerName(d.Name))
		}
	}
	conds, err := rt.deploys.GetConditionsForControllers(r.Context(), controllers)
	if err != nil {
		rt.internalError(w, "api: project services: load conditions failed", err, slog.String("id", id))
		return nil, false
	}
	for _, s := range shown {
		ref := startorder.App(s.Name)
		set.apps[s.Name] = s
		set.refs = append(set.refs, ref)
		set.nodes = append(set.nodes, projectServiceNode{
			Ref: ref.String(), Kind: string(ref.Kind), Name: s.Name, Replicas: s.Replicas,
			Health:   summarizeAppConditions(conds[applicationControllerName(s.Name)]),
			DNSNames: append([]string{s.Name}, s.InternalDNSNames...),
		})
	}
	for _, d := range shownDB {
		ref := startorder.Database(d.Name)
		set.refs = append(set.refs, ref)
		set.nodes = append(set.nodes, projectServiceNode{
			Ref: ref.String(), Kind: string(ref.Kind), Name: d.Name,
			Health: summarizeAppConditions(conds[databaseControllerName(d.Name)]), DNSNames: []string{d.Name},
		})
	}
	rt.addStartAfterEdges(r.Context(), set)
	addEnvEdges(set, shown)
	sort.Slice(set.edges, func(i, j int) bool {
		a, b := set.edges[i], set.edges[j]
		return a.From+"|"+a.To+"|"+a.Kind < b.From+"|"+b.To+"|"+b.Kind
	})
	return set, true
}

func (rt *Router) addStartAfterEdges(ctx context.Context, set *projectServiceSet) {
	st, ok := rt.apps.(interface {
		ListStartAfter(ctx context.Context) (map[string][]startorder.Ref, error)
	})
	if !ok {
		return
	}
	declared, err := st.ListStartAfter(ctx)
	if err != nil {
		return
	}
	in := map[startorder.Ref]bool{}
	for _, ref := range set.refs {
		in[ref] = true
	}
	for app, deps := range declared {
		self := startorder.App(app)
		if !in[self] {
			continue
		}
		for _, dep := range deps {
			if in[dep] {
				set.graph[self] = append(set.graph[self], dep)
				set.edges = append(set.edges, projectServiceEdge{From: self.String(), To: dep.String(), Kind: "start_after"})
			}
		}
	}
}

// addEnvEdges links an app to another service when a *_URL, *_HOST or *_ADDR value names it.
func addEnvEdges(set *projectServiceSet, apps []store.DesiredService) {
	names := map[string]startorder.Ref{}
	for _, n := range set.nodes {
		for _, dns := range n.DNSNames {
			names[dns] = startorder.Ref{Kind: startorder.Kind(n.Kind), Name: n.Name}
		}
	}
	for _, s := range apps {
		seen := map[string]bool{}
		for k, v := range s.Env {
			up := strings.ToUpper(k)
			if !strings.HasSuffix(up, "_URL") && !strings.HasSuffix(up, "_HOST") && !strings.HasSuffix(up, "_ADDR") {
				continue
			}
			if target, ok := names[envHost(v)]; ok && target.Name != s.Name && !seen[target.String()] {
				seen[target.String()] = true
				set.edges = append(set.edges, projectServiceEdge{From: startorder.App(s.Name).String(), To: target.String(), Kind: "env"})
			}
		}
	}
}

func envHost(v string) string {
	if _, rest, ok := strings.Cut(v, "://"); ok {
		v = rest
	}
	if _, rest, ok := strings.Cut(v, "@"); ok {
		v = rest
	}
	if i := strings.IndexAny(v, ":/?"); i >= 0 {
		v = v[:i]
	}
	return v
}

// handleGetProjectServices handles GET /api/v1/projects/{id}/services: the project's apps and databases with health, replicas, internal DNS names and start-after or env edges.
func (rt *Router) handleGetProjectServices(w http.ResponseWriter, r *http.Request) {
	set, ok := rt.loadProjectServices(w, r)
	if !ok {
		return
	}
	out := projectServicesResource{Nodes: set.nodes, Edges: set.edges}
	if out.Nodes == nil {
		out.Nodes = []projectServiceNode{}
	}
	if out.Edges == nil {
		out.Edges = []projectServiceEdge{}
	}
	writeJSON(w, http.StatusOK, out)
}

type projectDeployRequest struct {
	Apply bool `json:"apply"`
}

type projectDeployResponse struct {
	Plan   []projectdeploy.Step  `json:"plan"`
	Result *projectdeploy.Result `json:"result,omitempty"`
	DryRun bool                  `json:"dry_run"`
}

// handleProjectDeploy plans, or with apply runs, an ordered deploy of every app in the project (POST /api/v1/projects/{id}/deploy or rollback).
func (rt *Router) handleProjectDeploy(w http.ResponseWriter, r *http.Request) {
	rt.runProjectAction(w, r, projectdeploy.ActionDeploy)
}

// handleProjectRollback plans, or with apply runs, a reverse ordered rollback of every app in the project (POST /api/v1/projects/{id}/deploy or rollback).
func (rt *Router) handleProjectRollback(w http.ResponseWriter, r *http.Request) {
	rt.runProjectAction(w, r, projectdeploy.ActionRollback)
}

// runProjectAction returns the ordered plan unless the body sets apply, then runs it.
func (rt *Router) runProjectAction(w http.ResponseWriter, r *http.Request, action projectdeploy.Action) {
	var req projectDeployRequest
	if r.ContentLength != 0 && !decodeReq(w, r, &req) {
		return
	}
	set, ok := rt.loadProjectServices(w, r)
	if !ok {
		return
	}
	steps, err := projectdeploy.Order(set.refs, set.graph, action)
	if err != nil {
		writeError(w, http.StatusConflict, "project services cannot be ordered: "+err.Error())
		return
	}
	if !req.Apply {
		if action == projectdeploy.ActionDeploy {
			rt.annotateStepChanges(r.Context(), steps, set.apps)
		}
		writeJSON(w, http.StatusOK, projectDeployResponse{Plan: steps, DryRun: true})
		return
	}
	canDeploy, _, err := rt.callerAppAccess(r, AbilityDeploy)
	if err != nil {
		rt.internalError(w, "api: project deploy: resolve caller", err)
		return
	}
	for _, s := range steps {
		if s.Action != "wait" && !canDeploy(s.Name) {
			writeError(w, http.StatusForbidden, "no deploy access to "+s.Name)
			return
		}
	}
	timeout := time.Duration(rt.projectDeploySetting(r.Context(), runtimesettings.KeyProjectDeployHealthTimeout, 120)) * time.Second
	poll := time.Duration(rt.projectDeploySetting(r.Context(), runtimesettings.KeyProjectDeployHealthPoll, 2)) * time.Second
	ex := &projectExecutor{rt: rt, r: r, projectID: r.PathValue("id"), poll: poll}
	ex.actorType, ex.actorID, ex.actorName, _ = rt.currentActor(r)
	res := projectdeploy.Run(r.Context(), steps, action, ex, timeout)
	rt.auditSystemEvent(r.Context(), ex.actorType+":"+ex.actorID, "project."+string(action), fmt.Sprintf("%s ok=%t failed=%q rolled_back=%d", r.PathValue("id"), res.OK, res.Failed, len(res.RolledBack)))
	writeJSON(w, http.StatusOK, projectDeployResponse{Plan: steps, Result: &res})
}

func (rt *Router) projectDeploySetting(ctx context.Context, key string, def int) int {
	if rt.runtimeSettings != nil {
		return rt.runtimeSettings.Int(ctx, key)
	}
	return def
}

// projectExecutor reuses the per app deploy and rollback handlers, so every per app gate still runs.
type projectExecutor struct {
	rt        *Router
	r         *http.Request
	projectID string
	poll      time.Duration
	// before is each app's image when this run first touched it, for undo.
	before   map[string]string
	deployed map[string]string
	// actor is resolved once at run start, since a mid run revoke empties it.
	actorType, actorID, actorName string
}

// stepDenied marks a step refused before it ran, so its audit row reads 403.
type stepDenied struct{ msg string }

func (e stepDenied) Error() string { return e.msg }

func (e *projectExecutor) sub(ctx context.Context, method, path string, set map[string]string, body string, h http.HandlerFunc) (*httptest.ResponseRecorder, error) {
	// The memo is dropped so handlers resolve the caller fresh; allowStep gates each step.
	req, err := http.NewRequestWithContext(authMemoBypass(withoutProjectAccessMemo(ctx)), method, path, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header = e.r.Header.Clone()
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = e.r.RemoteAddr
	for k, v := range set {
		req.SetPathValue(k, v)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	if rec.Code >= 300 {
		return rec, fmt.Errorf("status %d: %s", rec.Code, strings.TrimSpace(rec.Body.String()))
	}
	return rec, nil
}

// allowStep rechecks the caller per step, since sub requests skip route middleware.
func (e *projectExecutor) allowStep(ctx context.Context, name string) error {
	// Agent tokens pass the AI control gate on the route, which steps skip.
	if agentNameFrom(e.r.Context()) != "" {
		return stepDenied{"project runs are not available to agent tokens, deploy each app directly"}
	}
	r := e.r.WithContext(authMemoBypass(withoutProjectAccessMemo(ctx)))
	denied, err := e.rt.firstDeniedRef(r, AbilityDeploy, []resourceRef{appRef(name)})
	if err != nil {
		return fmt.Errorf("resolve caller: %w", err)
	}
	if denied != nil {
		return stepDenied{"no deploy access to " + name}
	}
	return nil
}

// stepAudit records one row per step, pathed at the app, so the actor shows for each app that moved.
func (e *projectExecutor) stepAudit(ctx context.Context, name string, err error) {
	status := http.StatusOK
	var denied stepDenied
	switch {
	case errors.As(err, &denied):
		status = http.StatusForbidden
	case err != nil:
		status = http.StatusBadGateway
	}
	sr := e.r.Clone(ctx)
	sr.URL.Path = "/api/v1/apps/" + name + "/deploys"
	e.rt.recordAuditProject(ctx, sr, AbilityDeploy, e.actorType, e.actorID, e.actorName, status, e.projectID)
}

// stepResult turns a deploy response into a step error when it only queued an approval.
func stepResult(rec *httptest.ResponseRecorder, name string) error {
	var res struct {
		PendingApproval *struct {
			ID string `json:"id"`
		} `json:"pending_approval"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &res) == nil && res.PendingApproval != nil {
		return fmt.Errorf("%s needs deploy approval %s before it can move", name, res.PendingApproval.ID)
	}
	return nil
}

func (e *projectExecutor) Deploy(ctx context.Context, name string) (err error) {
	defer func() { e.stepAudit(ctx, name, err) }()
	if err := e.allowStep(ctx, name); err != nil {
		return err
	}
	// A redeploy reuses the app's current image, like the dashboard redeploy.
	svc, err := e.rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return fmt.Errorf("load app %s: %w", name, err)
	}
	if svc.Image == "" {
		return fmt.Errorf("%s has no image to redeploy, use its build or publish", name)
	}
	if e.before == nil {
		e.before = map[string]string{}
	}
	if _, seen := e.before[name]; !seen {
		e.before[name] = svc.Image
	}
	if e.deployed == nil {
		e.deployed = map[string]string{}
	}
	e.deployed[name] = svc.Image
	body, err := json.Marshal(deployTriggerRequest{Image: svc.Image})
	if err != nil {
		return err
	}
	rec, err := e.sub(ctx, http.MethodPost, "/api/v1/apps/"+name+"/deploys", map[string]string{"name": name}, string(body), e.rt.handleTriggerDeploy)
	if err != nil {
		return err
	}
	return stepResult(rec, name)
}

// undoDeploy restores the image recorded before this run and leaves apps it never changed alone.
func (e *projectExecutor) undoDeploy(ctx context.Context, name, image string) error {
	svc, err := e.rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return fmt.Errorf("load app %s: %w", name, err)
	}
	// Only revert our own change, never a deploy someone else made during the run.
	if svc.Image == image || svc.Image != e.deployed[name] {
		return nil
	}
	body, err := json.Marshal(deployTriggerRequest{Image: image, Rollback: true})
	if err != nil {
		return err
	}
	rec, err := e.sub(ctx, http.MethodPost, "/api/v1/apps/"+name+"/deploys", map[string]string{"name": name}, string(body), e.rt.handleTriggerDeploy)
	if err != nil {
		return err
	}
	return stepResult(rec, name)
}

func (e *projectExecutor) Rollback(ctx context.Context, name string) (err error) {
	defer func() { e.stepAudit(ctx, name, err) }()
	if err := e.allowStep(ctx, name); err != nil {
		return err
	}
	if image, ok := e.before[name]; ok {
		return e.undoDeploy(ctx, name, image)
	}
	rec, err := e.sub(ctx, http.MethodGet, "/api/v1/apps/"+name+"/rollback-targets", map[string]string{"name": name}, "", e.rt.handleListRollbackTargets)
	if err != nil {
		return err
	}
	var targets []rollbackTargetResource
	if err := json.Unmarshal(rec.Body.Bytes(), &targets); err != nil {
		return fmt.Errorf("read rollback targets: %w", err)
	}
	for _, t := range targets {
		if t.Live || t.Held || t.DeployID == "" {
			continue
		}
		_, err := e.sub(ctx, http.MethodPost, "/api/v1/apps/"+name+"/deploys/"+t.DeployID+"/rollback", map[string]string{"name": name, "deployId": t.DeployID}, "{}", e.rt.handleRollbackToDeploy)
		return err
	}
	return errors.New("no earlier release to roll back to")
}

func (e *projectExecutor) WaitHealthy(ctx context.Context, ref startorder.Ref, timeout time.Duration) error {
	controller := applicationControllerName(ref.Name)
	if ref.Kind == startorder.KindDatabase {
		controller = databaseControllerName(ref.Name)
	}
	deadline := time.Now().Add(timeout)
	for {
		conds, err := e.rt.deploys.GetConditionsForControllers(ctx, []string{controller})
		if err != nil {
			return err
		}
		if summarizeAppConditions(conds[controller]).Variant == "success" {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s not healthy after %s", ref.Name, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(e.poll):
		}
	}
}

// annotateStepChanges adds image, env key and port differences to deploy steps; names only, no values.
func (rt *Router) annotateStepChanges(ctx context.Context, steps []projectdeploy.Step, apps map[string]store.DesiredService) {
	for i := range steps {
		svc, ok := apps[steps[i].Name]
		if !ok || steps[i].Action != "deploy" {
			continue
		}
		steps[i].Changes = rt.stepChanges(ctx, svc)
	}
}

func (rt *Router) stepChanges(ctx context.Context, svc store.DesiredService) *projectdeploy.StepChanges {
	var out projectdeploy.StepChanges
	if last := rt.lastSucceededImage(ctx, svc.Name); last != "" && unpinnedRef(last) != unpinnedRef(svc.Image) {
		out.Image = &projectdeploy.ValueChange{From: last, To: svc.Image}
	}
	var applied *store.AppliedConfig
	if events := rt.appEvents(); events != nil {
		applied, _ = events.GetAppliedConfig(ctx, svc.Name)
	}
	if applied != nil {
		rt.envKeyChanges(ctx, svc, applied, &out)
		if prev, ok := applied.Fields[store.AppliedFieldPort]; ok && svc.Port != 0 && prev != strconv.Itoa(svc.Port) {
			out.Ports = &projectdeploy.ValueChange{From: prev, To: strconv.Itoa(svc.Port)}
		}
	}
	if out.Image == nil && out.Ports == nil && len(out.EnvAdded)+len(out.EnvRemoved)+len(out.EnvChanged) == 0 {
		return nil
	}
	return &out
}

// lastSucceededImage reads one row when the store pages, else the full history.
func (rt *Router) lastSucceededImage(ctx context.Context, name string) string {
	if rt.deployAttempts == nil {
		return ""
	}
	if p, ok := rt.deployAttempts.(deployAttemptPager); ok {
		id, err := p.NewestSucceededDeployAttemptID(ctx, name)
		if err != nil || id == "" {
			return ""
		}
		a, err := rt.deployAttempts.GetDeployAttempt(ctx, id)
		if err != nil || a == nil {
			return ""
		}
		return a.Image
	}
	list, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
	if err != nil {
		return ""
	}
	var last *store.DeployAttempt
	for i := range list {
		a := &list[i]
		if a.Status == store.DeployAttemptStatusSucceeded && a.Image != "" && (last == nil || a.StartedAt.After(last.StartedAt)) {
			last = a
		}
	}
	if last == nil {
		return ""
	}
	return last.Image
}

// envKeyChanges classifies drifted env and secret keys as added, removed or changed; names only.
func (rt *Router) envKeyChanges(ctx context.Context, svc store.DesiredService, applied *store.AppliedConfig, out *projectdeploy.StepChanges) {
	pending, err := rt.computePendingChanges(ctx, svc)
	if err != nil {
		return
	}
	declared := map[string]bool{}
	for k := range svc.Env {
		declared[k] = true
	}
	for k := range svc.VaultEnv {
		declared[k] = true
	}
	for _, k := range store.SecretEnvNames(svc.SecretEnv) {
		declared[k] = true
	}
	for _, c := range pending.Changes {
		if c.Kind != pendingKindEnv && c.Kind != pendingKindSecret {
			continue
		}
		for _, k := range c.Keys {
			_, was := applied.EnvHashes[k]
			switch {
			case !was:
				out.EnvAdded = append(out.EnvAdded, k)
			case !declared[k]:
				out.EnvRemoved = append(out.EnvRemoved, k)
			default:
				out.EnvChanged = append(out.EnvChanged, k)
			}
		}
	}
}

// withPinnedAgent carries the agent name of the token behind a session link, so per step gates see it.
func (rt *Router) withPinnedAgent(r *http.Request, originTokenID string) (*http.Request, error) {
	rec, err := rt.tokens.GetAPITokenByID(r.Context(), originTokenID)
	if err != nil {
		return nil, fmt.Errorf("api: pinned session token: %w", err)
	}
	if err := rt.bindAgent(r.Context(), rec); err != nil {
		return nil, err
	}
	return r.WithContext(withAgentCall(withAgentName(r.Context(), rec.AgentName), rec)), nil
}
