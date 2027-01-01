package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// cloneAppRequest is POST /api/v1/apps/{name}/clone's body.
type cloneAppRequest struct {
	NewName string `json:"new_name"`
	// CopySecrets re-encrypts the source's secret values under the clone's
	// own slot bindings; the caller must hold read:sensitive.
	CopySecrets bool `json:"copy_secrets,omitempty"`
	// Domains is "none" (default) or "suffix", which derives each clone
	// domain by appending DomainSuffix to the first label.
	Domains      string `json:"domains,omitempty"`
	DomainSuffix string `json:"domain_suffix,omitempty"`
	// EnvironmentID places the clone in an environment of the source's project.
	EnvironmentID string `json:"environment_id,omitempty"`
	// CopyData copies the source's own volume data on the source's node; the
	// caller must hold write:sensitive, as for a volume export and import.
	CopyData bool `json:"copy_data,omitempty"`
}

// handleCloneApp duplicates {name}'s desired state under req.NewName, with the same 409 conflict rule as handleCreateApp.
// Domains, secret values and NodeID do not carry over: domains would collide, secret keys are scoped per service, and placement is a deliberate follow-up.
// ProjectID carries over, since a project is a pure organizational label.
func (rt *Router) handleCloneApp(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	req, ok := decodeJSON[cloneAppRequest](w, r, maxCloneAppBody)
	if !ok {
		return
	}
	if req.NewName == "" {
		writeError(w, http.StatusBadRequest, "new_name is required")
		return
	}

	if err := spec.ValidateNewAppName(req.NewName); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.CopySecrets && !rt.authorizeRefs(w, r, AbilityReadSensitive, notFoundAs(http.StatusForbidden, "copying secret values requires read:sensitive on the source app"), appRef(name)) {
		return
	}
	if req.CopyData && !rt.authorizeCloneData(w, r, name, req) {
		return
	}
	if req.CopySecrets && rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured")
		return
	}
	cloneDomains, err := cloneDomainsFor(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	source, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: clone app: load source failed", err, slog.String("name", name))
		return
	}

	// Held through the row save and secret copy; released before any rollback, which takes the lock itself.
	unlockName := lockAppName(req.NewName)
	defer unlockName()

	// Covers the undo-window name reservation too; it also rejects a self-clone as a conflict instead of overwriting the source.
	if ferr := rt.appNameFree(r.Context(), req.NewName); errors.Is(ferr, errAppNameTaken) {
		rt.writeNameTaken(r.Context(), w, req.NewName, "an app with this name already exists")
		return
	} else if ferr != nil {
		rt.internalError(w, "api: clone app: check new name failed", ferr, slog.String("new_name", req.NewName))
		return
	}
	_, err = rt.apps.GetDesiredService(r.Context(), req.NewName)
	if err == nil {
		writeError(w, http.StatusConflict, "an app with this name already exists")
		return
	}
	if !errors.Is(err, store.ErrServiceNotFound) {
		rt.internalError(w, "api: clone app: check new name failed", err, slog.String("new_name", req.NewName))
		return
	}
	if taken, merr := rt.stackNameTaken(r.Context(), req.NewName); merr != nil {
		rt.internalError(w, "api: clone app: check stack name failed", merr, slog.String("new_name", req.NewName))
		return
	} else if taken {
		writeError(w, http.StatusConflict, "an app with this name already exists")
		return
	}
	if !rt.refuseDeniedNewName(w, r, req.NewName) {
		return
	}

	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusBadRequest, errCloneEnvironmentMsg), environmentRef(req.EnvironmentID)) {
		return
	}
	if err := rt.validateCloneEnvironment(r.Context(), *source, req.EnvironmentID); err != nil {
		var bad errCloneRequest
		if errors.As(err, &bad) {
			writeError(w, http.StatusBadRequest, bad.Error())
			return
		}
		rt.internalError(w, "api: clone app: check environment failed", err, slog.String("new_name", req.NewName))
		return
	}

	clone := cloneDesiredService(*source, req.NewName, deriveCloneDomains(source.Domains, cloneDomains))
	rt.dropBindMountsUnlessRoot(r, &clone)
	// Checked against the source: the clone starts without its access rules.
	if !rt.refuseGuardedLANNames(w, r, name, clone.Domains) {
		return
	}
	// Vault refs and the registry credential resolve to secrets: only a reader of the source keeps them.
	denied, derr := rt.firstDeniedRef(r, AbilityReadSensitive, []resourceRef{appRef(name)})
	if derr != nil {
		rt.internalError(w, "api: clone app: secret read check failed", derr, slog.String("name", name))
		return
	}
	if denied != nil {
		stripCloneSecretRefs(&clone)
	}
	wiring, werr := rt.allowedCloneWiring(r, *source)
	if werr != nil {
		rt.internalError(w, "api: clone app: authorize app wiring failed", werr, slog.String("name", name))
		return
	}
	wiring.strip(&clone)
	// A duplicate has no sibling services, so a dependency on one would never start.
	clonedStack{}.keepSiblingDependencies(*source, &clone)
	// A duplicate is a standalone app: a volume a sibling owns becomes its own empty copy.
	clone.Volumes = cloneServiceVolumes(*source, req.NewName, map[string]string{})
	if other, err := rt.cloneVolumeConflict(r.Context(), clone); err != nil {
		rt.internalError(w, "api: clone app: check volume owners failed", err, slog.String("new_name", req.NewName))
		return
	} else if other != "" {
		writeError(w, http.StatusConflict, fmt.Sprintf("a volume of the clone is also held by app %q: pick another name", other))
		return
	}
	clone.ProjectID = source.ProjectID
	if rt.refuseUnsignedService(r.Context(), w, clone) {
		return
	}
	if st, msg := rt.checkServiceImageRepo(r.Context(), clone); st != 0 {
		writeError(w, st, msg)
		return
	}
	gated := clone
	gated.EnvironmentID = req.EnvironmentID
	if !rt.policyGateNewApps(w, r, []store.DesiredService{gated}) {
		rt.releaseImageRepoClaim(r.Context(), req.NewName)
		return
	}
	var data *cloneDataPlan
	if req.CopyData {
		if data, ok = rt.planCloneData(w, r, *source, clone, req.EnvironmentID); !ok {
			rt.releaseImageRepoClaim(r.Context(), req.NewName)
			return
		}
	}
	defer data.done()
	if err := rt.saveClone(r.Context(), clone, data); err != nil {
		if errors.Is(err, store.ErrServiceExists) {
			// The image repo claim now belongs to the other app, so it is not released here.
			rt.writeNameTaken(r.Context(), w, req.NewName, "an app with this name already exists")
			return
		}
		rt.releaseImageRepoClaim(r.Context(), req.NewName)
		var domainTaken *store.ErrDomainTaken
		if errors.As(err, &domainTaken) {
			writeError(w, http.StatusConflict, rt.domainTakenMessage(r, domainTaken))
			return
		}
		rt.internalError(w, "api: clone app failed", err, slog.String("name", name), slog.String("new_name", req.NewName))
		return
	}

	made, err := rt.cloneTarget(r.Context(), req.NewName)
	if err != nil {
		// The name lock is still held, so the row is this clone.
		rt.rollbackNewClone(r.Context(), req.NewName)
		rt.releaseImageRepoClaim(r.Context(), req.NewName)
		rt.internalError(w, "api: clone app: identify clone failed", err, slog.String("new_name", req.NewName))
		return
	}
	if err := rt.copyEnvSettings(r.Context(), name, req.NewName); err != nil {
		unlockName()
		rt.rollbackCloneOf(r.Context(), req.NewName, clone.AppID, made)
		rt.internalError(w, "api: clone app: copy variable protection failed", err, slog.String("new_name", req.NewName))
		return
	}
	if source.ProjectID != "" {
		if err := rt.apps.UpdateServiceProject(r.Context(), req.NewName, source.ProjectID); err != nil {
			unlockName()
			rt.rollbackCloneOf(r.Context(), req.NewName, clone.AppID, made)
			rt.internalError(w, "api: clone app: assign project failed", err, slog.String("new_name", req.NewName), slog.String("project_id", source.ProjectID))
			return
		}
	}

	// Only the files this caller may carry get their secret contents copied.
	extras := *source
	extras.Files = clone.Files
	err = rt.applyCloneExtras(r.Context(), extras, req)
	if err == nil {
		err = rt.saveCloneAttachment(r.Context(), clone)
	}
	if err != nil {
		unlockName()
		rt.rollbackCloneOf(r.Context(), req.NewName, clone.AppID, made)
		var bad errCloneRequest
		if errors.As(err, &bad) {
			writeError(w, http.StatusBadRequest, bad.Error())
			return
		}
		rt.internalError(w, "api: clone app: apply options failed", err, slog.String("new_name", req.NewName))
		return
	}

	unlockName()

	rt.copyVariableNotes(r.Context(), name, req.NewName)
	rt.copyResourceNotes(r, store.LabelKindApp, name, req.NewName)
	if data != nil && !rt.copyCloneData(w, r, *source, req.NewName, made, data) {
		return
	}

	cloned, err := rt.apps.GetDesiredService(r.Context(), req.NewName)
	if err != nil {
		rt.internalError(w, "api: clone app: reload after clone failed", err, slog.String("new_name", req.NewName))
		return
	}
	writeJSON(w, http.StatusCreated, rt.appOut(r.Context(), *cloned))
}
