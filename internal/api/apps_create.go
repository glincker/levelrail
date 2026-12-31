package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/deploytrace"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/quota"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// handleCreateApp creates an app from an image, git source or template and queues its first deploy.
//
// handleCreateApp handles POST /api/v1/apps. A duplicate name or a taken
// domain is a 409 (PUT is the update path). ProjectID is accepted only here
// and written via UpdateServiceProject, the single writer of project_id.
func (rt *Router) handleCreateApp(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxDecodeBodyBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	var req appResource
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if rt.refuseIfEmergencyLocked(w, r) {
		return
	}
	if err := validateAppResource(req); err != nil {
		writeAppInvalid(w, err)
		return
	}
	if err := validateImageReference(req.Image); err != nil {
		writeAppInvalid(w, err)
		return
	}
	if err := rt.checkThroughputCaps(r.Context(), req.Resources); err != nil {
		writeAppInvalid(w, err)
		return
	}
	req.Domains = normalizeDomainList(req.Domains)
	if err := rt.checkAppDNSNames(r.Context(), req.Name, &req.DNSNames); err != nil {
		writeAppInvalid(w, err)
		return
	}
	if err := rt.checkReplicaCap(r.Context(), req.Replicas); err != nil {
		writeAppInvalid(w, err)
		return
	}
	// Create only: apps that predate this rule keep updating under their old names.
	if err := spec.ValidateNewAppName(req.Name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Target != nil {
		rt.createK8sTargetApp(w, r, req)
		return
	}
	r, takeBack := rt.takeBackRequest(r, req.Name)
	if !rt.requireWildcardDNS01(w, r, req.Domains, nil) {
		return
	}
	if !rt.refusePlatformDomains(w, r, req.Domains) {
		return
	}
	if _, err := envredact.Merge(req.Env, nil); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if dup := envSecretOverlap(req.Env, unionSecretEnvNames(req.SecretEnv, req.Secrets)); len(dup) > 0 {
		writeError(w, http.StatusBadRequest, dualCopyMessage(dup))
		return
	}
	if msg := rt.bundleEnvRefusal(r.Context(), req.Env, unionSecretEnvNames(req.SecretEnv, req.Secrets)); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if !rt.vetSecretRefs(w, r, req.Name, req.EnvironmentID, nil, &req) {
		return
	}
	if !rt.enforceSecretPolicy(r.Context(), w, req.EnvironmentID, createLiteralSecretKeys(req)) {
		return
	}
	credentialID, credOK := rt.resolveCreateRegistryCredential(w, r, req.RegistryCredential, "")
	if !credOK {
		return
	}
	autoDomain := rt.attachAppsBaseDomain(r.Context(), &req)
	if len(req.Secrets) > 0 && rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}
	for _, v := range req.Secrets {
		if !rt.allowProviderRefs(w, r, v) {
			return
		}
	}
	req.ProjectID = defaultProjectFor(r, req.ProjectID)
	if err := rt.authorizeProjectRef(r, AbilityWrite, req.ProjectID); err != nil {
		if errors.Is(err, store.ErrProjectNotFound) {
			writeError(w, http.StatusBadRequest, "unknown project_id")
			return
		}
		rt.internalError(w, "api: create app: check project failed", err, slog.String("project_id", req.ProjectID))
		return
	}

	defaultEnvID, envOK := rt.defaultEnvironmentFor(w, r, req.ProjectID)
	if !envOK {
		return
	}
	// An environment outside the caller's team or project is ignored, so it can
	// neither leak its defaults nor be charged.
	if !rt.authorizeCreateEnvironment(r.Context(), req.EnvironmentID, req.ProjectID) {
		req.EnvironmentID = ""
	}
	// Explicit values win; the environment only fills what the request left unset.
	if inherited := rt.environmentResourceDefaults(r.Context(), firstNonEmpty(req.EnvironmentID, defaultEnvID)).ApplyTo(req.Resources); inherited != req.Resources {
		if err := validateServiceResources(inherited); err != nil {
			writeError(w, http.StatusBadRequest, "environment defaults conflict with this app: "+err.Error())
			return
		}
		req.Resources = inherited
	}

	// node_id present in the body (even "") is an explicit placement
	// override, validated the same way handleSetAppNode validates one.
	// Omitted entirely lets simple spread scheduling (autoPlaceNode) pick
	// a node when more than one is registered; AutoPlaced only turns
	// true when that pick actually lands somewhere other than local. A
	// domain-bearing app prefers the control plane's own node, since
	// ingress has no mesh path to a worker node yet (CrossNodeIngress).
	cp := &createPlacement{Kind: store.NodeMoveKindApp, Name: req.Name, Needs: serviceRequests(req.Resources, req.Replicas), Rules: placementRules{Tolerations: req.Tolerations, Affinity: normalizeAffinity(req.Affinity), ImageArchs: rt.createImageArchs(r.Context(), req.Image)}}
	if !rt.resolveCreateNodePlacement(w, r, body, &req.NodeID, &req.AutoPlaced, len(req.Domains) > 0, cp, "api: create app") {
		return
	}
	if !rt.settleGPUCreatePlacement(w, r, body, &req) {
		return
	}

	_, err = rt.apps.GetDesiredService(r.Context(), req.Name)
	if err == nil {
		writeError(w, http.StatusConflict, "an app with this name already exists")
		return
	}
	if eerr := rt.hostPortConflict(r.Context(), req.Name, req.NodeID, req.HostPort, nil); eerr != nil {
		rt.writeExposureError(w, r, eerr)
		return
	}
	if !errors.Is(err, store.ErrServiceNotFound) {
		rt.internalError(w, "api: create app: check existing failed", err, slog.String("name", req.Name))
		return
	}
	// A compose stack's name has no service row; taking it would hand the stack to the creator's team.
	groupCtx, gerr := rt.siteGroupContext(r, req.Name)
	if gerr != nil {
		rt.internalError(w, "api: create app: check static sites failed", gerr, slog.String("name", req.Name))
		return
	}
	if taken, merr := rt.stackNameTaken(groupCtx, req.Name); merr != nil {
		rt.internalError(w, "api: create app: check stack name failed", merr, slog.String("name", req.Name))
		return
	} else if taken {
		rt.writeNameTaken(r.Context(), w, req.Name, "an app with this name already exists")
		return
	}
	if !rt.refuseDeniedNewName(w, r, req.Name) {
		return
	}

	desired := req.toDesiredService()
	desired.ProjectID = req.ProjectID
	egress, egressOK := rt.createEgressPolicy(w, r, req.Egress)
	if !egressOK {
		return
	}
	desired.Egress = egress
	// Volumes ride the create so the first container mounts them; a follow-up PUT would land after it exists.
	if len(req.Volumes) > 0 {
		vols, msg := resolveAppVolumes(req.Name, req.Volumes, nil)
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		if clash, cerr := rt.volumeCollision(r.Context(), req.Name, vols); cerr != nil {
			rt.internalError(w, "api: create app: volume collision check failed", cerr, slog.String("name", req.Name))
			return
		} else if clash != "" {
			writeError(w, http.StatusConflict, clash)
			return
		}
		desired.Volumes = vols
	}
	// Required: false for every entry here, since this endpoint has no
	// { required: true } concept of its own to carry over (that only
	// ever comes from app.yaml, via internal/deploy's translate.go); the
	// same permissive default specServiceFromDesired's own doc comment
	// already documents for a plain manual build.
	desired.SecretEnv = store.SecretEnvRefsFromNames(unionSecretEnvNames(req.SecretEnv, req.Secrets))
	if len(req.VaultEnv) > 0 {
		desired.VaultEnv = make(map[string]store.VaultEnvRef, len(req.VaultEnv))
		for k, v := range req.VaultEnv {
			desired.VaultEnv[k] = v.store()
		}
	}
	desired.RegistryCredentialID = credentialID
	gate := desired
	gate.ProjectID, gate.EnvironmentID = req.ProjectID, defaultEnvID
	if req.EnvironmentID != "" {
		gate.EnvironmentID = req.EnvironmentID
	}
	if !spec.IsPendingImage(desired.Image) && !rt.policyAdmit(w, r, gate) {
		return
	}
	imageWarning := ""
	if !spec.IsPendingImage(desired.Image) {
		// Ownership first, unclaimed: the lookup must not answer about another app's repository.
		if st, msg := rt.checkRunImage(r.Context(), req.Name, desired.Image); st != 0 {
			writeError(w, st, msg)
			return
		}
		candidate := desired
		candidate.NodeID = req.NodeID
		var ok bool
		if imageWarning, ok = rt.admitImage(w, r, store.DesiredService{}, candidate); !ok {
			return
		}
	}
	// A pending image deploys nothing yet; its build is refused on its own.
	if !spec.IsPendingImage(desired.Image) && rt.refuseNodeFull(r.Context(), w, req.NodeID) {
		return
	}
	// Before admission: a registry round trip must not hold the port lock.
	resolution, createTrace := rt.resolveCreateImage(r.Context(), &desired)

	// Taken before the port and quota locks: a compose deploy holds this name first, then those.
	unlockName := lockAppName(req.Name)
	defer unlockName()
	admitted := req.toDesiredService()
	admitted.NodeID = req.NodeID
	portsRelease, portsOK := rt.admitPublishedPorts(w, r, req.Name, nil, []store.DesiredService{admitted})
	if !portsOK {
		return
	}
	defer portsRelease()

	appReserve := serviceReservation(req.Resources, req.Replicas)
	quotaRelease, quotaOK := rt.admitQuotaEnvOrWrite(w, r, req.ProjectID, firstNonEmpty(req.EnvironmentID, defaultEnvID), store.ResourceOwner{},
		quota.Amounts{Apps: 1, MemoryBytes: appReserve.MemoryBytes, NanoCPUs: appReserve.NanoCPUs})
	if !quotaOK {
		return
	}
	defer quotaRelease()

	// A gate outlives a deleted app, so a new app of that name must pass it too.
	if err := rt.checkExternalGate(r.Context(), req.Name, "", req.Image, ""); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}

	// Secret values are stored before SaveDesiredService, not after: the
	// reconciler converges as soon as the desired state exists, so a
	// required secret must already be resolvable by then rather than
	// leaving a window where the app exists but its secret doesn't yet.
	// internal/store's service_secret_values table has no foreign key to
	// desired_services, so this ordering is safe even though the service
	// row below doesn't exist yet.
	// The checks above ran unlocked; a clone or compose deploy may have taken the name since.
	if groupCtx, gerr = rt.siteGroupContext(r, req.Name); gerr != nil {
		rt.internalError(w, "api: create app: recheck static sites failed", gerr, slog.String("name", req.Name))
		return
	}
	if ferr := rt.appNameFree(groupCtx, req.Name); errors.Is(ferr, errAppNameTaken) {
		rt.writeNameTaken(r.Context(), w, req.Name, "an app with this name already exists")
		return
	} else if ferr != nil {
		rt.internalError(w, "api: create app: recheck name failed", ferr, slog.String("name", req.Name))
		return
	}
	if rt.refuseForeignAppVolumes(w, r, req.Name, req.NodeID, desired.Volumes, takeBack) {
		return
	}
	if v := rt.existingVolume(r.Context(), desired); v != "" && !takeBack {
		writeError(w, http.StatusConflict, fmt.Sprintf("volume %q already exists on the node, likely left by an earlier app of this name; remove it or choose another name", v))
		return
	}
	if rt.refuseUnsignedService(r.Context(), w, desired) {
		return
	}
	if st, msg := rt.checkServiceImageRepo(r.Context(), desired); st != 0 {
		writeError(w, st, msg)
		return
	}
	for key, value := range req.Secrets {
		if err := rt.secrets.SetValueGuarded(r.Context(), req.Name, key, value, false); err != nil {
			if errors.Is(err, secrets.ErrSecretLocked) {
				writeError(w, http.StatusConflict, fmt.Sprintf("secret %q is locked", key))
				return
			}
			if errors.Is(err, secrets.ErrValueTooLarge) {
				writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("secret %q is too large. Store large content as a file on the app instead.", key))
				return
			}
			rt.internalError(w, "api: create app: set secret failed", err, slog.String("name", req.Name), slog.String("key", key))
			return
		}
	}

	// Insert-only: a create must never overwrite an app that took the name meanwhile.
	if err := insertedSaver(rt.apps, false, rt.saveNewOnly)(r.Context(), desired); err != nil {
		if errors.Is(err, store.ErrServiceExists) {
			// The image repo claim now belongs to the other app, so it is not released here.
			rt.writeNameTaken(r.Context(), w, req.Name, "an app with this name already exists")
			return
		}
		rt.releaseImageRepoClaim(r.Context(), req.Name)
		var domainTaken *store.ErrDomainTaken
		if errors.As(err, &domainTaken) {
			writeError(w, http.StatusConflict, rt.domainTakenMessage(r, domainTaken))
			return
		}
		rt.internalError(w, "api: create app failed", err, slog.String("name", req.Name))
		return
	}
	if desired.Egress != nil {
		rt.auditEgressPolicy(r, req.Name, "egress_policy.set", desired.Egress)
	}

	if req.ProjectID != "" {
		if err := rt.apps.UpdateServiceProject(r.Context(), req.Name, req.ProjectID); err != nil {
			rt.logger.Error("api: create app: assign project failed", slog.String("error", err.Error()), slog.String("name", req.Name), slog.String("project_id", req.ProjectID))
			rt.partialFailure(w, "The app was created, but it was not added to the project. Open the app and set its project.")
			return
		}
	}

	if defaultEnvID != "" {
		if err := rt.environments.SetServiceEnvironment(r.Context(), req.Name, defaultEnvID); err != nil {
			rt.logger.Error("api: create app: assign default environment failed", slog.String("error", err.Error()), slog.String("name", req.Name), slog.String("environment_id", defaultEnvID))
			rt.partialFailure(w, "The app was created, but it was not added to the default environment. Open the app and set its environment.")
			return
		}
	}

	// SaveDesiredService never writes node_id (see toDesiredService above),
	// so an explicit or auto-placed non-local req.NodeID needs this
	// trailing call, the same pattern UpdateServiceProject just above
	// already establishes for ProjectID.
	if req.NodeID != "" {
		if err := rt.apps.UpdateServiceNode(r.Context(), req.Name, req.NodeID); err != nil {
			rt.logger.Error("api: create app: assign node failed", slog.String("error", err.Error()), slog.String("name", req.Name), slog.String("node_id", req.NodeID))
			rt.partialFailure(w, "The app was created, but it was not placed on the chosen server. Open the app and set its server.")
			return
		}
		rt.recordCreatePlacement(r.Context(), cp, req.NodeID)
	}

	// Every app gets a store.App row, single-service or not: see
	// ensureAppLinked's own doc comment for why this must not be
	// special-cased away for the common single-service case.
	appID, err := rt.ensureAppLinked(r.Context(), req.Name, req.Name)
	if err != nil {
		rt.internalError(w, "api: create app: link to app row failed", err, slog.String("name", req.Name))
		return
	}
	req.AppID = appID
	unlockName()

	// Skip the git-build path's ":pending" placeholder (cmd/levelrail-cli's
	// pendingImageTag): its own POST .../builds call records the real
	// history entry once a build actually succeeds.
	req.DeployAttemptID = ""
	if !spec.IsPendingImage(req.Image) {
		req.DeployAttemptID = rt.recordResolvedDeployAttempt(r.Context(), desired, desired.Image, store.DeployAttemptSourceImage, resolution, createTrace)
	}
	req.Volumes = toAppVolumeResources(desired)
	req.Image = desired.Image
	req.ImageDigest = appImageDigest(desired)

	// A new app is never dirty regardless of what the client sent:
	// toDesiredService never carries EnvDirty into the INSERT (it's
	// response-only), so echoing anything but false here would lie about
	// what was actually persisted.
	req.EnvDirty = false
	// SecretEnv echoes back the union actually stored (declared names
	// plus any inline value's own key); Secrets never round-trips a
	// value, matching PUT .../secrets/{key}'s own "never echo it back"
	// rule.
	req.SecretEnv = store.SecretEnvNames(desired.SecretEnv)
	req.Secrets = nil
	// VaultEnv echoes back exactly what was stored: unlike Secrets, this
	// never carried a value in the first place, so there is nothing to
	// scrub before echoing it.
	req.VaultEnv = toAppResource(desired).VaultEnv

	if autoDomain != "" {
		req.AutoDomain = autoDomain
		rt.approveCreatedLANName(r, req.Name, autoDomain)
		req.DNS = rt.dnsForAutoDomain(r.Context(), r, req.Name, autoDomain)
	}
	rt.redactAppResponse(r.Context(), &req, desired)
	rt.attachSecretPolicy(r.Context(), &req, desired)
	rt.autoProtectNewVolumes(r.Context(), nil, []store.DesiredService{desired})
	rt.changes.Publish(changeApps, req.Name)
	rt.nudgeReconciler()
	writeJSON(w, http.StatusCreated, appCreateResponse{appResource: req, Warning: imageWarning})
}

