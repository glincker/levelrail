package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/deploytrace"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/quota"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// composeDeployResponse is POST /api/v1/apps/{name}/compose's response
// shape: the services a compose.yaml fanned out into, reusing
// appResource so it round-trips through the same shape every other app
// read/write endpoint already uses.
type composeDeployResponse struct {
	AppID    string                `json:"app_id"`
	Services []appResource         `json:"services"`
	Notices  []composeNoticeResult `json:"notices,omitempty"`
	Revision int                   `json:"revision,omitempty"`
	Skipped  []string              `json:"skipped_services,omitempty"`
	// Setup says how the first login and mail were handled when a template was installed.
	Setup *templateSetupResult `json:"setup,omitempty"`
}

// composeNoticeResult is the wire shape of compose.Notice: a compose
// keyword that parsed but doesn't behave the way it would under real
// Docker Compose, surfaced to the operator rather than silently dropped.
type composeNoticeResult struct {
	Level   string `json:"level"`
	Message string `json:"message"`
	// Service, Key and Alternative are set for an ignored compose key.
	Service     string `json:"service,omitempty"`
	Key         string `json:"key,omitempty"`
	Alternative string `json:"alternative,omitempty"`
}

func composeFileNotice(n compose.Notice) composeNoticeResult {
	return composeNoticeResult{Level: string(n.Level), Message: n.Message, Service: n.Service, Key: n.Key, Alternative: n.Alternative}
}

// handleDeployCompose handles POST /api/v1/apps/{name}/compose: the
// request body is a compose.yaml document, name is the store.App it
// becomes (App.ID == App.Name, matching how migrations/0039_apps.sql's
// own backfill treats a single-service app's ID). Each resulting
// service is saved directly via SaveDesiredService, the same path
// POST /api/v1/apps (a pre-built image, no build step) already uses,
// since every compose service here already carries a resolved image.
// Each saved service also gets its own deploy_attempts row, so a
// compose/template deploy shows up in that service's own deploy history.
//
// This route's own gate (routes.go) is AbilityDeploy, but a compose file
// bind-mounting a host directory (internal/compose's own doc comment on
// volumes:) additionally requires AbilityRoot, checked here rather than
// at the route: only some compose files carry a bind mount, so the
// gate has to be conditional on the parsed body, the same "gate
// something tighter than the route itself" shape callerHasAbility's own
// doc comment (auth.go) describes.
func (rt *Router) handleDeployCompose(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	// The protected-environment check runs in deployComposeBody, which holds the deploy for approval.
	if _, ok := rt.freezeGate(w, r, name, freezeOverride{}); !ok {
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxDecodeBodyBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	opts := composeDeployOpts{profiles: splitProfiles(r.URL.Query().Get("profiles")), source: store.ComposeRevisionSourceAPI}
	envelope, ok := splitComposeEnvelope(w, r, body)
	if !ok {
		return
	}
	body = []byte(envelope.ComposeYAML)
	opts.promptedArgs, opts.variables, opts.choices = envelope.Env, envelope.Variables, envelope.Choices
	if in, ok := r.Context().Value(iacComposeKey{}).(iacComposeInput); ok {
		// The declared environment is the only variable source there, so nothing undeclared slips in.
		if len(opts.variables) > 0 {
			writeError(w, http.StatusBadRequest, "variables are not accepted here, declare them in the app's env")
			return
		}
		if !strictIaCCompose(w, body, in.env) {
			return
		}
		opts.interpEnv = in.env
	}
	if id := r.URL.Query().Get("template"); id != "" {
		if instanceOnlyTemplates[id] && !callerIsInstance(r) {
			writeError(w, http.StatusForbidden, msgTemplateInstanceOnly)
			return
		}
		// A tenant's template label is ignored: provenance comes from the catalog paths.
		if _, ok := catalog.TemplateByID(id); ok && callerIsInstance(r) {
			opts.source, opts.templateID = store.ComposeRevisionSourceTemplate, id
		}
		// The hold only closes the caller's own app, so it is planned whatever becomes of the label.
		tpl, _, err := rt.resolveTemplate(r.Context(), id)
		if err != nil {
			rt.internalError(w, "api: deploy compose: resolve template failed", err, slog.String("template", id))
			return
		}
		if opts.setup, ok = rt.planTemplateSetup(w, r, name, tpl.Access, tpl.Mail, nil, nil); !ok {
			return
		}
	}
	node, ok := rt.resolveRequestNode(w, r, r.URL.Query().Get("node_id"), r.URL.Query().Get("node_selector"))
	if !ok {
		return
	}
	opts.node = node
	opts.policyOverride = policyOverrideFromQuery(r)
	opts.createOnly = r.URL.Query().Get("create_only") == "true"
	if id := r.URL.Query().Get("project_id"); id != "" {
		// Same check template install uses, so the project's gates and quota apply to this stack.
		if err := rt.authorizeProjectRef(r, AbilityDeploy, id); err != nil {
			if errors.Is(err, store.ErrProjectNotFound) {
				writeError(w, http.StatusNotFound, "project not found")
				return
			}
			rt.internalError(w, "api: deploy compose: check project failed", err, slog.String("project_id", id))
			return
		}
		opts.projectID = id
		if sr, ok := w.(*statusRecorder); ok {
			sr.auditProjectID = id
		}
	}
	if raw := r.URL.Query().Get("base_revision"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "base_revision must be a positive integer")
			return
		}
		opts.baseRevision = n
	}
	resp, ok := rt.lockedComposeDeploy(w, r, name, body, opts)
	if !ok {
		return
	}
	rt.changes.Publish(changeCompose, name)
	writeJSON(w, http.StatusOK, resp)
}

// anyServiceExists reports whether any of names already has desired state.
func (rt *Router) anyServiceExists(ctx context.Context, names []string) (bool, error) {
	for _, n := range names {
		if _, err := rt.apps.GetDesiredService(ctx, n); err == nil {
			return true, nil
		} else if !errors.Is(err, store.ErrServiceNotFound) {
			return false, fmt.Errorf("get service %q: %w", n, err)
		}
	}
	return false, nil
}

// composeNamesTaken is anyServiceExists plus names a static site or a branch deploy already uses.
func (rt *Router) composeNamesTaken(ctx context.Context, names []string) (bool, error) {
	if taken, err := rt.anyServiceExists(ctx, names); err != nil || taken {
		return taken, err
	}
	for _, n := range names {
		if taken, err := rt.staticSiteExists(ctx, n); err != nil || taken {
			return taken, err
		}
		if taken, err := rt.branchDeployNameTaken(ctx, n); err != nil || taken {
			return taken, err
		}
	}
	return false, nil
}

func composeServiceTakenMsg(name string) string {
	return "an app named " + name + " already exists; rename the service in the compose file"
}

// composePlainConflict returns the 409 text when this deploy would replace an app that is not a member
// of the stack, or "". A preview owns its own name, so it may change from a plain app to a stack.
func (rt *Router) composePlainConflict(ctx context.Context, name string, derived []string, opts composeDeployOpts) (string, error) {
	if opts.preview == nil && !opts.replacePlain {
		if taken, err := rt.anyServiceExists(ctx, []string{name}); err != nil {
			return "", err
		} else if taken {
			return msgNameUnavailable, nil
		}
	}
	for _, n := range derived {
		got, err := rt.apps.GetDesiredService(ctx, n)
		if errors.Is(err, store.ErrServiceNotFound) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("get service %q: %w", n, err)
		}
		if got.AppID != name {
			return composeServiceTakenMsg(n), nil
		}
	}
	return "", nil
}

