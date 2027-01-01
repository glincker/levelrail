package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// Clone environment (this file): given a source environment (a
// project-scoped label, see store.Environment's own doc comment), create
// a new environment in the same project plus an equivalent copy of every
// app tagged with the source, and actually deploy those copies through
// the normal reconcile-driven path (recordInstantDeployAttempt +
// nudgeReconciler), the same real-deploy shape handleCreateApp already
// establishes. Unlike promote.go (one app's image, onto an existing
// sibling), this creates brand-new apps and a brand-new environment in
// one call.
//
// What is copied verbatim: image, port, bind address, env vars, command/
// entrypoint, pull policy, registry credential, secret/vault env
// declarations (names only, see below), resources, health checks, hooks,
// egress policy, bind mounts, init containers, sidecars, depends_on,
// labels, strategy/replicas, storage target,
// log drain, auto-rollback flag, exec-enabled flag, and scheduled tasks (paused unless armed).
//
// What is regenerated: the app's own name (desired_services.name is
// globally unique, so a straight copy would collide with the source) and
// any Docker-volume name derived from it.
//
// What is dropped, deliberately, not carried over "for free": domains (a
// domain can only ever belong to one service, so the clone starts with
// none, or whatever the caller explicitly assigns), any host port pin
// (same collision reasoning as domains), node placement, and any git build source (the
// clone deploys the source app's *current* image, the same thing
// promote.go itself moves).
//
// Mounted files need read:sensitive on the source app; database
// attachments and database env references also need write on the
// database (the clone connects to the same database, none is copied).
//
// Secret values are the one deliberately opt-in exception to "copy
// everything real": every secret-backed env var, per-app or
// environment-wide, is declared on the clone (same key, same
// required flag) but left with no value, exactly like a brand-new
// required secret, unless the caller sets copy_secret_values: true on
// the POST request. See internal/api/promote.go's own
// promotePreviewUnsnapshottedFields doc comment for the precedent this
// follows: being careful about what crosses a tier boundary unprompted.
const environmentClonePreviewNote = "Domains are not copied by default: a domain can only ever belong to one service, so every cloned app starts with none unless you assign new ones, or set copy_domains with a domain_rewrite to copy every domain set under new hostnames. Host port pins and fixed compose network subnets and addresses are cleared for the same reason. Mounted files are cloned only with read:sensitive on the source app, database connections only with write on the database too (the clone uses the same database). Git build source and node placement are not cloned either. Vault references and the registry credential follow the same rule. Secret values (per-app and environment-wide alike) are declared on the clone with no value set unless you opt in with copy_secret_values: true on the actual clone request; every declared secret otherwise behaves like a brand-new required secret until you set it. Scheduled tasks are copied paused, so a new environment never runs the source's jobs, unless you set arm_scheduled_tasks: true."

// environmentCloneUnclonedFields lists what a clone never carries over
// regardless of flags, the read-only-preview counterpart to
// promote.go's own promotePreviewUnsnapshottedFields.
var environmentCloneUnclonedFields = []string{
	"domains", "host_port", "git_source", "node_id",
}

// environmentCloneAppPreview is one source app's own view inside GET
// .../clone/preview: enough for an operator to judge what a clone would
// create before committing to it.
type environmentCloneAppPreview struct {
	SourceApp             string   `json:"source_app"`
	SuggestedNewName      string   `json:"suggested_new_name"`
	Image                 string   `json:"image"`
	EnvVarCount           int      `json:"env_var_count"`
	SecretEnvKeys         []string `json:"secret_env_keys"`
	CurrentDomains        []string `json:"current_domains"`
	VolumeCount           int      `json:"volume_count"`
	BindMountCount        int      `json:"bind_mount_count"`
	HasHealthCheck        bool     `json:"has_health_check"`
	HasDatabaseAttachment bool     `json:"has_database_attachment"`
	HasHostPortPin        bool     `json:"has_host_port_pin"`
	ScheduledTaskCount    int      `json:"scheduled_task_count"`
}

// environmentClonePreviewResource is GET .../clone/preview's response
// shape.
type environmentClonePreviewResource struct {
	SourceEnvironment        environmentResource          `json:"source_environment"`
	NewEnvironmentName       string                       `json:"new_environment_name"`
	Apps                     []environmentCloneAppPreview `json:"apps"`
	EnvironmentEnvVarKeys    []string                     `json:"environment_env_var_keys"`
	EnvironmentSecretEnvKeys []string                     `json:"environment_secret_env_keys"`
	UnclonedFields           []string                     `json:"uncloned_fields"`
	Note                     string                       `json:"note"`
}

