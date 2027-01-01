package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// ComposeRevisionStore is the store surface compose stacks need for history and rollback.
type ComposeRevisionStore interface {
	AddComposeRevision(ctx context.Context, rev store.ComposeRevision) (int, error)
	ListComposeRevisions(ctx context.Context, appID string, limit int) ([]store.ComposeRevision, error)
	GetComposeRevision(ctx context.Context, appID string, revision int) (store.ComposeRevision, error)
	ListComposeApps(ctx context.Context) ([]string, error)
	DeleteComposeRevisions(ctx context.Context, appID string) error
}

// Stack phases, a rollup over every member service's Ready condition.
const (
	composePhaseRunning     = "running"
	composePhaseProgressing = "progressing"
	composePhaseDegraded    = "degraded"
	composePhaseFailed      = "failed"
	composePhaseStopped     = "stopped"
)

type composeDeployOpts struct {
	// databaseLinks are managed database env refs per compose service key.
	databaseLinks map[string]map[string]store.DatabaseEnvRef
	// nameLocked: the caller already holds composeGitLock then lockAppName for the name.
	nameLocked bool
	// sameStack: the caller checked under the lock that this is still the stack it was allowed to change.
	sameStack  bool
	isTrial    bool
	profiles   []string
	source     string
	templateID string
	// repoPath is the repository file a git deploy read.
	repoPath string
	// createOnly refuses a taken stack or service name, so a paste never replaces anything.
	createOnly bool
	// replacePlain is set when the caller confirmed that the stack replaces a plain app of the same name.
	replacePlain bool
	// protectFrom maps a new member to the app whose variable protection it takes over.
	protectFrom map[string]string
	// projectID scopes the policy gate for services a first deploy adds.
	projectID string
	// interpEnv is the install form's env, counted as the app env on a first deploy.
	interpEnv map[string]string
	// promptedArgs are install-form values for command placeholders; sealed per app, never interpolated.
	promptedArgs map[string]string
	// variables are caller supplied ${VAR} values; they win over the app's current env.
	variables map[string]string
	// saved are the base revision's ${VAR} values, used only where nothing current or supplied has one.
	saved map[string]string
	// suspended saves every service stopped, so an import never runs until asked.
	suspended bool
	// actor names a deploy with no request caller, such as git:<sha> for a push.
	actor string
	// noCaller marks a push deploy: name collisions are refused outright.
	noCaller bool
	// capGrants are the per-service cap_add values a template manifest declared and the install approved.
	capGrants map[string][]string
	// baseRevision, when set, is the revision an in-place edit started from.
	baseRevision int
	// dropUngrantedCaps lets a rollback drop a Review or Elevated cap_add the current policy no longer grants.
	dropUngrantedCaps bool
	// choices are the port answers sent with this deploy; choicesApproved marks a replayed hold.
	choices         []compose.PortChoice
	choicesApproved bool
	// capGate sees the caps this deploy would newly add, under the app lock and computed
	// from the translated services; it writes the refusal and returns false to stop.
	capGate func(added []string) bool
	// addedCaps, when set, receives the newly added caps once the gate has passed.
	addedCaps *[]string
	// node is the request-level node every service lacking x-levelrail-node is pinned to.
	node *nodeTarget
	// approved marks the replay of an approved hold; allowBindMounts carries the
	// requester's root check from hold time, since a replay has no caller.
	approved        bool
	allowBindMounts bool
	// policyOverride is the audited escape hatch, read from the request query.
	policyOverride policyOverride
	// built holds the images this deploy just built, keyed by image reference.
	built map[string]deploy.ImageResolution
	// preview isolates a pull request copy of the stack; no revision, backups or env contract.
	preview *composePreview
	// setup holds the login page and connects mail on a template's first deploy.
	setup *templateSetup
}

type composeServiceStatus struct {
	Key              string   `json:"key"`
	Name             string   `json:"name"`
	Image            string   `json:"image"`
	Port             int      `json:"port,omitempty"`
	Domains          []string `json:"domains,omitempty"`
	DependsOn        []string `json:"depends_on,omitempty"`
	DependsOnHealthy []string `json:"depends_on_healthy,omitempty"`
	Volumes          []string `json:"volumes,omitempty"`
	Replicas         int      `json:"replicas"`
	Suspended        bool     `json:"suspended,omitempty"`
	Ready            string   `json:"ready"`
	Reason           string   `json:"reason,omitempty"`
	Message          string   `json:"message,omitempty"`
	Since            string   `json:"since,omitempty"`
	// Protected members refuse a deploy or rollback that would change or remove them.
	Protected       bool   `json:"protected,omitempty"`
	ProtectedReason string `json:"protected_reason,omitempty"`
}

