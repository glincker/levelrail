package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

// promotePreviewSide is one side of a promotion preview: the app and the
// image it currently runs. Unlike deployCompareSide there is no
// DeployID/CommitSHA/Status/timestamps to show, source and target are
// both live desired state, not stored deploy attempts.
type promotePreviewSide struct {
	AppName     string `json:"app_name"`
	Image       string `json:"image"`
	ImageDigest string `json:"image_digest,omitempty"`
}

// promotePreviewResource is GET .../promote/preview's response shape.
type promotePreviewResource struct {
	SourceApp           string               `json:"source_app"`
	TargetApp           string               `json:"target_app"`
	Environment         environmentResource  `json:"environment"`
	From                promotePreviewSide   `json:"from"`
	To                  promotePreviewSide   `json:"to"`
	Changes             []deployCompareField `json:"changes"`
	UnsnapshottedFields []string             `json:"unsnapshotted_fields"`
	Note                string               `json:"note"`
	Diff                promoteDiff          `json:"diff"`
	Blockers            []string             `json:"blockers"`
	NeedsConfirmation   bool                 `json:"needs_confirmation"`
	Frozen              bool                 `json:"frozen"`
	FreezeReason        string               `json:"freeze_reason,omitempty"`
	// Vulnerabilities is the image's latest finished scan, absent when it has none.
	Vulnerabilities *promoteVuln `json:"vulnerabilities,omitempty"`
	// SBOMURL downloads the image's stored SBOM, absent when none was generated.
	SBOMURL string `json:"sbom_url,omitempty"`
	// Soak is set only when a minimum healthy time is configured.
	Soak *PromoteSoak `json:"soak,omitempty"`
}

const promotePreviewNote = "The diff lists env key names only, never values. Domains, ports, node placement, volumes and secret values are the target app's own and are left untouched; env changes apply only when include_env is set."

// promotePreviewUnsnapshottedFields is its own list, distinct from
// deploy_compare.go's unsnapshottedDeployFields: that one means "not
// captured per deploy attempt," this one means "not part of what a
// promotion changes at all" (see promotePreviewNote), a different reason
// that happens to name an overlapping but not identical set of fields.
var promotePreviewUnsnapshottedFields = []string{
	"env", "port", "host_port", "domains", "resources", "health",
	"replicas", "strategy", "volumes", "labels",
}

// handlePromotePreview handles
// GET /api/v1/apps/{name}/promote/preview?to={environmentId}&target={appName}.
// See resolvePromotion for how the target app is found or validated.
func (rt *Router) handlePromotePreview(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	res, ok := rt.resolvePromotion(w, r, name, r.URL.Query().Get("to"), r.URL.Query().Get("target"))
	if !ok {
		return
	}
	out := toPromotePreviewResource(res)
	out.Diff = buildPromoteDiff(res.source, res.target)
	out.NeedsConfirmation = promoteNeedsConfirmation(res.env, false)
	blockers, err := rt.promoteBlockers(r.Context(), res.source)
	if err != nil {
		rt.internalError(w, "api: promote preview: check source failed", err, slog.String("name", name))
		return
	}
	out.Vulnerabilities = rt.promoteVulnReport(r.Context(), res.source.Name, promoteImageRef(res.source), res.env.Protected)
	out.SBOMURL = rt.promoteSBOMURL(r.Context(), res.source.Name, promoteImageRef(res.source))
	if out.Vulnerabilities != nil && out.Vulnerabilities.Blocked {
		blockers = append(blockers, out.Vulnerabilities.Reason)
	}
	out.Blockers = blockers
	if out.Soak, err = rt.promoteSoak(r.Context(), res.source.Name); err != nil {
		rt.internalError(w, "api: promote preview: check soak failed", err, slog.String("name", name))
		return
	}
	out.Frozen, out.FreezeReason = rt.freezeStatus(r.Context(), res.target.Name)
	if out.Blockers == nil {
		out.Blockers = []string{}
	}
	writeJSON(w, http.StatusOK, out)
}