// appCreateResponse adds the unverified-image note to a created app.
type appCreateResponse struct {
	appResource
	Warning string `json:"warning,omitempty"`
}

// resolveCreateImage pins desired's image the way a deploy does (registry
// digest, or the local image ID when only a local image exists) and returns
// the resolution to record on the first deploy attempt. A resolver failure
// leaves the image as given: creating an app must not depend on a registry.
func (rt *Router) resolveCreateImage(ctx context.Context, desired *store.DesiredService) (deploy.ImageResolution, *deploytrace.Tracer) {
	res := deploy.ImageResolution{Image: desired.Image}
	if spec.IsPendingImage(desired.Image) {
		return res, nil
	}
	tr := deploytrace.NewBuffered()
	var auth *docker.RegistryAuth
	if desired.RegistryCredentialID != "" {
		if a, aerr := rt.registryAuthFor(ctx, desired.RegistryCredentialID, desired.Image); aerr == nil {
			auth = a
		}
	}
	got, err := deploy.ResolveImageTraced(ctx, tr, rt.imageResolver, desired.Image, auth, false, "")
	if err != nil {
		rt.logger.Warn("api: create app: resolve image failed, deploying it unresolved", slog.String("error", err.Error()), slog.String("name", desired.Name))
		// Deploy continues with the tag, so the step is a warning, not a failure, but never a silent Done.
		tr.Note(ctx, deploytrace.StepResolveDigest, store.TraceStatusWarning, "DigestResolveFailed",
			fmt.Sprintf("digest resolve failed, the node pulls %s as given: %s", desired.Image, err.Error()))
		return res, tr
	}
	desired.Image = got.Image
	desired.ImageID, desired.ImageIDRef = "", ""
	if got.LocalID != "" && docker.ImageDigestOf(got.Image) == "" {
		desired.ImageID, desired.ImageIDRef = got.LocalID, got.Image
	}
	return got, tr
}

