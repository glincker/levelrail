package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/scheduledeploy"
	"github.com/glincker/levelrail/internal/store"
)

const (
	defaultScheduledDeployListLimit = 50
	maxScheduledDeployListLimit     = 200

	// AppEventScheduledDeploy marks a scheduled deploy being created, canceled, skipped or missed.
	appEventScheduledDeploy = "scheduled_deploy"

	errCodeScheduleTargetRequired = "schedule_target_required"
	msgScheduledDeployChanged     = "this scheduled deploy changed since you opened it, reload it and try again"
	msgScheduledDeployLocked      = "this deploy needs two-person approval, so its image or ref cannot be changed and nobody else can take it over: cancel it and schedule it again"
)

// ScheduledDeployStore is the store surface the scheduled deploy handlers need.
// *store.DB satisfies it.
type ScheduledDeployStore interface {
	CreateScheduledDeploy(ctx context.Context, d store.ScheduledDeploy) (store.ScheduledDeploy, error)
	GetScheduledDeploy(ctx context.Context, serviceName, id string) (*store.ScheduledDeploy, error)
	ListScheduledDeploys(ctx context.Context, serviceName string, statuses []string, limit int) ([]store.ScheduledDeploy, error)
	CancelScheduledDeploy(ctx context.Context, serviceName, id string, at time.Time) (*store.ScheduledDeploy, error)
	UpdateScheduledDeploy(ctx context.Context, serviceName, id string, e store.ScheduledDeployEdit, at time.Time) (*store.ScheduledDeploy, error)
}

