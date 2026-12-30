package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// Every app gets an AppID, even single-service ones: the reconciler attaches containers to a network only when it is set.
func (rt *Router) ensureAppLinked(ctx context.Context, appName, serviceName string) (string, error) {
	// A same-name delete can drop the App row between the lookup and the link; look it up again.
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		var id string
		if id, err = rt.linkAppOnce(ctx, appName, serviceName); err == nil {
			return id, nil
		}
		if ctx.Err() != nil {
			break
		}
	}
	return "", err
}

func (rt *Router) linkAppOnce(ctx context.Context, appName, serviceName string) (string, error) {
	app, err := rt.appGroups.GetAppByName(ctx, appName)
	if errors.Is(err, store.ErrAppNotFound) {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		app = store.App{ID: appName, Name: appName, CreatedAt: now, UpdatedAt: now}
		if saveErr := rt.appGroups.SaveApp(ctx, app); saveErr != nil {
			return "", fmt.Errorf("save app: %w", saveErr)
		}
	} else if err != nil {
		return "", fmt.Errorf("look up app: %w", err)
	}

	if err := rt.apps.UpdateServiceApp(ctx, serviceName, app.ID); err != nil {
		return "", fmt.Errorf("link service to app: %w", err)
	}
	return app.ID, nil
}

// A git source plus the full app.yaml services map, fanned out under one app.
type deploySpecRequest struct {
	RepoURL string `json:"repo_url"`
	Ref     string `json:"ref"`
	// ImageRepoBase defaults to the app name (the {name} path segment)
	// when empty, the same default triggerBuildRequest.ImageRepo already
	// uses for a single service.
	ImageRepoBase string                  `json:"image_repo_base,omitempty"`
	Services      map[string]spec.Service `json:"services"`
	// SingleServiceName overrides the default "<name>-<serviceKey>"
	// naming for the sole entry in Services, see deploy.MultiRequest's
	// own field of the same name.
	SingleServiceName string `json:"single_service_name,omitempty"`
}

// deploySpecServiceResult is one service key's own outcome:
// deploy.ServiceOutcome's wire shape, Error as a plain string (never a
// Go error value) so a partial failure is still valid JSON.
type deploySpecServiceResult struct {
	ServiceKey  string `json:"service_key"`
	ServiceName string `json:"service_name"`
	Image       string `json:"image,omitempty"`
	Error       string `json:"error,omitempty"`
}

// A per-service Error does not fail the request: the fan-out itself succeeded.
type deploySpecResponse struct {
	AppID        string                    `json:"app_id"`
	Services     []deploySpecServiceResult `json:"services"`
	AllSucceeded bool                      `json:"all_succeeded"`
	// Warnings are config translation findings, one line each, such as keys a Procfile or app.json deploy could not carry over.
	Warnings []string `json:"warnings,omitempty"`
}

