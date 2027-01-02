package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// A deploy candidate is a new version of an app that runs beside the live one, on an
// address only people who may open the app can sign in to, until it is made live,
// discarded or expired. The row in deploy_candidates is the only record of intent.

// DeployCandidateStore is the store surface the candidate routes need.
type DeployCandidateStore interface {
	CreateDeployCandidate(ctx context.Context, c store.DeployCandidate) error
	UpdateDeployCandidate(ctx context.Context, c store.DeployCandidate) error
	GetDeployCandidate(ctx context.Context, appName string) (store.DeployCandidate, error)
	ListDeployCandidates(ctx context.Context) ([]store.DeployCandidate, error)
	MarkDeployCandidateRemoving(ctx context.Context, id string) error
	DeleteDeployCandidate(ctx context.Context, id string) error
}

// Candidate states of the API; starting, ready and part of failed come from the reconciler.
const (
	candidateStateBuilding = "building"
	candidateStateStarting = "starting"
	candidateStateReady    = "ready"
	candidateStateFailed   = "failed"
	candidateStateRemoving = "removing"
)

const (
	candidateServiceInfix  = "--try-"
	candidateHostPrefix    = "try-"
	candidateServiceBytes  = 4
	candidateHostBytes     = 16
	hintCandidateProtected = "a trial copy runs new code with the app's variables, so it cannot start here without approval; try the version in an unprotected environment"
)

type deployCandidateRequest struct {
	// Image runs this image; empty builds Ref from the app's connected git source.
	Image string `json:"image,omitempty"`
	// Ref is a branch, tag or commit; empty uses the connected branch.
	Ref        string `json:"ref,omitempty"`
	TTLSeconds int    `json:"ttl_seconds,omitempty"`
	// WithInitAndSidecars also runs the app's init containers and sidecars in the copy. They
	// use the app's variables, so a migration in one of them changes the real database.
	WithInitAndSidecars bool `json:"with_init_and_sidecars,omitempty"`
	freezeOverride
	policyOverride
}

type deployCandidateResource struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	URL    string `json:"url"`
	Image  string `json:"image,omitempty"`
	Ref    string `json:"ref,omitempty"`
	// CommitSHA is set once the source is fetched.
	CommitSHA string `json:"commit_sha,omitempty"`
	// Service is the hidden service that runs the copy; its logs are read under this name. The files of
	// a static site are kept under it.
	Service   string    `json:"service"`
	DeployID  string    `json:"deploy_id,omitempty"`
	CreatedBy string    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type deployCandidateState struct {
	App string `json:"app"`
	// Available is false when this app cannot have a candidate; UnavailableReason says why.
	Available         bool   `json:"available"`
	UnavailableReason string `json:"unavailable_reason,omitempty"`
	// CanBuild is true when a candidate can be built from the connected git source.
	CanBuild bool `json:"can_build"`
	// Static is true for a static site, which is built from Git and never from an image.
	Static bool `json:"static,omitempty"`
	// Services lists what the repository deploys together; each one has its own trial.
	Services []candidateServiceResource `json:"services,omitempty"`
	// HasInitOrSidecars is true when the app has init containers or sidecars, which a copy leaves out by default.
	HasInitOrSidecars bool                     `json:"has_init_or_sidecars"`
	Candidate         *deployCandidateResource `json:"candidate,omitempty"`
	// Notes say what the copy shares with the live app and what it lacks.
	Notes []string `json:"notes"`
}

type promoteCandidateRequest struct {
	Confirm bool `json:"confirm,omitempty"`
	freezeOverride
	policyOverride
}

// candidateStart is what the request that starts a candidate decided, kept until its copy runs.
type candidateStart struct {
	gates releaseGates
	// withHelpers runs the app's init containers and sidecars in the copy.
	withHelpers bool
	// static builds the files of a static site instead of a container.
	static bool
}

func lockCandidate(app string) func() { return lockAppName("candidate:" + app) }

// candidateApp loads the {name} app for a candidate route.
func (rt *Router) candidateApp(w http.ResponseWriter, r *http.Request) (*store.DesiredService, bool) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: deploy candidate: load app failed", err, slog.String("name", name))
		return nil, false
	}
	return svc, true
}

