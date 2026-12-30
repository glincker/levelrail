package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

// deletedNameReserved reports whether name is held by an app inside its undo window.
// restoreConfirmBody is the typed-name confirmation both restore routes require.
type restoreConfirmBody struct {
	Confirm string `json:"confirm"`
}

func (rt *Router) deletedNameReserved(ctx context.Context, name string) bool {
	if rt.recentlyDeleted() == nil {
		return false
	}
	_, err := rt.liveDeleted(ctx, store.RecentlyDeletedApp, name)
	// A store error keeps the name reserved: reusing it could hand over the kept history.
	return !errors.Is(err, store.ErrRecentlyDeletedNotFound)
}

// writeNameTaken answers 409 for a taken app name. A name held by a recently deleted app says
// why, when it frees and what to do, instead of the fallback text.
func (rt *Router) writeNameTaken(ctx context.Context, w http.ResponseWriter, name, fallback string) {
	if name == alerting.DefaultRuleResource {
		writeError(w, http.StatusConflict, fmt.Sprintf("the name %q is reserved for built-in alerts, pick another name", name))
		return
	}
	if rt.recentlyDeleted() == nil {
		writeError(w, http.StatusConflict, fallback)
		return
	}
	e, err := rt.liveDeleted(ctx, store.RecentlyDeletedApp, name)
	if err != nil {
		writeError(w, http.StatusConflict, fallback)
		return
	}
	until := e.DeletedAt.Add(rt.recentlyDeletedWindow(ctx)).UTC().Format("2006-01-02 15:04 MST")
	msg := fmt.Sprintf("an app named %q was deleted and its name is held until %s so the delete can be undone; restore it (apps restore %s), purge it now (apps purge %s --confirm %s), both also under Recently deleted in the dashboard, or pick another name", name, until, name, name, name)
	writeJSON(w, http.StatusConflict, apiError{Error: msg, Code: errCodeAppNameHeld, RequestID: w.Header().Get(requestIDHeader)})
}

// deletedAppEnvironment resolves the environment a deleted app was tagged with; nil when none or gone.
func (rt *Router) deletedAppEnvironment(ctx context.Context, svc store.DesiredService) (*store.EnvironmentRef, error) {
	if svc.EnvironmentID == "" {
		return nil, nil
	}
	var getter interface {
		GetEnvironment(ctx context.Context, id string) (store.Environment, error)
	}
	if g, ok := rt.policies.(interface {
		GetEnvironment(ctx context.Context, id string) (store.Environment, error)
	}); ok {
		getter = g
	} else if g, ok := rt.apps.(interface {
		GetEnvironment(ctx context.Context, id string) (store.Environment, error)
	}); ok {
		getter = g
	}
	if getter == nil {
		return nil, nil
	}
	env, err := getter.GetEnvironment(ctx, svc.EnvironmentID)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &store.EnvironmentRef{ID: env.ID, Name: env.Name, Kind: env.Kind, Scope: env.Scope, ProjectID: env.ProjectID, Protected: env.Protected}, nil
}

// deletedAppOwner is the owner of a deleted app's project, the default team when it had none.
func (rt *Router) deletedAppOwner(ctx context.Context, svc store.DesiredService) (store.ResourceOwner, error) {
	owner := store.ResourceOwner{TeamID: store.DefaultTeamID}
	if svc.ProjectID == "" {
		return owner, nil
	}
	o, err := rt.ownerOfObject(ctx, "project", svc.ProjectID)
	if err != nil && !errors.Is(err, store.ErrProjectNotFound) {
		return owner, err
	}
	return o, nil
}

