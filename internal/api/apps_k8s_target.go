package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const appTargetKindK8s = "kubernetes"

// appTarget is where a cluster app runs. Kind is always kubernetes today.
type appTarget struct {
	Kind      string `json:"kind"`
	Cluster   string `json:"cluster"`
	Namespace string `json:"namespace,omitempty"`
}

// appK8sTargetRows is the optional store surface behind cluster targets.
type appK8sTargetRows interface {
	SetAppK8sTarget(ctx context.Context, t store.AppK8sTarget) error
	GetAppK8sTarget(ctx context.Context, app string) (store.AppK8sTarget, error)
	ListAppK8sTargets(ctx context.Context) (map[string]store.AppK8sTarget, error)
	DeleteAppK8sTarget(ctx context.Context, app string) error
}

func (rt *Router) appK8sTargetRows() appK8sTargetRows {
	r, _ := rt.apps.(appK8sTargetRows)
	return r
}

func (rt *Router) appK8sTargetOf(ctx context.Context, name string) (store.AppK8sTarget, bool) {
	t, ok, _ := rt.appK8sTargetStrict(ctx, name)
	return t, ok
}

// appK8sTargetStrict is appK8sTargetOf for deletes, where a failed read must not look like a local app.
func (rt *Router) appK8sTargetStrict(ctx context.Context, name string) (store.AppK8sTarget, bool, error) {
	rows := rt.appK8sTargetRows()
	if rows == nil {
		return store.AppK8sTarget{}, false, nil
	}
	t, err := rows.GetAppK8sTarget(ctx, name)
	if errors.Is(err, store.ErrAppK8sTargetNotFound) {
		return store.AppK8sTarget{}, false, nil
	}
	if err != nil {
		return store.AppK8sTarget{}, false, fmt.Errorf("read cluster target of %q: %w", name, err)
	}
	return t, true, nil
}

var errAppOnCluster = errors.New("this app runs on a Kubernetes cluster: delete it individually so the cluster workload is removed too (needs Kubernetes clusters turned on)")

// clusterDeleteBlock is errAppOnCluster for an app that still has a cluster target, or the read error.
func (rt *Router) clusterDeleteBlock(ctx context.Context, name string) error {
	_, onCluster, err := rt.appK8sTargetStrict(ctx, name)
	if err != nil {
		return err
	}
	if onCluster {
		return errAppOnCluster
	}
	return nil
}

func (rt *Router) appK8sTargets(ctx context.Context) map[string]store.AppK8sTarget {
	m, _ := rt.appK8sTargetsStrict(ctx)
	return m
}

func (rt *Router) appK8sTargetsStrict(ctx context.Context) (map[string]store.AppK8sTarget, error) {
	rows := rt.appK8sTargetRows()
	if rows == nil {
		return nil, nil
	}
	m, err := rows.ListAppK8sTargets(ctx)
	if err != nil {
		rt.logger.Warn("api: list app k8s targets failed", slog.String("error", err.Error()))
		return nil, err
	}
	return m, nil
}

func targetResource(m map[string]store.AppK8sTarget, name string) *appTarget {
	t, ok := m[name]
	if !ok {
		return nil
	}
	return &appTarget{Kind: appTargetKindK8s, Cluster: t.Cluster, Namespace: t.Namespace}
}

// refuseK8sTargetLocalAction stops start and restart of an app whose workload lives on a cluster.
func (rt *Router) refuseK8sTargetLocalAction(w http.ResponseWriter, r *http.Request, name, verb string) bool {
	if _, ok := rt.appK8sTargetOf(r.Context(), name); !ok {
		return false
	}
	writeCodedError(w, http.StatusConflict, errCodeK8sTargetUnsupport, fmt.Sprintf("this app runs on a Kubernetes cluster; %s it there (deploy again to roll it out)", verb))
	return true
}

// k8sCaptureWriter lets the cluster deploy path answer into memory so the app path can reuse it.
type k8sCaptureWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func newK8sCaptureWriter() *k8sCaptureWriter {
	return &k8sCaptureWriter{header: http.Header{}, status: http.StatusOK}
}

func (c *k8sCaptureWriter) Header() http.Header         { return c.header }
func (c *k8sCaptureWriter) WriteHeader(code int)        { c.status = code }
func (c *k8sCaptureWriter) Write(b []byte) (int, error) { return c.body.Write(b) }