// handleEnvironmentClonePreview handles
// GET /api/v1/environments/{id}/clone/preview?new_environment_name={name}.
// Read-only: it never mints IDs or reserves the suggested app names,
// only computes what a same-request POST .../clone would most likely
// produce, the same "preview never commits" contract
// handlePromotePreview already keeps for its own resource.
func (rt *Router) handleEnvironmentClonePreview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	env, err := rt.environments.GetEnvironment(r.Context(), id)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		writeError(w, http.StatusNotFound, "environment not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: preview environment clone: load environment failed", err, slog.String("id", id))
		return
	}

	newName := strings.TrimSpace(r.URL.Query().Get("new_environment_name"))

	source, err := rt.appsInEnvironment(r.Context(), env)
	if err == nil {
		source, err = rt.authorizeReadableServices(r, source)
	}
	if err != nil {
		rt.internalError(w, "api: preview environment clone: list apps failed", err, slog.String("id", id))
		return
	}

	uncloned, err := rt.unclonedEnvironmentFields(r, source)
	if err != nil {
		rt.internalError(w, "api: preview environment clone: authorize app wiring failed", err, slog.String("id", id))
		return
	}

	apps := make([]environmentCloneAppPreview, 0, len(source))
	sourceNames := make([]string, 0, len(source))
	for _, svc := range source {
		sourceNames = append(sourceNames, svc.Name)
	}
	tasksByApp, err := rt.tasksForServices(r.Context(), sourceNames)
	if err != nil {
		rt.internalError(w, "api: preview environment clone: list scheduled tasks failed", err, slog.String("id", id))
		return
	}
	for _, svc := range source {
		tasks := tasksByApp[svc.Name]
		apps = append(apps, environmentCloneAppPreview{
			SourceApp:             svc.Name,
			SuggestedNewName:      defaultClonedAppName(svc, newName),
			Image:                 svc.Image,
			EnvVarCount:           len(svc.Env),
			SecretEnvKeys:         store.SecretEnvNames(svc.SecretEnv),
			CurrentDomains:        svc.Domains,
			VolumeCount:           len(svc.Volumes),
			BindMountCount:        len(svc.BindMounts),
			HasHealthCheck:        svc.Health != nil,
			HasDatabaseAttachment: svc.DatabaseAttachment != nil,
			HasHostPortPin:        svc.HostPort != nil,
			ScheduledTaskCount:    len(tasks),
		})
	}

	envVars, err := rt.environments.ListEnvironmentEnvVars(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: preview environment clone: list shared env vars failed", err, slog.String("id", id))
		return
	}
	envVarKeys := make([]string, 0, len(envVars))
	for k := range envVars {
		envVarKeys = append(envVarKeys, k)
	}
	sort.Strings(envVarKeys)

	secretKeys, err := rt.environments.ListEnvironmentSecretEnvKeys(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: preview environment clone: list shared secret env keys failed", err, slog.String("id", id))
		return
	}

	writeJSON(w, http.StatusOK, environmentClonePreviewResource{
		SourceEnvironment:        toEnvironmentResource(env),
		NewEnvironmentName:       newName,
		Apps:                     apps,
		EnvironmentEnvVarKeys:    envVarKeys,
		EnvironmentSecretEnvKeys: secretKeys,
		UnclonedFields:           uncloned,
		Note:                     environmentClonePreviewNote,
	})
}

// environmentCloneAppInput overrides one source app's own new name and/or
// domains inside a clone request; omitted entirely for a source app
// means "use the auto-suggested name, assign no domains".
type environmentCloneAppInput struct {
	SourceApp string   `json:"source_app"`
	NewName   string   `json:"new_name,omitempty"`
	Domains   []string `json:"domains,omitempty"`
}

// environmentCloneRequest is POST .../clone's body.
type environmentCloneRequest struct {
	NewEnvironmentName string `json:"new_environment_name"`
	// CopySecretValues opts into carrying real secret plaintext across
	// the tier boundary (see this file's own package doc comment above);
	// false (the default a bare JSON body without the field already
	// gives) declares every secret on the clone with no value, the safe
	// default.
	CopySecretValues bool                       `json:"copy_secret_values,omitempty"`
	Apps             []environmentCloneAppInput `json:"apps,omitempty"`
	// CopyDomains copies each source app's domain sets onto its clone,
	// rewritten through DomainRewrite (a hostname can belong to only one
	// app, so copying verbatim would always conflict).
	CopyDomains   bool                 `json:"copy_domains,omitempty"`
	DomainRewrite *store.DomainRewrite `json:"domain_rewrite,omitempty"`
	// ArmScheduledTasks keeps cloned tasks running on their schedules; by default they are paused.
	ArmScheduledTasks bool `json:"arm_scheduled_tasks,omitempty"`
}

// environmentCloneAppResult is one cloned app's own entry inside POST
// .../clone's response.
type environmentCloneAppResult struct {
	SourceApp string `json:"source_app"`
	NewApp    string `json:"new_app"`
	Image     string `json:"image"`
}

// environmentCloneResultResource is POST .../clone's response shape.
type environmentCloneResultResource struct {
	Environment        environmentResource         `json:"environment"`
	Apps               []environmentCloneAppResult `json:"apps"`
	CopiedSecretValues bool                        `json:"copied_secret_values"`
	Note               string                      `json:"note"`
}