// rollbackComposeMembers removes the services a failed deploy added; members that existed before stay.
func (rt *Router) rollbackComposeMembers(reqCtx context.Context, created []string, setup *templateSetup) {
	if len(created) == 0 {
		return
	}
	for _, name := range created {
		rt.rollbackClone(reqCtx, name)
	}
	if setup != nil {
		setup.loginSaved = false
		rt.dropUnusedHold(context.WithoutCancel(reqCtx), setup)
	}
	rt.nudgeReconciler()
}

// refuseComposeNodeFull writes one 507 naming the node when any member lands on a critical one.
// Members that already exist also get a refused attempt in their history.
func (rt *Router) refuseComposeNodeFull(w http.ResponseWriter, r *http.Request, services []store.DesiredService, pins map[string]string, previous []store.DesiredService, revisionSource string) bool {
	ctx := r.Context()
	existing := make(map[string]store.DesiredService, len(previous))
	for _, p := range previous {
		existing[p.Name] = p
	}
	source := store.DeployAttemptSourceManual
	if revisionSource == store.ComposeRevisionSourceGit {
		source = store.DeployAttemptSourceWebhook
	}
	first := ""
	for _, svc := range services {
		prev, had := existing[svc.Name]
		nodeID := cmp.Or(svc.NodeID, prev.NodeID)
		if pin, pinned := pins[svc.Name]; pinned {
			nodeID = pin
		}
		why := rt.nodeBlockReason(ctx, nodeID)
		if why == "" {
			continue
		}
		why = rt.nodeDisplayName(ctx, nodeID) + ": " + why
		if had {
			rt.recordRefusedAttempt(ctx, prev, svc.Image, source, "this node is out of room ("+why+")")
		}
		first = cmp.Or(first, why)
	}
	if first == "" {
		return false
	}
	writeNodeFull(w, first)
	return true
}

