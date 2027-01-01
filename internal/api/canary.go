package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/glincker/levelrail/internal/secrets"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/canary"
	"github.com/glincker/levelrail/internal/canarypolicy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const (
	canaryDefaultWeight = 10
	canaryMaxWeight     = canary.MaxWeight
)

// CanaryStore is the store surface the canary routes need.
type CanaryStore interface {
	SetCanaryRelease(ctx context.Context, c store.CanaryRelease) error
	GetCanaryRelease(ctx context.Context, serviceName string) (store.CanaryRelease, bool, error)
	DeleteCanaryRelease(ctx context.Context, serviceName string) error
	ListCanaryReleases(ctx context.Context) ([]store.CanaryRelease, error)
	GetCanaryPolicy(ctx context.Context, serviceName string) (store.CanaryPolicy, bool, error)
	SetCanaryOutcome(ctx context.Context, o store.CanaryOutcome) error
	GetCanaryOutcome(ctx context.Context, serviceName string) (store.CanaryOutcome, bool, error)
}

// CanaryProgress reports the live stage comparison of a staged canary.
type CanaryProgress interface {
	Progress(rel store.CanaryRelease) (canary.Progress, bool)
}

// SetCanaryProgress wires the canary reconciler's live view into GET responses.
func (rt *Router) SetCanaryProgress(p CanaryProgress) { rt.canaryProgress = p }

type canaryOutcomeResource struct {
	Outcome string    `json:"outcome"`
	Reason  string    `json:"reason,omitempty"`
	Image   string    `json:"image,omitempty"`
	At      time.Time `json:"at"`
}

type canaryResource struct {
	Active       bool                   `json:"active"`
	Image        string                 `json:"image,omitempty"`
	Weight       int                    `json:"weight"`
	CreatedAt    *time.Time             `json:"created_at,omitempty"`
	Staged       bool                   `json:"staged,omitempty"`
	Stages       []int                  `json:"stages,omitempty"`
	PauseSecs    []int                  `json:"pause_secs,omitempty"`
	Stage        int                    `json:"stage,omitempty"`
	IntervalSecs int                    `json:"interval_secs,omitempty"`
	MaxErrorRate float64                `json:"max_error_rate,omitempty"`
	MaxP95Ratio  float64                `json:"max_p95_ratio,omitempty"`
	StatusReason string                 `json:"status_reason,omitempty"`
	Progress     *canary.Progress       `json:"progress,omitempty"`
	LastOutcome  *canaryOutcomeResource `json:"last_outcome,omitempty"`
	// Ref and CommitSHA say what a canary built from git runs.
	Ref       string `json:"ref,omitempty"`
	CommitSHA string `json:"commit_sha,omitempty"`
	// Build is set while the image of a canary is still being built.
	Build *canaryBuildResource `json:"build,omitempty"`
	// GitRef is the branch a new canary is built from by default; empty when this app cannot be built.
	GitRef string `json:"git_ref,omitempty"`
	// Services lists what the repository deploys together; each one takes its own canary.
	Services []canaryServiceResource `json:"services,omitempty"`
}

type canaryRequest struct {
	Image string `json:"image,omitempty"`
	// Ref is a branch, tag or commit of the app's git source to build and run instead of an image.
	Ref    string `json:"ref,omitempty"`
	Weight *int   `json:"weight,omitempty"`
	Staged *bool  `json:"staged,omitempty"`
	Stages []int  `json:"stages,omitempty"`
	// Steps is Stages with a hold per step: a duration such as 5m or "manual".
	Steps        []canaryStepRequest `json:"steps,omitempty"`
	Interval     string              `json:"interval,omitempty"`
	MaxErrorRate float64             `json:"max_error_rate,omitempty"`
	MaxP95Ratio  float64             `json:"max_p95_ratio,omitempty"`
}

type canaryStepRequest struct {
	Weight int    `json:"weight"`
	Pause  string `json:"pause,omitempty"`
}