// handleEnvironmentClone handles POST /api/v1/environments/{id}/clone:
// creates a new environment in the same project as id, then an
// equivalent copy of every app tagged with id, each one actually
// deployed (recordInstantDeployAttempt + nudgeReconciler, the same real
// path handleCreateApp uses), not just written to the database. A failed
// request removes the apps it saved and the new environment, so a retry can
// use the same names.
func (rt *Router) handleEnvironmentClone(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	env, err := rt.environments.GetEnvironment(r.Context(), id)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		writeError(w, http.StatusNotFound, "environment not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: clone environment: load environment failed", err, slog.String("id", id))
		return
	}

	var req environmentCloneRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.NewEnvironmentName = strings.TrimSpace(req.NewEnvironmentName)
	if req.NewEnvironmentName == "" {
		writeError(w, http.StatusBadRequest, "new_environment_name is required")
		return
	}
	if req.CopySecretValues && rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set); omit copy_secret_values or set a master key first")
		return
	}
	var rewrite store.DomainRewrite
	if req.DomainRewrite != nil {
		rewrite = *req.DomainRewrite
	}
	if req.CopyDomains && rewrite.Empty() {
		writeError(w, http.StatusBadRequest, "copy_domains needs domain_rewrite (prefix, or find and replace): a hostname can belong to only one app")
		return
	}

	source, err := rt.appsInEnvironment(r.Context(), env)
	if err == nil {
		source, err = rt.authorizeReadableServices(r, source)
	}
	if err != nil {
		rt.internalError(w, "api: clone environment: list apps failed", err, slog.String("id", id))
		return
	}
	for i := range source {
		rt.dropBindMountsUnlessRoot(r, &source[i])
	}
	names := make([]string, 0, len(source))
	for _, svc := range source {
		names = append(names, svc.Name)
	}
	if !rt.authorizeAgentRefs(w, r, appRefs(names)...) {
		return
	}
	if req.CopySecretValues {
		refs := append(appRefs(names), environmentRef(id))
		if !rt.authorizeRefs(w, r, AbilityReadSensitive, notFoundAs(http.StatusForbidden, "copy_secret_values needs read:sensitive on the environment and every app in it"), refs...) {
			return
		}
	}
	if len(source) == 0 {
		writeError(w, http.StatusBadRequest, "no apps tagged with environment "+id+" found in its project; nothing to clone")
		return
	}

	overrides := make(map[string]environmentCloneAppInput, len(req.Apps))
	for _, a := range req.Apps {
		overrides[a.SourceApp] = a
	}

	newNames, conflicts, err := rt.resolveClonedAppNames(r.Context(), source, req.NewEnvironmentName, overrides)
	if errors.Is(err, errInvalidClonedName) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		rt.internalError(w, "api: clone environment: resolve app names failed", err, slog.String("id", id))
		return
	}
	stacks, memberConflicts, stackConflicts, err := rt.planClonedStacks(r.Context(), source, req.NewEnvironmentName, newNames, overrides)
	if errors.Is(err, errInvalidClonedName) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		rt.internalError(w, "api: clone environment: resolve compose app names failed", err, slog.String("id", id))
		return
	}
	conflicts = append(conflicts, memberConflicts...)
	if len(conflicts) > 0 {
		writeError(w, http.StatusConflict, "app name conflicts: "+strings.Join(conflicts, "; ")+"; specify apps[].new_name to resolve")
		return
	}
	if len(stackConflicts) > 0 {
		writeError(w, http.StatusConflict, "compose app name conflicts: "+strings.Join(stackConflicts, "; ")+"; choose another environment name")
		return
	}
	// Deny rules on new names are checked before any write, for member and stack names alike.
	for _, n := range newNames {
		if !rt.refuseDeniedNewName(w, r, n) {
			return
		}
	}
	for _, cs := range stacks {
		if !rt.refuseDeniedNewName(w, r, cs.appID) {
			return
		}
	}
	wiring := make(map[string]cloneWiring, len(source))
	for _, svc := range source {
		if wiring[svc.Name], err = rt.allowedCloneWiring(r, svc); err != nil {
			rt.internalError(w, "api: clone environment: authorize app wiring failed", err, slog.String("source", svc.Name))
			return
		}
	}
	// Checked before anything is created so a refusal leaves no partial environment.
	gate := make([]store.DesiredService, 0, len(source))
	for _, svc := range source {
		c := cloneDesiredService(svc, newNames[svc.Name], nil)
		if !req.CopySecretValues {
			stripCloneSecretRefs(&c)
		}
		wiring[svc.Name].strip(&c)
		c.ProjectID, c.EnvironmentID = env.ProjectID, ""
		gate = append(gate, c)
	}
	if !rt.policyGateNewApps(w, r, gate) {
		return
	}
	var undo environmentCloneUndo
	// Registered before the name locks, so it runs once they are released: the rollback takes them again.
	defer func() { rt.rollbackEnvironmentClone(r.Context(), undo) }()
	// Every new name is locked up front in one sorted pass, so two clones never wait on each other.
	defer lockCloneNames(newNames, stacks)()
	created, err := rt.createClonedStacks(r.Context(), stacks, env.ProjectID)
	cloned := false
	defer func() {
		if !cloned {
			rt.dropEmptyClonedStacks(context.WithoutCancel(r.Context()), created)
		}
	}()
	if errors.Is(err, errAppNameTaken) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		rt.internalError(w, "api: clone environment: create compose apps failed", err, slog.String("id", id))
		return
	}

	newEnvID, err := randomEnvironmentID()
	if err != nil {
		rt.internalError(w, "api: clone environment: generate id failed", err)
		return
	}
	newEnv := store.Environment{ID: newEnvID, ProjectID: env.ProjectID, Name: req.NewEnvironmentName, Protected: false, CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	// Recorded before the save: it can fail after the row is written, and the id is this request's alone.
	undo.envID = newEnvID
	if err := rt.saveClonedEnvironment(r.Context(), id, newEnv, req.CopySecretValues); err != nil {
		rt.internalError(w, "api: clone environment: save new environment failed", err, slog.String("id", id))
		return
	}

	results := make([]environmentCloneAppResult, 0, len(source))
	for _, svc := range source {
		newName := newNames[svc.Name]
		domains := overrides[svc.Name].Domains
		var extraSets map[string][]string
		if req.CopyDomains && domains == nil {
			domains, extraSets, err = rt.cloneDomainSets(r.Context(), svc, rewrite)
			if err != nil {
				rt.internalError(w, "api: clone environment: read domain sets failed", err, slog.String("source", svc.Name))
				return
			}
		}
		stack := stacks[composeAppOf(svc)]
		stack.wiring = wiring[svc.Name]
		stack.pauseTasks = !req.ArmScheduledTasks
		final, err := rt.cloneOneApp(r.Context(), svc, newName, stack, newEnvID, domains, req.CopySecretValues)
		var partial errClonePartial
		if err == nil || errors.As(err, &partial) {
			undo.apps = append(undo.apps, clonedApp{name: newName, tagged: err == nil})
		}
		if err == nil {
			err = rt.copyEnvironmentDomainSets(r.Context(), newName, extraSets)
		}
		if err != nil {
			var domainTaken *store.ErrDomainTaken
			if errors.As(err, &domainTaken) {
				writeError(w, http.StatusConflict, rt.domainTakenMessage(r, domainTaken))
				return
			}
			if errors.Is(err, errAppNameTaken) || errors.Is(err, errCloneVolumeHeld) {
				writeError(w, http.StatusConflict, err.Error())
				return
			}
			rt.internalError(w, "api: clone environment: clone app failed", err, slog.String("source", svc.Name), slog.String("new_name", newName))
			return
		}
		results = append(results, environmentCloneAppResult{SourceApp: svc.Name, NewApp: newName, Image: final.Image})
	}

	cloned = true
	undo = environmentCloneUndo{}
	rt.nudgeReconciler()
	writeJSON(w, http.StatusCreated, environmentCloneResultResource{
		Environment:        toEnvironmentResource(newEnv),
		Apps:               results,
		CopiedSecretValues: req.CopySecretValues,
		Note:               environmentClonePreviewNote,
	})
}

// environmentCloneUndo is what one clone request saved and must remove if it fails.
type environmentCloneUndo struct {
	envID string
	apps  []clonedApp
}

// clonedApp is an app the request saved; tagged means it also reached the new environment.
type clonedApp struct {
	name   string
	tagged bool
}