// candidateUnavailable says why svc cannot have a candidate, or "".
func (rt *Router) candidateUnavailable(ctx context.Context, svc store.DesiredService) string {
	switch {
	case svc.BuildOnly():
		return "this entry only builds images and serves no traffic"
	case store.IsCanaryService(svc.Name) || rt.isDeployURLCopy(ctx, svc.Name):
		return "this is itself a copy of an app"
	case rt.isStaticSiteApp(ctx, svc.Name):
		if rt.staticRootDir == "" {
			return "publishing static sites is not configured on this control plane"
		}
		return rt.candidateAddressMissing(ctx)
	case svc.Image == "" || spec.IsPendingImage(svc.Image):
		return "deploy this app once first, there is no live version to try a new one against"
	case svc.Port == 0:
		return "this app serves no HTTP port, so there is nothing to open"
	}
	if reason := rt.candidateAddressMissing(ctx); reason != "" {
		return reason
	}
	if _, ok := rt.appK8sTargetOf(ctx, svc.Name); ok {
		return "this app runs on a Kubernetes cluster"
	}
	return ""
}

// candidateAddressMissing says why no private address behind the sign-in can be made now, or "".
func (rt *Router) candidateAddressMissing(ctx context.Context) string {
	switch {
	case !rt.loginGateAvailable(ctx):
		return "set the platform primary domain first, the sign-in that protects the private address is served from it"
	case rt.DeployURLHost(ctx, candidateHostPrefix) == "":
		return "set an apps base domain first, the private address is created under it"
	}
	return ""
}

func hasInitOrSidecars(svc store.DesiredService) bool {
	return len(svc.InitContainers) > 0 || len(svc.Sidecars) > 0
}

func candidateNotes(svc store.DesiredService) []string {
	notes := []string{"The copy uses the app's own variables, so what you save in it is written to the real database."}
	if hasInitOrSidecars(svc) {
		notes = append(notes, "The app's init containers and sidecars run in the copy only when you choose that at the start; a migration in one of them changes the real database.")
	}
	if len(svc.Volumes) > 0 || len(svc.BindMounts) > 0 {
		notes = append(notes, "The copy starts without the app's volumes, so stored files are missing in it.")
	}
	if svc.HostPort != nil || len(svc.PublishedPorts) > 0 {
		notes = append(notes, "Published ports stay with the live app; the copy answers only on its own address.")
	}
	if svc.Hooks != nil {
		notes = append(notes, "Deploy hooks do not run for the copy; they run when it is made live.")
	}
	return notes
}

// candidateGitSource returns the connected source when it builds this one container.
func (rt *Router) candidateGitSource(ctx context.Context, name string) (*store.GitSource, string, error) {
	if rt.gitSources == nil || rt.gitSourceSecrets == nil || rt.builder == nil {
		return nil, "building is not configured on this control plane, name an image instead", nil
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) || (err == nil && (gs == nil || gs.RepoURL == "")) {
		return nil, "this app has no connected git source, name an image instead", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("load git source: %w", err)
	}
	if len(gs.Services) > 0 || gs.ComposePath != "" || gs.BuildType == spec.BuildCompose {
		return nil, "this repository deploys several services together, so one of them cannot be built alone; name an image instead", nil
	}
	if gs.BuildType == spec.BuildStatic || gs.BuildType == spec.BuildImage {
		return nil, "this git source does not build a container, name an image instead", nil
	}
	return gs, "", nil
}

func (rt *Router) deployCandidateState(ctx context.Context, svc store.DesiredService) (deployCandidateState, error) {
	out := deployCandidateState{App: svc.Name, Static: rt.isStaticSiteApp(ctx, svc.Name)}
	if out.Static {
		out.Notes = staticCandidateNotes()
	} else {
		out.Notes, out.HasInitOrSidecars = candidateNotes(svc), hasInitOrSidecars(svc)
	}
	out.UnavailableReason = rt.candidateUnavailable(ctx, svc)
	out.Available = out.UnavailableReason == ""
	from, _, err := rt.trialSource(ctx, svc, out.Static)
	if err != nil {
		return out, err
	}
	out.CanBuild = from != nil
	c, err := rt.candidates.GetDeployCandidate(ctx, svc.Name)
	if errors.Is(err, store.ErrDeployCandidateNotFound) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	// Already live: only the cleanup is left.
	if rt.candidateIsLive(ctx, c, svc) {
		return out, nil
	}
	res := &deployCandidateResource{
		ID: c.ID, URL: rt.publicHTTPSURL(ctx, c.Host), Image: c.Image, Ref: c.GitRef, CommitSHA: c.CommitSHA, Service: c.ServiceName,
		DeployID: c.AttemptID, CreatedBy: c.CreatedBy, CreatedAt: c.CreatedAt, ExpiresAt: c.ExpiresAt,
	}
	res.Status, res.Reason = rt.candidateHealth(ctx, c)
	out.Candidate = res
	return out, nil
}