func (rt *Router) toCanaryResource(ctx context.Context, name string, c store.CanaryRelease, ok bool) canaryResource {
	if !ok {
		out := canaryResource{}
		if b, building := rt.runningCanaryBuild(name); building {
			out.Build = &canaryBuildResource{Ref: b.rel.GitRef, Weight: b.rel.Weight, StartedAt: b.startedAt, DeployID: b.attemptID}
			return out
		}
		if o, found, err := rt.canaries.GetCanaryOutcome(ctx, name); err == nil && found {
			out.LastOutcome = &canaryOutcomeResource{Outcome: o.Outcome, Reason: o.Reason, Image: o.Image, At: o.At}
		}
		return out
	}
	out := canaryResource{Active: true, Image: c.Image, Weight: c.Weight, CreatedAt: &c.CreatedAt, StatusReason: c.StatusReason, Ref: c.GitRef, CommitSHA: c.CommitSHA}
	if c.Staged() {
		out.Staged, out.Stages, out.PauseSecs, out.Stage = true, c.Stages, c.PauseSecs, c.StageIndex+1
		out.IntervalSecs, out.MaxErrorRate, out.MaxP95Ratio = c.IntervalSecs, c.MaxErrorRate, c.MaxP95Ratio
		if rt.canaryProgress != nil {
			if p, seen := rt.canaryProgress.Progress(c); seen {
				out.Progress = &p
			}
		}
	}
	return out
}

func validCanaryWeight(w int) bool { return w >= 0 && w <= canaryMaxWeight }

func (rt *Router) handleGetCanary(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	c, ok, err := rt.canaries.GetCanaryRelease(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: get canary", err, slog.String("name", name))
		return
	}
	rt.writeCanary(w, r, http.StatusOK, name, c, ok)
}

// resolveCanaryPolicy layers env defaults, the app's saved policy and the
// request, in that order, and reports whether the canary is staged.
func (rt *Router) resolveCanaryPolicy(ctx context.Context, name string, req canaryRequest) (canary.Policy, bool, error) {
	pol := canary.DefaultPolicy(canary.OSEnv)
	saved, hasSaved, err := rt.canaries.GetCanaryPolicy(ctx, name)
	if err != nil {
		return pol, false, fmt.Errorf("read canary policy: %w", err)
	}
	if hasSaved {
		pol.Stages = saved.Stages
		pol.Interval = time.Duration(saved.IntervalSecs) * time.Second
		pol.MaxErrorRate, pol.MaxP95Ratio = saved.MaxErrorRate, saved.MaxP95Ratio
		pol.Pauses = canarypolicy.PausesFromSecs(saved.PauseSecs)
	}
	staged := len(req.Stages) > 0 || len(req.Steps) > 0 || (req.Staged != nil && *req.Staged) || (req.Staged == nil && req.Weight == nil && hasSaved)
	if !staged {
		return pol, false, nil
	}
	if len(req.Stages) > 0 && len(req.Steps) > 0 {
		return pol, true, errors.New("send either stages or steps, not both")
	}
	if len(req.Stages) > 0 {
		pol.Stages, pol.Pauses = req.Stages, nil
	}
	if len(req.Steps) > 0 {
		pol.Stages, pol.Pauses = nil, nil
		for _, st := range req.Steps {
			d, err := canarypolicy.ParsePause(st.Pause)
			if err != nil {
				return pol, true, err
			}
			pol.Stages, pol.Pauses = append(pol.Stages, st.Weight), append(pol.Pauses, d)
		}
	}
	if req.Interval != "" {
		d, err := time.ParseDuration(req.Interval)
		if err != nil || d < time.Second {
			return pol, true, errors.New("interval must be a duration of at least 1s, such as 5m")
		}
		pol.Interval = d
	}
	if req.MaxErrorRate != 0 {
		pol.MaxErrorRate = req.MaxErrorRate
	}
	if req.MaxP95Ratio != 0 {
		pol.MaxP95Ratio = req.MaxP95Ratio
	}
	return pol, true, pol.Validate()
}