// resolveCreateRegistryCredential maps the credential name to its id; an unknown name fails instead of pulling anonymously.
// keepID is the credential the app already holds: keeping it needs no new grant.
func (rt *Router) resolveCreateRegistryCredential(w http.ResponseWriter, r *http.Request, name, keepID string) (string, bool) {
	if name == "" {
		return "", true
	}
	if rt.registryCredentials == nil {
		writeCodedError(w, http.StatusBadRequest, "registry_credential_not_found", fmt.Sprintf("registry credential %q does not exist; create it with registry-credentials create first", name))
		return "", false
	}
	cred, err := rt.registryCredentials.GetRegistryCredentialByName(r.Context(), name)
	if errors.Is(err, store.ErrRegistryCredentialNotFound) {
		writeCodedError(w, http.StatusBadRequest, "registry_credential_not_found", fmt.Sprintf("registry credential %q does not exist; create it with registry-credentials create first", name))
		return "", false
	}
	if err != nil {
		rt.internalError(w, "api: create app: look up registry credential failed", err, slog.String("registry_credential", name))
		return "", false
	}
	if cred.ID == keepID {
		return cred.ID, true
	}
	// Same coded answer as an unknown name, so a refusal is no existence oracle.
	denied, err := rt.firstDeniedRef(r, AbilityReadSensitive, []resourceRef{registryCredentialRef(cred.ID)})
	if err != nil {
		rt.internalError(w, "api: create app: authorize registry credential failed", err, slog.String("registry_credential", name))
		return "", false
	}
	if denied != nil {
		writeCodedError(w, http.StatusBadRequest, "registry_credential_not_found", fmt.Sprintf("registry credential %q does not exist; create it with registry-credentials create first", name))
		return "", false
	}
	return cred.ID, true
}