var errCloneAppChanged = errors.New("app no longer belongs to this clone")

// rollbackEnvironmentClone removes the saved apps, newest first, then the new environment. The environment
// stays while any app is still in it, or when that cannot be read.
func (rt *Router) rollbackEnvironmentClone(reqCtx context.Context, undo environmentCloneUndo) {
	if undo.envID == "" {
		return
	}
	for _, app := range slices.Backward(undo.apps) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(reqCtx), cloneRollbackTimeout)
		// The name was unlocked since the save, so another environment's app of this name is left alone.
		_, err := rt.deleteAppGuarded(ctx, app.name, func(svc store.DesiredService) error {
			if svc.EnvironmentID == undo.envID || (!app.tagged && svc.EnvironmentID == "") {
				return nil
			}
			return errCloneAppChanged
		})
		cancel()
		if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			rt.logger.Error("api: clone environment: roll back app failed", slog.String("error", err.Error()), slog.String("new_name", app.name))
		}
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(reqCtx), cloneRollbackTimeout)
	defer cancel()
	left, err := rt.apps.ListDesiredServicesByEnvironment(ctx, undo.envID)
	if err != nil || len(left) > 0 {
		rt.logger.Error("api: clone environment: new environment kept", slog.String("id", undo.envID), slog.Int("apps", len(left)), slog.Any("error", err))
		return
	}
	if err := rt.environments.DeleteEnvironment(ctx, undo.envID); err != nil {
		if !errors.Is(err, store.ErrEnvironmentNotFound) {
			rt.logger.Error("api: clone environment: roll back environment failed", slog.String("error", err.Error()), slog.String("id", undo.envID))
		}
		return
	}
	if rt.secrets != nil {
		if err := rt.secrets.DeleteAll(ctx, store.EnvironmentEnvSecretsKey(undo.envID)); err != nil {
			rt.logger.Error("api: clone environment: roll back shared secrets failed", slog.String("error", err.Error()), slog.String("id", undo.envID))
		}
	}
}

// appsInEnvironment lists every app tagged with env, defensively
// filtered to env's own project the same way promote.go's own
// findPromotionCandidates already is: SetServiceEnvironment never
// validates that an app's project matches the environment it's being
// tagged with, so this is the one place that mismatch could otherwise
// leak into a clone.
func (rt *Router) appsInEnvironment(ctx context.Context, env store.Environment) ([]store.DesiredService, error) {
	all, err := rt.apps.ListDesiredServicesByEnvironment(ctx, env.ID)
	if err != nil {
		return nil, err
	}
	out := make([]store.DesiredService, 0, len(all))
	for _, s := range all {
		// A canary clone is transient and its name is reserved, so it is never cloned.
		if s.ProjectID == env.ProjectID && !store.IsCanaryService(s.Name) {
			out = append(out, s)
		}
	}
	return out, nil
}

// errInvalidClonedName marks a new app name that breaks the service name rules.
var errInvalidClonedName = errors.New("invalid cloned app name")

// resolveClonedAppNames computes every source app's new name up front,
// so every collision is reported together in one 409 rather than the
// caller discovering them one failed app at a time: the same
// "every problem in one response" reasoning resolvePromotion's own
// multi-candidate 400 already follows.
func (rt *Router) resolveClonedAppNames(ctx context.Context, source []store.DesiredService, newEnvironmentName string, overrides map[string]environmentCloneAppInput) (map[string]string, []string, error) {
	newNames := make(map[string]string, len(source))
	seen := make(map[string]string, len(source))
	var conflicts []string

	for _, svc := range source {
		newName := defaultClonedAppName(svc, newEnvironmentName)
		if o, ok := overrides[svc.Name]; ok && o.NewName != "" {
			newName = o.NewName
		}
		if verr := spec.ValidateServiceName(newName); verr != nil {
			return nil, nil, fmt.Errorf("%w: app %q: %s", errInvalidClonedName, svc.Name, verr.Error())
		}

		if owner, dup := seen[newName]; dup {
			conflicts = append(conflicts, fmt.Sprintf("%q and %q would both become %q", owner, svc.Name, newName))
			continue
		}
		seen[newName] = svc.Name

		_, err := rt.apps.GetDesiredService(ctx, newName)
		if err == nil {
			conflicts = append(conflicts, fmt.Sprintf("an app named %q already exists (source %q)", newName, svc.Name))
			continue
		}
		if !errors.Is(err, store.ErrServiceNotFound) {
			return nil, nil, err
		}
		taken, err := rt.stackNameTaken(ctx, newName)
		if err != nil {
			return nil, nil, err
		}
		if taken {
			conflicts = append(conflicts, fmt.Sprintf("an app named %q already exists (source %q)", newName, svc.Name))
			continue
		}
		newNames[svc.Name] = newName
	}
	return newNames, conflicts, nil
}

// saveClonedEnvironment saves e with sourceEnvID's shared env vars; no app may join between the two.
func (rt *Router) saveClonedEnvironment(ctx context.Context, sourceEnvID string, e store.Environment, copySecretValues bool) error {
	defer lockRunKeys()()
	if err := rt.environments.SaveEnvironment(ctx, e); err != nil {
		return fmt.Errorf("save environment: %w", err)
	}
	if sourceEnvID == "" {
		return nil
	}
	return rt.cloneEnvironmentSharedEnv(ctx, sourceEnvID, e.ID, copySecretValues)
}