// deployComposeBody is the compose.yaml-to-running-services core both
// handleDeployCompose and the one-click template deploy path
// (handleDeployServiceTemplateNow, service_templates.go) share: parse,
// resolve magic vars, translate to desired services, save, and prune
// whatever the previous deploy under this name no longer declares. name
// is the store.App this becomes (App.ID == App.Name), body is a
// compose.yaml document. isTrial marks every resulting service
// store.DesiredService.IsTrial (handleDeployCompose always passes
// false; only the one-click template path opts in), never read from the
// request body itself. On failure it writes the response itself
// (matching writeError/internalError's own w-owns-the-response
// convention) and returns ok == false; the caller has nothing left to
// do but return.
func (rt *Router) deployComposeBody(w http.ResponseWriter, r *http.Request, name string, body []byte, opts composeDeployOpts) (composeDeployResponse, bool) {
	isTrial := opts.isTrial
	if instanceOnlyTemplates[opts.templateID] && !callerIsInstance(r) {
		writeError(w, http.StatusForbidden, msgTemplateInstanceOnly)
		return composeDeployResponse{}, false
	}
	applied := false
	var created []string
	// Registered before the name locks, so it runs once they are released: the rollback takes them again.
	defer func() {
		if !applied && opts.preview == nil {
			rt.rollbackComposeMembers(r.Context(), created, opts.setup)
		}
	}()
	// Serializes the stack name with create and clone; every caller holds composeGitLock first.
	if !opts.nameLocked {
		defer lockAppName(name)()
	}
	if _, bound := catalog.DatabaseBindingFor(opts.templateID); bound {
		existing, err := rt.appGroups.ListServicesByApp(r.Context(), name)
		if err != nil {
			rt.internalError(w, "api: deploy compose: list previous services failed", err, slog.String("name", name))
			return composeDeployResponse{}, false
		}
		if body, err = keepManagedDatabase(name, opts.templateID, body, existing); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return composeDeployResponse{}, false
		}
	}
	trace := deploytrace.NewBuffered()
	parseSpan := trace.Begin(r.Context(), deploytrace.StepComposeParse, fmt.Sprintf("parsing compose file (%d bytes)", len(body)))
	file, err := compose.Parse(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return composeDeployResponse{}, false
	}
	file.CapGrants, file.DropUngrantedCaps = opts.capGrants, opts.dropUngrantedCaps
	skipped, err := file.ApplyProfiles(opts.profiles)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return composeDeployResponse{}, false
	}
	// Every derived name is held from validation to the flush, so another team cannot take one in between.
	derived := make([]string, 0, len(file.Services))
	for key := range file.Services {
		derived = append(derived, name+"-"+key)
	}
	slices.Sort(derived)
	for _, n := range derived {
		defer lockAppName(n)()
	}

	// Loaded before this deploy writes anything: staleComposeServices
	// below needs the previous member list to diff against, and name is
	// already this app's own ID (App.ID == App.Name, same convention
	// this handler's own SaveApp call below relies on), so this is safe
	// to look up even on a first-ever deploy (ListServicesByApp on an
	// app with no row yet just returns none).
	previousServices, err := rt.appGroups.ListServicesByApp(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: deploy compose: list previous services failed", err, slog.String("name", name))
		return composeDeployResponse{}, false
	}
	// Server decided from the store: a running stack, or a pull request copy of one, is not refused.
	file.TolerateUndeclaredNetworks = len(previousServices) > 0 || opts.preview != nil
	// A preview's mail catcher is not in the file, so a redeploy must not prune it.
	if opts.preview != nil {
		previousServices = withoutPreviewMail(previousServices)
	}
	// A replace never moves an existing stack to another project.
	if len(previousServices) > 0 {
		opts.projectID = ""
	}
	if opts.createOnly {
		// A plain app is in no app group, so every name this deploy writes is looked up too.
		taken, err := rt.composeNamesTaken(r.Context(), append([]string{name}, derived...))
		if err != nil {
			rt.internalError(w, "api: deploy compose: check names failed", err, slog.String("name", name))
			return composeDeployResponse{}, false
		}
		if taken || len(previousServices) > 0 {
			writeError(w, http.StatusConflict, msgNameUnavailable)
			return composeDeployResponse{}, false
		}
	}
	// The route checked the name before the lock, so another team's stack may hold it by now.
	if len(previousServices) > 0 && !opts.noCaller && !opts.approved && !opts.sameStack {
		ability := AbilityDeploy
		if opts.suspended {
			ability = AbilityWrite
		}
		if !rt.authorizeRefs(w, r, ability, notFoundAs(http.StatusNotFound, "app not found"), appRef(name)) {
			return composeDeployResponse{}, false
		}
	}
	if msg, err := rt.composePlainConflict(r.Context(), name, derived, opts); err != nil {
		rt.internalError(w, "api: deploy compose: check names failed", err, slog.String("name", name))
		return composeDeployResponse{}, false
	} else if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return composeDeployResponse{}, false
	}
	keptRefs, reuse, ok := rt.fillComposeVariables(w, r, name, file, previousServices, opts)
	if !ok {
		return composeDeployResponse{}, false
	}
	file.PromptedValues = maps.Clone(opts.promptedArgs)
	if file.PromptedValues == nil {
		file.PromptedValues = map[string]string{}
	}
	for k, v := range opts.interpEnv {
		if promptedSecretKeyRe.MatchString(k) {
			file.PromptedValues[k] = v
		}
	}
	if opts.preview != nil {
		opts.preview.prepareFile(file)
	}
	// Every namespace a magic var can write is checked before any secret is probed or generated.
	if !rt.admitComposeNamespaces(w, r, name, previousServices, file, opts.noCaller || opts.approved) {
		return composeDeployResponse{}, false
	}
	file.PromptedSealed = rt.promptedArgSealed(r.Context(), name, previousServices)
	file.PublicURL = rt.publicURLFunc(r.Context())
	if opts.preview == nil {
		file.RuntimeDomains = rt.composeRuntimeDomains(r.Context(), name, file)
	}
	missing := compose.MissingRequired(file, file.InterpVars)
	missing = append(missing, fillComposeSourced(name, file, previousServices, opts)...)
	if len(missing) > 0 {
		names := make([]string, len(missing))
		for i, m := range missing {
			names[i] = m.Name
		}
		writeJSON(w, http.StatusBadRequest, missingVariablesError{
			apiError:         apiError{Error: "required variable(s) not set: " + strings.Join(names, ", "), Code: errorCodeForStatus(http.StatusBadRequest), RequestID: w.Header().Get(requestIDHeader)},
			MissingVariables: missing,
		})
		return composeDeployResponse{}, false
	}
	if len(previousServices) == 0 && opts.preview == nil {
		if err := rt.dropComposeVariables(r.Context(), name); err != nil {
			rt.internalError(w, "api: deploy compose: clear old variables failed", err, slog.String("name", name))
			return composeDeployResponse{}, false
		}
	}
	if err := file.ResolvePorts(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return composeDeployResponse{}, false
	}
	// Before magic vars, so a chosen domain is the address SERVICE_URL resolves to.
	exposures := composeExposures(file)
	sent, ok := rt.prepareComposeChoices(w, r, name, file, opts)
	if !ok {
		return composeDeployResponse{}, false
	}
	for _, c := range sent {
		c.Domain = canonicalDomain(c.Domain)
		e := exposures[c.Service]
		e.sent = append(e.sent, c)
		exposures[c.Service] = e
	}
	if opts.preview == nil {
		mergeComposeDomains(name, file, previousServices, exposures)
	}
	pending := &pendingComposeSecrets{rt: rt}
	secretEnv, unresolved, err := compose.ResolveMagicVars(file, rt.generateComposeSecret(r.Context(), name, pending), rt.persistComposeSecret(r.Context(), name, pending))
	// Before err and unresolved, which can quote what the variables filled in.
	if refuseMovedValues(w, file, reuse) {
		return composeDeployResponse{}, false
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return composeDeployResponse{}, false
	}
	if len(unresolved) > 0 {
		msgs := make([]string, len(unresolved))
		for i, u := range unresolved {
			msgs[i] = u.String()
		}
		writeError(w, http.StatusBadRequest, "unresolved template variable(s), no default and not auto-generatable: "+strings.Join(msgs, "; "))
		return composeDeployResponse{}, false
	}
	if opts.preview == nil && !opts.isTrial && opts.source != store.ComposeRevisionSourceRollback {
		for _, key := range slices.Sorted(maps.Keys(file.Services)) {
			if err := rt.checkExternalGate(r.Context(), name+"-"+key, "", file.Services[key].Image, ""); err != nil {
				writeError(w, http.StatusConflict, key+": "+err.Error())
				return composeDeployResponse{}, false
			}
		}
	}

	services, healthWarnings, err := compose.ToDesiredServices(name, file)
	if errors.Is(err, spec.ErrInvalidPublishedPort) {
		writeCodedError(w, http.StatusBadRequest, codePublishedPortInvalid, err.Error())
		return composeDeployResponse{}, false
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return composeDeployResponse{}, false
	}
	canonicalComposeDomains(services, previousServices)
	for key, names := range carryKeptRefs(name, services, previousServices, keptRefs) {
		secretEnv[key] = append(secretEnv[key], names...)
	}
	applyDatabaseLinks(name, services, previousServices, opts.databaseLinks)
	// Before every gate, so quota and protection see the sizes that will run.
	keepSavedLimits(services, previousServices, opts.templateID != "")
	// A preview stack shapes its own ports and domains below, so nothing is carried into it.
	merges := map[string]composeExposure{}
	for i := range services {
		c, ok := exposures[strings.TrimPrefix(services[i].Name, name+"-")]
		if !ok || opts.preview != nil {
			continue
		}
		var prev *store.DesiredService
		if j := slices.IndexFunc(previousServices, func(p store.DesiredService) bool { return p.Name == services[i].Name }); j >= 0 {
			prev = &previousServices[j]
		}
		c.apply(&services[i], prev)
		merges[services[i].Name] = c
	}
	if err := rt.applyComposeOverrides(r.Context(), name, services); err != nil {
		rt.internalError(w, "api: deploy compose: load service overrides failed", err, slog.String("name", name))
		return composeDeployResponse{}, false
	}
	if err := keptPortReplicaConflict(services); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return composeDeployResponse{}, false
	}
	builtHere, err := rt.pinBuiltImages(r.Context(), services, opts.built)
	if err != nil {
		rt.internalError(w, "api: deploy compose: look up built images failed", err, slog.String("name", name))
		return composeDeployResponse{}, false
	}
	// New services join the target project before the gates, quota and save see them.
	if opts.projectID != "" {
		for i := range services {
			if services[i].ProjectID == "" && !composeHadService(previousServices, services[i].Name) {
				services[i].ProjectID = opts.projectID
			}
		}
	}
	if opts.preview != nil {
		if err := opts.preview.shape(services); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return composeDeployResponse{}, false
		}
	}
	bindMounts := hasBindMount(services)
	if bindMounts && !opts.allowBindMounts && !rt.callerHasAbility(r, AbilityRoot) {
		writeError(w, http.StatusForbidden, "this compose file bind-mounts a host directory, which requires the root ability")
		return composeDeployResponse{}, false
	}
	if !rt.composePolicyGate(w, r, previousServices, services, opts) {
		return composeDeployResponse{}, false
	}
	// Before the protected gate, which already writes an approval hold.
	untouched, ok := rt.composeLockGate(w, r, composeLockInput{
		app: name, previous: previousServices, next: services, secretEnv: secretEnv, pending: pending, templateID: opts.templateID,
		preview: opts.preview, noCaller: opts.noCaller,
	})
	if !ok {
		return composeDeployResponse{}, false
	}
	for _, svc := range services {
		if !untouched[svc.Name] && !rt.refuseComposeLANNames(w, r, previousServices, svc) {
			return composeDeployResponse{}, false
		}
	}
	// Every caller saves desired state below, so the protected gate lives here, before any write.
	if !rt.composeProtectedGate(w, r, name, body, opts, bindMounts) {
		return composeDeployResponse{}, false
	}
	parseSpan.Done(r.Context(), fmt.Sprintf("valid: %d service(s), %d skipped by profile, %d health warning(s)", len(services), len(skipped), len(healthWarnings)))
	for _, warning := range healthWarnings {
		rt.logger.Warn("api: deploy compose: healthcheck not translatable to a readiness probe", slog.String("app", name), slog.String("detail", warning))
	}
	for i := range services {
		key := strings.TrimPrefix(services[i].Name, name+"-")
		services[i].SecretEnv = append(services[i].SecretEnv, store.SecretEnvRefsFromNames(secretEnv[key])...)
		services[i].IsTrial = isTrial
		services[i].TemplateID = opts.templateID
		// Generated secrets were appended after shape and would override the catcher's values.
		if opts.preview != nil && opts.preview.mail != nil {
			catchPreviewMailService(&services[i], opts.preview.mail.shared)
		}
	}
	if msg := rt.composeEnvRefusal(r.Context(), services); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return composeDeployResponse{}, false
	}
	nodePins, ok := rt.applyComposeNodeTargets(w, r, name, file, services, opts.node)
	if !ok || rt.refuseLockedPins(w, r, name, previousServices, untouched, nodePins) {
		return composeDeployResponse{}, false
	}
	// From here on the protected members are out of the deploy: no save, secret, snapshot, attempt or prune.
	if locked := lockedChoiceMembers(name, untouched, sent, previousServices, services); len(locked) > 0 {
		writeLockedMembers(w, locked)
		return composeDeployResponse{}, false
	}
	members := previousServices
	if len(untouched) > 0 {
		services, previousServices = withoutMembers(services, untouched), withoutMembers(previousServices, untouched)
		pending.dropNamespaces(untouched)
	}
	rt.applyFirstBootTimeout(r.Context(), opts.templateID, services)
	if !rt.reviewCapabilityChange(w, name, previousServices, services, opts) {
		return composeDeployResponse{}, false
	}

	for _, svc := range services {
		nodeID := svc.NodeID
		if pin, pinned := nodePins[svc.Name]; pinned {
			nodeID = pin
		}
		if rt.refuseForeignAppVolumes(w, r, svc.Name, nodeID, svc.Volumes, composeHadService(previousServices, svc.Name)) {
			return composeDeployResponse{}, false
		}
	}

	// Suspended imports start nothing and a rollback is the way out, so neither is blocked.
	if !opts.suspended && opts.source != store.ComposeRevisionSourceRollback &&
		rt.refuseComposeNodeFull(w, r, services, nodePins, previousServices, opts.source) {
		return composeDeployResponse{}, false
	}

	// After the foreign volume check, so teardown never records a volume this preview may not touch.
	if opts.preview != nil {
		if err := rt.refuseLocalImagesOfOthers(r.Context(), name, services, nodePins); err != nil {
			writeError(w, http.StatusForbidden, err.Error())
			return composeDeployResponse{}, false
		}
		if err := rt.isolatePreviewVolumes(r.Context(), name, services); err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return composeDeployResponse{}, false
		}
	} else if opts.source != store.ComposeRevisionSourceRollback && rt.refuseForeignComposeImages(w, r, members, services) {
		return composeDeployResponse{}, false
	}
	// Interpolation and magic vars can assemble a provider reference, so the final values are checked.
	for _, it := range pending.items {
		if !rt.allowProviderRefs(w, r, it.value) {
			return composeDeployResponse{}, false
		}
	}
	finishSnapshot := map[string]func(context.Context, string){}
	if opts.source != store.ComposeRevisionSourceRollback {
		for _, prev := range previousServices {
			finish, err := rt.BeforeRelease(r.Context(), prev.Name, "")
			if err != nil {
				rt.writeSnapshotError(w, err, prev.Name)
				return composeDeployResponse{}, false
			}
			finishSnapshot[prev.Name] = finish
		}
	}

	if msg := rt.remoteChoiceHostPort(name, previousServices, services); msg != "" {
		writeCodedError(w, http.StatusBadRequest, codePublishedPortRemoteNode, msg)
		return composeDeployResponse{}, false
	}

	portsRelease, portsOK := rt.admitPublishedPorts(w, r, name, previousServices, services)
	if !portsOK {
		return composeDeployResponse{}, false
	}
	defer portsRelease()
	contractDone, cok := rt.envContractDeployGuardAll(w, r, previousServices)
	if !cok {
		return composeDeployResponse{}, false
	}
	mountCheck, err := rt.composeMountCheck(r, name, body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return composeDeployResponse{}, false
	}
	// Asked here so a refusal writes nothing; the save asks again under the lock.
	for _, svc := range services {
		if err := mountCheck(r.Context(), svc); err != nil {
			rt.writeGainedMounts(w, err, svc.Name)
			return composeDeployResponse{}, false
		}
	}
	if err := pending.flush(r.Context()); err != nil {
		rt.logger.Error("api: deploy compose: save generated secrets failed", slog.String("error", err.Error()), slog.String("name", name))
		rt.partialFailure(w, "the app was not deployed because its generated passwords could not be stored securely. Check the control plane master key and secret storage, then try again.")
		return composeDeployResponse{}, false
	}
	if opts.preview != nil {
		// Runs before the name locks release, so no other owner can take a name in between.
		defer func() {
			if !applied {
				if len(members) == 0 {
					// A half applied first deploy has no gate or usable preview, so none of it may stay.
					opts.preview.leftover = rt.teardownPreviewApp(context.WithoutCancel(r.Context()), name)
				}
				rt.undoPreviewSecrets(context.WithoutCancel(r.Context()), name, pending)
			}
		}()
	}

	quotaRelease, quotaOK := rt.admitComposeQuota(w, r, previousServices, services)
	if !quotaOK {
		return composeDeployResponse{}, false
	}
	defer quotaRelease()

	for _, svc := range services {
		if st, msg := rt.checkServiceImageRepo(r.Context(), svc); st != 0 {
			writeError(w, st, msg)
			return composeDeployResponse{}, false
		}
	}
	for _, svc := range services {
		// A new service is gated with the project it is saved into, never the request scope header.
		if svc.ProjectID == "" && !composeHadService(previousServices, svc.Name) {
			svc.ProjectID = opts.projectID
		}
		if rt.refuseUnsignedService(r.Context(), w, svc) {
			return composeDeployResponse{}, false
		}
	}
	if !rt.storeComposeSecretFiles(w, r, services, pending) {
		return composeDeployResponse{}, false
	}
	rt.pruneStaleComposeSecretFiles(r.Context(), previousServices, services)
	templateDefaults := rt.planTemplateDefaults(r.Context(), name, opts.templateID, file, services, previousServices)

	now := time.Now().UTC().Format(time.RFC3339)
	app := store.App{ID: name, Name: name, CreatedAt: now, UpdatedAt: now}
	if opts.preview != nil {
		app.ProjectID = opts.preview.project
	} else if app.ProjectID, err = rt.composeGroupProject(r.Context(), name, members); err != nil {
		rt.internalError(w, "api: deploy compose: load app failed", err, slog.String("name", name))
		return composeDeployResponse{}, false
	}
	if err := rt.appCompose.SaveApp(r.Context(), app); err != nil {
		rt.internalError(w, "api: deploy compose: save app failed", err, slog.String("name", name))
		return composeDeployResponse{}, false
	}
	if !rt.holdTemplateSetup(w, r, opts.setup, services, previousServices) {
		return composeDeployResponse{}, false
	}
	defer rt.dropUnusedHold(context.WithoutCancel(r.Context()), opts.setup)

	traceComposePlan(r.Context(), trace, name, services)
	out := make([]appResource, 0, len(services))
	saved := make([]store.DesiredService, 0, len(services))
	for _, svc := range services {
		save := rt.appCompose.SaveDesiredService
		if opts.suspended {
			save = rt.appCompose.SaveSuspendedDesiredService
		}
		releaseMounts := func() {}
		if len(svc.BindMounts) > 0 {
			// Held until the project is set, so shared env writes see the mounts.
			releaseMounts = lockRunKeys()
			defer releaseMounts()
		}
		var remerge func(*store.DesiredService, store.DesiredService)
		if c, ok := merges[svc.Name]; ok {
			remerge = func(out *store.DesiredService, fresh store.DesiredService) { c.apply(out, &fresh) }
		}
		row, err := rt.saveComposeService(r.Context(), save, opts.suspended, svc, previousServices, mountCheck, remerge)
		if err != nil {
			if !composeHadService(previousServices, svc.Name) {
				rt.releaseImageRepoClaim(r.Context(), svc.Name)
			}
			if errors.Is(err, store.ErrServiceExists) {
				writeError(w, http.StatusConflict, composeServiceTakenMsg(svc.Name))
				return composeDeployResponse{}, false
			}
			if errors.Is(err, deploy.ErrGainedMounts) {
				rt.writeGainedMounts(w, err, svc.Name)
				return composeDeployResponse{}, false
			}
			if errors.Is(err, deploy.ErrGainedMounts) {
				rt.writeGainedMounts(w, err, svc.Name)
				return composeDeployResponse{}, false
			}
			rt.internalError(w, "api: deploy compose: save service failed", err, slog.String("service", svc.Name))
			return composeDeployResponse{}, false
		}
		svc = row
		saved = append(saved, row)
		if !composeHadService(previousServices, svc.Name) {
			created = append(created, svc.Name)
			// First step after the insert: the settings row references the service row, so it cannot be written earlier.
			if source := opts.protectFrom[svc.Name]; source != "" {
				if err := rt.copyEnvSettings(r.Context(), source, svc.Name); err != nil {
					rt.internalError(w, "api: deploy compose: copy variable protection failed", err, slog.String("service", svc.Name))
					return composeDeployResponse{}, false
				}
			}
		}
		opts.setup.serviceSaved(svc.Name)
		// The save does not write the project column, so file a new service here under the same lock.
		newInProject := opts.projectID != "" && svc.ProjectID == opts.projectID && !composeHadService(previousServices, svc.Name)
		if newInProject || (opts.preview != nil && svc.ProjectID != "") {
			if err := rt.apps.UpdateServiceProject(r.Context(), svc.Name, svc.ProjectID); err != nil {
				rt.internalError(w, "api: deploy compose: assign project failed", err, slog.String("service", svc.Name), slog.String("project_id", svc.ProjectID))
				return composeDeployResponse{}, false
			}
		}
		releaseMounts()
		if nodeID, pinned := nodePins[svc.Name]; pinned {
			if err := rt.apps.UpdateServiceNode(r.Context(), svc.Name, nodeID); err != nil {
				rt.internalError(w, "api: deploy compose: assign node failed", err, slog.String("service", svc.Name), slog.String("node_id", nodeID))
				return composeDeployResponse{}, false
			}
		}
		rt.templateServiceSaved(r, opts.setup, name, svc)
		svcTrace := trace.Clone()
		svcTrace.Note(r.Context(), deploytrace.StepComposeService, store.TraceStatusDone, "", composeServiceLine(svc))
		attemptID := rt.recordResolvedDeployAttempt(r.Context(), svc, svc.Image, store.DeployAttemptSourceCompose, builtHere[svc.Name], svcTrace)
		if finish := finishSnapshot[svc.Name]; finish != nil {
			finish(r.Context(), attemptID)
		}
		rt.recreateIfConfigChanged(r.Context(), previousServices, svc, pending.changed[svc.Name])
		out = append(out, rt.appOut(r.Context(), svc))
	}

	for _, m := range members {
		if untouched[m.Name] {
			out = append(out, rt.appOut(r.Context(), m))
		}
	}

	rt.saveTemplateDefaults(r.Context(), templateDefaults)
	kept := rt.pruneStaleComposeServices(r.Context(), name, previousServices, services)

	fileNotices := file.Notices()
	notices := make([]composeNoticeResult, 0, len(fileNotices))
	for _, n := range fileNotices {
		notices = append(notices, composeFileNotice(n))
	}

	if n := firewallNotice(services); n != nil {
		notices = append(notices, *n)
	}
	if len(kept) > 0 {
		notices = append(notices, composeKeptNotice(kept))
	}
	notices = append(notices, opts.setup.setupNotices()...)
	notices = append(notices, rt.attachComposeModels(r, name, file, services, opts)...)

	revision := 0
	// A preview is disposable: nothing that would outlive its teardown or lock its volumes.
	if opts.preview == nil {
		if stored := redactedComposeBody(rt.logger, body); stored != nil {
			// Inherited values count too, or a rollback to this revision would pick up newer ones.
			opts.variables = file.InterpVars
			revision = rt.recordComposeRevision(r, name, stored, opts)
		}
		rt.autoProtectNewVolumes(r.Context(), previousServices, services)
	}
	rt.nudgeReconciler()
	contractDone()
	seeds := envContractSeedRules(name, file, envContractSeedSource(opts.templateID))
	maps.DeleteFunc(seeds, func(member string, _ []store.EnvContractRule) bool { return untouched[member] })
	if len(seeds) > 0 && opts.preview == nil {
		go rt.seedEnvContract(r.Context(), seeds)
	}
	applied = true
	notices = append(notices, rt.syncComposeChoiceRules(r.Context(), name, previousServices, saved)...)
	return composeDeployResponse{AppID: name, Services: out, Notices: notices, Revision: revision, Skipped: skipped, Setup: opts.setup.setupResult()}, true
}