// candidateIsLive reports whether the app already runs the candidate's version.
func (rt *Router) candidateIsLive(ctx context.Context, c store.DeployCandidate, app store.DesiredService) bool {
	if c.StaticDir != "" {
		return rt.staticCandidateIsLive(ctx, c)
	}
	return c.Status == store.DeployCandidateRunning && c.Image != "" && c.Image == app.Image
}

// candidateHealth is the state of c now, read from the reconciler for a started copy.
func (rt *Router) candidateHealth(ctx context.Context, c store.DeployCandidate) (state, reason string) {
	switch c.Status {
	case store.DeployCandidateBuilding:
		return candidateStateBuilding, ""
	case store.DeployCandidateFailed:
		return candidateStateFailed, c.Reason
	case store.DeployCandidateRemoving:
		return candidateStateRemoving, ""
	}
	if c.StaticDir != "" {
		return staticCandidateHealth(c)
	}
	svc, err := rt.apps.GetDesiredService(ctx, c.ServiceName)
	if errors.Is(err, store.ErrServiceNotFound) {
		return candidateStateFailed, "the copy no longer exists, discard it and start again"
	}
	if err != nil {
		return candidateStateStarting, "the state of the copy could not be read"
	}
	conds, err := rt.deploys.GetConditions(ctx, applicationControllerName(c.ServiceName))
	if err != nil {
		return candidateStateStarting, "the state of the copy could not be read"
	}
	msg := ""
	ready := false
	for _, cond := range conds {
		if cond.Type == reconcile.ConditionTypeReady {
			ready, msg = cond.Status == reconcile.ConditionTrue, cond.Message
		}
	}
	// The reconciler stops a copy that keeps failing its health check.
	if svc.Suspended {
		if msg == "" {
			msg = "the copy did not become healthy and was stopped"
		}
		return candidateStateFailed, msg
	}
	if ready {
		return candidateStateReady, ""
	}
	return candidateStateStarting, msg
}

func (rt *Router) writeCandidateState(w http.ResponseWriter, r *http.Request, status int, svc store.DesiredService) {
	res, err := rt.deployCandidateState(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: deploy candidate: read failed", err, slog.String("name", svc.Name))
		return
	}
	if res.Services, err = rt.candidateServices(r, svc); err != nil {
		// The trial itself is known, so a failed lookup only hides the choices.
		rt.logger.Warn("api: deploy candidate: read its repository failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
	}
	writeJSON(w, status, res)
}

func (rt *Router) handleGetDeployCandidate(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		// The name of a group of services, which may have no service of its own.
		services, err := rt.candidateServices(r, store.DesiredService{Name: name})
		if err != nil {
			rt.internalError(w, "api: deploy candidate: list services failed", err, slog.String("name", name))
			return
		}
		if len(services) > 0 {
			writeJSON(w, http.StatusOK, deployCandidateState{App: name, UnavailableReason: "choose one of its services", Services: services, Notes: []string{}})
			return
		}
	}
	if svc, ok := rt.candidateApp(w, r); ok {
		rt.writeCandidateState(w, r, http.StatusOK, *svc)
	}
}