type composeStackResource struct {
	AppID      string   `json:"app_id"`
	Phase      string   `json:"phase"`
	Revision   int      `json:"revision,omitempty"`
	DeployedAt string   `json:"deployed_at,omitempty"`
	Source     string   `json:"source,omitempty"`
	TemplateID string   `json:"template_id,omitempty"`
	Profiles   []string `json:"profiles,omitempty"`
	// ComposeDigest is sha256 of the latest revision body as received, computed on read.
	ComposeDigest string                 `json:"compose_digest,omitempty"`
	Services      []composeServiceStatus `json:"services"`
}

func (rt *Router) composeRevisionStore() ComposeRevisionStore {
	s, _ := rt.apps.(ComposeRevisionStore)
	return s
}

func splitProfiles(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// recordComposeRevision is best effort: the stack already deployed, a
// missing history row only costs a rollback target.
func (rt *Router) recordComposeRevision(r *http.Request, appID string, body []byte, opts composeDeployOpts) int {
	revs := rt.composeRevisionStore()
	if revs == nil {
		return 0
	}
	actor := opts.actor
	if actor == "" {
		actor = rt.pipelineActor(r)
	}
	n, err := revs.AddComposeRevision(r.Context(), store.ComposeRevision{
		AppID: appID, Compose: string(body), Profiles: opts.profiles, Source: opts.source,
		TemplateID: opts.templateID, CreatedBy: actor, RepoPath: opts.repoPath,
	})
	if err != nil {
		rt.logger.Error("api: compose: record revision failed", slog.String("error", err.Error()), slog.String("app", appID))
		return 0
	}
	rt.saveComposeVariables(r.Context(), appID, n, opts.variables)
	return n
}

// composeStackPhase rolls member conditions into one phase.
func composeStackPhase(services []composeServiceStatus) string {
	if len(services) == 0 {
		return composePhaseStopped
	}
	var ready, failed, suspended int
	for _, s := range services {
		switch {
		case s.Suspended:
			suspended++
		case s.Ready == string(reconcile.ConditionTrue):
			ready++
		case s.Ready == string(reconcile.ConditionFalse):
			failed++
		}
	}
	switch {
	case suspended == len(services):
		return composePhaseStopped
	case ready+suspended == len(services):
		return composePhaseRunning
	case failed == len(services):
		return composePhaseFailed
	case failed > 0:
		return composePhaseDegraded
	default:
		return composePhaseProgressing
	}
}

// loadComposeStack builds the stack view; ok is false (response written)
// when appID has no member services.
func (rt *Router) loadComposeStack(w http.ResponseWriter, r *http.Request, appID string) (composeStackResource, []store.DesiredService, bool) {
	services, err := rt.appGroups.ListServicesByApp(r.Context(), appID)
	if err != nil {
		rt.internalError(w, "api: compose: list services failed", err, slog.String("app", appID))
		return composeStackResource{}, nil, false
	}
	if len(services) == 0 {
		writeError(w, http.StatusNotFound, "compose app not found")
		return composeStackResource{}, nil, false
	}
	names := make([]string, len(services))
	for i, s := range services {
		names[i] = applicationControllerName(s.Name)
	}
	conds, err := rt.deploys.GetConditionsForControllers(r.Context(), names)
	if err != nil {
		rt.internalError(w, "api: compose: load conditions failed", err, slog.String("app", appID))
		return composeStackResource{}, nil, false
	}
	out := composeStackResource{AppID: appID, Services: make([]composeServiceStatus, 0, len(services))}
	for _, s := range services {
		out.Services = append(out.Services, composeServiceView(appID, s, conds[applicationControllerName(s.Name)]))
	}
	rt.fillComposeLocks(r.Context(), out.Services)
	sort.Slice(out.Services, func(i, j int) bool { return out.Services[i].Key < out.Services[j].Key })
	out.Phase = composeStackPhase(out.Services)
	if revs := rt.composeRevisionStore(); revs != nil {
		if rev, err := revs.GetComposeRevision(r.Context(), appID, 0); err == nil {
			out.Revision, out.Source, out.TemplateID, out.Profiles = rev.Revision, rev.Source, rev.TemplateID, rev.Profiles
			out.DeployedAt = rev.CreatedAt.UTC().Format(time.RFC3339)
			sum := sha256.Sum256([]byte(rev.Compose))
			out.ComposeDigest = "sha256:" + hex.EncodeToString(sum[:])
		}
	}
	return out, services, true
}

func composeServiceView(appID string, s store.DesiredService, conds []reconcile.Condition) composeServiceStatus {
	v := composeServiceStatus{
		Key: strings.TrimPrefix(s.Name, appID+"-"), Name: s.Name, Image: s.Image, Port: s.Port, Domains: s.Domains,
		DependsOn: s.DependsOn, DependsOnHealthy: s.DependsOnHealthy, Replicas: s.Replicas, Suspended: s.Suspended,
		Ready: string(reconcile.ConditionUnknown),
	}
	for _, vol := range s.Volumes {
		v.Volumes = append(v.Volumes, vol.Name+":"+vol.ContainerPath)
	}
	for _, c := range conds {
		if c.Type != reconcile.ConditionTypeReady {
			continue
		}
		v.Ready, v.Reason, v.Message = string(c.Status), c.Reason, c.Message
		if !c.LastTransitionTime.IsZero() {
			v.Since = c.LastTransitionTime.UTC().Format(time.RFC3339)
		}
	}
	return v
}

// handleGetComposeStack handles GET /api/v1/apps/{name}/compose.
func (rt *Router) handleGetComposeStack(w http.ResponseWriter, r *http.Request) {
	stack, _, ok := rt.loadComposeStack(w, r, r.PathValue("name"))
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, stack)
}