func toPromotePreviewResource(res promoteResolution) promotePreviewResource {
	var changes []deployCompareField
	if res.source.Image != res.target.Image {
		changes = append(changes, deployCompareField{Field: "image", From: res.target.Image, To: res.source.Image})
	}
	return promotePreviewResource{
		SourceApp:           res.source.Name,
		TargetApp:           res.target.Name,
		Environment:         toEnvironmentResource(res.env),
		From:                promotePreviewSide{AppName: res.source.Name, Image: res.source.Image, ImageDigest: appImageDigest(res.source)},
		To:                  promotePreviewSide{AppName: res.target.Name, Image: res.target.Image, ImageDigest: appImageDigest(res.target)},
		Changes:             changes,
		UnsnapshottedFields: promotePreviewUnsnapshottedFields,
		Note:                promotePreviewNote,
	}
}

type promoteTriggerRequest struct {
	To      string `json:"to"`
	Target  string `json:"target,omitempty"`
	Confirm bool   `json:"confirm,omitempty"`
	// IncludeEnv also applies the diff's added and removed plain env keys.
	IncludeEnv bool `json:"include_env,omitempty"`
	// Force promotes even when the source is unhealthy or its last deploy failed.
	Force bool `json:"force,omitempty"`
	// OverrideSoak promotes before the minimum healthy time passed; it is audited.
	OverrideSoak bool `json:"override_soak,omitempty"`
	// ReleaseID promotes this release of the source app instead of its bound one.
	ReleaseID string `json:"release_id,omitempty"`
	// RunAt (RFC 3339) schedules the promotion of the release picked now instead of running it.
	RunAt string `json:"run_at,omitempty"`
	freezeOverride
}