// handleStartDeployCandidate starts a new version beside the live app. An image starts
// in the request; a build answers 202 and goes on in the background.
func (rt *Router) handleStartDeployCandidate(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.candidateApp(w, r)
	if !ok {
		return
	}
	var req deployCandidateRequest
	if !decodeReq(w, r, &req) {
		return
	}
	req.Image, req.Ref = strings.TrimSpace(req.Image), strings.TrimSpace(req.Ref)
	if req.Image != "" && req.Ref != "" {
		writeError(w, http.StatusBadRequest, "send either image or ref, not both")
		return
	}
	if req.TTLSeconds < 0 {
		writeError(w, http.StatusBadRequest, "ttl_seconds must not be negative")
		return
	}
	ctx := r.Context()
	if reason := rt.candidateUnavailable(ctx, *svc); reason != "" {
		writeError(w, http.StatusConflict, "this app cannot have a trial copy: "+reason)
		return
	}
	static := rt.isStaticSiteApp(ctx, svc.Name)
	if static && req.Image != "" {
		writeError(w, http.StatusBadRequest, "a static site is built from its connected git source, send a ref instead of an image")
		return
	}
	// Read before the checks below, so a gate that closes in between is not taken for an accepted one.
	gates, err := rt.readReleaseGates(ctx, *svc)
	if err != nil {
		rt.internalError(w, "api: deploy candidate: read release gates failed", err, slog.String("name", svc.Name))
		return
	}
	start := candidateStart{gates: gates, withHelpers: req.WithInitAndSidecars, static: static}
	// Same gates as a deploy: the copy runs new code with the app's secrets.
	if rt.refuseIfProtectedEnvironment(w, r, svc.Name, hintCandidateProtected) {
		return
	}
	if _, ok := rt.freezeGate(w, r, svc.Name, req.freezeOverride); !ok {
		return
	}
	if rt.refuseLowDisk(w, diskguard.OpPull) || rt.refuseOfflineNode(ctx, w, *svc, false) || rt.refuseNodeCritical(ctx, w, *svc, svc.Image, store.DeployAttemptSourceManual) {
		return
	}

	defer lockCandidate(svc.Name)()
	if !rt.clearFinishedCandidate(w, r, *svc) {
		return
	}
	c, err := rt.newCandidate(ctx, *svc, req, rt.actorLabel(r))
	if err != nil {
		rt.internalError(w, "api: deploy candidate: prepare failed", err, slog.String("name", svc.Name))
		return
	}
	if req.Image == "" {
		rt.startCandidateBuild(w, r, *svc, c, start)
		return
	}
	rt.startCandidateImage(w, r, *svc, c, req, start)
}

// clearFinishedCandidate makes room for a new candidate: a failed or already live one goes,
// any other stays and the request is refused.
func (rt *Router) clearFinishedCandidate(w http.ResponseWriter, r *http.Request, svc store.DesiredService) bool {
	old, err := rt.candidates.GetDeployCandidate(r.Context(), svc.Name)
	if errors.Is(err, store.ErrDeployCandidateNotFound) {
		return true
	}
	if err != nil {
		rt.internalError(w, "api: deploy candidate: check existing failed", err, slog.String("name", svc.Name))
		return false
	}
	state, _ := rt.candidateHealth(r.Context(), old)
	if state != candidateStateFailed && state != candidateStateRemoving && !rt.candidateIsLive(r.Context(), old, svc) {
		writeError(w, http.StatusConflict, "this app already has a version on trial; make it live or discard it first")
		return false
	}
	if err := rt.removeCandidate(r.Context(), old); err != nil {
		rt.internalError(w, "api: deploy candidate: remove the previous one failed", err, slog.String("name", svc.Name))
		return false
	}
	return true
}

func (rt *Router) newCandidate(ctx context.Context, svc store.DesiredService, req deployCandidateRequest, by string) (store.DeployCandidate, error) {
	raw := make([]byte, candidateServiceBytes+candidateHostBytes)
	if _, err := rand.Read(raw); err != nil {
		return store.DeployCandidate{}, fmt.Errorf("generate candidate id: %w", err)
	}
	short, token := hex.EncodeToString(raw[:candidateServiceBytes]), hex.EncodeToString(raw[candidateServiceBytes:])
	ttl := req.TTLSeconds
	if ttl == 0 {
		ttl = rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeployCandidateDefaultTTLSeconds)
	}
	ttl = min(ttl, rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeployCandidateMaxTTLSeconds))
	now := time.Now().UTC().Truncate(time.Second)
	return store.DeployCandidate{
		ID: "cand_" + short, AppName: svc.Name, ServiceName: svc.Name + candidateServiceInfix + short, Status: store.DeployCandidateBuilding,
		// The host carries no app name: certificates are public, and the token is not derived from the id.
		Host: rt.DeployURLHost(ctx, candidateHostPrefix+token), Image: req.Image, GitRef: req.Ref, CreatedBy: by,
		CreatedAt: now, ExpiresAt: now.Add(time.Duration(ttl) * time.Second),
	}, nil
}