// missingVariablesError is the 400 body listing every unset required variable.
type missingVariablesError struct {
	apiError
	MissingVariables []compose.MissingVar `json:"missing_variables"`
}

// appInterpVars is the only variable scope compose interpolation sees: the
// plain env of this app's own services. Secret values, other apps and the
// control plane's process environment are never read, so nothing secret can
// be copied into plain desired state.
func appInterpVars(services []store.DesiredService) map[string]string {
	sorted := slices.Clone(services)
	slices.SortFunc(sorted, func(a, b store.DesiredService) int { return strings.Compare(a.Name, b.Name) })
	vars := map[string]string{}
	for _, svc := range sorted {
		for k, v := range svc.Env {
			if _, seen := vars[k]; !seen {
				vars[k] = v
			}
		}
	}
	return vars
}

// composeConfigChanged reports whether next differs from prev in a field that
// only takes effect when the container is recreated.
func composeConfigChanged(prev, next store.DesiredService) bool {
	return !maps.Equal(prev.Env, next.Env) ||
		!maps.Equal(prev.Labels, next.Labels) ||
		!slices.Equal(prev.Command, next.Command) ||
		!slices.Equal(prev.Entrypoint, next.Entrypoint) ||
		prev.User != next.User || prev.WorkingDir != next.WorkingDir ||
		!jsonEqual(prev.Runtime, next.Runtime) ||
		prev.Port != next.Port || prev.BindAddress != next.BindAddress ||
		!ptrIntEqual(prev.HostPort, next.HostPort) ||
		!slices.Equal(prev.PublishedPorts, next.PublishedPorts) ||
		composeFilesChanged(prev, next) ||
		// A rebuild under the same tag is new content the reference alone does not show.
		(prev.Image == next.Image && prev.LocalImageID() != next.LocalImageID() && next.LocalImageID() != "")
}