// Builds run in sequence and block the response, since no build-progress stream exists yet.
// Each service still gets its own deploy attempt, with its build log.
func (rt *Router) handleDeploySpec(w http.ResponseWriter, r *http.Request) {
	if rt.builder == nil {
		writeError(w, http.StatusNotImplemented, "manual build trigger is not configured on this control plane")
		return
	}

	name := r.PathValue("name")
	if !rt.directDeployGate(w, r, name) {
		return
	}

	var req deploySpecRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.RepoURL == "" {
		writeError(w, http.StatusBadRequest, "repo_url is required")
		return
	}
	if err := requireHTTPOrHTTPSScheme(req.RepoURL); err != nil {
		writeError(w, http.StatusBadRequest, "repo_url must use http or https")
		return
	}
	if req.Ref == "" {
		writeError(w, http.StatusBadRequest, "ref is required")
		return
	}
	if len(req.Services) == 0 {
		writeError(w, http.StatusBadRequest, "services must declare at least one service")
		return
	}
	if req.SingleServiceName != "" && len(req.Services) != 1 {
		writeError(w, http.StatusBadRequest, "single_service_name requires exactly one service")
		return
	}
	if req.SingleServiceName != "" {
		if err := spec.ValidateNewAppName(req.SingleServiceName); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if err := validateDeploySpecServiceTypes(req.Services); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	for key, svc := range req.Services {
		if err := svc.Health.Validate(key); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if deploySpecHasBindMount(req.Services) && !rt.callerHasAbility(r, AbilityRoot) {
		writeError(w, http.StatusForbidden, "one or more services declare a bind mount, which requires the root ability")
		return
	}

	if !rt.authorizeSpecDatabaseRefs(w, r, name, req.Services) {
		return
	}
	if !rt.authorizeServiceNames(w, r, name, specServiceNames(name, req.SingleServiceName, req.Services)) {
		return
	}
	var existingSvcs []store.DesiredService
	for _, n := range specServiceNames(name, req.SingleServiceName, req.Services) {
		if svc, gerr := rt.apps.GetDesiredService(r.Context(), n); gerr == nil {
			existingSvcs = append(existingSvcs, *svc)
		}
	}
	if !rt.authorizeSpecRegistryCredentials(w, r, req.Services, existingSvcs) {
		return
	}
	inlineSecrets := deploySpecInlineSecrets(req.Services)
	// Inline secrets are stored before the deploy runs, so they satisfy a required key.
	pendingBy := map[string][]string{}
	for key, values := range inlineSecrets {
		svcName := name + "-" + key
		if req.SingleServiceName != "" {
			svcName = req.SingleServiceName
		}
		for envKey := range values {
			pendingBy[svcName] = append(pendingBy[svcName], envKey)
		}
	}
	contractDone, cok := rt.envContractDeployGuardAllWith(w, r, existingSvcs, pendingBy)
	if !cok {
		return
	}
	if len(inlineSecrets) > 0 && rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}
	for _, values := range inlineSecrets {
		for _, v := range values {
			if !rt.allowProviderRefs(w, r, v) {
				return
			}
		}
	}
	// Stored before DeploySpec runs, since validateEnv checks required secrets up front.
	// Names are admitted under their locks first, so a refused name never gets a value written.
	var written []writtenSecret
	var fresh []string
	var admitted *admittedNames
	didAdmit := false
	admitNames := specServiceNames(name, req.SingleServiceName, req.Services)
	if len(inlineSecrets) > 0 || deploySpecHasSecretFile(req.Services) {
		var ok bool
		if admitted, ok = rt.admitServiceNames(w, r, admitNames); !ok {
			return
		}
		fresh = admitted.fresh
		didAdmit = true
		defer func() {
			if admitted != nil {
				admitted.release()
			}
		}()
	}
	for key, values := range inlineSecrets {
		svcName := name + "-" + key
		if req.SingleServiceName != "" {
			svcName = req.SingleServiceName
		}
		for envKey, value := range values {
			if err := rt.secrets.SetValueGuarded(r.Context(), svcName, envKey, value, false); err != nil {
				rt.dropUnsavedSecrets(r.Context(), admitted.fresh, written)
				if errors.Is(err, secrets.ErrSecretLocked) {
					writeError(w, http.StatusConflict, fmt.Sprintf("service %q secret %q is locked", key, envKey))
					return
				}
				rt.internalError(w, "api: deploy spec: set secret failed", err, slog.String("name", name), slog.String("service_key", key), slog.String("env_key", envKey))
				return
			}
			written = append(written, writtenSecret{service: svcName, key: envKey})
		}
	}
	// A service that never reached the store must not keep the value written for it.
	defer func() { rt.dropUnsavedSecrets(r.Context(), fresh, written) }()
	if admitted != nil {
		// Locks only need to cover admission and the writes, not the long build.
		admitted.release()
		admitted = nil
	}
	deployCtx := r.Context()
	if didAdmit {
		deployCtx = withAdmittedNames(deployCtx, admitNames)
	}

	// Checked before the fetch so a refused caller costs no clone. A pinned scope project wins; a switcher header is only trusted once
	// the caller is checked against that project's team.
	scopeProject := defaultProjectFor(r, "")
	if sc := requestTeamScope(r); sc != nil && sc.projectID != "" {
		scopeProject = sc.projectID
	}
	if scopeProject != "" {
		if err := rt.authorizeProjectAssignment(r.Context(), scopeProject); err != nil {
			if errors.Is(err, store.ErrProjectNotFound) {
				writeError(w, http.StatusForbidden, "project is outside your teams")
				return
			}
			rt.internalError(w, "api: deploy spec: check project failed", err, slog.String("project_id", scopeProject))
			return
		}
	}

	imageRepoBase := req.ImageRepoBase
	if imageRepoBase == "" {
		imageRepoBase = name
	}

	// AbilityDeploy alone does not authorize minting a GitHub App installation token.
	token, cloneScope := rt.cloneCredential(r.Context(), name, req.RepoURL, rt.callerHasAbility(r, AbilityReadSensitive) && gitHubAppTokenAllowed(r.Context()))

	sourceDir, commit, cleanup, err := rt.fetch(sourcecache.WithScope(r.Context(), cloneScope), req.RepoURL, req.Ref, token)
	if err != nil {
		rt.logger.Error("api: deploy spec: fetch source failed", slog.String("error", err.Error()), slog.String("name", name), slog.String("repo_url", redactURLCredentials(req.RepoURL)), slog.String("ref", req.Ref))
		writeError(w, http.StatusBadRequest, "fetching source failed: check repo_url and ref")
		return
	}
	defer cleanup()

	// Tag by the resolved commit, not req.Ref: see fetchFunc (builds.go).
	commitLabel := req.Ref
	if commit != "" {
		commitLabel = commit
	}

	progress := func(serviceKey string, ev build.ProgressEvent) {
		rt.logger.Info("api: deploy spec: build progress", slog.String("name", name), slog.String("service_key", serviceKey), slog.String("step", ev.Step), slog.Bool("completed", ev.Completed), slog.String("error", ev.Error))
	}

	outcomes, err := rt.builder.DeploySpec(deployCtx, deploy.MultiRequest{
		PublicURL:      rt.publicURLFunc(deployCtx),
		RuntimeDomains: rt.specRuntimeDomains(deployCtx, name),
		// Compose files add names the early checks never saw; the same checks run on the final set.
		CheckServices: func(_ context.Context, names []string) error {
			return rt.checkFinalServiceNames(r, name, names)
		},
		AppName:           name,
		Services:          req.Services,
		SourceDir:         sourceDir,
		CommitSHA:         commitLabel,
		ImageRepoBase:     imageRepoBase,
		SingleServiceName: req.SingleServiceName,
		ProjectID:         scopeProject,
		AuthorizeProject:  rt.authorizeProjectAssignment,
		AllowBindMounts:   rt.callerHasAbility(r, AbilityRoot),
		LiveRoot:          rt.callerHasAbility(r, AbilityRoot),
		TrackService: func(ctx context.Context, req deploy.Request) deploy.ServiceTrack {
			return rt.trackSpecService(ctx, req, store.DeployAttemptSourceManual)
		},
	}, progress)
	if err != nil {
		rt.logger.Error("api: deploy spec failed", slog.String("error", err.Error()), slog.String("name", name))
		if errors.Is(err, errFinalNamesInternal) {
			rt.internalError(w, "api: deploy spec: check final service names failed", err, slog.String("name", name))
			return
		}
		if errors.Is(err, deploy.ErrServicesRefused) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		if errors.Is(err, deploy.ErrAppNameTaken) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if errors.Is(err, deploy.ErrNoServices) {
			writeError(w, http.StatusBadRequest, "services must declare at least one service")
			return
		}
		if errors.Is(err, deploy.ErrBindMountRefused) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		if errors.Is(err, deploy.ErrBindMountPath) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "deploy failed")
		return
	}

	resp := deploySpecResponse{AllSucceeded: true, Services: make([]deploySpecServiceResult, 0, len(outcomes))}
	for _, o := range outcomes {
		result := deploySpecServiceResult{ServiceKey: o.ServiceKey, ServiceName: o.ServiceName, Image: o.Image}
		if o.Err != nil {
			result.Error = o.Err.Error()
			resp.AllSucceeded = false
			rt.logger.Error("api: deploy spec: service failed", slog.String("name", name), slog.String("service_key", o.ServiceKey), slog.String("error", o.Err.Error()))
		}
		resp.Services = append(resp.Services, result)
		if len(resp.Warnings) == 0 {
			resp.Warnings = o.Warnings
		}
	}

	if app, err := rt.appGroups.GetAppByName(r.Context(), name); err == nil {
		resp.AppID = app.ID
	}

	rt.logger.Info("api: multi-service deploy triggered", slog.String("name", name), slog.String("repo_url", redactURLCredentials(req.RepoURL)), slog.String("ref", req.Ref), slog.Int("services", len(req.Services)), slog.Bool("all_succeeded", resp.AllSucceeded))

	status := http.StatusCreated
	if !resp.AllSucceeded {
		status = http.StatusMultiStatus
	}
	rt.nudgeReconciler()
	contractDone()
	writeJSON(w, status, resp)
}