// createCandidateRow records c before anything runs, so an interrupted start is cleaned up.
func (rt *Router) createCandidateRow(w http.ResponseWriter, r *http.Request, c store.DeployCandidate) bool {
	err := rt.candidates.CreateDeployCandidate(r.Context(), c)
	if errors.Is(err, store.ErrDeployCandidateExists) {
		writeError(w, http.StatusConflict, "this app already has a version on trial; make it live or discard it first")
		return false
	}
	if err != nil {
		rt.internalError(w, "api: deploy candidate: record failed", err, slog.String("name", c.AppName))
		return false
	}
	return true
}

func (rt *Router) startCandidateImage(w http.ResponseWriter, r *http.Request, svc store.DesiredService, c store.DeployCandidate, req deployCandidateRequest, start candidateStart) {
	ctx := r.Context()
	if err := validateImageReference(req.Image); err != nil {
		writeCodedError(w, http.StatusBadRequest, errCodeInvalidImageRef, "image: "+err.Error())
		return
	}
	if st, msg := rt.checkRunImage(ctx, svc.Name, req.Image); st != 0 {
		writeError(w, st, msg)
		return
	}
	auth := rt.imageTrigger(ctx, svc, false, "").AuthFor(ctx, req.Image)
	res, err := deploy.ResolveImage(ctx, rt.imageResolver, req.Image, auth, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, "cannot resolve image "+req.Image+": "+err.Error())
		return
	}
	next := svc
	next.Image, next.ImageID, next.ImageIDRef = res.Image, "", ""
	if docker.ImageDigestOf(res.Image) == "" {
		next.ImageID, next.ImageIDRef = res.LocalID, res.Image
	}
	if _, ok := rt.policyGate(w, r, next, req.policyOverride); !ok {
		return
	}
	contractDone, ok := rt.envContractDeployGuard(w, r, &svc, true)
	if !ok {
		return
	}
	// The copy writes to the app's own data, so the same snapshot is taken as for a deploy.
	finish, err := rt.BeforeRelease(ctx, svc.Name, "")
	if err != nil {
		rt.writeSnapshotError(w, err, svc.Name)
		return
	}
	defer finish(ctx, "")
	rt.candidateBuilds.Store(c.ID, context.CancelFunc(func() {}))
	defer rt.candidateBuilds.Delete(c.ID)
	if !rt.createCandidateRow(w, r, c) {
		return
	}
	if err := rt.runCandidate(ctx, c, next.Image, next.ImageID, start); err != nil {
		if rerr := rt.removeCandidate(context.WithoutCancel(ctx), c); rerr != nil {
			rt.logger.Warn("api: deploy candidate: cleanup failed, retried later", slog.String("name", svc.Name), slog.String("error", rerr.Error()))
		}
		var refused candidateRefusedError
		if errors.As(err, &refused) {
			writeError(w, http.StatusConflict, refused.Error())
			return
		}
		if errors.Is(err, deploy.ErrReleaseChanged) {
			rt.writeSnapshotError(w, err, svc.Name)
			return
		}
		if errors.Is(err, store.ErrDesiredImageRefused) {
			writeError(w, http.StatusForbidden, imageRefusedMessage)
			return
		}
		rt.internalError(w, "api: deploy candidate: start failed", err, slog.String("name", svc.Name))
		return
	}
	contractDone()
	rt.writeCandidateState(w, r, http.StatusCreated, svc)
}

// candidateRefusedError is a refusal with a message meant for the operator.
type candidateRefusedError string

func (e candidateRefusedError) Error() string { return string(e) }

var errCandidateGone = errors.New("the candidate was discarded")

type candidateServiceStore interface {
	InsertSuspendedDesiredService(ctx context.Context, svc store.DesiredService) error
	UpdateServiceSuspended(ctx context.Context, name string, suspended bool) error
}