type scheduledDeployResource struct {
	ID          string     `json:"id"`
	ServiceName string     `json:"service_name"`
	Kind        string     `json:"kind"`
	Image       string     `json:"image,omitempty"`
	Ref         string     `json:"ref,omitempty"`
	RunAt       time.Time  `json:"run_at"`
	Status      string     `json:"status"`
	Reason      string     `json:"reason,omitempty"`
	ApprovalID  string     `json:"approval_id,omitempty"`
	CreatedBy   string     `json:"created_by,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
	// SourceApp, EnvironmentID, ReleaseID, IncludeEnv and BatchID are set for a scheduled promotion.
	SourceApp     string `json:"source_app,omitempty"`
	EnvironmentID string `json:"environment_id,omitempty"`
	ReleaseID     string `json:"release_id,omitempty"`
	IncludeEnv    bool   `json:"include_env,omitempty"`
	BatchID       string `json:"batch_id,omitempty"`
	// Warning is set on a save whose image its registry could not confirm.
	Warning string `json:"warning,omitempty"`
}

func toScheduledDeployResource(d store.ScheduledDeploy) scheduledDeployResource {
	return scheduledDeployResource{
		ID: d.ID, ServiceName: d.ServiceName, Kind: d.Kind, Image: d.Image, Ref: d.Ref, RunAt: d.RunAt,
		Status: d.Status, Reason: d.Reason, ApprovalID: d.ApprovalID, CreatedBy: d.CreatedByName,
		CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt, FinishedAt: d.FinishedAt,
		SourceApp: d.SourceApp, EnvironmentID: d.EnvironmentID, ReleaseID: d.ReleaseID, IncludeEnv: d.IncludeEnv, BatchID: d.BatchID,
	}
}

type createScheduledDeployRequest struct {
	RunAt string `json:"run_at"`
	Image string `json:"image"`
	Ref   string `json:"ref"`
}

// handleCreateScheduledDeploy handles POST /api/v1/apps/{name}/scheduled-deploys:
// an image or git ref deploy that runs once at run_at.
func (rt *Router) handleCreateScheduledDeploy(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	existing, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: create scheduled deploy: load app failed", err, slog.String("name", name))
		return
	}
	var req createScheduledDeployRequest
	if !decodeReq(w, r, &req) {
		return
	}
	req.Image, req.Ref = strings.TrimSpace(req.Image), strings.TrimSpace(req.Ref)
	kind, ok := rt.scheduledDeployKind(w, r, name, req.Image, req.Ref)
	if !ok {
		return
	}
	if rt.refuseBindMountSchedule(w, r, *existing, req.Image, req.Ref) {
		return
	}
	d := store.ScheduledDeploy{ServiceName: name, Kind: kind, Image: req.Image, Ref: req.Ref}
	runAt, err := parseAppScheduleRunAt(req.RunAt, time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d.RunAt = runAt
	var warning string
	if req.Image != "" {
		if warning, ok = rt.admitDeployImage(w, r, *existing, req.Image); !ok {
			return
		}
	}
	var known bool
	if d.CreatedByType, d.CreatedBy, d.CreatedByName, known = rt.currentActor(r); !known {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	created, err := rt.scheduledDeploys.CreateScheduledDeploy(r.Context(), d)
	if err != nil {
		rt.internalError(w, "api: create scheduled deploy failed", err, slog.String("name", name))
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: appEventScheduledDeploy,
		Title: "Deploy scheduled for " + created.RunAt.Format(time.RFC3339), Detail: scheduledDeployTarget(created)})
	out := toScheduledDeployResource(created)
	out.Warning = warning
	writeJSON(w, http.StatusCreated, out)
}

func (rt *Router) refuseBindMountSchedule(w http.ResponseWriter, r *http.Request, svc store.DesiredService, image, ref string) bool {
	if ref != "" {
		return rt.refuseBindMountRef(w, r, svc.Name, ref)
	}
	return rt.refuseBindMountRun(w, r, svc.BindMounts, image != svc.Image)
}

// scheduledDeployKind validates a deploy target and writes the refusal itself.
func (rt *Router) scheduledDeployKind(w http.ResponseWriter, r *http.Request, name, image, ref string) (string, bool) {
	switch {
	case image != "" && ref != "":
		writeError(w, http.StatusBadRequest, "set exactly one of image or ref, not both")
	case image == "" && ref == "":
		writeError(w, http.StatusBadRequest, "one of image or ref is required")
	case image != "":
		if err := validateImageReference(image); err != nil {
			writeCodedError(w, http.StatusBadRequest, errCodeInvalidImageRef, "image: "+err.Error())
			return "", false
		}
		return store.ScheduledDeployKindImage, true
	default:
		if _, err := rt.gitSources.GetGitSource(r.Context(), name); errors.Is(err, store.ErrGitSourceNotFound) {
			writeError(w, http.StatusBadRequest, "this app has no connected git source; connect one via PUT /api/v1/apps/{name}/git-source before scheduling a ref deploy")
		} else if err != nil {
			rt.internalError(w, "api: scheduled deploy: load git source failed", err, slog.String("name", name))
		} else {
			return store.ScheduledDeployKindGit, true
		}
	}
	return "", false
}

type updateScheduledDeployRequest struct {
	RunAt string `json:"run_at,omitempty"`
	Image string `json:"image,omitempty"`
	Ref   string `json:"ref,omitempty"`
	// UpdatedAt is the version the caller edited; an edit of an older one is refused.
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// handleUpdateScheduledDeploy edits a pending, not yet due image or git deploy;
// omitted fields are kept.
func (rt *Router) handleUpdateScheduledDeploy(w http.ResponseWriter, r *http.Request) {
	name, id := r.PathValue("name"), r.PathValue("id")
	var req updateScheduledDeployRequest
	if !decodeReq(w, r, &req) {
		return
	}
	req.RunAt, req.Image, req.Ref = strings.TrimSpace(req.RunAt), strings.TrimSpace(req.Image), strings.TrimSpace(req.Ref)
	if req.RunAt == "" && req.Image == "" && req.Ref == "" {
		writeError(w, http.StatusBadRequest, "set at least one of run_at, image or ref")
		return
	}
	cur, err := rt.scheduledDeploys.GetScheduledDeploy(r.Context(), name, id)
	if errors.Is(err, store.ErrScheduledDeployNotFound) {
		writeError(w, http.StatusNotFound, "scheduled deploy not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: update scheduled deploy: load failed", err, slog.String("name", name))
		return
	}
	if cur.Kind == store.ScheduledDeployKindPromote {
		writeError(w, http.StatusConflict, "a scheduled promotion cannot be edited; cancel it and schedule it again")
		return
	}
	if req.UpdatedAt != nil && !req.UpdatedAt.Equal(cur.UpdatedAt) {
		writeError(w, http.StatusConflict, msgScheduledDeployChanged)
		return
	}
	e := store.ScheduledDeployEdit{Seen: cur.UpdatedAt, Image: req.Image, Ref: req.Ref}
	if req.Image != "" || req.Ref != "" {
		var ok bool
		if e.Kind, ok = rt.scheduledDeployKind(w, r, name, req.Image, req.Ref); !ok {
			return
		}
	}
	if req.RunAt != "" {
		if e.RunAt, err = parseAppScheduleRunAt(req.RunAt, time.Now()); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	var warning string
	if e.Kind != "" {
		existing, err := rt.apps.GetDesiredService(r.Context(), name)
		if err != nil {
			rt.internalError(w, "api: update scheduled deploy: load app failed", err, slog.String("name", name))
			return
		}
		if rt.refuseBindMountSchedule(w, r, *existing, req.Image, req.Ref) {
			return
		}
		if req.Image != "" && req.Image != cur.Image {
			var ok bool
			if warning, ok = rt.admitDeployImage(w, r, *existing, req.Image); !ok {
				return
			}
		}
	}
	// The run time permission check must apply to whoever last changed the deploy.
	var known bool
	if e.CreatedByType, e.CreatedBy, e.CreatedByName, known = rt.currentActor(r); !known {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	// An approval covers one target from one requester; a time change by that requester keeps both.
	otherRequester := e.CreatedByType != cur.CreatedByType || e.CreatedBy != cur.CreatedBy
	if otherRequester || (req.Image != "" && req.Image != cur.Image) || (req.Ref != "" && req.Ref != cur.Ref) {
		held, err := rt.scheduledDeployHeld(r.Context(), name)
		if err != nil {
			rt.internalError(w, "api: update scheduled deploy: approval check failed", err, slog.String("name", name))
			return
		}
		if held {
			writeError(w, http.StatusConflict, msgScheduledDeployLocked)
			return
		}
	}
	// The editor answers for what runs, so a new requester has to name the target, not only a time.
	if e.Kind == "" && otherRequester {
		writeCodedError(w, http.StatusConflict, errCodeScheduleTargetRequired, "someone else scheduled this deploy: send its image or ref together with the new time to take it over")
		return
	}
	d, err := rt.scheduledDeploys.UpdateScheduledDeploy(r.Context(), name, id, e, time.Now())
	switch {
	case errors.Is(err, store.ErrScheduledDeployNotFound):
		writeError(w, http.StatusNotFound, "scheduled deploy not found")
		return
	case errors.Is(err, store.ErrScheduledDeployNotPending):
		writeError(w, http.StatusConflict, "only a pending scheduled deploy that is not yet due can be edited")
		return
	case errors.Is(err, store.ErrScheduledDeployChanged):
		writeError(w, http.StatusConflict, msgScheduledDeployChanged)
		return
	case err != nil:
		rt.internalError(w, "api: update scheduled deploy failed", err, slog.String("name", name))
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: appEventScheduledDeploy,
		Title: "Scheduled deploy changed, runs " + d.RunAt.Format(time.RFC3339), Detail: scheduledDeployChange(*cur, *d)})
	out := rt.visibleScheduledDeploy(r, *d)
	out.Warning = warning
	writeJSON(w, http.StatusOK, out)
}

// scheduledDeployChange names the new target and what the edit replaced.
func scheduledDeployChange(old, now store.ScheduledDeploy) string {
	return fmt.Sprintf("%s (was %s at %s, scheduled by %s)", scheduledDeployTarget(now),
		scheduledDeployTarget(old), old.RunAt.Format(time.RFC3339), cmp.Or(old.CreatedByName, "unknown"))
}

func scheduledDeployTarget(d store.ScheduledDeploy) string {
	switch d.Kind {
	case store.ScheduledDeployKindImage:
		return "image " + d.Image
	case store.ScheduledDeployKindPromote:
		return "promotion of " + d.Image
	}
	return "git ref " + d.Ref
}

// handleListScheduledDeploys handles GET /api/v1/apps/{name}/scheduled-deploys?status=&limit=.
func (rt *Router) handleListScheduledDeploys(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	limit := defaultScheduledDeployListLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		limit = min(n, maxScheduledDeployListLimit)
	}
	var statuses []string
	if raw := r.URL.Query().Get("status"); raw != "" {
		statuses = strings.Split(raw, ",")
	}
	rows, err := rt.scheduledDeploys.ListScheduledDeploys(r.Context(), name, statuses, limit)
	if err != nil {
		rt.internalError(w, "api: list scheduled deploys failed", err, slog.String("name", name))
		return
	}
	out := make([]scheduledDeployResource, 0, len(rows))
	for _, d := range rows {
		out = append(out, rt.visibleScheduledDeploy(r, d))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetScheduledDeploy handles GET /api/v1/apps/{name}/scheduled-deploys/{id}.
func (rt *Router) handleGetScheduledDeploy(w http.ResponseWriter, r *http.Request) {
	d, err := rt.scheduledDeploys.GetScheduledDeploy(r.Context(), r.PathValue("name"), r.PathValue("id"))
	if errors.Is(err, store.ErrScheduledDeployNotFound) {
		writeError(w, http.StatusNotFound, "scheduled deploy not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get scheduled deploy failed", err)
		return
	}
	writeJSON(w, http.StatusOK, rt.visibleScheduledDeploy(r, *d))
}

// handleCancelScheduledDeploy handles DELETE /api/v1/apps/{name}/scheduled-deploys/{id}.
// Only a pending one can be canceled; anything else is 409.
func (rt *Router) handleCancelScheduledDeploy(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	d, err := rt.scheduledDeploys.CancelScheduledDeploy(r.Context(), name, r.PathValue("id"), time.Now())
	switch {
	case errors.Is(err, store.ErrScheduledDeployNotFound):
		writeError(w, http.StatusNotFound, "scheduled deploy not found")
		return
	case errors.Is(err, store.ErrScheduledDeployNotPending):
		writeError(w, http.StatusConflict, "only a pending scheduled deploy can be canceled")
		return
	case err != nil:
		rt.internalError(w, "api: cancel scheduled deploy failed", err, slog.String("name", name))
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: appEventScheduledDeploy,
		Title: "Scheduled deploy canceled", Detail: scheduledDeployTarget(*d)})
	writeJSON(w, http.StatusOK, rt.visibleScheduledDeploy(r, *d))
}

// ExecuteScheduledDeploy runs a due scheduled deploy through the same gates a
// manual deploy uses (policy, signature, running-deploy guard, protected
// environment approval). The freeze gate ran in the scanner before this.
func (rt *Router) ExecuteScheduledDeploy(ctx context.Context, d store.ScheduledDeploy) (scheduledeploy.Outcome, error) {
	existing, err := rt.apps.GetDesiredService(ctx, d.ServiceName)
	if errors.Is(err, store.ErrServiceNotFound) {
		return scheduledeploy.Outcome{}, errors.New("app no longer exists")
	}
	if err != nil {
		return scheduledeploy.Outcome{}, fmt.Errorf("load app: %w", err)
	}
	if rt.hasRunningDeployAttempt(ctx, d.ServiceName) {
		return scheduledeploy.Outcome{}, scheduledeploy.ErrBusy
	}
	if d.Kind == store.ScheduledDeployKindPromote {
		return rt.executeScheduledPromotion(ctx, d, *existing)
	}
	if d.CreatedByType == "" || d.CreatedBy == "" {
		return scheduledeploy.Outcome{}, errors.New("who scheduled this deploy is not recorded; schedule it again")
	}
	allowed, err := rt.requesterMayStillDeploy(ctx, d.ServiceName, d.CreatedByType, d.CreatedBy, true, false)
	if err != nil {
		return scheduledeploy.Outcome{}, fmt.Errorf("check requester access: %w", err)
	}
	if !allowed {
		return scheduledeploy.Outcome{}, errors.New(requesterLostDeployReason)
	}
	// Checked again here: a row can predate the gate, or the app's host mounts.
	var mounts []store.ServiceBindMount
	if d.Kind == store.ScheduledDeployKindGit {
		if mounts, err = rt.refBindMounts(ctx, d.ServiceName, d.Ref); err != nil {
			return scheduledeploy.Outcome{}, err
		}
	} else if d.Image != existing.Image {
		mounts = existing.BindMounts
	}
	if msg, err := rt.bindMountRequesterRefusal(withAgentRoute(ctx, deployRoutePattern), mounts, d.ServiceName, d.CreatedByType, d.CreatedBy); err != nil {
		return scheduledeploy.Outcome{}, err
	} else if msg != "" {
		return scheduledeploy.Outcome{}, errors.New(msg)
	}
	env, protected, err := rt.scheduledDeployEnvironment(ctx, *existing)
	if err != nil {
		return scheduledeploy.Outcome{}, err
	}
	if d.Kind == store.ScheduledDeployKindGit {
		if protected {
			return scheduledeploy.Outcome{}, errors.New("protected environments need an image deploy so it can go through approval")
		}
		msg, err := rt.triggerGitDeploy(ctx, d.ServiceName, d.Ref, store.DeployAttemptSourceSchedule)
		return scheduledeploy.Outcome{Message: msg}, err
	}

	candidate := *existing
	candidate.Image = d.Image
	if msg, perr := rt.deployPolicyRefusal(ctx, candidate); perr != nil {
		return scheduledeploy.Outcome{}, perr
	} else if msg != "" {
		return scheduledeploy.Outcome{}, errors.New(msg)
	}
	if status, msg := rt.enforceImageSignatureFor(ctx, d.ServiceName, d.Image); status != 0 {
		return scheduledeploy.Outcome{}, errors.New(msg)
	}
	if protected {
		id, err := rt.requestScheduledDeployApproval(ctx, env, d)
		return scheduledeploy.Outcome{ApprovalID: id}, err
	}
	// Checked at run time, not when scheduled: the contract may have changed in between.
	refusal, contractDone := rt.envContractDeployRefusal(ctx, existing, appEventActorSystem)
	if refusal != "" {
		return scheduledeploy.Outcome{}, errors.New(refusal)
	}
	if _, err := rt.executeConfirmedDeploy(ctx, *existing, d.Image, confirmedDeployOptions{source: store.DeployAttemptSourceSchedule, reason: "Scheduled deploy " + d.ID}); err != nil {
		return scheduledeploy.Outcome{}, err
	}
	contractDone()
	return scheduledeploy.Outcome{Message: "deployed " + d.Image}, nil
}

// deployPolicyRefusal is the first blocking deploy policy message for candidate, or "".
func (rt *Router) deployPolicyRefusal(ctx context.Context, candidate store.DesiredService) (string, error) {
	set, err := rt.effectivePolicy(ctx, candidate.ProjectID, candidate.EnvironmentID)
	if err != nil {
		return "", fmt.Errorf("load deploy policy: %w", err)
	}
	if blocking := policy.Blocking(rt.evaluatePolicy(ctx, candidate.Name, set, rt.subjectWithBackup(ctx, set, candidate))); len(blocking) > 0 {
		return "blocked by deploy policy: " + blocking[0].Message, nil
	}
	return "", nil
}

func (rt *Router) scheduledDeployEnvironment(ctx context.Context, svc store.DesiredService) (store.Environment, bool, error) {
	if svc.EnvironmentID == "" {
		return store.Environment{}, false, nil
	}
	env, err := rt.environments.GetEnvironment(ctx, svc.EnvironmentID)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		return store.Environment{}, false, nil
	}
	if err != nil {
		return store.Environment{}, false, fmt.Errorf("load environment: %w", err)
	}
	return env, rt.deployNeedsApproval(ctx, env), nil
}

// scheduledDeployHeld reports whether the app's deploys wait for approval; an unreadable answer is an error.
func (rt *Router) scheduledDeployHeld(ctx context.Context, app string) (bool, error) {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return false, fmt.Errorf("load app: %w", err)
	}
	if svc.EnvironmentID == "" {
		return false, nil
	}
	env, err := rt.environments.GetEnvironment(ctx, svc.EnvironmentID)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load environment: %w", err)
	}
	return DeployNeedsApproval(ctx, rt.runtimeSettings, env)
}

// requestScheduledDeployApproval files a pending approval attributed to whoever scheduled the deploy.
func (rt *Router) requestScheduledDeployApproval(ctx context.Context, env store.Environment, d store.ScheduledDeploy) (string, error) {
	id, err := store.NewDeployApprovalID()
	if err != nil {
		return "", err
	}
	target, err := rt.approvalTarget(ctx, store.DeployApprovalActionDeploy, d.ServiceName)
	if err != nil {
		return "", fmt.Errorf("identify target: %w", err)
	}
	now := time.Now().UTC()
	a := store.DeployApproval{
		HeldState: target,
		ID:        id, ServiceName: d.ServiceName, EnvironmentID: env.ID, Action: store.DeployApprovalActionDeploy, Image: d.Image,
		Status:          store.DeployApprovalStatusPending,
		RequestedByType: d.CreatedByType, RequestedBy: d.CreatedBy, RequestedByName: d.CreatedByName,
		CreatedAt: store.FormatAuditTime(now), ExpiresAt: store.FormatAuditTime(now.Add(rt.effectiveDeployApprovalTTL())),
	}
	// Unresolved here means unrecorded; the decide path then looks it up strictly.
	if human, err := rt.approvalHuman(ctx, d.CreatedByType, d.CreatedBy); err == nil {
		a.RequesterUserID, a.RequesterRecorded = human, true
	}
	if err := rt.deployApprovals.SaveDeployApproval(ctx, a); err != nil {
		return "", fmt.Errorf("save deploy approval: %w", err)
	}
	rt.notifyApprovalRequested(ctx, a)
	return id, nil
}

// NotifyScheduledDeploy records a timeline event and sends a deploy-outcome
// notification when a scheduled deploy was missed, skipped or failed.
func (rt *Router) NotifyScheduledDeploy(ctx context.Context, d store.ScheduledDeploy, status, reason string) {
	if s := rt.appEvents(); s != nil {
		e := store.AppEvent{AppName: d.ServiceName, Kind: appEventScheduledDeploy, Actor: appEventActorSystem,
			Title: "Scheduled deploy " + strings.ReplaceAll(status, "_", " "), Detail: reason}
		if err := s.AddAppEvent(ctx, e); err != nil {
			rt.logger.Error("api: record scheduled deploy event failed", slog.String("error", err.Error()), slog.String("name", d.ServiceName))
		}
	}
	if rt.deployNotifier != nil {
		rt.deployNotifier.Dispatch(ctx, resourceIDForApp(d.ServiceName), alerting.DeployOutcome{
			AppName: d.ServiceName, Image: d.Image, Succeeded: false, Error: "scheduled deploy " + status + ": " + reason,
		})
	}
}