// handleStartCanary clones the app into a hidden "<app>--canary" service
// running the new image. Ingress then sends weight percent of requests to it;
// a staged canary has that weight walked up by the canary reconciler.
func (rt *Router) handleStartCanary(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if rt.refuseIfProtectedEnvironment(w, r, name, hintTrafficShiftProtected) || rt.refuseIfProtected(w, r, name) {
		return
	}
	var req canaryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Image, req.Ref = strings.TrimSpace(req.Image), strings.TrimSpace(req.Ref)
	weight := canaryDefaultWeight
	if req.Weight != nil {
		weight = *req.Weight
	}
	if req.Image == "" && req.Ref == "" {
		writeError(w, http.StatusBadRequest, "image is required, or ref to build one from the app's git source")
		return
	}
	if req.Image != "" && req.Ref != "" {
		writeError(w, http.StatusBadRequest, "send either image or ref, not both")
		return
	}
	pol, staged, err := rt.resolveCanaryPolicy(r.Context(), name, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if staged && req.Weight != nil {
		writeError(w, http.StatusBadRequest, "weight cannot be combined with a staged canary, the first stage sets it")
		return
	}
	if staged {
		weight = pol.Weight(0)
	}
	if weight < 1 || weight > canaryMaxWeight {
		writeError(w, http.StatusBadRequest, "weight must be between 1 and 99")
		return
	}
	if store.IsCanaryService(name) {
		writeError(w, http.StatusBadRequest, "a canary cannot have its own canary")
		return
	}
	source, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: start canary: load app", err, slog.String("name", name))
		return
	}
	// Promote writes the canary's image onto the app, mounts included.
	if rt.refuseBindMountRun(w, r, source.BindMounts, req.Ref != "" || req.Image != source.Image) {
		return
	}
	if reason := rt.canaryBlockReason(r.Context(), *source, req.Ref != ""); reason != "" {
		writeError(w, http.StatusConflict, reason)
		return
	}
	if _, exists, err := rt.canaries.GetCanaryRelease(r.Context(), name); err != nil {
		rt.internalError(w, "api: start canary: check existing", err, slog.String("name", name))
		return
	} else if exists {
		writeError(w, http.StatusConflict, "a canary is already running for this app, promote or abort it first")
		return
	}
	if _, building := rt.runningCanaryBuild(name); building {
		writeError(w, http.StatusConflict, "a canary is already being built for this app, wait for it or abort it first")
		return
	}
	// A canary is a second copy, so it needs room before anything is built or created.
	if rt.refuseNodeFull(r.Context(), w, source.NodeID) {
		return
	}
	canaryName := store.CanaryServiceName(name)
	rel := store.CanaryRelease{ServiceName: name, CanaryService: canaryName, Image: req.Image, Weight: weight, GitRef: req.Ref, BaseImage: source.Image}
	if staged {
		rel.Stages, rel.PauseSecs, rel.IntervalSecs = pol.Stages, pol.PauseSecs(), int(pol.Interval/time.Second)
		rel.MaxErrorRate, rel.MaxP95Ratio = pol.MaxErrorRate, pol.MaxP95Ratio
	}

	// The canary is a copy of the app, so it may run what the app itself may run.
	if req.Image != "" {
		if st, msg := rt.checkRunImage(r.Context(), name, req.Image); st != 0 {
			writeError(w, st, msg)
			return
		}
	}
	if req.Image != "" && rt.imageResolver != nil {
		auth := rt.imageTrigger(r.Context(), *source, true, "canary start").AuthFor(r.Context(), req.Image)
		if _, err := rt.imageResolver.ResolveImage(r.Context(), req.Image, auth, true); err != nil {
			writeError(w, http.StatusBadRequest, "cannot resolve image "+req.Image+": "+err.Error())
			return
		}
	}

	unlock := lockAppName(canaryName)
	defer unlock()
	if taken, err := rt.canaryNameTaken(r.Context(), canaryName); err != nil {
		rt.internalError(w, "api: start canary: check clone name", err, slog.String("name", name))
		return
	} else if taken != "" {
		writeError(w, http.StatusConflict, taken)
		return
	}
	// Leftovers under a free canary name must not be inherited by the new clone.
	if err := rt.clearStaleSecretNamespace(r.Context(), canaryName); err != nil {
		rt.internalError(w, "api: start canary: clear stale secrets", err, slog.String("name", name))
		return
	}
	if err := rt.clearStaleDeployHistory(r.Context(), canaryName); err != nil {
		rt.internalError(w, "api: start canary: clear stale history", err, slog.String("name", name))
		return
	}
	if req.Ref != "" {
		rt.startCanaryBuild(w, r, *source, rel)
		return
	}
	clone := canaryClone(*source, canaryName, req.Image)
	if rt.refuseUnsignedService(r.Context(), w, clone) {
		return
	}
	if st, msg := rt.checkServiceImageRepo(r.Context(), clone); st != 0 {
		writeError(w, st, msg)
		return
	}
	gated := clone
	gated.ProjectID, gated.EnvironmentID = source.ProjectID, source.EnvironmentID
	if !rt.policyGateNewApps(w, r, []store.DesiredService{gated}) {
		rt.releaseImageRepoClaim(r.Context(), canaryName)
		return
	}
	// The canary runs the new image against the app's own data.
	finishSnapshot, err := rt.BeforeRelease(r.Context(), name, "")
	if err != nil {
		rt.releaseImageRepoClaim(r.Context(), canaryName)
		rt.writeSnapshotError(w, err, name)
		return
	}
	defer finishSnapshot(r.Context(), "")
	if err := rt.runCanary(r.Context(), *source, clone, rel, unlock); err != nil {
		rt.internalError(w, "api: start canary", err, slog.String("name", name))
		return
	}
	rel, _, _ = rt.canaries.GetCanaryRelease(r.Context(), name)
	rt.writeCanary(w, r, http.StatusCreated, name, rel, true)
}