// runCandidate turns c into a running service. Its row must still be building, so a
// discard during the build wins, and so does a gate that closed since start. The caller holds the candidate lock.
func (rt *Router) runCandidate(ctx context.Context, c store.DeployCandidate, image, imageID string, start candidateStart) error {
	cur, err := rt.builtCandidate(ctx, c, start)
	if err != nil {
		return err
	}
	ins, ok := rt.apps.(candidateServiceStore)
	if !ok {
		return errors.New("the store cannot start a copy")
	}
	app, err := rt.apps.GetDesiredService(ctx, c.AppName)
	if err != nil {
		return fmt.Errorf("load app: %w", err)
	}
	if app.Image == image {
		return candidateRefusedError("this version is already live")
	}
	signed := *app
	signed.Image, signed.ImageID, signed.ImageIDRef = image, imageID, ""
	if imageID != "" {
		signed.ImageIDRef = image
	}
	if st, msg := rt.enforceServiceImageSignature(ctx, signed); st != 0 {
		return candidateRefusedError(msg)
	}
	hash, err := rt.candidateConfigHash(ctx, *app)
	if err != nil {
		return err
	}
	svc := deploy.CandidateService(*app, c.ServiceName, c.Host, image, imageID, docker.ImageIdentityMatches(app.Image, image), start.withHelpers)
	// Stored stopped and with the live image first, so the image check of the second save sees the app's environment.
	first := svc
	first.Image, first.ImageID, first.ImageIDRef = app.Image, app.ImageID, app.ImageIDRef
	if err := ins.InsertSuspendedDesiredService(ctx, first); err != nil {
		return fmt.Errorf("save copy: %w", err)
	}
	// Both callers remove the copy when this fails.
	if err := rt.copyEnvSettings(ctx, c.AppName, c.ServiceName); err != nil {
		return err
	}
	fresh, err := rt.apps.GetDesiredService(ctx, c.ServiceName)
	if err != nil {
		return fmt.Errorf("load copy: %w", err)
	}
	withImage := func(s store.DesiredService) store.DesiredService {
		s.Image, s.ImageID, s.ImageIDRef, s.GrantedCaps = svc.Image, svc.ImageID, svc.ImageIDRef, svc.GrantedCaps
		return s
	}
	if _, err := store.SaveRebased(ctx, withImage(*fresh), rt.apps.GetDesiredService, rt.apps.SaveDesiredService, withImage); err != nil {
		return fmt.Errorf("save copy image: %w", err)
	}
	cur.Status, cur.Reason, cur.Image, cur.ImageID = store.DeployCandidateRunning, "", image, imageID
	cur.CommitSHA, cur.AttemptID, cur.BaseImage, cur.ConfigHash = c.CommitSHA, c.AttemptID, app.Image, hash
	if err := rt.candidates.UpdateDeployCandidate(ctx, cur); err != nil {
		return err
	}
	if err := ins.UpdateServiceSuspended(ctx, c.ServiceName, false); err != nil {
		return fmt.Errorf("start copy: %w", err)
	}
	rt.nudgeReconciler()
	return nil
}

// builtCandidate reads the row of c again after its build. It fails when the trial was discarded
// or a release gate closed meanwhile.
func (rt *Router) builtCandidate(ctx context.Context, c store.DeployCandidate, start candidateStart) (store.DeployCandidate, error) {
	cur, err := rt.candidates.GetDeployCandidate(ctx, c.AppName)
	if errors.Is(err, store.ErrDeployCandidateNotFound) || (err == nil && (cur.ID != c.ID || cur.Status != store.DeployCandidateBuilding)) {
		return cur, errCandidateGone
	}
	if err != nil {
		return cur, err
	}
	return cur, rt.recheckReleaseGates(ctx, c.AppName, start.gates)
}