// authorizeSpecRegistryCredentials refuses a spec that names a registry credential the caller may not use.
// A credential an existing service of the app already holds is kept, not a new grant.
func (rt *Router) authorizeSpecRegistryCredentials(w http.ResponseWriter, r *http.Request, services map[string]spec.Service, existing []store.DesiredService) bool {
	held := map[string]bool{}
	for _, svc := range existing {
		if svc.RegistryCredentialID != "" {
			held[svc.RegistryCredentialID] = true
		}
	}
	for _, svc := range services {
		name := svc.Build.RegistryCredential
		if name == "" {
			continue
		}
		keep := ""
		// A nil store keeps nothing; the resolve below answers not found.
		if rt.registryCredentials != nil {
			if cred, err := rt.registryCredentials.GetRegistryCredentialByName(r.Context(), name); err == nil && held[cred.ID] {
				keep = cred.ID
			}
		}
		if _, ok := rt.resolveCreateRegistryCredential(w, r, name, keep); !ok {
			return false
		}
	}
	return true
}

// saveNewOnly creates svc through the revision check for a store with no insert: no row has revision -1, so an existing app is refused.
func (rt *Router) saveNewOnly(ctx context.Context, svc store.DesiredService) error {
	svc.Rev, svc.CheckRev = -1, true
	err := rt.apps.SaveDesiredService(ctx, svc)
	if errors.Is(err, store.ErrStaleDesiredService) {
		return store.ErrServiceExists
	}
	return err
}