// canaryNameTaken says who holds the clone's name, or "". Only a free name may become the clone:
// an existing app, database or stack belongs to someone else.
func (rt *Router) canaryNameTaken(ctx context.Context, canaryName string) (string, error) {
	if _, err := rt.apps.GetDesiredService(ctx, canaryName); err == nil {
		return "the canary name is already used by another app", nil
	} else if !errors.Is(err, store.ErrServiceNotFound) {
		return "", fmt.Errorf("check canary name: %w", err)
	}
	taken, err := rt.nameTakenByOtherKind(ctx, canaryName, store.NameKindApp, true)
	if err != nil {
		return "", fmt.Errorf("check canary name kinds: %w", err)
	}
	if taken {
		return "the canary name is already used by another resource", nil
	}
	return "", nil
}

func canaryClone(source store.DesiredService, canaryName, image string) store.DesiredService {
	clone := cloneDesiredService(source, canaryName, nil)
	clone.ProjectID = source.ProjectID
	clone.Image = image
	if !docker.ImageIdentityMatches(source.Image, image) {
		clone.GrantedCaps = nil
	}
	return clone
}

// holdCanaryMounts lets a copy of source's host mounts be saved only while source still holds them in that
// project, since that is what keeps the project's shared keys checked.
func (rt *Router) holdCanaryMounts(ctx context.Context, source store.DesiredService) (release func(), err error) {
	if len(source.BindMounts) == 0 {
		return func() {}, nil
	}
	release = lockRunKeys()
	cur, err := rt.apps.GetDesiredService(ctx, source.Name)
	if err == nil && (cur.ProjectID != source.ProjectID || len(cur.BindMounts) == 0) {
		err = errors.New("its project or host mounts changed")
	}
	if err != nil {
		release()
		return nil, fmt.Errorf("recheck app: %w", err)
	}
	return release, nil
}

// runCanary saves the clone with the app's secrets, then the release row that sends it traffic.
// A failure leaves neither behind. The caller holds the clone's name lock; unlock (idempotent)
// releases it before a rollback, which takes it again.
func (rt *Router) runCanary(ctx context.Context, source, clone store.DesiredService, rel store.CanaryRelease, unlock func()) error {
	canaryName := clone.Name
	releaseMounts, err := rt.holdCanaryMounts(ctx, source)
	if err != nil {
		rt.releaseImageRepoClaim(ctx, canaryName)
		return err
	}
	defer releaseMounts()
	if err := rt.apps.SaveDesiredService(ctx, clone); err != nil {
		rt.releaseImageRepoClaim(ctx, canaryName)
		return fmt.Errorf("save clone: %w", err)
	}
	if err := rt.copyEnvSettings(ctx, source.Name, canaryName); err != nil {
		releaseMounts()
		unlock()
		rt.rollbackClone(ctx, canaryName)
		return fmt.Errorf("copy variable protection: %w", err)
	}
	if source.ProjectID != "" {
		if err := rt.apps.UpdateServiceProject(ctx, canaryName, source.ProjectID); err != nil {
			releaseMounts()
			unlock()
			rt.rollbackClone(ctx, canaryName)
			return fmt.Errorf("assign project: %w", err)
		}
	}
	releaseMounts()
	if rt.secrets != nil {
		if err := rt.applyCloneExtras(ctx, source, cloneAppRequest{NewName: canaryName, CopySecrets: true}); err != nil {
			unlock()
			rt.rollbackClone(ctx, canaryName)
			return fmt.Errorf("copy secrets: %w", err)
		}
	}
	if err := rt.saveCloneAttachment(ctx, clone); err != nil {
		unlock()
		rt.rollbackClone(ctx, canaryName)
		return err
	}
	if err := rt.canaries.SetCanaryRelease(ctx, rel); err != nil {
		unlock()
		rt.rollbackClone(ctx, canaryName)
		return fmt.Errorf("record: %w", err)
	}
	rt.nudgeReconciler()
	return nil
}