// trackSpecService records one fanned-out service in the deploy history. History never blocks
// the deploy: without a row the service deploys as before.
func (rt *Router) trackSpecService(ctx context.Context, req deploy.Request, source string) deploy.ServiceTrack {
	svc, err := deploy.ToDesiredService(req.ServiceName, req.ImageRepo+":"+req.CommitSHA, req.Service)
	if err != nil {
		rt.logger.Warn("api: deploy spec: build deploy snapshot failed", slog.String("name", req.ServiceName), slog.String("error", err.Error()))
		svc = store.DesiredService{Name: req.ServiceName}
	}
	id, progress, finish, _ := rt.beginBuildDeployAttempt(ctx, req, svc, source, "")
	t := deploy.ServiceTrack{Ctx: ctx, AttemptID: id, Progress: progress, Finish: finish}
	if id == "" {
		return t
	}
	if req.Service.Build.Type == spec.BuildImage {
		// Nothing is built, so the tag a build would get does not exist and a rollback to it would fail.
		if err := rt.deployAttempts.SetDeployAttemptCommit(ctx, id, req.Service.Build.Image, ""); err != nil {
			rt.logger.Error("api: deploy spec: record service image failed", slog.String("attempt_id", id), slog.String("error", err.Error()))
		}
	}
	t.Ctx = rt.cancels.Bind(ctx, id)
	t.Commit = func() error { return rt.cancels.Commit(id) }
	return t
}