// cloneEnvironmentSharedEnv copies sourceEnvID's own shared env vars
// (environment_env.go) onto newEnvID: plain values always, secret-marked
// keys always declared but their values only copied when
// copySecretValues is set (this file's own package doc comment explains
// why).
func (rt *Router) cloneEnvironmentSharedEnv(ctx context.Context, sourceEnvID, newEnvID string, copySecretValues bool) error {
	vars, err := rt.environments.ListEnvironmentEnvVars(ctx, sourceEnvID)
	if err != nil {
		return fmt.Errorf("list source shared env vars: %w", err)
	}
	if len(vars) > 0 {
		if err := rt.environments.SetEnvironmentEnvVars(ctx, newEnvID, vars); err != nil {
			return fmt.Errorf("set shared env vars: %w", err)
		}
	}

	keys, err := rt.environments.ListEnvironmentSecretEnvKeys(ctx, sourceEnvID)
	if err != nil {
		return fmt.Errorf("list source shared secret env keys: %w", err)
	}
	for _, key := range keys {
		if err := rt.environments.SetEnvironmentSecretEnvVar(ctx, newEnvID, key); err != nil {
			return fmt.Errorf("declare shared secret env var %q: %w", key, err)
		}
		if !copySecretValues || rt.secrets == nil {
			continue
		}
		value, err := rt.secrets.Resolve(ctx, store.EnvironmentEnvSecretsKey(sourceEnvID), key)
		if errors.Is(err, secrets.ErrValueNotFound) {
			continue
		}
		if err != nil {
			return fmt.Errorf("resolve shared secret env var %q: %w", key, err)
		}
		if err := rt.secrets.SetValueGuarded(ctx, store.EnvironmentEnvSecretsKey(newEnvID), key, value, false); err != nil {
			return fmt.Errorf("copy shared secret env var %q value: %w", key, err)
		}
	}
	return nil
}

// cloneOneApp creates newName as a full copy of source's own desired
// state (see cloneDesiredService), tags it with newEnvID, links it to
// its own store.App row (ensureAppLinked, the same call handleCreateApp
// makes for an ordinary single-service app), optionally copies its
// secret values, copies its scheduled tasks, then records and triggers a
// real deploy the same way handleCreateApp's own trailing
// recordPlainDeployAttempt/nudgeReconciler does (nudgeReconciler itself
// is called once by the caller after every app in the batch is done, not
// once per app).
func (rt *Router) cloneOneApp(ctx context.Context, source store.DesiredService, newName string, stack clonedStack, newEnvID string, domains []string, copySecretValues bool) (store.DesiredService, error) {
	return rt.cloneOneAppScoped(ctx, source, newName, stack, newEnvID, domains, copySecretValues, false)
}

// errClonePartial marks a clone that failed after its app was saved, so the caller knows the app is its own to remove.
type errClonePartial struct{ error }

func (e errClonePartial) Unwrap() error { return e.error }

// cloneOneAppScoped is cloneOneApp; sameScope keeps the registry credential (sandboxes stay on the source's scope).
func (rt *Router) cloneOneAppScoped(ctx context.Context, source store.DesiredService, newName string, stack clonedStack, newEnvID string, domains []string, copySecretValues, sameScope bool) (_ store.DesiredService, err error) {
	// The caller holds lockAppName(newName), so a same-name delete cannot wipe the secrets copied below.
	if err := rt.appNameFree(ctx, newName); err != nil {
		return store.DesiredService{}, err
	}
	desired := cloneDesiredService(source, newName, domains)
	if !copySecretValues {
		if sameScope {
			stripCloneVaultRefs(&desired)
		} else {
			stripCloneSecretRefs(&desired)
		}
	}
	siblings := stack.siblings
	if siblings == nil {
		siblings = map[string]string{}
	}
	desired.Volumes = cloneServiceVolumes(source, newName, siblings)
	// Members of one new App row may share a volume; the store rule refuses any other holder.
	desired.AppID = stack.appID
	stack.wiring.strip(&desired)
	stack.keepSiblingDependencies(source, &desired)
	if other, err := rt.cloneVolumeConflict(ctx, desired); err != nil {
		return store.DesiredService{}, fmt.Errorf("check volume owners: %w", err)
	} else if other != "" {
		return store.DesiredService{}, fmt.Errorf("%w: a volume of %q is also held by app %q", errCloneVolumeHeld, newName, other)
	}

	desired.ProjectID = source.ProjectID
	if st, msg := rt.enforceServiceImageSignature(ctx, desired); st != 0 {
		return store.DesiredService{}, errors.New(msg)
	}
	if st, msg := rt.checkServiceImageRepo(ctx, desired); st != 0 {
		return store.DesiredService{}, errors.New(msg)
	}
	// The project is assigned after the save; the hint checks the first claim against its team.
	desired.ProjectID = source.ProjectID
	if err := insertedSaver(rt.apps, false, rt.apps.SaveDesiredService)(ctx, desired); err != nil {
		if errors.Is(err, store.ErrServiceExists) {
			// The name belongs to someone else's app now, so its repo claim is not ours to release.
			return store.DesiredService{}, fmt.Errorf("save desired service: %w", errAppNameTaken)
		}
		rt.releaseImageRepoClaim(ctx, newName)
		return store.DesiredService{}, fmt.Errorf("save desired service: %w", err)
	}
	defer func() {
		if err != nil {
			err = errClonePartial{err}
		}
	}()
	if err := rt.copyEnvSettings(ctx, source.Name, newName); err != nil {
		return store.DesiredService{}, fmt.Errorf("copy variable protection: %w", err)
	}
	if err := rt.apps.UpdateServiceProject(ctx, newName, source.ProjectID); err != nil {
		return store.DesiredService{}, fmt.Errorf("assign project: %w", err)
	}
	if err := rt.environments.SetServiceEnvironment(ctx, newName, newEnvID); err != nil {
		return store.DesiredService{}, fmt.Errorf("tag environment: %w", err)
	}
	if source.StorageTargetID != "" {
		if err := rt.apps.UpdateServiceStorageTarget(ctx, newName, source.StorageTargetID); err != nil {
			return store.DesiredService{}, fmt.Errorf("assign storage target: %w", err)
		}
	}
	if source.LogDrain != nil {
		drain := *source.LogDrain
		// The header value is a secret that is not copied, so the clone starts without the header.
		drain.HeaderName = ""
		if err := rt.apps.UpdateServiceLogDrain(ctx, newName, &drain); err != nil {
			return store.DesiredService{}, fmt.Errorf("assign log drain: %w", err)
		}
	}
	if source.AutoRollbackOnCrashloop {
		if err := rt.apps.SetServiceAutoRollbackOnCrashloop(ctx, newName, true); err != nil {
			return store.DesiredService{}, fmt.Errorf("set auto rollback on crashloop: %w", err)
		}
	}
	if source.AutoRollbackOnSLOBurn != "" && source.AutoRollbackOnSLOBurn != store.AutoRollbackSLOBurnOff {
		if err := rt.apps.SetServiceAutoRollbackOnSLOBurn(ctx, newName, source.AutoRollbackOnSLOBurn); err != nil {
			return store.DesiredService{}, fmt.Errorf("set auto rollback on slo burn: %w", err)
		}
	}
	if err := rt.apps.SetServiceExecEnabled(ctx, newName, source.ExecEnabled); err != nil {
		return store.DesiredService{}, fmt.Errorf("set exec enabled: %w", err)
	}
	if err := rt.saveCloneAttachment(ctx, desired); err != nil {
		return store.DesiredService{}, err
	}
	if stack.appID == "" {
		if _, err := rt.ensureAppLinked(ctx, newName, newName); err != nil {
			return store.DesiredService{}, fmt.Errorf("link app: %w", err)
		}
	}

	if copySecretValues && rt.secrets != nil {
		if err := errors.Join(secrets.AppNamespace(source.Name), secrets.AppNamespace(newName)); err != nil {
			return store.DesiredService{}, err
		}
		for _, ref := range source.SecretEnv {
			value, err := rt.secrets.Resolve(ctx, source.Name, ref.Name)
			if errors.Is(err, secrets.ErrValueNotFound) {
				continue
			}
			if err != nil {
				return store.DesiredService{}, fmt.Errorf("resolve secret %q: %w", ref.Name, err)
			}
			if err := rt.secrets.SetValueGuarded(ctx, newName, ref.Name, value, false); err != nil {
				return store.DesiredService{}, fmt.Errorf("copy secret %q value: %w", ref.Name, err)
			}
		}
	}

	if copySecretValues {
		if err := rt.copyFileSecrets(ctx, source.Name, newName, desired.Files); err != nil {
			return store.DesiredService{}, err
		}
	}

	if err := rt.copyScheduledTasks(ctx, source.Name, newName, stack.pauseTasks); err != nil {
		return store.DesiredService{}, fmt.Errorf("copy scheduled tasks: %w", err)
	}

	final, err := rt.apps.GetDesiredService(ctx, newName)
	if err != nil {
		return store.DesiredService{}, fmt.Errorf("reload cloned app: %w", err)
	}
	rt.recordInstantDeployAttempt(ctx, *final, final.Image, store.DeployAttemptSourceClone)
	return *final, nil
}