// handlePromoteApp handles POST /api/v1/apps/{name}/promote: points the
// resolved target app's image at name's current image and redeploys it
// through the exact same setDesiredImage/recordInstantDeployAttempt path
// a plain trigger or rollback uses (deploys.go), rather than a separate
// promotion-specific reconciliation mechanism. Promoting into a protected
// environment requires confirm: true just to be accepted at all, the
// same gate handleTriggerDeploy enforces (environments.go's
// environmentNeedsConfirmation); once accepted it becomes a pending
// deploy_approvals row exactly like a protected deploy does
// (deploy_approvals.go), not an immediate promotion.
func (rt *Router) handlePromoteApp(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	var req promoteTriggerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	sched, ok := rt.promotionScheduleFor(w, r, req.RunAt, req.Force || req.OverrideSoak || req.Override)
	if !ok {
		return
	}
	res, ok := rt.resolvePromotion(w, r, name, req.To, req.Target)
	if !ok {
		return
	}

	if !req.Force {
		blockers, err := rt.promoteBlockers(r.Context(), res.source)
		if err != nil {
			rt.internalError(w, "api: promote app: check source failed", err, slog.String("name", name))
			return
		}
		blockers = append(blockers, rt.promoteVulnBlockers(r.Context(), res.source.Name, promoteImageRef(res.source), res.env.Protected)...)
		if len(blockers) > 0 {
			hint := "; set force: true to promote anyway"
			if sched != nil {
				hint = ""
			}
			writeError(w, http.StatusConflict, strings.Join(blockers, "; ")+hint)
			return
		}
	}
	soak, err := rt.promoteSoak(r.Context(), res.source.Name)
	if err != nil {
		rt.internalError(w, "api: promote app: check soak failed", err, slog.String("name", name))
		return
	}
	soakUnmet := soak != nil && soak.RemainingSeconds > 0
	// A scheduled promotion measures the healthy time when it runs.
	if soakUnmet && !req.OverrideSoak && sched == nil {
		writePromoteSoakRefusal(w, res.source.Name, *soak)
		return
	}
	rel := rt.promotionRelease(r.Context(), res.source)
	if !rt.authorizeRefs(w, r, AbilityDeploy, notFoundAs(http.StatusForbidden, "your account lacks the required ability on the target app (needs "+AbilityDeploy+")"), appRef(res.target.Name)) {
		return
	}
	if rt.refuseBindMountRun(w, r, res.target.BindMounts, true) {
		return
	}
	if req.ReleaseID != "" {
		if rel, ok = rt.requestedRelease(w, r, res.source.Name, req.ReleaseID); !ok {
			return
		}
	}
	sigRef := promoteImageRef(res.source)
	if rel != nil {
		sigRef = rel.ImageRef
	}
	if status, msg := rt.enforceImageSignatureFor(r.Context(), res.target.Name, sigRef); status != 0 {
		writeError(w, status, msg)
		return
	}
	if promoteNeedsConfirmation(res.env, req.Confirm) {
		writeEnvironmentConfirmationRequired(w, res.env)
		return
	}
	if sched != nil {
		rt.schedulePromotion(w, r, *sched, res, rel, req.IncludeEnv)
		return
	}
	freezeNote, ok := rt.freezeGate(w, r, res.target.Name, req.freezeOverride)
	if !ok {
		return
	}
	gateTarget := envContractTarget(&res.target)
	if req.IncludeEnv {
		applyPromoteEnv(gateTarget, res.source, buildPromoteDiff(res.source, res.target))
	}
	contractDone, ok := rt.envContractDeployGuard(w, r, gateTarget, true)
	if !ok {
		return
	}
	if rt.deployNeedsApproval(r.Context(), res.env) {
		snapshot, err := rt.promoteEnvSnapshot(r.Context(), res.source, res.target, req.IncludeEnv)
		if err != nil {
			rt.internalError(w, "api: promote app: snapshot env failed", err, slog.String("name", name))
			return
		}
		pinned, releaseID := rt.promotionHoldImage(r.Context(), res.source, rel)
		approval, ok := rt.requestDeployApproval(w, r, res.env, res.target.Name, res.source.Name, store.DeployApprovalActionPromote, pinned, deployApprovalOptions{includeEnv: req.IncludeEnv, promoteEnv: snapshot, freezeOverride: freezeNote, releaseID: releaseID})
		if !ok {
			return
		}
		if soakUnmet {
			rt.auditPromoteSoakOverride(r, res.source.Name, res.target.Name, *soak)
		}
		contractDone()
		writeJSON(w, http.StatusAccepted, deployTriggerResult{PendingApproval: &approval})
		return
	}

	image := promoteImageRef(res.source)
	if rel != nil {
		image = rel.ImageRef
	}
	updated, err := rt.applyPromotion(r.Context(), res, rel, image, req.IncludeEnv, rt.actorLabel(r))
	if err != nil {
		var full *nodeFullError
		switch {
		case errors.As(err, &full):
			writeNodeFull(w, full.reason)
		case errors.Is(err, deploy.ErrGateRefused):
			writeError(w, http.StatusConflict, err.Error())
		case errors.Is(err, errPromoteImageGone):
			writeError(w, http.StatusGone, "image "+image+" is no longer in its registry; rebuild or promote another release")
		case errors.Is(err, store.ErrDesiredImageRefused):
			writeError(w, http.StatusForbidden, imageRefusedMessage)
		case errors.Is(err, deploy.ErrSnapshotRequired), errors.Is(err, deploy.ErrReleaseChanged):
			rt.writeSnapshotError(w, err, res.target.Name)
		default:
			rt.internalError(w, "api: promote app failed", err, slog.String("source", name), slog.String("target", res.target.Name))
		}
		return
	}

	rt.recordPromoteAudit(r.Context(), r, res.source.Name, res.target.Name)
	rt.recordPromotion(r.Context(), r, res.env.ProjectID, res.source.EnvironmentID, res.env.ID, "", []store.PromotionApp{promotionApp(res.source, res.target, updated, promotionResultPromoted)})
	if soakUnmet {
		rt.auditPromoteSoakOverride(r, res.source.Name, res.target.Name, *soak)
	}

	rt.nudgeReconciler()
	contractDone()
	res2 := toAppResource(updated)
	writeJSON(w, http.StatusAccepted, deployTriggerResult{appResource: &res2})
}

var errPromoteImageGone = errors.New("api: promoted image is no longer in its registry")

// promotionHoldImage is the image and release an approval hold pins.
func (rt *Router) promotionHoldImage(ctx context.Context, source store.DesiredService, rel *store.Release) (string, string) {
	if rel != nil {
		return rel.ImageRef, rel.ID
	}
	return rt.promotionPinnedImage(ctx, source), ""
}