func (c *k8sCaptureWriter) relay(w http.ResponseWriter) {
	for k, v := range c.header {
		w.Header()[k] = v
	}
	w.WriteHeader(c.status)
	_, _ = w.Write(c.body.Bytes())
}

// k8sTargetGate checks the setting, root, and that the cluster exists and is connected.
func (rt *Router) k8sTargetGate(w http.ResponseWriter, r *http.Request, cluster string) (store.K8sCluster, bool) {
	ctx := r.Context()
	if rt.runtimeSettings == nil || !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sAppTargetEnabled) {
		writeCodedError(w, http.StatusForbidden, errCodeK8sTargetDisabled, "cluster targets are off; enable the runtime setting k8s.app_target_enabled")
		return store.K8sCluster{}, false
	}
	if !rt.callerHasAbility(r, AbilityRoot) {
		writeCodedError(w, http.StatusForbidden, errCodeK8sTargetRootOnly, "only root can set or change a cluster target")
		return store.K8sCluster{}, false
	}
	if !rt.k8sGate(w, r) {
		return store.K8sCluster{}, false
	}
	if rt.k8sDeploymentRows == nil {
		writeError(w, http.StatusNotImplemented, "kubernetes deployments are not available on this store")
		return store.K8sCluster{}, false
	}
	c, err := rt.k8sClusterRows.GetK8sCluster(ctx, cluster)
	if errors.Is(err, store.ErrK8sClusterNotFound) {
		writeCodedError(w, http.StatusBadRequest, errCodeK8sTargetCluster, "target cluster is not connected to this Levelrail; connect it first")
		return store.K8sCluster{}, false
	}
	if err != nil {
		rt.internalError(w, "api: get k8s cluster failed", err)
		return store.K8sCluster{}, false
	}
	if c.LastCheckClass != "" && c.LastCheckClass != "ok" {
		writeCodedError(w, http.StatusConflict, errCodeK8sTargetNotReady, "the target cluster failed its last connection test ("+c.LastCheckClass+"); test it again first")
		return store.K8sCluster{}, false
	}
	return c, true
}

// k8sTargetDeployRequest maps an app to the cluster deploy request. Cluster apps carry plain env only.
func k8sTargetDeployRequest(req appResource, namespace string) (k8sDeployRequest, string) {
	if len(req.Secrets) > 0 || len(req.SecretEnv) > 0 || len(req.VaultEnv) > 0 || len(req.DatabaseEnv) > 0 {
		return k8sDeployRequest{}, "cluster apps take plain env values only; secret and vault references are not supported yet"
	}
	if req.RegistryCredential != "" {
		return k8sDeployRequest{}, "cluster apps do not use a registry login yet; configure image pull access on the cluster"
	}
	if len(req.Domains) > 1 {
		return k8sDeployRequest{}, "a cluster app takes at most one domain"
	}
	d := k8sDeployRequest{App: req.Name, Namespace: namespace, Image: req.Image, Port: req.Port, Env: req.Env}
	if req.Replicas > 0 {
		n := req.Replicas
		d.Replicas = &n
	}
	if len(req.Domains) == 1 {
		d.Host = strings.ToLower(req.Domains[0])
	}
	return d, ""
}

// deployK8sTarget applies the app on its cluster. ok false means the answer was already written.
func (rt *Router) deployK8sTarget(w http.ResponseWriter, r *http.Request, c store.K8sCluster, d k8sDeployRequest) bool {
	cw := newK8sCaptureWriter()
	rt.runK8sDeploy(cw, r, c, d)
	if cw.status/100 != 2 {
		cw.relay(w)
		return false
	}
	return true
}