// deletedVisibleToCaller hides another team's undo entries and, for a restricted caller, other environments.
// A lookup failure hides the row.
func (rt *Router) deletedVisibleToCaller(r *http.Request, e store.RecentlyDeleted) bool {
	scope, _ := callerTeamScope(r.Context())
	if e.Kind != store.RecentlyDeletedApp {
		return rt.deletedDatabaseVisible(r, e)
	}
	if scope == nil {
		return true
	}
	var svc store.DesiredService
	if err := json.Unmarshal([]byte(e.Snapshot), &svc); err != nil {
		return false
	}
	owner, err := rt.deletedAppOwner(r.Context(), svc)
	if err != nil {
		rt.logger.Warn("api: recently deleted: resolve team failed", slog.String("name", e.Name), slog.String("error", err.Error()))
		return false
	}
	return scope.roleFor(&owner) != ""
}

// deletedDatabaseVisible mirrors the team and environment checks of authorizeDatabaseRestore.
func (rt *Router) deletedDatabaseVisible(r *http.Request, e store.RecentlyDeleted) bool {
	scope, _ := callerTeamScope(r.Context())
	if scope != nil && !scope.instance {
		return false
	}
	var snap databaseUndoSnapshot
	if err := json.Unmarshal([]byte(e.Snapshot), &snap); err != nil {
		return false
	}
	placed := store.DesiredService{ProjectID: snap.ProjectID, EnvironmentID: snap.EnvironmentID}
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		return false
	}
	vis, err := rt.principalVisibility(r.Context(), principalType, principalID)
	if err != nil {
		return false
	}
	if vis.Restricted {
		ref, err := rt.deletedAppEnvironment(r.Context(), placed)
		if err != nil || ref == nil || !vis.Allows(ref.ID) {
			return false
		}
	}
	if scope == nil {
		return true
	}
	owner, err := rt.deletedAppOwner(r.Context(), placed)
	if err != nil {
		rt.logger.Warn("api: recently deleted: resolve team failed", slog.String("name", e.Name), slog.String("error", err.Error()))
		return false
	}
	return scope.roleFor(&owner) != ""
}

// authorizeAppPurge applies the restore's principal visibility and policy checks to a purge, so a deny that
// blocks delete and restore also blocks purge. It writes the refusal itself.
func (rt *Router) authorizeAppPurge(w http.ResponseWriter, r *http.Request, e store.RecentlyDeleted) bool {
	const gone = "nothing to purge: the undo window has passed or it was never deleted"
	var svc store.DesiredService
	if err := json.Unmarshal([]byte(e.Snapshot), &svc); err != nil {
		rt.internalError(w, "api: purge app: read snapshot", err, slog.String("name", e.Name))
		return false
	}
	principalType, principalID, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: purge app: resolve caller", err)
		return false
	}
	ref, err := rt.deletedAppEnvironment(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: purge app: resolve environment", err, slog.String("name", e.Name))
		return false
	}
	vis, err := rt.principalVisibility(r.Context(), principalType, principalID)
	if err != nil {
		rt.internalError(w, "api: purge app: resolve visibility", err)
		return false
	}
	if vis.Restricted && (ref == nil || !vis.Allows(ref.ID)) {
		writeError(w, http.StatusNotFound, gone)
		return false
	}
	policies, err := rt.principalPolicies(r.Context(), principalType, principalID)
	if err != nil {
		rt.internalError(w, "api: purge app: load policies", err)
		return false
	}
	if !authorizeResource(abilities, policies, AbilityRoot, "app:"+e.Name, environmentResources(ref)...) {
		writeError(w, http.StatusForbidden, "a policy denies purging this app")
		return false
	}
	return true
}

// authorizeAppRestore runs the checks a restore adds to the route's ability gate: the original team,
// the typed name and the host mounts. It writes the refusal itself.
func (rt *Router) authorizeAppRestore(w http.ResponseWriter, r *http.Request, e store.RecentlyDeleted) bool {
	var svc store.DesiredService
	if err := json.Unmarshal([]byte(e.Snapshot), &svc); err != nil {
		rt.internalError(w, "api: restore app: read snapshot", err, slog.String("name", e.Name))
		return false
	}
	if !rt.authorizeDeletedAppWrite(w, r, svc, e.Name, "nothing to restore: the undo window has passed or it was never deleted", "restoring") {
		return false
	}
	body, ok := decodeJSON[restoreConfirmBody](w, r, 4096, decodeMessage("restore needs confirm set to the exact app name"))
	if !ok {
		return false
	}
	if body.Confirm != e.Name {
		writeError(w, http.StatusBadRequest, "restore needs confirm set to the exact app name")
		return false
	}
	holds, err := rt.restoreJoinsRunKeys(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: restore app: check host mounts", err, slog.String("name", e.Name))
		return false
	}
	if rt.refuseBindMountRun(w, r, svc.BindMounts, holds) {
		return false
	}
	return true
}