type composeStackListItem struct {
	AppID      string `json:"app_id"`
	Phase      string `json:"phase"`
	Revision   int    `json:"revision"`
	Services   int    `json:"services"`
	DeployedAt string `json:"deployed_at,omitempty"`
	TemplateID string `json:"template_id,omitempty"`
}

type appMembersBatcher interface {
	ListServicesByApps(ctx context.Context, appIDs []string) (map[string][]store.DesiredService, error)
}

// composeStackMembers reads the members of every stack in one query where the store can.
func (rt *Router) composeStackMembers(ctx context.Context, ids []string) (map[string][]store.DesiredService, error) {
	if b, ok := rt.appGroups.(appMembersBatcher); ok {
		return b.ListServicesByApps(ctx, ids)
	}
	out := make(map[string][]store.DesiredService, len(ids))
	for _, id := range ids {
		services, err := rt.appGroups.ListServicesByApp(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("app %q: %w", id, err)
		}
		out[id] = services
	}
	return out, nil
}

// handleListComposeStacks handles GET /api/v1/compose: every app deployed from a compose file.
func (rt *Router) handleListComposeStacks(w http.ResponseWriter, r *http.Request) {
	revs := rt.composeRevisionStore()
	if revs == nil {
		writeError(w, http.StatusNotImplemented, "compose history is not available on this store")
		return
	}
	ids, err := revs.ListComposeApps(r.Context())
	if err != nil {
		rt.internalError(w, "api: compose: list stacks failed", err)
		return
	}
	stacks, err := rt.composeStackMembers(r.Context(), ids)
	if err != nil {
		rt.internalError(w, "api: compose: list services failed", err)
		return
	}
	var names []string
	for _, id := range ids {
		for _, s := range stacks[id] {
			names = append(names, applicationControllerName(s.Name))
		}
	}
	var conds map[string][]reconcile.Condition
	if len(names) > 0 {
		conds, err = rt.deploys.GetConditionsForControllers(r.Context(), names)
		if err != nil {
			rt.internalError(w, "api: compose: load conditions failed", err)
			return
		}
	}
	out := make([]composeStackListItem, 0, len(ids))
	for _, id := range ids {
		services := stacks[id]
		if len(services) == 0 {
			continue
		}
		item := composeStackListItem{AppID: id, Services: len(services)}
		views := make([]composeServiceStatus, 0, len(services))
		for _, s := range services {
			views = append(views, composeServiceView(id, s, conds[applicationControllerName(s.Name)]))
		}
		item.Phase = composeStackPhase(views)
		if rev, err := revs.GetComposeRevision(r.Context(), id, 0); err == nil {
			item.Revision, item.TemplateID = rev.Revision, rev.TemplateID
			item.DeployedAt = rev.CreatedAt.UTC().Format(time.RFC3339)
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"stacks": out})
}