// canarySetupReason says why svc cannot run two releases with its current settings, or "".
func canarySetupReason(svc store.DesiredService, fromGit bool) string {
	switch {
	case svc.HostPort != nil, len(svc.PublishedPorts) > 0:
		return "an app with a pinned or published host port cannot run two releases at once"
	case svc.Replicas > 1:
		return "canary needs a single-replica app"
	case svc.ImageIDRef != "" && !fromGit:
		return "this app is built from source, start the canary from a git ref instead of an image"
	case svc.Suspended:
		return "app is stopped"
	}
	return ""
}

func (rt *Router) canaryBlockReason(ctx context.Context, svc store.DesiredService, fromGit bool) string {
	if reason := canarySetupReason(svc, fromGit); reason != "" {
		return reason
	}
	if rt.hasRunningDeployAttempt(ctx, svc.Name) {
		return "a deploy is already running"
	}
	frozen, reason, err := rt.freezeCheck(ctx, svc.Name)
	if err != nil {
		rt.logger.Warn("api: canary start refused, freeze state unreadable", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return "could not read the deploy freeze state, retry later"
	}
	if frozen {
		return "deploy freeze active: " + reason
	}
	return ""
}

// handleSetCanaryWeight sets the share by hand. On a staged canary a weight of
// 0 pauses the automation; any other value is overwritten at the next stage.
func (rt *Router) handleSetCanaryWeight(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req canaryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Weight == nil || !validCanaryWeight(*req.Weight) {
		writeError(w, http.StatusBadRequest, "weight must be between 0 and 99 (0 pauses the canary)")
		return
	}
	c, ok, err := rt.canaries.GetCanaryRelease(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: set canary weight: load", err, slog.String("name", name))
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "no canary is running for this app")
		return
	}
	// Only sending more traffic to the new image is gated; lowering or pausing stays open.
	if *req.Weight > c.Weight && !rt.deployGateWithHint(w, r, name, hintTrafficShiftProtected) {
		return
	}
	c.Weight = *req.Weight
	if err := rt.canaries.SetCanaryRelease(r.Context(), c); err != nil {
		rt.internalError(w, "api: set canary weight: save", err, slog.String("name", name))
		return
	}
	rt.nudgeReconciler()
	rt.writeCanary(w, r, http.StatusOK, name, c, true)
}

// handleAbortCanary removes the canary clone; all traffic returns to the stable release.
func (rt *Router) handleAbortCanary(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	defer lockCanary(name)()
	if rel, building := rt.abortCanaryBuild(name); building {
		rt.recordCanaryBuildOutcome(r.Context(), rel, store.CanaryOutcomeAborted, "aborted by an operator while it was being built")
		rt.writeCanary(w, r, http.StatusOK, name, store.CanaryRelease{}, false)
		return
	}
	c, ok, err := rt.canaries.GetCanaryRelease(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: abort canary: load", err, slog.String("name", name))
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "no canary is running for this app")
		return
	}
	rt.recordCanaryOutcome(r.Context(), c, store.CanaryOutcomeAborted, "aborted by an operator")
	if err := rt.removeCanary(r.Context(), name); err != nil {
		rt.internalError(w, "api: abort canary", err, slog.String("name", name))
		return
	}
	rt.writeCanary(w, r, http.StatusOK, name, store.CanaryRelease{}, false)
}