// restoreJoinsRunKeys reports that restoring svc puts its host mounts beside shared keys that run code.
func (rt *Router) restoreJoinsRunKeys(ctx context.Context, svc store.DesiredService) (bool, error) {
	if len(svc.BindMounts) == 0 {
		return false, nil
	}
	project, env := svc.ProjectID, svc.EnvironmentID
	// A removed project or environment is dropped by the restore, so it cannot hand over keys.
	if err := rt.fitRestoreTargets(ctx, "", &project, &env); err != nil {
		return false, fmt.Errorf("fit restore targets: %w", err)
	}
	tiers, err := rt.joinedTiers(ctx, project, env)
	if err != nil {
		return false, err
	}
	return rt.tiersHoldRunKeys(ctx, tiers...)
}

// restoreMountRefusal says why whoever asked for the restore may not bring these host mounts back beside such
// keys; "" allows it. A replayed approval answers for its requester, not its approver.
func (rt *Router) restoreMountRefusal(r *http.Request, mounts []store.ServiceBindMount) (string, error) {
	if v := r.Context().Value(riskyApprovedKey{}); v != nil {
		a, _ := v.(store.DeployApproval)
		return rt.bindMountRequesterRefusal(r.Context(), mounts, a.ServiceName, a.RequestedByType, a.RequestedBy)
	}
	if rt.callerHasAbility(r, AbilityRoot) {
		return "", nil
	}
	return msgBindMountRun, nil
}

// authorizeDeletedAppWrite is authorizeDeletedWrite for a deleted app.
func (rt *Router) authorizeDeletedAppWrite(w http.ResponseWriter, r *http.Request, svc store.DesiredService, name, gone, doing string) bool {
	return rt.authorizeDeletedWrite(w, r, svc, "app:"+name, name, gone, doing)
}

// authorizeDeletedWrite checks team, visibility and policies against the snapshot of a deleted resource,
// whose own rows are gone. gone is the answer for a caller who may not know it; doing names the act.
func (rt *Router) authorizeDeletedWrite(w http.ResponseWriter, r *http.Request, svc store.DesiredService, resource, name, gone, doing string) bool {
	principalType, principalID, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: deleted app access: resolve caller", err)
		return false
	}
	scope, _ := callerTeamScope(r.Context())
	caller := deletedWriteCaller{principalType: principalType, principalID: principalID, abilities: abilities, scope: scope}
	status, reason, err := rt.deletedWriteRefusal(r.Context(), caller, svc, resource, gone, doing)
	if err != nil {
		rt.internalError(w, "api: deleted app access", err, slog.String("name", name))
		return false
	}
	if status != 0 {
		writeError(w, status, reason)
		return false
	}
	return true
}

// deletedWriteCaller is who writes to a deleted resource; scope is nil when no team limits them.
type deletedWriteCaller struct {
	principalType, principalID string
	abilities                  []string
	scope                      *teamScope
}