type composeRedeployRequest struct {
	Service string `json:"service,omitempty"`
}

// handleRedeployCompose handles POST /api/v1/apps/{name}/compose/redeploy:
// recreate every member's containers, or only body.service's.
func (rt *Router) handleRedeployCompose(w http.ResponseWriter, r *http.Request) {
	appID := r.PathValue("name")
	var req composeRedeployRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if !rt.deployGateWithHint(w, r, appID, hintComposeRedeployProtected) {
		return
	}
	mu := composeGitLock(appID)
	mu.Lock()
	defer mu.Unlock()
	_, services, ok := rt.loadComposeStack(w, r, appID)
	if !ok {
		return
	}
	var targets []store.DesiredService
	for _, s := range services {
		if req.Service == "" || s.Name == appID+"-"+req.Service {
			targets = append(targets, s)
		}
	}
	// Every member is checked before the first restart, so a refusal never leaves the stack half redeployed.
	if rt.refuseLockedRecreate(w, r, appID, targets) {
		return
	}
	for _, s := range targets {
		// A redeploy releases saved changes, so a full node refuses the whole stack before any restart.
		if rt.refuseRestartNow(w, r, s) || rt.refuseNodeFull(r.Context(), w, s.NodeID) {
			return
		}
	}
	contractDone, cok := rt.envContractDeployGuardAll(w, r, targets)
	if !cok {
		return
	}
	var restarted []string
	for _, s := range services {
		if req.Service != "" && s.Name != appID+"-"+req.Service {
			continue
		}
		if err := rt.restartRequested(r.Context(), s.Name, s.Suspended); err != nil {
			rt.internalError(w, "api: compose: redeploy service failed", err, slog.String("service", s.Name))
			return
		}
		if !s.Suspended {
			rt.recordRestartAttempt(r.Context(), s.Name)
		}
		restarted = append(restarted, s.Name)
	}
	if len(restarted) == 0 {
		writeError(w, http.StatusNotFound, "service "+req.Service+" is not part of this compose app")
		return
	}
	rt.nudgeReconciler()
	rt.changes.Publish(changeCompose, appID)
	contractDone()
	writeJSON(w, http.StatusAccepted, map[string]any{"app_id": appID, "restarted": restarted})
}

// refuseIfServiceProtected refuses a teardown when any member service is protected,
// because only the member apps exist to be protected, never the compose App itself.
func (rt *Router) refuseIfServiceProtected(w http.ResponseWriter, r *http.Request, appID string) bool {
	if rt.appGroups == nil {
		return false
	}
	services, err := rt.appGroups.ListServicesByApp(r.Context(), appID)
	if err != nil {
		rt.internalError(w, "api: compose: list services failed", err, slog.String("app", appID))
		return true
	}
	for _, s := range services {
		if rt.refuseIfProtected(w, r, s.Name) {
			return true
		}
	}
	return false
}

// refuseIfServiceProtectedEnvironment applies the protected environment gate to every member of a compose app.
func (rt *Router) refuseIfServiceProtectedEnvironment(w http.ResponseWriter, r *http.Request, appID string) bool {
	if rt.appGroups == nil {
		return false
	}
	services, err := rt.appGroups.ListServicesByApp(r.Context(), appID)
	if err != nil {
		rt.internalError(w, "api: compose: list services failed", err, slog.String("app", appID))
		return true
	}
	for _, s := range services {
		if rt.refuseIfProtectedEnvironment(w, r, s.Name, hintDeleteProtected) {
			return true
		}
	}
	return false
}

// refuseComposeDownHeld applies the delete approval hold to a stack. A stack has no
// single approval to replay, so a held stack is refused and its members go through the held delete.
func (rt *Router) refuseComposeDownHeld(w http.ResponseWriter, r *http.Request, appID string) bool {
	if r.Context().Value(riskyApprovedKey{}) != nil {
		return false
	}
	members, err := rt.composeMembers(r.Context(), appID)
	if errors.Is(err, store.ErrServiceNotFound) {
		return false
	}
	if err != nil {
		rt.internalError(w, "api: compose: down: list members failed", err, slog.String("app", appID))
		return true
	}
	for _, m := range members {
		if _, held, _ := rt.riskyAppGate(r.Context(), m.EnvironmentID); held {
			writeError(w, http.StatusConflict, "this stack is in a project that holds deletes for approval: delete its apps with DELETE /api/v1/apps/{name} so each is held for approval")
			return true
		}
	}
	return false
}