func ptrIntEqual(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// recreateIfConfigChanged makes a redeploy apply its own edits: an existing
// member whose config changed is recreated now, since the pending-changes
// snapshot only exists for releases that went live and a broken one never did.
// What the deploy approved is everything that was saved, so a member that still
// waits for an earlier edit is recreated too. A stopped member stays stopped and
// only gets a new identity, so its next start uses what was approved.
func (rt *Router) recreateIfConfigChanged(ctx context.Context, previous []store.DesiredService, next store.DesiredService, forced bool) {
	if rt.apps == nil {
		return
	}
	for _, prev := range previous {
		if prev.Name != next.Name {
			continue
		}
		stored, waits := rt.composeMemberWaits(ctx, prev, next)
		if !forced && !waits && !composeConfigChanged(prev, next) {
			return
		}
		mark := rt.newRecreateMark(ctx, stored)
		if err := rt.apps.RestartService(ctx, next.Name); err != nil {
			slog.Error("api: deploy compose: recreate changed service failed", "service", next.Name, "error", err)
			return
		}
		if fresh, err := rt.apps.GetDesiredService(ctx, next.Name); err == nil && !fresh.Suspended {
			mark.nonce = fresh.RestartNonce
			rt.recreates.Store(next.Name, mark)
		}
		return
	}
}

// composeMemberWaits returns next as stored, and whether it runs without something that was saved for it: this
// deploy's mounts and address, or an older edit. Another image makes a new container by itself.
func (rt *Router) composeMemberWaits(ctx context.Context, prev, next store.DesiredService) (store.DesiredService, bool) {
	stored, err := rt.apps.GetDesiredService(ctx, next.Name)
	if err != nil {
		slog.Error("api: deploy compose: reload service failed", "service", next.Name, "error", err)
		return next, false
	}
	if stored.ReleaseKey() != prev.ReleaseKey() {
		return *stored, false
	}
	was, now := store.AppliedFields(prev), store.AppliedFields(*stored)
	for _, field := range []string{store.AppliedFieldVolumes, store.AppliedFieldBindMounts, store.AppliedFieldBindAddr} {
		if was[field] != now[field] {
			return *stored, true
		}
	}
	up := *stored
	up.Suspended = false
	res, err := rt.computePendingChanges(ctx, up)
	if err != nil {
		slog.Error("api: deploy compose: read waiting changes failed", "service", next.Name, "error", err)
		return *stored, false
	}
	return *stored, res.Pending && !rt.recreateInFlight(ctx, up, up)
}

// pruneStaleComposeServices deletes every member of appName's previous
// deploy (previous) that this deploy's own file no longer declares
// (current), plus their real containers: without this, a compose.yaml
// that drops a service (e.g. removing a "worker" entry) left that
// service's DesiredService row and containers running forever, since
// handleDeployCompose otherwise only ever saves what the new file
// declares and never diffs against what the last one did. Mirrors
// teardownPreviewApp's own delete-then-tear-down-containers shape
// (preview_environments.go), logged rather than failing the request on
// error: the new services this deploy actually asked for already
// deployed successfully by the time this runs, and a stale sibling
// left behind by a failed prune is a real but lesser problem than
// discarding an otherwise-successful deploy over it. A protected member is
// never deleted here; its name is returned so the deploy can report it.
func (rt *Router) pruneStaleComposeServices(ctx context.Context, appName string, previous, current []store.DesiredService) []string {
	var kept []string
	keep := make(map[string]bool, len(current))
	for _, svc := range current {
		keep[svc.Name] = true
	}
	for _, svc := range previous {
		if keep[svc.Name] {
			continue
		}
		if rt.composePruneKept(ctx, appName, svc.Name) {
			kept = append(kept, svc.Name)
			continue
		}
		if err := rt.apps.DeleteDesiredService(ctx, svc.Name); err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			rt.logger.Error("api: deploy compose: prune stale service failed", slog.String("error", err.Error()), slog.String("app", appName), slog.String("service", svc.Name))
			continue
		}
		rt.dropRotationPolicies(ctx, svc.Name)
		rt.removePrunedService(svc)
		// A removed service must not leave encrypted values or its key behind.
		if rt.secrets != nil && secrets.AppNamespace(svc.Name) == nil {
			if err := rt.secrets.DeleteAll(ctx, svc.Name); err != nil {
				rt.logger.Warn("api: deploy compose: remove pruned service secrets failed", slog.String("error", err.Error()), slog.String("service", svc.Name))
			}
		}
	}
	return kept
}