// deletedWriteRefusal answers the status and reason that refuse c, or 0 when the write is allowed.
func (rt *Router) deletedWriteRefusal(ctx context.Context, c deletedWriteCaller, svc store.DesiredService, resource, gone, doing string) (int, string, error) {
	ref, err := rt.deletedAppEnvironment(ctx, svc)
	if err != nil {
		return 0, "", fmt.Errorf("resolve environment: %w", err)
	}
	vis, err := rt.principalVisibility(ctx, c.principalType, c.principalID)
	if err != nil {
		return 0, "", fmt.Errorf("resolve visibility: %w", err)
	}
	if vis.Restricted && (ref == nil || !vis.Allows(ref.ID)) {
		return http.StatusNotFound, gone, nil
	}
	if c.scope != nil {
		owner, err := rt.deletedAppOwner(ctx, svc)
		if err != nil {
			return 0, "", fmt.Errorf("resolve team: %w", err)
		}
		role := c.scope.roleFor(&owner)
		if role == "" {
			return http.StatusNotFound, gone, nil
		}
		if !hasAbility(capAbilities(c.abilities, owner.TeamID, role), AbilityWrite) {
			return http.StatusForbidden, msgTeamRoleTooLow, nil
		}
		if protectedDenied(role, AbilityWrite, ref) {
			return http.StatusForbidden, "this environment is protected, " + doing + " needs an admin or owner", nil
		}
	}
	// The route gate is not resource scoped and the app is gone, so apply its snapshot's environment here.
	policies, err := rt.principalPolicies(ctx, c.principalType, c.principalID)
	if err != nil {
		return 0, "", fmt.Errorf("load policies: %w", err)
	}
	if !authorizeResource(c.abilities, policies, AbilityWrite, resource, environmentResources(ref)...) {
		return http.StatusForbidden, "a policy denies " + doing + " this " + strings.SplitN(resource, ":", 2)[0], nil
	}
	return 0, "", nil
}

// existingVolume names the first of svc's volumes already on its node, confirmed present; "" when none or unknown.
// A volume left by a deleted app of the same name would otherwise be mounted by the next one.
func (rt *Router) existingVolume(ctx context.Context, svc store.DesiredService) string {
	if rt.backupProtection == nil || rt.execRuntime == nil {
		return ""
	}
	nodeRuntime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		return ""
	}
	for _, v := range svc.Volumes {
		if v.Name == "" {
			continue
		}
		if exists, known, err := rt.backupProtection.VolumeExists(ctx, nodeRuntime, v.Name); err == nil && known && exists {
			return v.Name
		}
	}
	return ""
}

// missingRestoreVolume names the first volume confirmed absent. A node that cannot answer is not a refusal.
func (rt *Router) missingRestoreVolume(ctx context.Context, svc store.DesiredService) string {
	if rt.backupProtection == nil || rt.execRuntime == nil {
		return ""
	}
	nodeRuntime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		return ""
	}
	for _, v := range svc.Volumes {
		if v.Name == "" || v.Name == deploy.NextImageCacheVolume(svc.Name) {
			continue
		}
		exists, known, err := rt.backupProtection.VolumeExists(ctx, nodeRuntime, v.Name)
		if err == nil && known && !exists {
			return v.Name
		}
	}
	return ""
}

// authorizeDatabaseRestore keeps database restores instance wide, then applies the deleted resource checks
// to the project and environment the database was deleted from.
func (rt *Router) authorizeDatabaseRestore(w http.ResponseWriter, r *http.Request, e store.RecentlyDeleted) bool {
	name := e.Name
	if scope, _ := callerTeamScope(r.Context()); scope != nil && !scope.instance {
		writeError(w, http.StatusForbidden, msgInstanceOnly)
		return false
	}
	var snap databaseUndoSnapshot
	if err := json.Unmarshal([]byte(e.Snapshot), &snap); err != nil {
		rt.internalError(w, "api: restore database: read snapshot", err, slog.String("name", name))
		return false
	}
	placed := store.DesiredService{ProjectID: snap.ProjectID, EnvironmentID: snap.EnvironmentID}
	if !rt.authorizeDeletedWrite(w, r, placed, "database:"+name, name, "nothing to restore: the undo window has passed or it was never deleted", "restoring") {
		return false
	}
	body, ok := decodeJSON[restoreConfirmBody](w, r, 4096, decodeMessage("restore needs confirm set to the exact database name"))
	if !ok {
		return false
	}
	if body.Confirm != name {
		writeError(w, http.StatusBadRequest, "restore needs confirm set to the exact database name")
		return false
	}
	return true
}