// handlePromoteCanary deploys (with ?step=true on a staged canary it only moves to the next step) the canary image to the stable app through the
// normal deploy path (readiness gate, rollback target), then removes the clone.
func (rt *Router) handlePromoteCanary(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	c, ok, err := rt.canaries.GetCanaryRelease(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: promote canary: load", err, slog.String("name", name))
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "no canary is running for this app")
		return
	}
	if !rt.deployGateWithHint(w, r, name, hintTrafficShiftProtected) {
		return
	}
	if r.URL.Query().Get("step") == "true" && c.Staged() {
		if next := c.StageIndex + 1; next < len(c.Stages) && c.Stages[next] < canarypolicy.Full {
			c.StageIndex, c.StatusReason = next, ""
			c.Weight = canary.Policy{Stages: c.Stages}.Weight(next)
			if err := rt.canaries.SetCanaryRelease(r.Context(), c); err != nil {
				rt.internalError(w, "api: advance canary step", err, slog.String("name", name))
				return
			}
			rt.nudgeReconciler()
			rt.writeCanary(w, r, http.StatusOK, name, c, true)
			return
		}
	}
	contractDone := noEnvContractWarning
	if stable, gerr := rt.apps.GetDesiredService(r.Context(), name); gerr == nil && stable.Image != c.Image {
		var cok bool
		if contractDone, cok = rt.envContractDeployGuard(w, r, stable, true); !cok {
			return
		}
	}
	if err := rt.promoteCanary(r.Context(), c, "canary promote", false); err != nil {
		var refused canaryRefusedError
		if errors.As(err, &refused) {
			writeError(w, http.StatusConflict, refused.Error())
			return
		}
		if msg, ok := deployRefusal(err); ok {
			writeError(w, http.StatusConflict, msg)
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	contractDone()
	rt.writeCanary(w, r, http.StatusOK, name, store.CanaryRelease{}, false)
}

type canaryRefusedError string

func (e canaryRefusedError) Error() string { return string(e) }

// errCanaryChanged stops a promotion whose canary was aborted or changed while its snapshot ran.
const errCanaryChanged = canaryRefusedError("the canary was aborted or changed while it was being promoted, nothing was deployed")

// lockCanary serializes ending a canary: whoever holds it decides between promote, abort and rollback.
func lockCanary(app string) func() { return lockAppName("canary:" + app) }

// promoteCanary is idempotent: when the stable app already runs the canary
// image (an earlier attempt deployed but failed to clean up) it only cleans up.
// auto also stops when an operator moved the stage or weight meanwhile.
func (rt *Router) promoteCanary(ctx context.Context, c store.CanaryRelease, reason string, auto bool) error {
	name := c.ServiceName
	unlock := func() {}
	defer func() { unlock() }()
	// Taken only after the slow snapshot, so an abort never waits for a backup.
	claim := func(ctx context.Context) error {
		unlock = lockCanary(name)
		cur, ok, err := rt.canaries.GetCanaryRelease(ctx, name)
		if err != nil {
			return fmt.Errorf("recheck canary: %w", err)
		}
		if !ok || cur.Image != c.Image || (auto && (cur.StageIndex != c.StageIndex || cur.Weight != c.Weight)) {
			return errCanaryChanged
		}
		return nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return fmt.Errorf("load app: %w", err)
	}
	if svc.Image != c.Image {
		// Refused here only: abort and weight changes must stay open on a full node.
		if why := rt.nodeBlockReason(ctx, svc.NodeID); why != "" {
			return canaryRefusedError(nodeFullMessage(why))
		}
		if why := rt.canaryDeployBlock(ctx, c, *svc); why != "" {
			return canaryRefusedError(why)
		}
		if err := rt.checkCanaryImage(ctx, c); err != nil {
			return err
		}
		// A build of the app's own source is already here, a registry may not have it.
		trigger := rt.imageTrigger(ctx, *svc, c.CommitSHA == "", reason)
		trigger.Source = store.DeployAttemptSourceImage
		trigger.Ordered, trigger.Sequencer = nil, nil
		trigger.BeforeSave = claim
		if _, err := trigger.Deploy(ctx, *svc, c.Image); err != nil {
			return err
		}
	} else if err := claim(ctx); err != nil {
		return err
	}
	rt.recordCanaryOutcome(ctx, c, store.CanaryOutcomePromoted, reason)
	if err := rt.removeCanary(ctx, name); err != nil {
		return fmt.Errorf("remove canary after promote: %w", err)
	}
	return nil
}

func (rt *Router) recordCanaryOutcome(ctx context.Context, c store.CanaryRelease, outcome, reason string) {
	err := rt.canaries.SetCanaryOutcome(ctx, store.CanaryOutcome{ServiceName: c.ServiceName, Outcome: outcome, Reason: reason, Image: c.Image})
	if err != nil {
		rt.logger.Warn("api: record canary outcome failed", slog.String("name", c.ServiceName), slog.String("error", err.Error()))
	}
}

// removeCanary deletes the clone before the release row, so a failure leaves
// the row in place and a retry (operator or reconciler) finishes the job.
func (rt *Router) removeCanary(ctx context.Context, name string) error {
	if err := rt.deleteCanaryClone(ctx, store.CanaryServiceName(name)); err != nil {
		return err
	}
	if err := rt.canaries.DeleteCanaryRelease(ctx, name); err != nil {
		return err
	}
	rt.nudgeReconciler()
	return nil
}

func (rt *Router) deleteCanaryClone(ctx context.Context, cloneName string) error {
	// The clone is only ours while a release row points at it; any other row is a foreign app.
	if owner := strings.TrimSuffix(cloneName, store.CanaryServiceSuffix); owner == cloneName {
		return nil
	} else if rel, ok, err := rt.canaries.GetCanaryRelease(ctx, owner); err != nil {
		return fmt.Errorf("check canary release: %w", err)
	} else if !ok || rel.CanaryService != cloneName {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cloneRollbackTimeout)
	defer cancel()
	if rt.secrets != nil && secrets.AppNamespace(cloneName) == nil {
		if err := rt.secrets.DeleteAll(ctx, cloneName); err != nil {
			return fmt.Errorf("delete canary secrets: %w", err)
		}
	}
	teardownErr, err := rt.deleteApp(ctx, cloneName)
	if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		return fmt.Errorf("delete canary clone: %w", err)
	}
	if teardownErr != nil {
		rt.logger.Warn("api: canary clone teardown incomplete", slog.String("name", cloneName), slog.String("error", teardownErr.Error()))
	}
	return nil
}