// generateComposeSecret resolves one compose.ResolveMagicVars
// generatable value: reuses whatever was already generated for this
// app + kind/key (Resolve keyed by appName, a synthetic bucket distinct
// from any real service, matching store.EmailSettingsSecretsKey's own
// non-service-key convention), or generates and persists a fresh one on
// first use. Without rt.composeSecrets configured, any compose file
// needing a generated value fails loudly rather than deploying with a
// broken literal token.
func (rt *Router) generateComposeSecret(ctx context.Context, appName string, pending *pendingComposeSecrets) func(kind, key string, length int) (string, error) {
	return func(kind, key string, length int) (string, error) {
		if rt.composeSecrets == nil {
			return "", fmt.Errorf("this compose file needs a generated secret (SERVICE_%s_%s) but no secrets master key is configured", kind, key)
		}
		storageKey := composeSecretStorageKey(kind, key)
		if v, ok := pending.get(appName, storageKey); ok {
			return v, nil
		}
		val, err := rt.composeSecrets.Resolve(ctx, appName, storageKey)
		if err == nil {
			return val, nil
		}
		if !errors.Is(err, secrets.ErrValueNotFound) {
			return "", fmt.Errorf("resolve existing value for SERVICE_%s_%s: %w", kind, key, err)
		}
		val, err = compose.GenerateValue(kind, length)
		if err != nil {
			return "", err
		}
		pending.add(appName, storageKey, val)
		return val, nil
	}
}

// persistComposeSecret writes a magic var's resolved value into the
// real per-service secret location the application controller's own
// secret resolver reads from at container-create time
// (internal/reconcile/application's WithSecretResolver, keyed by the
// real service name, not by an app-wide magic-var key).
func (rt *Router) persistComposeSecret(_ context.Context, appName string, pending *pendingComposeSecrets) func(serviceKey, envKey, value string) error {
	return func(serviceKey, envKey, value string) error {
		if rt.composeSecrets == nil {
			return fmt.Errorf("no secrets master key configured")
		}
		ns := appName + "-" + serviceKey
		if spec.IsReservedName(ns) {
			return fmt.Errorf("namespace %q is reserved", ns)
		}
		pending.add(ns, envKey, value)
		return nil
	}
}

type pendingComposeSecret struct{ namespace, key, value string }

// pendingComposeSecrets holds generated values until the deploy has passed
// every name check, so a refused deploy leaves no secret row behind.
type pendingComposeSecrets struct {
	rt    *Router
	items []pendingComposeSecret
	// changed marks namespaces whose prompted argv value differs from the sealed one,
	// since the placeholder in desired state does not move when the value does.
	changed map[string]bool
	// written is every value this deploy stored, with what it replaced.
	written []writtenComposeSecret
}

func (p *pendingComposeSecrets) add(ns, key, value string) {
	p.items = append(p.items, pendingComposeSecret{ns, key, value})
}

func (p *pendingComposeSecrets) get(ns, key string) (string, bool) {
	for _, it := range p.items {
		if it.namespace == ns && it.key == key {
			return it.value, true
		}
	}
	return "", false
}

type writtenComposeSecret struct {
	item    pendingComposeSecret
	prior   string
	existed bool
}

// rollback undoes written values in reverse order, best effort per row.
func (p *pendingComposeSecrets) rollback(ctx context.Context, done []writtenComposeSecret) {
	for i := len(done) - 1; i >= 0; i-- {
		w := done[i]
		var err error
		switch {
		case w.existed:
			err = p.rt.composeSecrets.SetValue(ctx, w.item.namespace, w.item.key, w.prior)
		default:
			if d, ok := p.rt.composeSecrets.(composeSecretDeleter); ok {
				err = d.DeleteValue(ctx, w.item.namespace, w.item.key)
			}
		}
		if err != nil {
			p.rt.logger.Warn("api: deploy compose: roll back generated secret failed", slog.String("namespace", w.item.namespace), slog.String("error", err.Error()))
		}
	}
}

// flush is all or nothing: a failed write restores or removes every value this deploy already wrote.
func (p *pendingComposeSecrets) flush(ctx context.Context) error {
	if len(p.items) > 0 && p.rt.composeSecrets == nil {
		return fmt.Errorf("no secrets master key configured")
	}
	var done []writtenComposeSecret
	for _, it := range p.items {
		prior, perr := p.rt.composeSecrets.Resolve(ctx, it.namespace, it.key)
		if err := p.rt.composeSecrets.SetValue(ctx, it.namespace, it.key, it.value); err != nil {
			p.rollback(context.WithoutCancel(ctx), done)
			return err
		}
		done = append(done, writtenComposeSecret{item: it, prior: prior, existed: perr == nil && prior != ""})
		if strings.HasPrefix(it.key, compose.PromptedArgSecretKey("")) && prior != it.value {
			if p.changed == nil {
				p.changed = map[string]bool{}
			}
			p.changed[it.namespace] = true
		}
	}
	p.written = append(p.written, done...)
	return nil
}