// copyScheduledTasks copies every scheduled task attached to sourceApp
// onto newApp, minting a fresh store.ScheduledTask.ID for each (its own
// run history starts empty, the same "a clone is a new resource with no
// history of its own" shape a fresh deploy_attempts row already has for
// the app itself).
func (rt *Router) copyScheduledTasks(ctx context.Context, sourceApp, newApp string, paused bool) error {
	tasks, err := rt.scheduledTasks.ListScheduledTasksForService(ctx, sourceApp)
	if err != nil {
		return fmt.Errorf("list source scheduled tasks: %w", err)
	}
	now := time.Now().UTC()
	for _, t := range tasks {
		if isOneShotTask(t) {
			continue
		}
		id, err := randomScheduledTaskID()
		if err != nil {
			return fmt.Errorf("generate scheduled task id: %w", err)
		}
		// Copy the whole task so limits, retries and mode survive; only identity and history reset.
		c := t
		c.ID, c.ServiceName, c.CreatedAt, c.UpdatedAt = id, newApp, now, now
		c.Command = append([]string(nil), t.Command...)
		c.LastRunAt, c.LastRunStatus, c.LastRunOutput, c.ConsecutiveFailures, c.RunningSince = nil, "", "", 0, nil
		c.LastScheduledFor, c.ArmedAt, c.ConsecutiveMissed = nil, nil, 0
		c.Enabled = t.Enabled && !paused
		if err := rt.scheduledTasks.SaveScheduledTask(ctx, c); err != nil {
			return fmt.Errorf("save scheduled task %q: %w", t.ID, err)
		}
	}
	return nil
}

// stripCloneSecretRefs drops what resolves to a secret without a value copy:
// vault refs become declared-but-empty secrets and the registry credential is cleared.
func stripCloneSecretRefs(d *store.DesiredService) {
	stripCloneVaultRefs(d)
	d.RegistryCredentialID = ""
}

// stripCloneVaultRefs is the vault half alone, for same-scope copies that must still pull private images.
func stripCloneVaultRefs(d *store.DesiredService) {
	for k := range d.VaultEnv {
		if !slices.ContainsFunc(d.SecretEnv, func(r store.SecretEnvRef) bool { return r.Name == k }) {
			d.SecretEnv = append(d.SecretEnv, store.SecretEnvRef{Name: k, Required: true})
		}
	}
	d.VaultEnv = map[string]store.VaultEnvRef{}
}