// handleComposeDown handles DELETE /api/v1/apps/{name}/compose: removes
// every member, its containers and history. Named volumes are kept unless
// ?volumes=true, which additionally needs AbilityWriteSensitive.
func (rt *Router) handleComposeDown(w http.ResponseWriter, r *http.Request) {
	appID := r.PathValue("name")
	// Same guard as DELETE /apps/{name}: protection must stop a whole compose teardown too.
	if rt.refuseIfProtected(w, r, appID) || rt.refuseIfServiceProtected(w, r, appID) {
		return
	}
	if rt.refuseComposeDownHeld(w, r, appID) {
		return
	}
	removeVolumes := r.URL.Query().Get("volumes") == "true"
	if rt.refuseIfServiceProtectedEnvironment(w, r, appID) {
		return
	}
	if removeVolumes && !rt.callerHasAbility(r, AbilityWriteSensitive) {
		writeError(w, http.StatusForbidden, "removing volumes deletes data and requires the write-sensitive ability")
		return
	}
	// The lock keeps a push deploy from saving members while they are removed.
	mu := composeGitLock(appID)
	mu.Lock()
	defer mu.Unlock()
	_, services, ok := rt.loadComposeStack(w, r, appID)
	if !ok {
		return
	}
	going := make(map[string]bool, len(services))
	for _, s := range services {
		going[s.Name] = true
	}
	if denied, err := rt.siteDeniedWithServices(r, appID, going); err != nil {
		rt.internalError(w, "api: compose: down: check static sites failed", err, slog.String("app", appID))
		return
	} else if denied != "" {
		writeError(w, http.StatusForbidden, deniedSiteMessage(denied))
		return
	}
	// Checked for every member before the first delete, so a cluster app never leaves a half removed stack.
	for _, s := range services {
		if err := rt.clusterDeleteBlock(r.Context(), s.Name); errors.Is(err, errAppOnCluster) {
			writeError(w, http.StatusConflict, s.Name+": "+err.Error())
			return
		} else if err != nil {
			rt.internalError(w, "api: compose: down: check cluster target failed", err, slog.String("service", s.Name))
			return
		}
	}
	resp := map[string]any{"app_id": appID}
	var removed, pending, volumes, volumeErrors []string
	for _, s := range services {
		teardownErr, err := rt.deleteApp(withWholeAppDelete(r.Context()), s.Name)
		if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			rt.internalError(w, "api: compose: down: delete service failed", err, slog.String("service", s.Name))
			return
		}
		removed = append(removed, s.Name)
		if teardownErr != nil {
			pending = append(pending, s.Name)
		}
		for _, v := range s.Volumes {
			volumes = append(volumes, v.Name)
		}
	}
	if removeVolumes && rt.orphanedVolumes != nil {
		var kept []string
		for _, v := range volumes {
			if prot, why := rt.volumeLock(v); prot {
				volumeErrors = append(volumeErrors, v+": kept, "+why)
				continue
			}
			if err := rt.orphanedVolumes.RemoveVolume(r.Context(), v); err != nil {
				volumeErrors = append(volumeErrors, v+": "+err.Error())
				continue
			}
			kept = append(kept, v)
		}
		resp["volumes_removed"] = kept
	} else {
		resp["volumes_kept"] = volumes
	}
	if revs := rt.composeRevisionStore(); revs != nil {
		if err := revs.DeleteComposeRevisions(r.Context(), appID); err != nil {
			rt.logger.Error("api: compose: down: delete revisions failed", slog.String("error", err.Error()), slog.String("app", appID))
		}
	}
	rt.cancelWaitingComposeAttempts(r.Context(), appID)
	rt.nudgeReconciler()
	resp["removed"] = removed
	if len(pending) > 0 {
		resp["teardown_pending"] = pending
	}
	if len(volumeErrors) > 0 {
		resp["volume_errors"] = volumeErrors
	}
	rt.changes.Publish(changeCompose, appID)
	writeJSON(w, http.StatusOK, resp)
}