// admitComposeNamespaces refuses an app name or derived service name that is reserved,
// invalid or owned by another app, before any magic var can write a secret under it.
func (rt *Router) admitComposeNamespaces(w http.ResponseWriter, r *http.Request, name string, previous []store.DesiredService, file *compose.File, noCaller bool) bool {
	names := make([]string, 0, len(file.Services))
	for key := range file.Services {
		names = append(names, name+"-"+key)
	}
	for _, n := range append([]string{name}, names...) {
		if err := spec.ValidateServiceName(n); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return false
		}
		// Canary clones own this suffix; a stack member must never land on one.
		if store.IsCanaryService(n) {
			writeError(w, http.StatusBadRequest, "name "+n+" ends in "+spec.CanaryNameSuffix+", which is reserved for canary releases")
			return false
		}
	}
	member := map[string]bool{name: true}
	for _, p := range previous {
		member[p.Name] = true
	}
	// Magic vars write under each derived name, which a database credential may already hold.
	if len(previous) == 0 {
		// A new stack name has no member row yet, so only this check keeps it off a database name.
		delete(member, name)
	}
	for _, n := range append([]string{name}, names...) {
		if member[n] {
			continue
		}
		other, err := rt.nameTakenByOtherKind(r.Context(), n, store.NameKindApp, true)
		if err != nil {
			rt.internalError(w, "api: deploy compose: check name", err, slog.String("name", n))
			return false
		}
		if other {
			writeError(w, http.StatusConflict, msgNameUnavailable)
			return false
		}
	}
	fresh := names
	if noCaller {
		if !rt.refuseForeignServiceNames(r.Context(), w, name, previous, names) {
			return false
		}
	} else {
		if !rt.authorizeServiceNames(w, r, name, append([]string{name}, names...)) {
			return false
		}
		// A push deploy already recorded its own row under the stack name, a caller's deploy has none.
		if len(previous) == 0 {
			fresh = append([]string{name}, names...)
		}
	}
	// The caller holds every name lock and nothing is written yet.
	for _, n := range fresh {
		if member[n] {
			continue
		}
		if err := rt.clearStaleDeployHistory(r.Context(), n); err != nil {
			rt.internalError(w, "api: deploy compose: clear stale history", err, slog.String("name", n))
			return false
		}
	}
	return true
}

// composeGroupProject is the project a redeploy keeps on the app group: static sites of the group are
// authorized by it once no service is left. A leftover empty group gives none.
func (rt *Router) composeGroupProject(ctx context.Context, name string, previous []store.DesiredService) (string, error) {
	app, err := rt.appGroups.GetAppByName(ctx, name)
	if errors.Is(err, store.ErrAppNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("look up app group %q: %w", name, err)
	}
	if len(previous) == 0 {
		if refs, err := rt.siteGroupRefs(ctx, name); err != nil || len(refs) == 0 {
			return "", err
		}
	}
	return app.ProjectID, nil
}

func composeSecretStorageKey(kind, key string) string {
	return "compose_" + strings.ToLower(kind) + "_" + strings.ToLower(key)
}

// hasBindMount reports whether any of services carries a bind mount, the
// signal handleDeployCompose uses to decide whether this request needs
// AbilityRoot on top of the route's own AbilityDeploy gate.
func hasBindMount(services []store.DesiredService) bool {
	for _, svc := range services {
		if len(svc.BindMounts) > 0 {
			return true
		}
	}
	return false
}

// admitComposeQuota gates a compose deploy like apps create and update: a
// new service counts as one app plus its reservation in its project, an
// existing one only its growth. It runs before any write, so a refusal saves nothing.
func (rt *Router) admitComposeQuota(w http.ResponseWriter, r *http.Request, previous, next []store.DesiredService) (func(), bool) {
	noop := func() {}
	db := rt.quotaDB()
	if db == nil {
		return noop, true
	}
	prevByName := make(map[string]store.DesiredService, len(previous))
	for _, svc := range previous {
		prevByName[svc.Name] = svc
	}
	deltas := map[string]quota.Amounts{}
	var projects []string
	add := func(projectID string, d quota.Amounts) {
		if _, ok := deltas[projectID]; !ok {
			projects = append(projects, projectID)
		}
		cur := deltas[projectID]
		cur.Apps += d.Apps
		cur.MemoryBytes += d.MemoryBytes
		cur.NanoCPUs += d.NanoCPUs
		deltas[projectID] = cur
	}
	for _, svc := range next {
		existing, ok := prevByName[svc.Name]
		if !ok {
			got, err := rt.apps.GetDesiredService(r.Context(), svc.Name)
			switch {
			case err == nil:
				existing, ok = *got, true
			case !errors.Is(err, store.ErrServiceNotFound):
				rt.internalError(w, "api: deploy compose: quota: load service", err, slog.String("service", svc.Name))
				return nil, false
			}
		}
		if ok {
			add(existing.ProjectID, growth(serviceReservation(existing.Resources, existing.Replicas), serviceReservation(svc.Resources, svc.Replicas)))
			continue
		}
		res := serviceReservation(svc.Resources, svc.Replicas)
		add(svc.ProjectID, quota.Amounts{Apps: 1, MemoryBytes: res.MemoryBytes, NanoCPUs: res.NanoCPUs})
	}

	rt.quotaMu.Lock()
	for _, projectID := range projects {
		delta := deltas[projectID]
		if delta.Unlimited() {
			continue
		}
		denial, err := rt.quotaDenialFor(r.Context(), db, projectID, "", store.ResourceOwner{}, delta)
		if err != nil {
			rt.quotaMu.Unlock()
			rt.internalError(w, "api: quota check failed", err, slog.String("project_id", projectID))
			return nil, false
		}
		if denial != nil {
			rt.quotaMu.Unlock()
			writeQuotaDenied(w, *denial)
			return nil, false
		}
	}
	return rt.quotaMu.Unlock, true
}

// redactedComposeBody strips inline secret bodies before history keeps the
// file; on a parse failure nothing is stored, so plaintext never lands in a revision.
func redactedComposeBody(logger *slog.Logger, body []byte) []byte {
	out, _, err := compose.RedactSecretContent(body)
	if err != nil {
		logger.Error("api: compose: redact revision failed", slog.String("error", err.Error()))
		return nil
	}
	return out
}