// cloneDesiredService builds newName's own desired state from source:
// see this file's own package doc comment for exactly what is copied,
// regenerated, or dropped.
func cloneDesiredService(source store.DesiredService, newName string, domains []string) store.DesiredService {
	env := make(map[string]string, len(source.Env))
	for k, v := range source.Env {
		env[k] = v
	}
	labels := make(map[string]string, len(source.Labels))
	for k, v := range source.Labels {
		labels[k] = v
	}
	vaultEnv := make(map[string]store.VaultEnvRef, len(source.VaultEnv))
	for k, v := range source.VaultEnv {
		vaultEnv[k] = v
	}
	secretEnv := make([]store.SecretEnvRef, len(source.SecretEnv))
	copy(secretEnv, source.SecretEnv)

	var resources *store.ServiceResources
	if source.Resources != nil {
		v := *source.Resources
		resources = &v
	}
	var health *store.ServiceHealth
	if source.Health != nil {
		v := *source.Health
		if v.Readiness != nil {
			r := *v.Readiness
			v.Readiness = &r
		}
		if v.Liveness != nil {
			l := *v.Liveness
			v.Liveness = &l
		}
		health = &v
	}
	var hooks *store.ServiceHooks
	if source.Hooks != nil {
		v := *source.Hooks
		hooks = &v
	}
	var egress *store.ServiceEgressPolicy
	if source.Egress != nil {
		v := *source.Egress
		v.Allow = append([]store.ServiceEgressAllow(nil), source.Egress.Allow...)
		egress = &v
	}

	return store.DesiredService{
		Name:                 newName,
		Image:                source.Image,
		Port:                 source.Port,
		HostPort:             nil, // cleared: two environments must never fight over one host port pin
		BindAddress:          cloneBind(source.BindAddress),
		Domains:              append([]string(nil), domains...),
		Env:                  env,
		Command:              append([]string(nil), source.Command...),
		Entrypoint:           append([]string(nil), source.Entrypoint...),
		User:                 source.User,
		WorkingDir:           source.WorkingDir,
		Runtime:              cloneRuntime(source.Runtime),
		GrantedCaps:          reviewCapsOnly(source.GrantedCaps),
		PullPolicy:           source.PullPolicy,
		RegistryCredentialID: source.RegistryCredentialID,
		SecretEnv:            secretEnv,
		SecretFileEnv:        slices.Clone(source.SecretFileEnv),
		VaultEnv:             vaultEnv,
		Resources:            resources,
		Health:               health,
		Hooks:                hooks,
		Egress:               egress,
		Tolerations:          append(json.RawMessage(nil), source.Tolerations...),
		Affinity:             append(json.RawMessage(nil), source.Affinity...),
		Volumes:              cloneServiceVolumes(source, newName, nil),
		Files:                slices.Clone(source.Files),
		InitContainers:       cloneInitContainers(source.InitContainers),
		Sidecars:             cloneSidecars(source.Sidecars),
		DependsOn:            slices.Clone(source.DependsOn),
		DependsOnHealthy:     slices.Clone(source.DependsOnHealthy),
		DatabaseEnv:          maps.Clone(source.DatabaseEnv),
		DatabaseAttachment:   cloneAttachment(source.DatabaseAttachment),
		BindMounts:           append([]store.ServiceBindMount(nil), source.BindMounts...),
		Labels:               labels,
		Strategy:             source.Strategy,
		Replicas:             source.Replicas,
	}
}

// cloneBind drops one specific non loopback address, which may be a temporary opening
// whose restriction and expiry a copy would not carry.
func cloneBind(v string) string {
	if specificBind(v) {
		return ""
	}
	return v
}

// cloneServiceVolumes rewrites source's own Docker volume names for
// newName, so the clone never points at the source's volumes; it copies
// no data. siblings maps the members cloned along with source to their
// new names; nil keeps a volume a sibling owns as it is (a canary reads
// the same data as the release it shadows).
func cloneServiceVolumes(source store.DesiredService, newName string, siblings map[string]string) []store.ServiceVolume {
	if len(source.Volumes) == 0 {
		return nil
	}
	out := make([]store.ServiceVolume, len(source.Volumes))
	for i, v := range source.Volumes {
		switch newOwner, cloned := siblings[v.Owner]; {
		case v.Owner == "" || v.Owner == source.Name:
			v.Name, v.Owner = renameServiceVolume(v.Name, source.Name, newName), ""
		case siblings == nil:
		case cloned && newOwner != "":
			v.Name, v.Owner = renameServiceVolume(v.Name, v.Owner, newOwner), newOwner
		default:
			// The owner stays behind, so the copy gets its own empty volume instead of its data.
			logical := strings.TrimPrefix(v.Name, store.ServiceVolumeName(v.Owner, ""))
			v.Name, v.Owner = store.ServiceVolumeName(newName, logical), ""
		}
		out[i] = v
	}
	return out
}

func renameServiceVolume(name, from, to string) string {
	if logical, ok := strings.CutPrefix(name, store.ServiceVolumeName(from, "")); ok {
		return store.ServiceVolumeName(to, logical)
	}
	return name
}

// errCloneVolumeHeld marks a cloned volume name another app already holds.
var errCloneVolumeHeld = errors.New("volume already held by another app")

// clonedStack is the new App row the members of one compose app join, with
// each source member's new name.
type clonedStack struct {
	appID    string
	siblings map[string]string
	// wiring is what the caller may carry over; the zero value carries nothing.
	wiring cloneWiring
	// pauseTasks copies scheduled tasks disabled, so a clone does not run the source's crons.
	pauseTasks bool
}

// keepSiblingDependencies drops depends_on names the clone's stack has no member for,
// which would otherwise hold the deploy forever.
func (s clonedStack) keepSiblingDependencies(source store.DesiredService, d *store.DesiredService) {
	missing := func(dep string) bool {
		return s.appID == "" || s.siblings[source.AppID+"-"+dep] != s.appID+"-"+dep
	}
	d.DependsOn = slices.DeleteFunc(d.DependsOn, missing)
	d.DependsOnHealthy = slices.DeleteFunc(d.DependsOnHealthy, missing)
}

// composeAppOf is the compose app svc belongs to, or "" for a single-service app.
func composeAppOf(svc store.DesiredService) string {
	if svc.AppID == "" || svc.AppID == svc.Name {
		return ""
	}
	return svc.AppID
}

// defaultClonedAppName keeps the stack-service naming for a compose member,
// so the copy reads and exports as a member of the new stack.
func defaultClonedAppName(svc store.DesiredService, newEnvironmentName string) string {
	if stack := composeAppOf(svc); stack != "" {
		if key, ok := strings.CutPrefix(svc.Name, stack+"-"); ok && key != "" {
			return suggestClonedAppName(stack, newEnvironmentName) + "-" + key
		}
	}
	return suggestClonedAppName(svc.Name, newEnvironmentName)
}