// applyPromotion moves image onto the unprotected target; shared by the
// manual handler and the auto-promote sweep, which gate it first.
func (rt *Router) applyPromotion(ctx context.Context, res promoteResolution, rel *store.Release, image string, includeEnv bool, by string) (store.DesiredService, error) {
	target := res.target
	// Asked before anything is retargeted; an approved promotion is caught in promoteImage.
	if err := rt.blockNodeDeploy(ctx, target, image, store.DeployAttemptSourcePromote); err != nil {
		return store.DesiredService{}, err
	}
	var added []string
	if includeEnv {
		d := buildPromoteDiff(res.source, res.target)
		applyPromoteEnv(&target, res.source, d)
		added = d.EnvAdded
	}
	// Same registry check the approval path runs; inconclusive checks pass.
	if rt.verifyPromotionDigest(ctx, image) != nil {
		return store.DesiredService{}, errPromoteImageGone
	}
	if err := rt.protectPromotedEnv(ctx, res.source.Name, target.Name, added, nil); err != nil {
		return store.DesiredService{}, err
	}
	undo := func() {}
	if rel != nil {
		var err error
		if undo, err = rt.retargetBinding(ctx, target, rel.ID, bindingReasonPromote, by, ""); err != nil {
			return store.DesiredService{}, fmt.Errorf("retarget binding: %w", err)
		}
	}
	updated, err := rt.promoteImage(ctx, target, image)
	if err != nil {
		undo()
		return store.DesiredService{}, err
	}
	return updated, nil
}

// Stable refusal codes the dashboard translates; the message stays for API and CLI callers.
const (
	codePromoteNoNextEnvironment = "promote_no_next_environment"
	codePromoteNoTargetApp       = "promote_no_target_app"
	codePromoteMultipleTargets   = "promote_multiple_targets"
	// Shared with auto-promote, whose dashboard card already translates it.
	codePromoteTargetEnvironment = "auto_promote_target_wrong_environment"
)

type promoteRefusal struct {
	Error       string `json:"error"`
	Code        string `json:"code"`
	Message     string `json:"message"`
	Environment string `json:"environment,omitempty"`
}

func writePromoteRefusal(w http.ResponseWriter, status int, code, environment, msg string) {
	writeJSON(w, status, promoteRefusal{Error: msg, Code: code, Message: msg, Environment: environment})
}

// promoteResolution is what resolvePromotion found: the source app, the
// environment being promoted into, and the target app within it.
type promoteResolution struct {
	source store.DesiredService
	target store.DesiredService
	env    store.Environment
}