// storeComposeSecretFiles moves compose-origin secret file bodies into the
// secrets store and blanks them in desired state. A redacted marker (a
// rollback or upgrade of a stored revision) reuses the stored value, and a
// missing one refuses the deploy before anything is written.
func (rt *Router) storeComposeSecretFiles(w http.ResponseWriter, r *http.Request, services []store.DesiredService, written *pendingComposeSecrets) bool {
	type pending struct {
		svc, file int
		plain     string
		write     bool
	}
	var todo []pending
	for i := range services {
		for j, f := range services[i].Files {
			if !f.Secret || !f.NoExpand {
				continue
			}
			if rt.composeSecrets == nil {
				writeError(w, http.StatusBadRequest, "this compose file has a secret file but no secrets master key is configured")
				return false
			}
			key := store.FileSecretKey(f.Path)
			if f.Content != compose.RedactedSecretMarker {
				if !rt.allowProviderRefs(w, r, f.Content) {
					return false
				}
				todo = append(todo, pending{svc: i, file: j, plain: f.Content, write: true})
				continue
			}
			plain, err := rt.composeSecrets.Resolve(r.Context(), services[i].Name, key)
			if errors.Is(err, secrets.ErrValueNotFound) {
				writeError(w, http.StatusConflict, "secret file "+f.Path+" was redacted in this revision and has no stored value, deploy it again with its content")
				return false
			}
			if err != nil {
				rt.internalError(w, "api: deploy compose: resolve secret file failed", err, slog.String("service", services[i].Name))
				return false
			}
			todo = append(todo, pending{svc: i, file: j, plain: plain})
		}
	}
	for _, p := range todo {
		f := &services[p.svc].Files[p.file]
		if p.write {
			item := pendingComposeSecret{services[p.svc].Name, store.FileSecretKey(f.Path), p.plain}
			prior, perr := rt.composeSecrets.Resolve(r.Context(), item.namespace, item.key)
			if err := rt.composeSecrets.SetValue(r.Context(), item.namespace, item.key, item.value); err != nil {
				rt.internalError(w, "api: deploy compose: store secret file failed", err, slog.String("service", services[p.svc].Name))
				return false
			}
			written.written = append(written.written, writtenComposeSecret{item: item, prior: prior, existed: perr == nil && prior != ""})
		}
		f.Hash = store.FileContentHash(services[p.svc].Name, f.Path, p.plain)
		f.Content = ""
	}
	return true
}

// composeSecretDeleter is optional on the secret store so older fakes and
// stores without delete support keep working.
type composeSecretDeleter interface {
	DeleteValue(ctx context.Context, serviceName, envKey string) error
}

// pruneStaleComposeSecretFiles deletes stored bodies of secret files the new
// compose revision no longer declares, so dropped secrets do not linger.
// Only services that still exist are touched; removed services are cleaned elsewhere.
func (rt *Router) pruneStaleComposeSecretFiles(ctx context.Context, previous, next []store.DesiredService) {
	del, ok := rt.composeSecrets.(composeSecretDeleter)
	if !ok || rt.composeSecrets == nil {
		return
	}
	keep := map[string]bool{}
	for _, svc := range next {
		for _, f := range svc.Files {
			if f.Secret {
				keep[svc.Name+"|"+store.FileSecretKey(f.Path)] = true
			}
		}
	}
	live := map[string]bool{}
	for _, svc := range next {
		live[svc.Name] = true
	}
	for _, svc := range previous {
		if !live[svc.Name] {
			continue
		}
		for _, f := range svc.Files {
			key := store.FileSecretKey(f.Path)
			if !f.Secret || keep[svc.Name+"|"+key] {
				continue
			}
			if err := del.DeleteValue(ctx, svc.Name, key); err != nil {
				slog.Warn("api: deploy compose: delete stale secret file failed", slog.String("service", svc.Name), slog.Any("error", err))
			}
		}
	}
}

func canonicalComposeDomains(services, previous []store.DesiredService) {
	for i := range services {
		if len(services[i].Domains) == 0 {
			continue
		}
		var stored []string
		if j := slices.IndexFunc(previous, func(p store.DesiredService) bool { return p.Name == services[i].Name }); j >= 0 {
			stored = previous[j].Domains
		}
		services[i].Domains = canonicalSubmittedDomains(services[i].Domains, stored)
	}
}

// composeHadService tells a redeploy from a first deploy, so a failed save only frees claims it created.
func composeHadService(previous []store.DesiredService, name string) bool {
	for _, p := range previous {
		if p.Name == name {
			return true
		}
	}
	return false
}

// promptedArgSealed tells the resolver whether a command placeholder already
// has a sealed value, which is what lets a redeploy or rollback skip the prompt.
func (rt *Router) promptedArgSealed(ctx context.Context, app string, previous []store.DesiredService) func(serviceKey, key string) bool {
	return func(serviceKey, key string) bool {
		if rt.composeSecrets == nil {
			return false
		}
		ns, sk := app+"-"+serviceKey, compose.PromptedArgSecretKey(key)
		// Only a service this app already owns is probed, so a crafted key cannot read another app's state.
		if secrets.AppNamespace(ns) != nil || !composeHadService(previous, ns) {
			return false
		}
		if ex, has := rt.composeSecrets.(interface {
			Exists(ctx context.Context, serviceName, envKey string) (bool, error)
		}); has {
			ok, err := ex.Exists(ctx, ns, sk)
			return err == nil && ok
		}
		v, err := rt.composeSecrets.Resolve(ctx, ns, sk)
		return err == nil && v != ""
	}
}

// composeEnvelope is the optional JSON form of the compose deploy body: the
// install form sends prompted secret values beside the YAML, never inside it.
type composeEnvelope struct {
	ComposeYAML string            `json:"compose_yaml"`
	Env         map[string]string `json:"env"`
	// Variables fill ${VAR} forms in the file, so a first deploy can supply required ones.
	Variables map[string]string `json:"variables"`
	// Choices answers how each file port is exposed; omitted ports keep their saved answer.
	Choices []compose.PortChoice `json:"choices"`
	// App is read by the preview only, to judge a redeploy of that stack.
	App string `json:"app"`
}

// composeVariableRe is the name shape ${VAR} accepts.
var composeVariableRe = lazyre.New(`^[A-Za-z_][A-Za-z0-9_]*$`)

// promptedSecretKeyRe limits the envelope env to the keys a saved template
// prompts for, so it cannot override other interpolation variables.
var promptedSecretKeyRe = lazyre.New(`^[A-Z0-9_]+_(COMMAND|ENTRYPOINT)_SECRET_[0-9]+$`)

// splitComposeEnvelope returns the YAML with the prompted values and variables. A body that is
// not JSON stays raw YAML whatever its Content-Type says; values are never logged.
func splitComposeEnvelope(w http.ResponseWriter, r *http.Request, body []byte) (composeEnvelope, bool) {
	raw := composeEnvelope{ComposeYAML: string(body)}
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	// Older clients label raw YAML as application/json, so only real JSON is an envelope.
	if mt != "application/json" || !json.Valid(body) {
		return raw, true
	}
	var env composeEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		writeError(w, http.StatusBadRequest, "invalid compose request body")
		return composeEnvelope{}, false
	}
	// A JSON compose body from an SDK has no envelope key, so it stays raw YAML.
	if env.ComposeYAML == "" {
		return raw, true
	}
	for k := range env.Env {
		if !promptedSecretKeyRe.MatchString(k) {
			writeError(w, http.StatusBadRequest, "env key is not an install prompt: "+k)
			return composeEnvelope{}, false
		}
	}
	for k := range env.Variables {
		if !composeVariableRe.MatchString(k) {
			writeError(w, http.StatusBadRequest, "variable name is not valid: "+k)
			return composeEnvelope{}, false
		}
	}
	return env, true
}

// refuseComposeLANNames adds the new-app check for a service with nothing stored yet, whose rules
// live only on the other hostnames being added.
func (rt *Router) refuseComposeLANNames(w http.ResponseWriter, r *http.Request, previous []store.DesiredService, svc store.DesiredService) bool {
	if !rt.refuseGuardedLANNames(w, r, svc.Name, svc.Domains) {
		return false
	}
	if slices.ContainsFunc(previous, func(p store.DesiredService) bool { return p.Name == svc.Name && len(p.Domains) > 0 }) {
		return true
	}
	guarded, err := rt.guardedNewLANName(r.Context(), svc.Name, svc.Domains)
	if err != nil {
		rt.internalError(w, "api: check access rules for a local network name failed", err, slog.String("name", svc.Name))
		return false
	}
	if guarded != "" {
		writeError(w, http.StatusConflict, fmt.Sprintf(lanNameGuardedMessage, svc.Name, guarded))
		return false
	}
	return true
}