func (rt *Router) createK8sTargetApp(w http.ResponseWriter, r *http.Request, req appResource) {
	ctx := r.Context()
	c, ok := rt.k8sTargetGate(w, r, req.Target.Cluster)
	if !ok {
		return
	}
	ns := req.Target.Namespace
	if ns == "" {
		ns = rt.runtimeSettings.String(ctx, runtimesettings.KeyK8sDefaultNamespace)
	}
	dreq, msg := k8sTargetDeployRequest(req, ns)
	if msg != "" {
		writeCodedError(w, http.StatusBadRequest, errCodeK8sTargetUnsupport, msg)
		return
	}
	req.ProjectID = defaultProjectFor(r, req.ProjectID)
	if err := rt.authorizeProjectRef(r, AbilityWrite, req.ProjectID); err != nil {
		if errors.Is(err, store.ErrProjectNotFound) {
			writeError(w, http.StatusBadRequest, "unknown project_id")
			return
		}
		rt.internalError(w, "api: create cluster app: check project failed", err, slog.String("project_id", req.ProjectID))
		return
	}
	envID, envOK := rt.defaultEnvironmentFor(w, r, req.ProjectID)
	if !envOK {
		return
	}
	if envID != "" && rt.environments != nil {
		env, err := rt.environments.GetEnvironment(ctx, envID)
		if err != nil && !errors.Is(err, store.ErrEnvironmentNotFound) {
			rt.internalError(w, "api: create cluster app: check environment failed", err, slog.String("environment_id", envID))
			return
		}
		if err == nil && rt.deployNeedsApproval(ctx, env) {
			writeError(w, http.StatusConflict, "the default environment is protected: create the app in an unprotected environment first")
			return
		}
	}
	defer lockAppName(req.Name)()
	if _, err := rt.apps.GetDesiredService(ctx, req.Name); err == nil {
		writeError(w, http.StatusConflict, "an app with this name already exists")
		return
	} else if !errors.Is(err, store.ErrServiceNotFound) {
		rt.internalError(w, "api: create cluster app: check existing failed", err, slog.String("name", req.Name))
		return
	}
	if other, err := rt.nameTakenByOtherKind(ctx, req.Name, store.NameKindApp, true); err != nil {
		rt.internalError(w, "api: create cluster app: check name failed", err, slog.String("name", req.Name))
		return
	} else if other {
		rt.writeNameTaken(ctx, w, req.Name, msgNameUnavailable)
		return
	}
	// A compose stack's name has no service row; taking it would hand the stack to the creator's team.
	groupCtx, gerr := rt.siteGroupContext(r, req.Name)
	if gerr != nil {
		rt.internalError(w, "api: create cluster app: check static sites failed", gerr, slog.String("name", req.Name))
		return
	}
	if taken, merr := rt.stackNameTaken(groupCtx, req.Name); merr != nil {
		rt.internalError(w, "api: create cluster app: check stack name failed", merr, slog.String("name", req.Name))
		return
	} else if taken {
		rt.writeNameTaken(ctx, w, req.Name, "an app with this name already exists")
		return
	}
	if !rt.refuseDeniedNewName(w, r, req.Name) {
		return
	}
	if site, serr := rt.staticSiteExists(ctx, req.Name); serr != nil {
		rt.internalError(w, "api: create cluster app: check static site failed", serr, slog.String("name", req.Name))
		return
	} else if site {
		rt.writeNameTaken(ctx, w, req.Name, "an app with this name already exists")
		return
	}
	if err := rt.clearStaleDeployHistory(ctx, req.Name); err != nil {
		rt.internalError(w, "api: create cluster app: clear stale history failed", err, slog.String("name", req.Name))
		return
	}
	desired := req.toDesiredService()
	desired.ProjectID = req.ProjectID
	gate := desired
	gate.EnvironmentID = envID
	if !rt.directDeployGate(w, r, req.Name) || !rt.policyAdmit(w, r, gate) {
		return
	}
	if rt.refuseUnsignedService(ctx, w, desired) {
		return
	}
	if !rt.deployK8sTarget(w, r, c, dreq) {
		return
	}
	if err := rt.apps.SaveDesiredService(ctx, desired); err != nil {
		rt.internalError(w, "api: create cluster app failed", err, slog.String("name", req.Name))
		return
	}
	// Suspended keeps the local reconciler from also starting a container for it.
	if err := rt.apps.UpdateServiceSuspended(ctx, req.Name, true); err != nil {
		rt.internalError(w, "api: create cluster app: mark remote failed", err, slog.String("name", req.Name))
		return
	}
	if req.ProjectID != "" {
		if err := rt.apps.UpdateServiceProject(ctx, req.Name, req.ProjectID); err != nil {
			rt.internalError(w, "api: create cluster app: assign project failed", err, slog.String("name", req.Name))
			return
		}
	}
	if envID != "" {
		if err := rt.environments.SetServiceEnvironment(ctx, req.Name, envID); err != nil {
			rt.internalError(w, "api: create cluster app: assign environment failed", err, slog.String("name", req.Name))
			return
		}
	}
	if _, err := rt.ensureAppLinked(ctx, req.Name, req.Name); err != nil {
		rt.internalError(w, "api: create cluster app: link to app row failed", err, slog.String("name", req.Name))
		return
	}
	if err := rt.appK8sTargetRows().SetAppK8sTarget(ctx, store.AppK8sTarget{App: req.Name, Cluster: c.Name, Namespace: ns}); err != nil {
		rt.internalError(w, "api: create cluster app: save target failed", err, slog.String("name", req.Name))
		return
	}
	rt.changes.Publish(changeApps, req.Name)
	writeJSON(w, http.StatusCreated, rt.k8sTargetAppResource(ctx, desired, c.Name, ns))
}