// Shared with handleSetGitSource so the two never validate build types differently.
// A fan-out still needs repo_url and ref even when every service is build.type: image.
func validateDeploySpecServiceTypes(services map[string]spec.Service) error {
	for key, svc := range services {
		switch svc.Build.Type {
		case spec.BuildDockerfile, spec.BuildRailpack, spec.BuildStatic, spec.BuildImage, spec.BuildCompose:
		default:
			return fmt.Errorf("service %q: build.type %q is not recognized", key, svc.Build.Type)
		}
	}
	return nil
}

// deploySpecHasSecretFile reports whether any service declares a secret file, which writes under its name.
func deploySpecHasSecretFile(services map[string]spec.Service) bool {
	for _, svc := range services {
		for _, f := range svc.Files {
			if f.Secret {
				return true
			}
		}
	}
	return false
}

// app.yaml cannot carry a secret value, so this only fires for JSON requests such as the CLI's --secret.
func deploySpecInlineSecrets(services map[string]spec.Service) map[string]map[string]string {
	var out map[string]map[string]string
	for key, svc := range services {
		for envKey, v := range svc.Env {
			if !v.Secret || v.Value == "" {
				continue
			}
			if out == nil {
				out = make(map[string]map[string]string)
			}
			if out[key] == nil {
				out[key] = make(map[string]string)
			}
			out[key][envKey] = v.Value
		}
	}
	return out
}

// deploySpecHasBindMount reports whether any service declares a bind
// mount, the same signal hasBindMount (apps_compose.go) uses to require
// AbilityRoot on top of this route's own AbilityDeploy gate.
func deploySpecHasBindMount(services map[string]spec.Service) bool {
	for _, svc := range services {
		for _, v := range svc.Volumes {
			if v.HostPath != "" {
				return true
			}
		}
	}
	return false
}

// ownerProjectOfApp is the recorded project of an existing app, for deploys
// with no switcher (webhooks, previews): they act for the app's own project.
func (rt *Router) ownerProjectOfApp(ctx context.Context, name string) string {
	if rt.appGroups != nil {
		if app, err := rt.appGroups.GetAppByName(ctx, name); err == nil {
			return app.ProjectID
		}
	}
	db := rt.teamDB()
	if db == nil {
		return ""
	}
	owner, err := db.OwnerOfApp(ctx, name)
	if err != nil || owner == nil {
		return ""
	}
	return owner.ProjectID
}

// errFinalNamesInternal marks a store failure during the final name check, which is a 500, not a refusal.
var errFinalNamesInternal = errors.New("final service name check failed")

// checkFinalServiceNames runs the authorize and admit gates on the names a deploy will really write.
// The name locks cover the checks only and are released before the build starts.
func (rt *Router) checkFinalServiceNames(r *http.Request, appName string, names []string) error {
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	sorted = slices.Compact(sorted)
	for _, n := range sorted {
		defer lockAppName(n)()
	}
	rec := httptest.NewRecorder()
	if !rt.authorizeServiceNames(rec, r, appName, sorted) {
		return recordedFinalNamesError(rec)
	}
	for _, n := range sorted {
		if !rt.refuseDeniedNewName(rec, r, n) {
			return recordedFinalNamesError(rec)
		}
		if err := rt.checkNewServiceName(r.Context(), n); err != nil {
			switch {
			case errors.Is(err, spec.ErrReservedNamespace):
				return errors.New("service name " + n + " is reserved")
			case errors.Is(err, errAppNameTaken):
				return errors.New("an app named " + n + " already exists")
			default:
				return fmt.Errorf("%w: %w", errFinalNamesInternal, err)
			}
		}
	}
	// Every name passed, and none of this deploy's own rows exist yet.
	for _, n := range sorted {
		if err := rt.clearStaleDeployHistory(r.Context(), n); err != nil {
			return fmt.Errorf("%w: %w", errFinalNamesInternal, err)
		}
	}
	return nil
}

func recordedFinalNamesError(rec *httptest.ResponseRecorder) error {
	var body struct {
		Error string `json:"error"`
	}
	msg := "service names refused"
	if json.Unmarshal(rec.Body.Bytes(), &body) == nil && body.Error != "" {
		msg = body.Error
	}
	if rec.Code >= http.StatusInternalServerError {
		return fmt.Errorf("%w: %s", errFinalNamesInternal, msg)
	}
	return errors.New(msg)
}
