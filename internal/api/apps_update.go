package api

import (
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"reflect"
	"slices"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

// appUpdateResponse adds the build-time env hint to the saved app; the
// rebuild itself stays an explicit user action.
type appUpdateResponse struct {
	appResource
	RebuildRequired bool     `json:"rebuild_required,omitempty"`
	RebuildKeys     []string `json:"rebuild_keys,omitempty"`
	// Warning says a new image could not be verified; the change is saved anyway.
	Warning string `json:"warning,omitempty"`
}

// handleUpdateApp changes an app's settings such as image, port, resources and project.
//
// handleUpdateApp handles PUT /api/v1/apps/{name}. A field the body omits
// keeps its stored value; an explicit empty value or null clears it.
func (rt *Router) handleUpdateApp(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if rt.refuseIfProtected(w, r, name) {
		return
	}

	var req appResource
	sent, ok := decodeAppUpdate(w, r, &req)
	if !ok {
		return
	}
	req.Name = name // the path is authoritative, not whatever the body claims
	if len(req.Secrets) > 0 {
		writeError(w, http.StatusBadRequest, "secret values cannot be set through this endpoint: use PUT /api/v1/apps/{name}/secrets/{key}")
		return
	}

	defer lockAppName(name)()
	existing, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: update app: check existing failed", err, slog.String("name", name))
		return
	}
	if refuseBuildOnly(w, *existing) {
		return
	}
	mergeOmittedAppFields(&req, *existing, sent)
	runChosen := req.Image != existing.Image || !slices.Equal(req.Command, existing.Command) ||
		(req.Entrypoint != nil && !slices.Equal(req.Entrypoint, existing.Entrypoint))
	if rt.refuseBindMountRun(w, r, existing.BindMounts, runChosen) {
		return
	}
	if tgt, ok := rt.appK8sTargetOf(r.Context(), name); ok {
		rt.updateK8sTargetApp(w, r, *existing, req, tgt)
		return
	}
	if req.Target != nil {
		writeCodedError(w, http.StatusConflict, errCodeK8sTargetImmutable, "a cluster target can only be set when the app is created")
		return
	}

	if !rt.admitReadOnlyRootChange(w, r, existing, req.Resources) {
		return
	}

	if dup := newEnvSecretOverlap(req.Env, req.SecretEnv, existing.Env, store.SecretEnvNames(existing.SecretEnv)); len(dup) > 0 {
		writeError(w, http.StatusConflict, dualCopyMessage(dup))
		return
	}
	if msg := rt.updateEnvRefusal(r.Context(), req.Env, req.SecretEnv, existing); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if rt.refuseModelOwned(w, r, name, addedEnvNames(req, *existing)...) {
		return
	}
	if !rt.vetSecretRefs(w, r, name, existing.EnvironmentID, existing.VaultEnv, &req) {
		return
	}
	// Only submitted labels are validated; the platform's own stored ones are never dropped.
	reserved := reservedLabels(existing.Labels)
	req.Labels = withoutStoredLabels(req.Labels, reserved)
	if err := validateAppUpdate(req, *existing); err != nil {
		writeAppInvalid(w, err)
		return
	}
	req.Labels = withStoredLabels(req.Labels, reserved)
	req.Domains = canonicalSubmittedDomains(req.Domains, existing.Domains)
	if err := rt.checkThroughputCaps(r.Context(), req.Resources); err != nil {
		writeAppInvalid(w, err)
		return
	}
	if err := rt.checkGPUChange(r.Context(), existing.NodeID, req.Resources, existing.Resources); err != nil {
		writeAppInvalid(w, err)
		return
	}
	if sent["dns_names"] {
		if err := rt.checkAppDNSNames(r.Context(), name, &req.DNSNames); err != nil {
			writeAppInvalid(w, err)
			return
		}
	}
	if err := rt.checkReplicaCap(r.Context(), req.Replicas); err != nil {
		writeAppInvalid(w, err)
		return
	}
	if !rt.requireWildcardDNS01(w, r, req.Domains, existing.Domains) {
		return
	}
	if !rt.refusePlatformDomains(w, r, req.Domains) || !rt.refuseGuardedLANNames(w, r, name, req.Domains) {
		return
	}

	if eerr := rt.hostPortConflict(r.Context(), name, existing.NodeID, req.HostPort, existing); eerr != nil {
		rt.writeExposureError(w, r, eerr)
		return
	}

	if !rt.keepAutoscaledReplicas(w, r, name, existing, &req) {
		return
	}

	// imageChanged also makes this PUT a real redeploy (see
	// recordPlainDeployAttempt below), so it clears EnvDirty the same way
	// RestartService/handleTriggerDeploy do; otherwise EnvDirty latches
	// true the moment Env changes and stays true across an unrelated
	// save (e.g. a health check edit sent via the same PUT).
	if !rt.mergeEnvPlaceholders(w, &req, existing) {
		return
	}
	if !rt.enforceSecretPolicy(r.Context(), w, existing.EnvironmentID, literalSecretKeys(req.Env, existing.Env, rt.envOverrides(r.Context(), name))) {
		return
	}
	imageChanged := req.Image != existing.Image
	desired := req.toDesiredService()
	appID := existing.AppID
	if appID == "" {
		appID = name
	}
	// Command, env, ports, health, resources and hooks change what runs as much as the image does.
	if !imageChanged && runtimeFieldsChanged(desired, req.SecretEnv, sent["secret_env"], *existing) &&
		rt.refuseIfProtectedEnvironment(w, r, name, hintRuntimeChangeProtected) {
		return
	}
	if imageChanged {
		if err := validateImageReference(req.Image); err != nil {
			writeCodedError(w, http.StatusBadRequest, errCodeInvalidImageRef, "image: "+err.Error())
			return
		}
		if rt.refuseIfEmergencyLocked(w, r) {
			return
		}
		// A new image is a redeploy, so it takes the same approval and freeze gate as /deploys.
		if !rt.directDeployGate(w, r, name) {
			return
		}
		gate := desired
		gate.ProjectID, gate.EnvironmentID = existing.ProjectID, existing.EnvironmentID
		// The request carries no data; the saved volumes and database decide the backup rule.
		gate.Volumes, gate.DatabaseAttachment = existing.Volumes, existing.DatabaseAttachment
		if !rt.policyAdmit(w, r, gate) {
			return
		}
		if st, msg := rt.checkRunImage(r.Context(), name, desired.Image); st != 0 {
			writeError(w, st, msg)
			return
		}
		if st, msg := rt.enforceImageSignatureFor(r.Context(), name, desired.Image); st != 0 {
			writeError(w, st, msg)
			return
		}
	}
	// Looked up before ports and quota are reserved, so a slow registry holds neither.
	credentialID := existing.RegistryCredentialID
	if sent["registry_credential"] {
		id, credOK := rt.resolveCreateRegistryCredential(w, r, req.RegistryCredential, existing.RegistryCredentialID)
		if !credOK {
			return
		}
		credentialID = id
	}
	imageWarning := ""
	if imageChanged {
		candidate := desired
		// An empty project would let a team app borrow an instance-owned login.
		candidate.ProjectID = existing.ProjectID
		candidate.RegistryCredentialID = credentialID
		var ok bool
		if imageWarning, ok = rt.admitImage(w, r, *existing, candidate); !ok {
			return
		}
	}
	snapshotDeployID := ""
	if imageChanged {
		// Before ports and quota are reserved: a backup is slow.
		finishSnapshot, serr := rt.BeforeRelease(r.Context(), name, "")
		if serr != nil {
			rt.writeSnapshotError(w, serr, name)
			return
		}
		defer func() { finishSnapshot(r.Context(), snapshotDeployID) }()
	}
	portsRelease, portsOK := rt.admitPublishedPorts(w, r, appID, []store.DesiredService{*existing}, []store.DesiredService{desired})
	if !portsOK {
		return
	}
	defer portsRelease()
	quotaRelease, quotaOK := rt.admitAppResizeQuota(w, r, *existing, desired)
	if !quotaOK {
		return
	}
	defer quotaRelease()
	// Egress isn't in appResource.toDesiredService() (that field's own
	// doc comment), so without this it would silently reset to nil on
	// every save: SaveDesiredService, unlike NodeID/StorageTargetID,
	// always writes this column.
	desired.Egress = existing.Egress
	preserveUnsentAppFields(&desired, *existing, req, imageChanged)
	if sent["registry_credential"] {
		desired.RegistryCredentialID = credentialID
	}
	contractDone, contractOK := rt.envContractWriteGuardService(w, r, existing, &desired)
	if !contractOK {
		return
	}
	deploy.EnsureNextCacheLink(&desired)
	deploy.EnsureNextCacheCALink(r.Context(), &desired, rt.databases)
	if imageChanged {
		desired.EnvDirty = false
	} else {
		desired.EnvDirty = existing.EnvDirty || !maps.Equal(existing.Env, req.Env) || !maps.Equal(existing.VaultEnv, desired.VaultEnv)
	}
	// PUT owns env, but a stale write must keep keys a concurrent env write added: rebase merges only this request's env edits.
	desired.Rev = existing.Rev
	sent0 := desired
	rebase := func(fresh store.DesiredService) store.DesiredService {
		out := store.RebaseEnvColumns(*existing, sent0, fresh)
		preserveUnsentAppFields(&out, fresh, req, imageChanged)
		out.Egress = fresh.Egress
		return out
	}
	// Checked before the save so an unsupported store cannot leave a half-applied update.
	iconStore, iconOK := rt.apps.(appIconStore)
	iconChanged := sent["icon"] && req.Icon != existing.Icon
	if iconChanged && !iconOK {
		writeError(w, http.StatusNotImplemented, "app icons are not available")
		return
	}
	reload := rt.apps.GetDesiredService
	if imageChanged {
		reload = rt.getUnmoved(existing.Image)
	}
	desired, err = store.SaveRebased(r.Context(), desired, reload, rt.apps.SaveDesiredService, rebase)
	if err != nil {
		if msg, refused := snapshotRefusal(err); refused {
			writeError(w, http.StatusConflict, msg)
			return
		}
		var domainTaken *store.ErrDomainTaken
		if errors.As(err, &domainTaken) {
			writeError(w, http.StatusConflict, domainTaken.Error())
			return
		}
		rt.internalError(w, "api: update app failed", err, slog.String("name", name))
		return
	}
	contractDone()
	if iconChanged {
		if err := iconStore.SetAppIcon(r.Context(), name, req.Icon); err != nil {
			rt.internalError(w, "api: update app icon failed", err, slog.String("name", name))
			return
		}
	}
	// An image change here is functionally the same redeploy action as
	// handleTriggerDeploy, which already records one: an ordinary PUT
	// that happens to change Image must not be a blind spot in deploy
	// history just because it went through this endpoint instead.
	if imageChanged {
		snapshotDeployID = rt.recordPlainDeployAttempt(r.Context(), desired, req.Image)
	}
	rt.recordEnvChanges(r, name, existing.Env, desired.Env, envChangeSourceAPI)
	for _, ev := range updateEvents(name, *existing, desired) {
		rt.recordAppEvent(r, ev)
	}
	// SaveDesiredService never touches node_id or project_id (their own
	// doc comments explain why), so the response reflects existing's
	// placement and project, not req's: req.NodeID/req.ProjectID are
	// always their zero value here anyway (the client never has a way to
	// set either on this endpoint, unlike handleCreateApp's own
	// deliberate ProjectID exception), but spelling out "carry the real,
	// unchanged value forward" is clearer than relying on that zero
	// value happening to look right.
	req.NodeID = existing.NodeID
	req.ProjectID = existing.ProjectID
	req.SecretEnv = store.SecretEnvNames(desired.SecretEnv)
	req.VaultEnv = toAppResource(desired).VaultEnv
	// Re-fetch rather than reusing req.toDesiredService(): NodeID and
	// RestartNonce (both needed to compute the real running container's
	// name, desiredServiceContainerNames) are response-only fields this
	// endpoint's request body never carries, the same boundary NodeID's
	// own doc comment establishes.
	if saved, err := rt.apps.GetDesiredService(r.Context(), name); err == nil {
		req.ResourcesAppliedLive = rt.applyResourcesLiveToReplicas(r.Context(), *saved)
		req.EnvDirty = saved.EnvDirty
	}
	rt.redactAppResponse(r.Context(), &req, desired)
	rt.attachSecretPolicy(r.Context(), &req, desired)
	keys := buildTimeEnvChanges(existing.Env, desired.Env)
	rt.changes.Publish(changeApps, name)
	writeJSON(w, http.StatusOK, appUpdateResponse{appResource: req, RebuildRequired: len(keys) > 0, RebuildKeys: keys, Warning: imageWarning})
}