// resolvePromotion loads sourceName, validates envID, and finds the app
// to promote into: targetName if given, or the sole app in envID tagged
// with it otherwise. Promotion is scoped to one project (repo-plan
// section 5's own scope note for this feature): apps here have no
// declared 1:1 relationship across environments (an app is independently
// named and only optionally tagged with a project/environment), so
// "same project, sibling environment" is the actual constraint enforced,
// not "the same logical app in another environment". Writes the
// 400/404/500 response itself (ok=false) on failure, the same shape
// loadDeployCompareSide already establishes for a two-call-site handler
// pair (preview, trigger).
func (rt *Router) resolvePromotion(w http.ResponseWriter, r *http.Request, sourceName, envID, targetName string) (promoteResolution, bool) {
	source, err := rt.apps.GetDesiredService(r.Context(), sourceName)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return promoteResolution{}, false
	}
	if err != nil {
		rt.internalError(w, "api: resolve promotion: load source failed", err, slog.String("name", sourceName))
		return promoteResolution{}, false
	}

	if envID == "" {
		writeError(w, http.StatusBadRequest, "to is required")
		return promoteResolution{}, false
	}
	if envID == promoteNextEnvironment {
		next, msg := rt.nextEnvironment(r.Context(), *source)
		if next == "" {
			if msg == "" {
				rt.internalError(w, "api: resolve promotion: list environments failed", errors.New("list failed"), slog.String("name", sourceName))
				return promoteResolution{}, false
			}
			writePromoteRefusal(w, http.StatusBadRequest, codePromoteNoNextEnvironment, "", msg)
			return promoteResolution{}, false
		}
		envID = next
	}
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusBadRequest, "unknown environment: "+envID), environmentRef(envID)) {
		return promoteResolution{}, false
	}
	env, err := rt.environments.GetEnvironment(r.Context(), envID)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		writeError(w, http.StatusBadRequest, "unknown environment: "+envID)
		return promoteResolution{}, false
	}
	if err != nil {
		rt.internalError(w, "api: resolve promotion: load environment failed", err, slog.String("environment_id", envID))
		return promoteResolution{}, false
	}

	sourceProject, err := rt.appProject(r.Context(), *source)
	if err != nil {
		rt.internalError(w, "api: resolve promotion: load source project failed", err, slog.String("name", sourceName))
		return promoteResolution{}, false
	}
	if sourceProject == "" || sourceProject != env.ProjectID {
		writeError(w, http.StatusBadRequest, "app "+sourceName+" is not in the same project as environment "+envID+"; promotion only moves an image within one project. Move the app into that project, or pick an environment of the app's own project")
		return promoteResolution{}, false
	}

	if targetName != "" {
		if targetName == sourceName {
			writeError(w, http.StatusBadRequest, "target app must be different from the source app")
			return promoteResolution{}, false
		}
		if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "target app not found: "+targetName), appRef(targetName)) {
			return promoteResolution{}, false
		}
		target, err := rt.apps.GetDesiredService(r.Context(), targetName)
		if errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusNotFound, "target app not found: "+targetName)
			return promoteResolution{}, false
		}
		if err != nil {
			rt.internalError(w, "api: resolve promotion: load target failed", err, slog.String("name", targetName))
			return promoteResolution{}, false
		}
		targetProject, err := rt.appProject(r.Context(), *target)
		if err != nil {
			rt.internalError(w, "api: resolve promotion: load target project failed", err, slog.String("name", targetName))
			return promoteResolution{}, false
		}
		if targetProject != env.ProjectID {
			writeError(w, http.StatusBadRequest, "target app "+targetName+" is not in the same project as environment "+envID)
			return promoteResolution{}, false
		}
		if target.EnvironmentID != "" && target.EnvironmentID != env.ID {
			writePromoteRefusal(w, http.StatusConflict, codePromoteTargetEnvironment, env.Name, "target app "+targetName+" is in a different environment than "+env.Name+"; pick its own environment or another target app")
			return promoteResolution{}, false
		}
		return promoteResolution{source: *source, target: *target, env: env}, true
	}

	candidates, err := rt.findPromotionCandidates(r.Context(), sourceName, env)
	if err == nil {
		candidates, err = rt.authorizeReadableServices(r, candidates)
	}
	if err != nil {
		rt.internalError(w, "api: resolve promotion: list candidates failed", err, slog.String("environment_id", envID))
		return promoteResolution{}, false
	}
	switch len(candidates) {
	case 0:
		writePromoteRefusal(w, http.StatusNotFound, codePromoteNoTargetApp, env.Name, "no app tagged with environment "+env.Name+" found in this project; name a target app")
		return promoteResolution{}, false
	case 1:
		return promoteResolution{source: *source, target: candidates[0], env: env}, true
	default:
		names := make([]string, len(candidates))
		for i, c := range candidates {
			names[i] = c.Name
		}
		writePromoteRefusal(w, http.StatusBadRequest, codePromoteMultipleTargets, env.Name, "multiple apps tagged with environment "+env.Name+" in this project ("+strings.Join(names, ", ")+"); name a target app")
		return promoteResolution{}, false
	}
}

// findPromotionCandidates lists every app tagged with env's project and
// ID, excluding sourceName itself: the auto-discovery path resolvePromotion
// falls back to when no explicit target is given. There is deliberately
// no server-side filtered listing endpoint for this (projects.go's own
// doc comment on why project_id filtering stays client-side); filtering
// the full ListDesiredServices result in-memory here is the same
// judgment call, just server-side because both preview and trigger need
// it before responding, not for a UI list render.
func (rt *Router) findPromotionCandidates(ctx context.Context, sourceName string, env store.Environment) ([]store.DesiredService, error) {
	all, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, err
	}
	var out []store.DesiredService
	for _, s := range all {
		if s.Name == sourceName {
			continue
		}
		// An app tagged with env but given no project belongs to env's project.
		if (s.ProjectID == env.ProjectID || s.ProjectID == "") && s.EnvironmentID == env.ID {
			out = append(out, s)
		}
	}
	return out, nil
}