// CanaryActions returns the side effects the canary reconciler applies on a
// decision: a promote through the normal deploy path, or a rollback that
// records why and removes the canary.
func (rt *Router) CanaryActions() canary.Actions { return canaryActions{rt} }

type canaryActions struct{ rt *Router }

var _ canary.AdvanceGate = canaryActions{}

// AdvanceBlocked holds a staged canary's weight while a freeze, protection or protected environment applies.
func (a canaryActions) AdvanceBlocked(ctx context.Context, rel store.CanaryRelease) string {
	svc, err := a.rt.apps.GetDesiredService(ctx, rel.ServiceName)
	if err != nil {
		return "held: could not load the app, holding the canary weight"
	}
	if why := a.rt.canaryDeployBlock(ctx, rel, *svc); why != "" {
		return "held: " + why
	}
	return ""
}

// Auto promote shares imageUpdateSkipReason, so protection and freezes block it too.
func (a canaryActions) Promote(ctx context.Context, rel store.CanaryRelease) error {
	err := a.rt.promoteCanary(ctx, rel, "canary auto promote", true)
	if errors.Is(err, errCanaryChanged) {
		return nil
	}
	return err
}

func (a canaryActions) Rollback(ctx context.Context, rel store.CanaryRelease, reason string) error {
	rt := a.rt
	defer lockCanary(rel.ServiceName)()
	if cur, ok, err := rt.canaries.GetCanaryRelease(ctx, rel.ServiceName); err != nil {
		return fmt.Errorf("recheck canary: %w", err)
	} else if !ok || cur.Image != rel.Image {
		return nil
	}
	rt.recordCanaryOutcome(ctx, rel, store.CanaryOutcomeRolledBack, reason)
	if err := rt.removeCanary(ctx, rel.ServiceName); err != nil {
		return err
	}
	if rt.deployNotifier != nil {
		rt.deployNotifier.Dispatch(ctx, resourceIDForApp(rel.ServiceName), alerting.DeployOutcome{
			AppName: rel.ServiceName, Image: rel.Image, Error: "canary rolled back automatically: " + reason,
		})
	}
	return nil
}