// admitReadOnlyRootChange gates a change of the read-only root choice, which recreates the container.
func (rt *Router) admitReadOnlyRootChange(w http.ResponseWriter, r *http.Request, existing *store.DesiredService, next *store.ServiceResources) bool {
	before, after := resourcesOrZero(existing.Resources).ReadOnlyRootfs, resourcesOrZero(next).ReadOnlyRootfs
	if readOnlyRootfsText(before) == readOnlyRootfsText(after) {
		return true
	}
	denied, err := rt.firstDeniedRef(r, AbilityWriteSensitive, []resourceRef{appRef(existing.Name)})
	if err != nil {
		rt.internalError(w, "api: update app: access check failed", err, slog.String("name", existing.Name))
		return false
	}
	if denied != nil {
		writeError(w, http.StatusForbidden, "changing the read-only root requires the "+AbilityWriteSensitive+" ability")
		return false
	}
	if rt.refuseStackReadOnlyRoot(w, r, existing) {
		return false
	}
	if after != nil && *after && len(existing.Files) > 0 {
		writeCodedError(w, http.StatusConflict, codeLockdownUnavailable, "a read-only root cannot be combined with inline files")
		return false
	}
	return true
}

// refuseStackReadOnlyRoot refuses a per service choice the next deploy of the stack's file would drop.
func (rt *Router) refuseStackReadOnlyRoot(w http.ResponseWriter, r *http.Request, svc *store.DesiredService) bool {
	revs := rt.composeRevisionStore()
	if svc.AppID == "" || revs == nil {
		return false
	}
	_, err := revs.GetComposeRevision(r.Context(), svc.AppID, 0)
	if errors.Is(err, store.ErrComposeRevisionNotFound) {
		return false
	}
	if err != nil {
		rt.internalError(w, "api: read-only root: load compose revision failed", err, slog.String("app", svc.AppID))
		return true
	}
	writeError(w, http.StatusConflict, "this service is part of a compose stack: set read_only in the compose file, or the next deploy drops it")
	return true
}