// planClonedStacks names one new App row per source compose app. memberConflicts
// can be fixed with apps[].new_name, stackConflicts only with another environment name.
func (rt *Router) planClonedStacks(ctx context.Context, source []store.DesiredService, newEnvironmentName string, newNames map[string]string, overrides map[string]environmentCloneAppInput) (stacks map[string]clonedStack, memberConflicts, stackConflicts []string, err error) {
	stacks = map[string]clonedStack{}
	for _, svc := range source {
		stack := composeAppOf(svc)
		if stack == "" {
			continue
		}
		cs, ok := stacks[stack]
		if !ok {
			cs = clonedStack{appID: suggestClonedAppName(stack, newEnvironmentName), siblings: map[string]string{}}
			stacks[stack] = cs
		}
		cs.siblings[svc.Name] = newNames[svc.Name]
		// Aliases and depends_on resolve as "<app>-<service>", so a member keeps its service key.
		if key, ok := strings.CutPrefix(svc.Name, stack+"-"); ok && key != "" && overrides[svc.Name].NewName != "" {
			if want := cs.appID + "-" + key; overrides[svc.Name].NewName != want {
				return nil, nil, nil, fmt.Errorf("%w: apps[].new_name for compose service %q must be %q, so its services still reach each other", errInvalidClonedName, svc.Name, want)
			}
		}
	}
	members := make(map[string]string, len(newNames))
	for src, n := range newNames {
		members[n] = src
	}
	keys := make([]string, 0, len(stacks))
	for k := range stacks {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, stack := range keys {
		name := stacks[stack].appID
		if err := spec.ValidateServiceName(name); err != nil {
			return nil, nil, nil, fmt.Errorf("%w: compose app %q: %s", errInvalidClonedName, stack, err.Error())
		}
		if src, clash := members[name]; clash {
			memberConflicts = append(memberConflicts, fmt.Sprintf("the copy of %q would take the name %q of the copy of compose app %q", src, name, stack))
			continue
		}
		taken, err := rt.clonedStackNameTaken(ctx, name)
		if err != nil {
			return nil, nil, nil, err
		}
		if taken {
			stackConflicts = append(stackConflicts, fmt.Sprintf("an app named %q already exists (copy of compose app %q)", name, stack))
		}
	}
	return stacks, memberConflicts, stackConflicts, nil
}

func (rt *Router) clonedStackNameTaken(ctx context.Context, name string) (bool, error) {
	if _, err := rt.apps.GetDesiredService(ctx, name); err == nil {
		return true, nil
	} else if !errors.Is(err, store.ErrServiceNotFound) {
		return false, err
	}
	if taken, err := rt.stackNameTaken(ctx, name); err != nil || taken {
		return taken, err
	}
	if _, err := rt.appGroups.GetAppByName(ctx, name); err == nil {
		return true, nil
	} else if !errors.Is(err, store.ErrAppNotFound) {
		return false, err
	}
	return false, nil
}

// lockCloneNames locks every new app and compose app name once, in sorted order.
func lockCloneNames(newNames map[string]string, stacks map[string]clonedStack) func() {
	names := make([]string, 0, len(newNames)+len(stacks))
	for _, n := range newNames {
		names = append(names, n)
	}
	for _, cs := range stacks {
		names = append(names, cs.appID)
	}
	sort.Strings(names)
	names = slices.Compact(names)
	unlocks := make([]func(), 0, len(names))
	for _, n := range names {
		unlocks = append(unlocks, lockAppName(n))
	}
	return func() {
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
	}
}

// createClonedStacks saves each new App row; the caller holds every name. It
// returns the rows it saved, even on error, so the caller can drop them.
func (rt *Router) createClonedStacks(ctx context.Context, stacks map[string]clonedStack, projectID string) ([]string, error) {
	names := make([]string, 0, len(stacks))
	for _, cs := range stacks {
		names = append(names, cs.appID)
	}
	sort.Strings(names)
	var created []string
	now := time.Now().UTC().Format(time.RFC3339)
	for _, name := range names {
		taken := rt.appNameFree(ctx, name)
		if errors.Is(taken, errAppNameTaken) {
			return created, fmt.Errorf("%w: compose app %q; choose another environment name", errAppNameTaken, name)
		} else if taken != nil {
			return created, taken
		}
		if held, err := rt.clonedStackNameTaken(ctx, name); err != nil {
			return created, err
		} else if held {
			return created, fmt.Errorf("%w: compose app %q; choose another environment name", errAppNameTaken, name)
		}
		if err := rt.appGroups.SaveApp(ctx, store.App{ID: name, Name: name, ProjectID: projectID, CreatedAt: now, UpdatedAt: now}); err != nil {
			return created, fmt.Errorf("save app %q: %w", name, err)
		}
		created = append(created, name)
	}
	return created, nil
}

// dropEmptyClonedStacks removes the App rows a failed clone saved, unless a service joined one.
func (rt *Router) dropEmptyClonedStacks(ctx context.Context, created []string) {
	for _, id := range created {
		if _, err := rt.appGroups.DeleteAppIfOrphaned(ctx, id); err != nil {
			slog.Warn("api: clone environment: drop unused compose app", slog.String("app", id), slog.Any("err", err))
		}
	}
}

var slugInvalidChars = lazyre.New(`[^a-z0-9-]+`)

// slugify lowercases s and collapses every run of characters outside
// a-z0-9- into a single '-', trimming leading/trailing '-': the same
// DNS-label-safe shape a cloned app's own name needs, since it feeds
// both desired_services.name and, indirectly, its Docker volume names
// (cloneServiceVolumes).
func slugify(s string) string {
	lower := strings.ToLower(strings.TrimSpace(s))
	slug := slugInvalidChars.ReplaceAllString(lower, "-")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		slug = "env"
	}
	return slug
}

// suggestClonedAppName is the default new name for sourceApp when a
// clone request doesn't override it: sourceApp with the new
// environment's own slugified name appended. desired_services.name is
// globally unique (unlike an environment tag), so a straight copy of
// sourceApp would always collide with the source app itself.
func suggestClonedAppName(sourceApp, newEnvironmentName string) string {
	return sourceApp + "-" + slugify(newEnvironmentName)
}

// reviewCapsOnly keeps the Review-tier grants for a clone; Elevated ones need their own approval.
func reviewCapsOnly(caps []string) []string {
	var out []string
	for _, c := range caps {
		if !slices.Contains(dockerguard.GrantableCaps, c) && !dockerguard.IsAnyGrantCap(c) {
			out = append(out, c)
		}
	}
	return out
}