func (rt *Router) k8sTargetAppResource(ctx context.Context, svc store.DesiredService, cluster, ns string) appResource {
	if fresh, err := rt.apps.GetDesiredService(ctx, svc.Name); err == nil && fresh != nil {
		svc = *fresh
	}
	res := toAppResource(svc)
	res.Target = &appTarget{Kind: appTargetKindK8s, Cluster: cluster, Namespace: ns}
	return res
}

// updateK8sTargetApp redeploys a cluster app. The target itself cannot move.
func (rt *Router) updateK8sTargetApp(w http.ResponseWriter, r *http.Request, existing store.DesiredService, req appResource, tgt store.AppK8sTarget) {
	ctx := r.Context()
	if req.Target != nil && (req.Target.Cluster != tgt.Cluster || (req.Target.Namespace != "" && req.Target.Namespace != tgt.Namespace)) {
		writeCodedError(w, http.StatusConflict, errCodeK8sTargetImmutable, "a cluster target cannot be changed; create a new app instead")
		return
	}
	if rt.refuseIfEmergencyLocked(w, r) {
		return
	}
	c, ok := rt.k8sTargetGate(w, r, tgt.Cluster)
	if !ok {
		return
	}
	dreq, msg := k8sTargetDeployRequest(req, tgt.Namespace)
	if msg != "" {
		writeCodedError(w, http.StatusBadRequest, errCodeK8sTargetUnsupport, msg)
		return
	}
	next := existing
	next.Image, next.Port, next.Replicas, next.Env, next.Domains = req.Image, req.Port, req.Replicas, req.Env, req.Domains
	gate := next
	if !rt.directDeployGate(w, r, existing.Name) || !rt.policyAdmit(w, r, gate) {
		return
	}
	if rt.refuseUnsignedService(ctx, w, next) {
		return
	}
	if !rt.deployK8sTarget(w, r, c, dreq) {
		return
	}
	rebase := func(fresh store.DesiredService) store.DesiredService {
		fresh.Image, fresh.Port, fresh.Replicas, fresh.Env, fresh.Domains = req.Image, req.Port, req.Replicas, req.Env, req.Domains
		return fresh
	}
	if _, err := store.SaveRebased(ctx, next, rt.apps.GetDesiredService, rt.apps.SaveDesiredService, rebase); err != nil {
		rt.internalError(w, "api: update cluster app failed", err, slog.String("name", existing.Name))
		return
	}
	rt.changes.Publish(changeApps, existing.Name)
	writeJSON(w, http.StatusOK, rt.k8sTargetAppResource(ctx, next, tgt.Cluster, tgt.Namespace))
}

// removeK8sTargetApp takes a cluster app off its cluster before the app row goes. true means the
// answer was written and the delete must stop.
func (rt *Router) removeK8sTargetApp(w http.ResponseWriter, r *http.Request, name string) bool {
	tgt, ok, err := rt.appK8sTargetStrict(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: delete app: read k8s target failed", err, slog.String("name", name))
		return true
	}
	if !ok {
		return false
	}
	r2 := r.Clone(r.Context())
	r2.SetPathValue("name", tgt.Cluster)
	r2.SetPathValue("app", name)
	cw := newK8sCaptureWriter()
	rt.handleRemoveK8sDeployment(cw, r2)
	// A missing deployment record or cluster means there is nothing left to remove there.
	if cw.status/100 != 2 && cw.status != http.StatusNotFound {
		cw.relay(w)
		return true
	}
	if err := rt.appK8sTargetRows().DeleteAppK8sTarget(r.Context(), name); err != nil {
		rt.internalError(w, "api: delete app k8s target failed", err, slog.String("name", name))
		return true
	}
	return false
}