// addedEnvNames lists the env names req introduces; names the app already holds never block a save.
func addedEnvNames(req appResource, cur store.DesiredService) []string {
	var out []string
	for k := range req.Env {
		if _, ok := cur.Env[k]; !ok {
			out = append(out, k)
		}
	}
	declared := store.SecretEnvNames(cur.SecretEnv)
	for _, k := range req.SecretEnv {
		if !slices.Contains(declared, k) {
			out = append(out, k)
		}
	}
	for k := range req.VaultEnv {
		if _, ok := cur.VaultEnv[k]; !ok {
			out = append(out, k)
		}
	}
	return out
}

// runtimeFieldsChanged reports whether an update alters what the container
// runs; an empty and an unset value count as the same.
func runtimeFieldsChanged(next store.DesiredService, secretEnv []string, secretSent bool, cur store.DesiredService) bool {
	pairs := [][2]any{
		{next.Command, cur.Command}, {next.Entrypoint, cur.Entrypoint}, {next.Env, cur.Env}, {next.Port, cur.Port}, {next.HostPort, cur.HostPort},
		{next.BindAddress, cur.BindAddress}, {next.PublishedPorts, cur.PublishedPorts}, {next.Health, cur.Health},
		{next.Resources, cur.Resources}, {next.Hooks, cur.Hooks},
	}
	if secretSent {
		a, b := slices.Clone(secretEnv), store.SecretEnvNames(cur.SecretEnv)
		slices.Sort(a)
		slices.Sort(b)
		pairs = append(pairs, [2]any{a, b})
	}
	for _, p := range pairs {
		if !sameRuntimeValue(p[0], p[1]) {
			return true
		}
	}
	return false
}

func sameRuntimeValue(a, b any) bool {
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	if isEmptyValue(va) && isEmptyValue(vb) {
		return true
	}
	return reflect.DeepEqual(a, b)
}

func isEmptyValue(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Slice, reflect.Map:
		return v.Len() == 0
	case reflect.Pointer:
		return v.IsNil()
	}
	return v.IsZero()
}