// candidateConfigHash fingerprints what the app's container is made from, image aside.
// Values are hashed before they get here, so nothing readable is stored.
func (rt *Router) candidateConfigHash(ctx context.Context, app store.DesiredService) (string, error) {
	env, unresolved := rt.desiredEnvHashes(ctx, app)
	body, err := json.Marshal(map[string]any{
		"env": env, "unresolved": unresolved, "fields": store.AppliedFields(app),
		"health": app.Health, "resources": app.Resources, "egress": app.Egress, "sidecars": app.Sidecars, "init": app.InitContainers,
	})
	if err != nil {
		return "", fmt.Errorf("hash app config: %w", err)
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

// handlePromoteDeployCandidate deploys the candidate's exact image to the app through the
// normal deploy path, so approval, freeze, policy, signature and snapshot all apply.
func (rt *Router) handlePromoteDeployCandidate(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.candidateApp(w, r)
	if !ok {
		return
	}
	var req promoteCandidateRequest
	if r.ContentLength != 0 && !decodeReq(w, r, &req) {
		return
	}
	ctx := r.Context()
	c, err := rt.candidates.GetDeployCandidate(ctx, svc.Name)
	if errors.Is(err, store.ErrDeployCandidateNotFound) {
		writeError(w, http.StatusNotFound, "no version is on trial for this app")
		return
	}
	if err != nil {
		rt.internalError(w, "api: deploy candidate: load failed", err, slog.String("name", svc.Name))
		return
	}
	if reason, err := rt.candidatePromoteBlock(ctx, c, *svc, time.Now()); err != nil {
		rt.internalError(w, "api: deploy candidate: check failed", err, slog.String("name", svc.Name))
		return
	} else if reason != "" {
		writeError(w, http.StatusConflict, reason)
		return
	}
	if err := rt.candidateSigningRefusal(ctx, *svc, c); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if rt.refuseBindMountRun(w, r, svc.BindMounts, true) {
		return
	}
	if c.StaticDir != "" {
		rt.promoteStaticCandidate(w, r, *svc, req)
		return
	}
	// The cleanup pass removes the copy once the app runs this image, also after a later approval.
	rt.applyDeploy(w, r, *svc, deployTriggerRequest{Image: c.Image, Confirm: req.Confirm, freezeOverride: req.freezeOverride, policyOverride: req.policyOverride}, "")
}

// candidatePromoteBlock says why c must not go live, or "": what was tried has to be what goes live.
func (rt *Router) candidatePromoteBlock(ctx context.Context, c store.DeployCandidate, app store.DesiredService, now time.Time) (string, error) {
	if rt.candidateIsLive(ctx, c, app) {
		return "this version is already live", nil
	}
	if !now.Before(c.ExpiresAt) {
		return "the trial has expired, start it again", nil
	}
	switch state, reason := rt.candidateHealth(ctx, c); state {
	case candidateStateReady:
	case candidateStateFailed:
		return "this version did not start, so it cannot go live: " + reason, nil
	default:
		return "this version is not ready yet, wait until it is running", nil
	}
	base, hash, err := rt.candidateBase(ctx, c, app)
	if err != nil {
		return "", err
	}
	if base != c.BaseImage {
		return "another version went live since this trial started; discard it and try again on top of the current version", nil
	}
	if hash != c.ConfigHash {
		return "the app's variables or settings changed since this trial started, so it is not what would go live; discard it and try again", nil
	}
	if c.ImageID == "" {
		return "", nil
	}
	insp, ok := rt.imageResolver.(docker.ImageInspector)
	if !ok {
		return "", nil
	}
	id, err := insp.InspectImageID(ctx, c.Image)
	if err != nil {
		return "", fmt.Errorf("inspect candidate image: %w", err)
	}
	if id != c.ImageID {
		return "the image that was tried is gone or was built again; discard this trial and start a new one", nil
	}
	return "", nil
}

// handleDiscardDeployCandidate removes the candidate. It stays open during a freeze: it only takes code away.
func (rt *Router) handleDiscardDeployCandidate(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.candidateApp(w, r)
	if !ok {
		return
	}
	// Stops a running build first, so the lock below is not held up by it.
	c, err := rt.candidates.GetDeployCandidate(r.Context(), svc.Name)
	if errors.Is(err, store.ErrDeployCandidateNotFound) {
		writeError(w, http.StatusNotFound, "no version is on trial for this app")
		return
	}
	if err == nil {
		rt.cancelCandidateBuild(c.ID)
		unlock := lockCandidate(svc.Name)
		err = rt.removeCandidate(r.Context(), c)
		unlock()
	}
	if err != nil {
		rt.internalError(w, "api: deploy candidate: discard failed", err, slog.String("name", svc.Name))
		return
	}
	rt.nudgeReconciler()
	rt.writeCandidateState(w, r, http.StatusOK, *svc)
}
