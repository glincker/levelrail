package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/store"
)

// defaultDeployApprovalTTL is how long a pending deploy approval stays
// decidable before expireIfStale treats it as expired. Overridable via
// APP_DEPLOY_APPROVAL_TTL (cmd/levelrail/main.go, WithDeployApprovalTTL),
// the project's "no hardcoded thresholds" rule.
const defaultDeployApprovalTTL = 24 * time.Hour

func (rt *Router) effectiveDeployApprovalTTL() time.Duration {
	if rt.deployApprovalTTL > 0 {
		return rt.deployApprovalTTL
	}
	return defaultDeployApprovalTTL
}

// deployApprovalResource is the wire shape for a deploy approval.
type deployApprovalResource struct {
	ID                string `json:"id"`
	ServiceName       string `json:"service_name"`
	SourceServiceName string `json:"source_service_name,omitempty"`
	EnvironmentID     string `json:"environment_id"`
	Action            string `json:"action"`
	Image             string `json:"image"`
	Status            string `json:"status"`
	RequestedByType   string `json:"requested_by_type"`
	RequestedBy       string `json:"requested_by"`
	RequestedByName   string `json:"requested_by_name"`
	ApprovedByType    string `json:"approved_by_type,omitempty"`
	ApprovedBy        string `json:"approved_by,omitempty"`
	ApprovedByName    string `json:"approved_by_name,omitempty"`
	Reason            string `json:"reason,omitempty"`
	CreatedAt         string `json:"created_at"`
	ExpiresAt         string `json:"expires_at"`
	DecidedAt         string `json:"decided_at,omitempty"`
	FreezeOverride    string `json:"freeze_override,omitempty"`
	Pull              bool   `json:"pull,omitempty"`
	IncludeEnv        bool   `json:"include_env,omitempty"`
	// ApprovalsRequired and ApprovalsReceived show progress when the
	// environment needs more than one distinct approver; omitted otherwise.
	ApprovalsRequired int `json:"approvals_required,omitempty"`
	ApprovalsReceived int `json:"approvals_received,omitempty"`
	// HeldAgentID, HeldMethod and HeldPath show an approver which agent request a hold releases (never the body).
	HeldAgentID string `json:"held_agent_id,omitempty"`
	HeldMethod  string `json:"held_method,omitempty"`
	HeldPath    string `json:"held_path,omitempty"`
	// StateDigest identifies the app state an agent hold covers: a release after the app changed is plan_stale.
	StateDigest string `json:"state_digest,omitempty"`
	// CurrentStateDigest is that state now, on pending holds; approving must send it back as state_digest.
	CurrentStateDigest string `json:"current_state_digest,omitempty"`
	// AlsoRemoves lists what approving a parked app delete removes besides the app: webhook, alerts,
	// status, monitors or dns. Data volumes are always kept.
	AlsoRemoves []string `json:"also_removes,omitempty"`
	// Vulnerabilities is why the vulnerability gate held a promote for review.
	Vulnerabilities *promoteVuln `json:"vulnerabilities,omitempty"`
	// ComposePath and Profiles are what a held compose deploy releases; Profiles is set, maybe empty, only for one.
	// DeployedProfiles is what the last deploy enabled, while the approval is still open.
	ComposePath      string   `json:"compose_path,omitempty"`
	Profiles         []string `json:"profiles,omitzero"`
	DeployedProfiles []string `json:"deployed_profiles,omitzero"`
	// PortChoices are the port answers sent with a held compose deploy.
	PortChoices []string `json:"port_choices,omitempty"`
}

func toDeployApprovalResource(a store.DeployApproval) deployApprovalResource {
	// Only an agent hold asks the approver to echo the state back.
	var seen string
	if a.Action == store.DeployApprovalActionAgentHold {
		seen = heldStateDigest(a.HeldState)
	}
	return deployApprovalResource{
		ID: a.ID, ServiceName: a.ServiceName, SourceServiceName: a.SourceServiceName,
		EnvironmentID: a.EnvironmentID, Action: a.Action, Image: a.Image, Status: a.Status,
		RequestedByType: a.RequestedByType, RequestedBy: a.RequestedBy, RequestedByName: a.RequestedByName,
		ApprovedByType: a.ApprovedByType, ApprovedBy: a.ApprovedBy, ApprovedByName: a.ApprovedByName,
		Reason: a.Reason, CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt, DecidedAt: a.DecidedAt,
		FreezeOverride: a.FreezeOverride, Pull: a.Pull, IncludeEnv: a.IncludeEnv,
		HeldAgentID: a.HeldAgentID, HeldMethod: a.HeldMethod, HeldPath: a.HeldPath,
		StateDigest: seen,
		AlsoRemoves: approvalAlsoRemoves(a),
	}
}

// currentActor resolves r's authenticated principal as the same (type,
// id, name) triple requireAbilityDecided/recordAudit already resolve for
// every gated request: a session's user ID and DisplayName, or a bearer
// token's own ID and Name. deploy_approvals.go uses this to record who
// requested/decided an approval, and to compare "is the decider the
// same actor as the requester" against the identical
// PrincipalTypeUser/PrincipalTypeToken vocabulary iam_policy.go's own
// policies already key on.
func (rt *Router) currentActor(r *http.Request) (actorType, actorID, actorName string, ok bool) {
	if a, pushed := registryPushActorFrom(r.Context()); pushed {
		return actorTypeRegistryPush, a.app, "registry push (" + a.provider + ")", true
	}
	if userID, sessOK := rt.currentSessionUserID(r); sessOK {
		user, err := rt.auth.GetUserByID(r.Context(), userID)
		if err != nil {
			return "", "", "", false
		}
		return store.PrincipalTypeUser, userID, user.DisplayName, true
	}
	token, tokOK := bearerToken(r)
	if !tokOK {
		return "", "", "", false
	}
	rec, err := rt.lookupBearerToken(r.Context(), token)
	if err != nil {
		return "", "", "", false
	}
	return store.PrincipalTypeToken, rec.ID, rec.Name, true
}

type coRequesterStore interface {
	AddDeployApprovalCoRequesters(ctx context.Context, approvalID string, userIDs []string) error
	IsDeployApprovalCoRequester(ctx context.Context, approvalID, userID string) (bool, error)
}

// deployApprovalOptions are the request options an approval applies later.
type deployApprovalOptions struct {
	freezeOverride string
	pull           bool
	includeEnv     bool
	promoteEnv     string
	releaseID      string
	batchID        string
	// heldPath is the full request path of a parked delete that carries options, replayed on approval.
	heldPath string
	// coRequesters are users barred from deciding besides the requester.
	coRequesters []string
	// silent leaves notifyApprovalRequested to a caller that holds a lock while filing.
	silent bool
}

// requestDeployApproval creates and saves a pending deploy_approvals row
// gating action against env, writing its own 401/500 response and
// returning ok=false on failure, the same "writes its own failure
// response" contract requireEnvironmentConfirmation (environments.go)
// already established. Called by handleTriggerDeploy (deploys.go) and
// handlePromoteApp (promote.go) once each has already confirmed env is
// protected and the caller passed confirm: true.
func (rt *Router) requestDeployApproval(w http.ResponseWriter, r *http.Request, env store.Environment, serviceName, sourceServiceName, action, image string, opts deployApprovalOptions) (deployApprovalResource, bool) {
	actorType, actorID, actorName, ok := rt.currentActor(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return deployApprovalResource{}, false
	}
	a, err := rt.fileDeployApproval(r.Context(), actorType, actorID, actorName, env, serviceName, sourceServiceName, action, image, opts)
	if err != nil {
		rt.internalError(w, "api: request deploy approval failed", err, slog.String("service", serviceName))
		return deployApprovalResource{}, false
	}
	return toDeployApprovalResource(a), true
}

// fileDeployApproval saves and announces a pending approval for an explicit requester.
func (rt *Router) fileDeployApproval(ctx context.Context, actorType, actorID, actorName string, env store.Environment, serviceName, sourceServiceName, action, image string, opts deployApprovalOptions) (store.DeployApproval, error) {
	id, err := store.NewDeployApprovalID()
	if err != nil {
		return store.DeployApproval{}, fmt.Errorf("mint approval id: %w", err)
	}
	human, err := rt.approvalHuman(ctx, actorType, actorID)
	if err != nil {
		return store.DeployApproval{}, fmt.Errorf("resolve requester: %w", err)
	}
	target, err := rt.approvalTarget(ctx, action, serviceName)
	if err != nil {
		return store.DeployApproval{}, fmt.Errorf("identify target: %w", err)
	}
	now := time.Now().UTC()
	a := store.DeployApproval{
		HeldState:       target,
		RequesterUserID: human, RequesterRecorded: true,
		ID: id, ServiceName: serviceName, SourceServiceName: sourceServiceName,
		EnvironmentID: env.ID, Action: action, Image: image,
		Status:          store.DeployApprovalStatusPending,
		RequestedByType: actorType, RequestedBy: actorID, RequestedByName: actorName,
		CreatedAt:      store.FormatAuditTime(now),
		ExpiresAt:      store.FormatAuditTime(now.Add(rt.effectiveDeployApprovalTTL())),
		FreezeOverride: opts.freezeOverride, Pull: opts.pull, IncludeEnv: opts.includeEnv,
		PromoteEnv: opts.promoteEnv, ReleaseID: opts.releaseID, BatchID: opts.batchID,
		HeldPath: opts.heldPath,
	}
	// Barred people are saved first, so no approval exists without them.
	if err := rt.barFromApproval(ctx, id, opts.coRequesters); err != nil {
		return store.DeployApproval{}, err
	}
	if err := rt.deployApprovals.SaveDeployApproval(ctx, a); err != nil {
		return store.DeployApproval{}, fmt.Errorf("save approval: %w", err)
	}
	if !opts.silent {
		rt.notifyApprovalRequested(ctx, a)
	}
	return a, nil
}

// barFromApproval saves people who may not decide approval id besides its requester.
func (rt *Router) barFromApproval(ctx context.Context, id string, people []string) error {
	if len(people) == 0 {
		return nil
	}
	st, ok := rt.deployApprovals.(coRequesterStore)
	if !ok {
		return errors.New("this store cannot bar additional requesters")
	}
	if err := st.AddDeployApprovalCoRequesters(ctx, id, people); err != nil {
		return fmt.Errorf("save co-requesters: %w", err)
	}
	return nil
}

// barredKey is how a co-requester is stored: the user behind a principal, or type:id when there is none.
func barredKey(human, typ, id string) string {
	if human != "" {
		return human
	}
	return typ + ":" + id
}

// expireIfStale reports a's status as DeployApprovalStatusExpired,
// persisting that transition first, when a is still pending but past its
// ExpiresAt: the lazy sweep every read/decide path below runs before
// acting on a row, so "an expired request never proceeds" holds even
// between StartDeployApprovalExpirySweep's own ticks. Any other status is
// returned unchanged.
func (rt *Router) expireIfStale(ctx context.Context, a store.DeployApproval) store.DeployApproval {
	if a.Status != store.DeployApprovalStatusPending {
		return a
	}
	// ExpiresAt/CreatedAt are formatted with store.FormatAuditTime's fixed-
	// width RFC3339Nano layout, so comparing "now" formatted the same way
	// is a correct plain string comparison, the identical reasoning
	// AuditEntry's own before-cursor filter already relies on.
	now := store.FormatAuditTime(time.Now())
	if now < a.ExpiresAt {
		return a
	}
	ok, err := rt.deployApprovals.DecideDeployApproval(ctx, a.ID, store.DeployApprovalStatusExpired, "", "", "", "", now)
	if err != nil {
		rt.logger.Warn("api: expire deploy approval failed", slog.String("error", err.Error()), slog.String("id", a.ID))
		return a
	}
	if ok {
		a.Status = store.DeployApprovalStatusExpired
		a.DecidedAt = now
		rt.failAwaitingAttempt(ctx, a, "Approval expired")
		rt.announceApprovalOutcome(ctx, a)
	}
	return a
}

type deployApprovalListResponse struct {
	Approvals []deployApprovalResource `json:"approvals"`
}

// handleListDeployApprovals handles
// GET /api/v1/deploy-approvals?status=&service=: status defaults to
// "pending" (the queue an approver actually needs to see), pass
// status=all to see every decided request too.
func (rt *Router) handleListDeployApprovals(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status == "" {
		status = store.DeployApprovalStatusPending
	}
	if status == "all" {
		status = ""
	}
	service := r.URL.Query().Get("service")
	environment := r.URL.Query().Get("environment")

	approvals, err := rt.deployApprovals.ListDeployApprovals(r.Context(), status, service)
	if err != nil {
		rt.internalError(w, "api: list deploy approvals failed", err)
		return
	}
	canSee, err := rt.approvalVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: list deploy approvals: visibility", err)
		return
	}
	out := make([]deployApprovalResource, 0, len(approvals))
	for _, a := range approvals {
		if !canSee(a) || (environment != "" && a.EnvironmentID != environment) {
			continue
		}
		if status == store.DeployApprovalStatusPending {
			a = rt.expireIfStale(r.Context(), a)
			if a.Status != store.DeployApprovalStatusPending {
				continue
			}
		}
		out = append(out, rt.withCurrentState(r.Context(), a, rt.withApproverCounts(r.Context(), a)))
	}
	writeJSON(w, http.StatusOK, deployApprovalListResponse{Approvals: pageQueryDefault(w, r, out, ctxListMaxLimit(r.Context()))})
}

// handleGetDeployApproval handles GET /api/v1/deploy-approvals/{id}.
func (rt *Router) handleGetDeployApproval(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	a, err := rt.deployApprovals.GetDeployApproval(r.Context(), id)
	if errors.Is(err, store.ErrDeployApprovalNotFound) {
		writeError(w, http.StatusNotFound, "deploy approval not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get deploy approval failed", err, slog.String("id", id))
		return
	}
	a = rt.expireIfStale(r.Context(), a)
	writeJSON(w, http.StatusOK, rt.withCurrentState(r.Context(), a, rt.withApproverCounts(r.Context(), a)))
}

type rejectDeployApprovalRequest struct {
	Reason string       `json:"reason,omitempty"`
	StepUp *stepUpProof `json:"step_up,omitempty"`
}

// deployApprovalDecisionError is a stable, client-safe reason a
// decide-path couldn't proceed: distinct from a 500, this is always the
// caller's own request being invalid given the approval's current
// state, mirroring unknownRoleError/unknownAbilityError's own "name the
// specific problem" shape. status is the HTTP status an *http.Request
// caller maps it to (writeApprovalDecideError); the chat-interaction
// webhook handlers (chat_interactions.go) read only reason, since a
// Slack/Discord response has no HTTP-status-to-the-original-client
// semantics to preserve.
type deployApprovalDecisionError struct {
	status int
	reason string
}

func (e *deployApprovalDecisionError) Error() string { return e.reason }

// writeApprovalDecideError maps err to an HTTP response: a
// *deployApprovalDecisionError writes its own stable status/reason,
// anything else is an unexpected failure logged via internalError. The
// one error-to-response translation both handleApproveDeployApproval
// and handleRejectDeployApproval use for every error
// loadDecidableApprovalAs/applyAndDecideApproval/rejectApproval can
// return.
func (rt *Router) writeApprovalDecideError(w http.ResponseWriter, context, id string, err error) {
	var moved heldStateMovedError
	if errors.As(err, &moved) {
		writeCodedError(w, moved.decision.status, iac.CodePlanStale, moved.decision.reason)
		return
	}
	var de *deployApprovalDecisionError
	if errors.As(err, &de) {
		writeError(w, de.status, de.reason)
		return
	}
	rt.internalError(w, context, err, slog.String("id", id))
}

// loadDecidableApprovalAs loads id, expires it if stale, and reports
// whether it's still decidable (status pending) by a decider distinct
// from its own requester, identified by deciderType/deciderID rather
// than resolved from an *http.Request: the shared core both
// loadDecidableApproval (a session/token caller, via rt.currentActor)
// and the chat-interaction webhook handlers (chat_interactions.go, a
// signature-verified Slack/Discord button click with no session or
// token of its own, see chatApprovalActorType) call, so the dashboard
// and chat approval paths can never diverge on what "still decidable"
// means.
func (rt *Router) loadDecidableApprovalAs(ctx context.Context, id, deciderType, deciderID string) (store.DeployApproval, error) {
	a, err := rt.deployApprovals.GetDeployApproval(ctx, id)
	if errors.Is(err, store.ErrDeployApprovalNotFound) {
		return store.DeployApproval{}, &deployApprovalDecisionError{http.StatusNotFound, "deploy approval not found"}
	}
	if err != nil {
		return store.DeployApproval{}, fmt.Errorf("api: load deploy approval failed: %w", err)
	}
	a = rt.expireIfStale(ctx, a)
	if a.Status != store.DeployApprovalStatusPending {
		return store.DeployApproval{}, &deployApprovalDecisionError{http.StatusConflict, "deploy approval " + id + " is no longer pending (status: " + a.Status + ")"}
	}
	if deciderType == a.RequestedByType && deciderID == a.RequestedBy {
		return store.DeployApproval{}, errSameApprover
	}
	if err := rt.checkHoldDecider(ctx, a, deciderType, deciderID); err != nil {
		return store.DeployApproval{}, err
	}
	if a.Action == store.DeployApprovalActionAgentHold {
		// The agent's own owner may release it: the gate is the cap, not a second person.
		return a, nil
	}
	reqHuman := a.RequesterUserID
	if !a.RequesterRecorded {
		reqHuman, err = rt.approvalHuman(ctx, a.RequestedByType, a.RequestedBy)
	}
	decHuman, decErr := rt.approvalHuman(ctx, deciderType, deciderID)
	if err == nil {
		err = decErr
	}
	if errors.Is(err, errApprovalOwnerUnknown) {
		return store.DeployApproval{}, errSameApprover
	}
	if err != nil {
		return store.DeployApproval{}, fmt.Errorf("api: resolve approval principal failed: %w", err)
	}
	if reqHuman != "" && reqHuman == decHuman {
		return store.DeployApproval{}, errSameApprover
	}
	if st, ok := rt.deployApprovals.(coRequesterStore); ok {
		barred, err := st.IsDeployApprovalCoRequester(ctx, a.ID, barredKey(decHuman, deciderType, deciderID))
		if err != nil {
			return store.DeployApproval{}, fmt.Errorf("api: check co-requesters: %w", err)
		}
		if barred {
			return store.DeployApproval{}, errSameApprover
		}
	}
	return a, nil
}

var errSameApprover = &deployApprovalDecisionError{http.StatusForbidden, "the same user or token that requested this deploy cannot approve or reject it; a different privileged user must decide"}

// errApprovalOwnerUnknown means a token is gone, so whether a person stood
// behind it cannot be told; callers refuse rather than guess.
var errApprovalOwnerUnknown = errors.New("api: approval token owner unknown")

// approvalHuman returns the user behind a principal: the session user, or a
// token's owner. "" means no person (ownerless token, system or chat actor).
// A lookup failure is an error, never a silent fallback to the token pair.
func (rt *Router) approvalHuman(ctx context.Context, actorType, actorID string) (string, error) {
	switch actorType {
	case store.PrincipalTypeUser:
		return actorID, nil
	case store.PrincipalTypeToken:
		return rt.tokenOwnerOf(ctx, actorID)
	case actorTypeRegistryPush:
		return rt.pushRotator(ctx, actorID)
	default:
		return "", nil
	}
}

const requesterLostDeployReason = "the person who requested this deploy no longer has deploy access to the app, so it was not run"

var errRequesterLostAccess = &deployApprovalDecisionError{http.StatusConflict, requesterLostDeployReason}

const requesterLostWriteReason = "the person who requested this no longer has write access to the app, so it was not run"

var errRequesterLostWrite = &deployApprovalDecisionError{http.StatusConflict, requesterLostWriteReason}

// deployRoutePattern is the route the agent gates are replayed against for a stored plain deploy.
const deployRoutePattern = "POST /api/v1/apps/{name}/deploys"

// deleteRoutePattern is the same for a stored app delete.
const deleteRoutePattern = "DELETE /api/v1/apps/{name}"

// restoreRoutePattern is the same for a stored restore.
const restoreRoutePattern = "POST /api/v1/recently-deleted/{kind}/{name}/restore"

// approvalRequesterMayStillRun rechecks the requester of a deploy, replay or promote approval.
// A promote needs access to both apps; an undo has no source app and is checked on its target.
func (rt *Router) approvalRequesterMayStillRun(ctx context.Context, a store.DeployApproval) (bool, error) {
	ownerless := a.RequesterRecorded && a.RequesterUserID == "" && a.RequestedByType == store.PrincipalTypeToken
	if a.Action != store.DeployApprovalActionPromote {
		return rt.requesterMayStillDeploy(ctx, a.ServiceName, a.RequestedByType, a.RequestedBy, true, ownerless)
	}
	return rt.requesterMayStillRun(ctx, store.AppAutoPromote{
		AppName: cmp.Or(a.SourceServiceName, a.ServiceName), TargetApp: a.ServiceName,
		EnabledByType: a.RequestedByType, EnabledByID: a.RequestedBy,
	}, a.EnvironmentID, true, ownerless)
}

// requesterMayStillDeploy is requesterMayStillRun for a plain deploy of one app.
func (rt *Router) requesterMayStillDeploy(ctx context.Context, service, reqType, reqID string, strict, ownerless bool) (bool, error) {
	return rt.requesterMayStillRun(withAgentRoute(ctx, deployRoutePattern), store.AppAutoPromote{
		AppName: service, TargetApp: service, EnabledByType: reqType, EnabledByID: reqID,
	}, "", strict, ownerless)
}

// requesterMayStillRun rechecks a user or token requester at release time, so access
// removed while a deploy waited is honoured. Other requester types are not rechecked here.
// An empty envID means the target app's own environment for a promote; a plain deploy of one app
// then needs only deploy on the app, which is all that starting it asked for.
// strict closes the gap for a deleted user or purged token; only an ownerless CI token is exempt.
func (rt *Router) requesterMayStillRun(ctx context.Context, s store.AppAutoPromote, envID string, strict, ownerless bool) (bool, error) {
	reqType, reqID := s.EnabledByType, s.EnabledByID
	if reqType != store.PrincipalTypeUser && reqType != store.PrincipalTypeToken {
		return true, nil
	}
	if reqID == "" || rt.apps == nil {
		return true, nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, s.TargetApp)
	if errors.Is(err, store.ErrServiceNotFound) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("load app for requester recheck: %w", err)
	}
	// A freeze release parks under the requester and is rechecked at approval, so only strict callers refuse the gone.
	if rt.requesterGone(ctx, reqType, reqID) {
		return !strict || ownerless, nil
	}
	if envID == "" && s.AppName != s.TargetApp {
		envID = svc.EnvironmentID
	}
	return rt.principalMayPromote(ctx, s, envID, true)
}

// requesterGone reports a deleted user or purged token.
func (rt *Router) requesterGone(ctx context.Context, reqType, reqID string) bool {
	if reqType == store.PrincipalTypeToken {
		_, err := rt.tokens.GetAPITokenByID(ctx, reqID)
		return errors.Is(err, store.ErrAPITokenNotFound)
	}
	if rt.auth == nil {
		return false
	}
	_, err := rt.auth.GetUserByID(ctx, reqID)
	return errors.Is(err, store.ErrUserNotFound)
}

// requesterMayStillRemoveOrRestore rechecks write on the app for a delete or restore approval, which
// is what requesting it needed. A deleted app is checked against its snapshot.
func (rt *Router) requesterMayStillRemoveOrRestore(ctx context.Context, a store.DeployApproval) (bool, error) {
	reqType, reqID, name := a.RequestedByType, a.RequestedBy, a.ServiceName
	if reqType != store.PrincipalTypeUser && reqType != store.PrincipalTypeToken {
		return true, nil
	}
	if rt.requesterGone(ctx, reqType, reqID) {
		return a.RequesterRecorded && a.RequesterUserID == "" && reqType == store.PrincipalTypeToken, nil
	}
	restore := a.Action == store.DeployApprovalActionRestoreApp
	pattern := deleteRoutePattern
	if restore {
		pattern = restoreRoutePattern
	}
	abilities, _, ok, err := rt.principalAbilities(withAgentRoute(ctx, pattern), store.AppAutoPromote{
		AppName: name, TargetApp: name, EnabledByType: reqType, EnabledByID: reqID,
	}, true)
	if err != nil || !ok {
		return false, err
	}
	if !restore {
		policies, err := rt.principalPolicies(ctx, reqType, reqID)
		if err != nil {
			return false, fmt.Errorf("load requester policies: %w", err)
		}
		c := refCaller{principalType: reqType, principalID: reqID, abilities: abilities, policies: policies}
		return rt.refAllowed(ctx, &c, AbilityWrite, appRef(name))
	}
	e, err := rt.liveDeleted(ctx, store.RecentlyDeletedApp, name)
	if err != nil {
		return false, fmt.Errorf("load deleted app for requester recheck: %w", err)
	}
	var svc store.DesiredService
	if err := json.Unmarshal([]byte(e.Snapshot), &svc); err != nil {
		return false, fmt.Errorf("read deleted app for requester recheck: %w", err)
	}
	scope, err := rt.principalTeamScope(ctx, reqType, reqID)
	if err != nil {
		return false, fmt.Errorf("resolve requester team: %w", err)
	}
	caller := deletedWriteCaller{principalType: reqType, principalID: reqID, abilities: abilities, scope: scope}
	status, _, err := rt.deletedWriteRefusal(ctx, caller, svc, "app:"+name, "", "restoring")
	return err == nil && status == 0, err
}

// loadDecidableApproval is loadDecidableApprovalAs for a session/token
// caller: resolves the decider from r first (rt.currentActor), writing
// its own 401/404/409/403/500 response and returning ok=false on any
// failure, the same "writes its own failure response" contract
// requestDeployApproval above establishes.
func (rt *Router) loadDecidableApproval(w http.ResponseWriter, r *http.Request, id string) (store.DeployApproval, bool) {
	deciderType, deciderID, _, ok := rt.currentActor(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return store.DeployApproval{}, false
	}
	a, err := rt.loadDecidableApprovalAs(r.Context(), id, deciderType, deciderID)
	if err != nil {
		rt.writeApprovalDecideError(w, "api: load deploy approval failed", id, err)
		return store.DeployApproval{}, false
	}
	if a.Action == store.DeployApprovalActionAgentHold && !rt.heldDeciderAllowed(r, a) {
		rt.writeApprovalDecideError(w, "api: load deploy approval failed", id, errHoldNeedsOwner)
		return store.DeployApproval{}, false
	}
	return a, true
}

// requireApprovalStepUp demands a fresh manage step-up for the app from a
// dashboard session. API tokens are exempt: the bearer token is the
// credential the CLI and automation already hold, and they cannot answer a dialog.
// A proof a token caller does send is still verified, never silently dropped.
func (rt *Router) requireApprovalStepUp(w http.ResponseWriter, r *http.Request, proof *stepUpProof, app, doing string, useGrant bool) bool {
	if _, ok := rt.currentSessionUserID(r); !ok {
		if _, pinned := rt.currentPinnedSession(r); !pinned && proof.empty() {
			return true
		}
	}
	_, ok := rt.stepUpOwnerWith(w, r, proof, app, doing, "this decision", useGrant)
	return ok
}

// handleApproveDeployApproval handles
// POST /api/v1/deploy-approvals/{id}/approve: AbilityDeploy-gated
// (routes.go), same tier as triggering the deploy itself would have
// needed, plus loadDecidableApproval's own same-actor rejection above.
// Approving actually runs applyAndDecideApproval below, the exact same
// function the chat-interaction webhook path (chat_interactions.go)
// calls for a verified Slack/Discord button click: the two never
// diverge on what "approved" actually does.
func (rt *Router) handleApproveDeployApproval(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	a, ok := rt.loadDecidableApproval(w, r, id)
	if !ok {
		return
	}

	if a.Action == store.DeployApprovalActionAgentHold && a.Image == store.AgentActionDelete && !rt.callerHasAbility(r, AbilityWrite) {
		writeError(w, http.StatusForbidden, "releasing a held delete needs the write ability")
		return
	}
	var body struct {
		StepUp      *stepUpProof `json:"step_up,omitempty"`
		StateDigest string       `json:"state_digest,omitempty"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	// Before step-up, so a refused approval does not use up a grant.
	if err := rt.checkSeenState(r.Context(), a, body.StateDigest); err != nil {
		rt.writeApprovalDecideError(w, "api: approve deploy approval failed", id, err)
		return
	}
	if !rt.requireApprovalStepUp(w, r, body.StepUp, a.ServiceName, "approve this deploy", true) {
		return
	}
	deciderType, deciderID, deciderName, _ := rt.currentActor(r)
	resp, err := rt.applyAndDecideApproval(r.Context(), a, deciderType, deciderID, deciderName)
	if err != nil {
		rt.writeApprovalDecideError(w, "api: approve deploy approval failed", id, err)
		return
	}
	if resp.Approval.Status == store.DeployApprovalStatusPending {
		// Recorded, still waiting on more distinct approvers.
		writeJSON(w, http.StatusAccepted, resp)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// approvalBeforeClaim is a test seam run after an approval was loaded and
// checked but before it is claimed, so a test can race another decision in.
var approvalBeforeClaim func()

// applyAndDecideApproval runs a's gated action through the exact path
// an unprotected deploy/promote already uses (executeConfirmedDeploy,
// deploys.go; setDesiredImage+recordInstantDeployAttempt, promote.go),
// then records the decision. Shared by handleApproveDeployApproval and
// the chat-interaction webhook path (chat_interactions.go), so a
// dashboard click and a verified Slack/Discord click can never apply an
// approval differently.
func (rt *Router) applyAndDecideApproval(ctx context.Context, a store.DeployApproval, deciderType, deciderID, deciderName string) (deployApprovalDecisionResponse, error) {
	gate, err := rt.gateRequiredApprovers(ctx, a, deciderType, deciderID, deciderName)
	if err != nil {
		return deployApprovalDecisionResponse{}, err
	}
	if !gate.ready {
		return gate.waiting, nil
	}
	if approvalBeforeClaim != nil {
		approvalBeforeClaim()
	}
	// Claim first: only the one caller that wins this swap applies anything.
	claimedAt := store.FormatAuditTime(time.Now())
	ok, err := rt.deployApprovals.ClaimDeployApproval(ctx, a.ID, deciderType, deciderID, deciderName, claimedAt)
	if err != nil {
		return deployApprovalDecisionResponse{}, fmt.Errorf("api: approve deploy approval: claim failed: %w", err)
	}
	if !ok {
		return deployApprovalDecisionResponse{}, &deployApprovalDecisionError{http.StatusConflict, "deploy approval " + a.ID + " is no longer pending"}
	}
	if gate.image != "" {
		// Deploy the digest every approver saw, not whatever the tag points at now.
		a.Image = gate.image
	}
	if a.Action == store.DeployApprovalActionAgentHold {
		// The audit of a release names who released it, which only the claim knows.
		a.ApprovedByType, a.ApprovedBy, a.ApprovedByName = deciderType, deciderID, deciderName
	}
	resp, err := rt.applyClaimedApproval(ctx, a)
	if gate.multi {
		rt.auditRelease(ctx, a, deciderType, deciderID, err)
	}
	if errors.Is(err, errRequesterLostAccess) || errors.Is(err, errRequesterLostWrite) {
		// Reopening it would let a later approve run it once the requester is deleted.
		rt.releaseApprovalClaim(ctx, a.ID, claimedAt, "requester lost access")
		if _, rerr := rt.rejectApproval(context.WithoutCancel(ctx), a.ID, "system", "system", "system", err.Error()); rerr != nil {
			rt.logger.Warn("api: close approval of a requester without access failed", slog.String("id", a.ID), slog.String("error", rerr.Error()))
		}
		return deployApprovalDecisionResponse{}, err
	}
	var moved heldStateMovedError
	if errors.As(err, &moved) {
		// The request it covered no longer exists, so the hold is closed rather than put back.
		if xerr := rt.deployApprovals.ExpireMovedAgentHold(context.WithoutCancel(ctx), a.ID, store.FormatAuditTime(time.Now())); xerr != nil {
			return deployApprovalDecisionResponse{}, xerr
		}
		return deployApprovalDecisionResponse{}, err
	}
	if err != nil {
		rt.releaseApprovalClaim(ctx, a.ID, claimedAt, "apply failed: "+err.Error())
		return deployApprovalDecisionResponse{}, err
	}
	fin := context.WithoutCancel(ctx)
	if done, err := rt.deployApprovals.FinishDeployApproval(fin, a.ID, claimedAt, store.FormatAuditTime(time.Now())); err != nil || !done {
		rt.logger.Warn("api: record deploy approval decision failed", slog.Any("error", err), slog.Bool("claim_held", done), slog.String("id", a.ID))
	}
	final, err := rt.deployApprovals.GetDeployApproval(fin, a.ID)
	if err != nil {
		return deployApprovalDecisionResponse{}, fmt.Errorf("api: approve deploy approval: reload failed: %w", err)
	}
	resp.Approval = toDeployApprovalResource(final)
	if final.Status == store.DeployApprovalStatusApproved {
		rt.announceApprovalOutcome(ctx, final)
	}
	return resp, nil
}

// releaseApprovalClaim puts a claimed approval back to pending and audits why,
// so a failed apply never leaves the row stuck in approving.
func (rt *Router) releaseApprovalClaim(ctx context.Context, id, claimedAt, why string) {
	ctx = context.WithoutCancel(ctx)
	ok, err := rt.deployApprovals.ReleaseDeployApproval(ctx, id, claimedAt)
	if err != nil || !ok {
		rt.logger.Warn("api: release deploy approval claim failed", slog.Any("error", err), slog.String("id", id))
		return
	}
	rt.auditSystemEvent(ctx, "deploy-approval", "deploy_approval.released", id+" back to pending: "+why)
}

// applyClaimedApproval runs a's gated change; the caller holds its claim.
func (rt *Router) applyClaimedApproval(ctx context.Context, a store.DeployApproval) (deployApprovalDecisionResponse, error) {
	if a.Action == store.DeployApprovalActionAgentHold {
		return rt.applyHeldAgentApproval(ctx, a)
	}
	if err := rt.checkApprovalTarget(ctx, a); err != nil {
		return deployApprovalDecisionResponse{}, err
	}
	switch a.Action {
	case store.DeployApprovalActionMoveApp, store.DeployApprovalActionMoveDatabase:
	case store.DeployApprovalActionDeleteApp, store.DeployApprovalActionRestoreApp:
		ok, err := rt.requesterMayStillRemoveOrRestore(ctx, a)
		if err != nil {
			return deployApprovalDecisionResponse{}, fmt.Errorf("api: approve deploy approval: %w", err)
		}
		if !ok {
			return deployApprovalDecisionResponse{}, errRequesterLostWrite
		}
	default:
		ok, err := rt.approvalRequesterMayStillRun(ctx, a)
		if err != nil {
			return deployApprovalDecisionResponse{}, fmt.Errorf("api: approve deploy approval: %w", err)
		}
		if !ok {
			return deployApprovalDecisionResponse{}, errRequesterLostAccess
		}
	}
	if a.Action == store.DeployApprovalActionMoveApp || a.Action == store.DeployApprovalActionMoveDatabase {
		return rt.applyMoveApproval(ctx, a)
	}
	if a.Action == store.DeployApprovalActionReplay {
		return rt.applyReplayApproval(ctx, a)
	}
	if a.Action == store.DeployApprovalActionReleaseGroup {
		return rt.applyReleaseGroupApproval(ctx, a)
	}
	if a.Action == store.DeployApprovalActionDeleteApp || a.Action == store.DeployApprovalActionRestoreApp {
		return rt.applyRiskyApproval(ctx, a)
	}
	svc, err := rt.apps.GetDesiredService(ctx, a.ServiceName)
	if errors.Is(err, store.ErrServiceNotFound) {
		return deployApprovalDecisionResponse{}, &deployApprovalDecisionError{http.StatusConflict, "app " + a.ServiceName + " no longer exists"}
	}
	if err != nil {
		return deployApprovalDecisionResponse{}, fmt.Errorf("api: approve deploy approval: load app failed: %w", err)
	}

	var updated store.DesiredService
	switch a.Action {
	case store.DeployApprovalActionPromote:
		if _, gateErr := rt.approvalFreezeNote(ctx, a); gateErr != nil {
			return deployApprovalDecisionResponse{}, gateErr
		}
		image := a.Image
		if a.ReleaseID != "" {
			ref, derr := rt.applyReleaseApproval(ctx, a)
			if derr != nil {
				return deployApprovalDecisionResponse{}, derr
			}
			image = ref
		}
		if derr := rt.verifyPromotionDigest(ctx, image); derr != nil {
			return deployApprovalDecisionResponse{}, derr
		}
		if st, msg := rt.enforceImageSignatureFor(ctx, a.ServiceName, image); st != 0 {
			return deployApprovalDecisionResponse{}, &deployApprovalDecisionError{st, msg}
		}
		undo, rerr := rt.retargetBinding(ctx, *svc, a.ReleaseID, bindingReasonPromote, a.ApprovedByName, a.ID)
		if rerr != nil {
			return deployApprovalDecisionResponse{}, rerr
		}
		target := *svc
		var added, sensitive []string
		if a.IncludeEnv {
			if added, sensitive, err = applyPromoteEnvSnapshot(&target, a.PromoteEnv); err != nil {
				undo()
				return deployApprovalDecisionResponse{}, fmt.Errorf("api: approve deploy approval: read env snapshot failed: %w", err)
			}
		}
		refusal, contractDone := rt.envContractDeployRefusal(ctx, &target, a.ApprovedByName)
		if refusal != "" {
			undo()
			return deployApprovalDecisionResponse{}, &deployApprovalDecisionError{http.StatusConflict, refusal + "; the approval is still pending, fix the env and approve again"}
		}
		if err := rt.protectPromotedEnv(ctx, a.SourceServiceName, target.Name, added, sensitive); err != nil {
			undo()
			return deployApprovalDecisionResponse{}, fmt.Errorf("api: approve deploy approval: protect promoted env failed: %w", err)
		}
		if a.SourceServiceName == "" {
			// Only the undo of a promotion has no source app.
			updated, _, err = rt.restoreImage(ctx, target, image)
		} else {
			updated, err = rt.promoteImage(ctx, target, image)
		}
		if err == nil {
			contractDone()
			rt.recordApprovedPromotion(ctx, a, *svc, updated)
			rt.nudgeReconciler()
		} else {
			undo()
		}
	default:
		note, gateErr := rt.approvalFreezeNote(ctx, a)
		if gateErr != nil {
			return deployApprovalDecisionResponse{}, gateErr
		}
		refusal, contractDone := rt.envContractDeployRefusal(ctx, svc, a.ApprovedByName)
		if refusal != "" {
			return deployApprovalDecisionResponse{}, &deployApprovalDecisionError{http.StatusConflict, refusal + "; the approval is still pending, fix the env and approve again"}
		}
		undo, rerr := rt.retargetBinding(ctx, *svc, a.ReleaseID, bindingReasonRollback, a.ApprovedByName, a.ID)
		if rerr != nil {
			return deployApprovalDecisionResponse{}, rerr
		}
		target := *svc
		// A rollback held for approval carries its target only in the note.
		if to, keep, ok := parseRollbackNote(a.FreezeOverride); ok {
			t, found := rt.findAttempt(ctx, svc.Name, to)
			switch {
			case !keep:
				target = rt.withRollbackProcesses(ctx, target, t.ID, a.Image)
			case found:
				deploy.MarkRollback(&target, t)
			}
		}
		_, _, rollback := parseRollbackNote(a.FreezeOverride)
		if !rollback {
			note = strings.TrimSpace(note + " " + rt.migrationLintNote(ctx, target))
		}
		updated, err = rt.executeConfirmedDeploy(ctx, target, a.Image, confirmedDeployOptions{pull: a.Pull, reason: note, claimedRollback: rollback})
		if err != nil {
			undo()
		} else {
			contractDone()
		}
	}
	if msg, ok := deployRefusal(err); ok {
		return deployApprovalDecisionResponse{}, &deployApprovalDecisionError{http.StatusConflict, msg}
	}
	if err != nil && a.Pull && a.Action != store.DeployApprovalActionPromote {
		rt.logger.Error("api: approve deploy approval: fresh pull failed", slog.String("error", err.Error()), slog.String("id", a.ID))
		return deployApprovalDecisionResponse{}, &deployApprovalDecisionError{http.StatusBadGateway, "could not resolve the image from its registry; the approval is still pending, retry later or reject it and request again without pull"}
	}
	if err != nil {
		return deployApprovalDecisionResponse{}, fmt.Errorf("api: approve deploy approval: apply failed: %w", err)
	}
	return deployApprovalDecisionResponse{App: toAppResource(updated)}, nil
}

// approvalFreezeNote refuses to apply an approved deploy during a
// freeze unless the original request carried an override, returning a
// *deployApprovalDecisionError (423 for an HTTP caller) rather than
// writing a response directly: see applyAndDecideApproval's own doc
// comment for why this needs to be callable from both the HTTP handler
// and the chat-interaction webhook path.
func (rt *Router) approvalFreezeNote(ctx context.Context, a store.DeployApproval) (string, error) {
	if err := rt.appLockError(ctx, a.ServiceName); err != nil {
		return "", &deployApprovalDecisionError{http.StatusLocked, err.Error()}
	}
	if rt.deploySafety == nil {
		return "", nil
	}
	status, err := deploy.CheckFreeze(ctx, rt.deploySafety, a.ServiceName, time.Now())
	if err != nil {
		return "", fmt.Errorf("api: approve deploy approval: check freeze failed: %w", err)
	}
	if !status.Frozen {
		return "", nil
	}
	if status.Locked {
		return "", &deployApprovalDecisionError{http.StatusLocked, (&deploy.FrozenError{Status: status}).Error() + "; a saved override does not apply during an emergency lock"}
	}
	if a.FreezeOverride == "" {
		return "", &deployApprovalDecisionError{http.StatusLocked, (&deploy.FrozenError{Status: status}).Error() + "; this request did not override the freeze, reject it and request again with override_freeze and override_reason (CLI: --override-freeze --override-reason)"}
	}
	return a.FreezeOverride, nil
}

// deployApprovalDecisionResponse is POST .../approve's response: the
// decided approval, plus the app as it now stands (its desired image
// already pointed at the approved tag; the reconcile that actually
// converges a running container to it is still asynchronous, the same
// "202-shaped" caveat handleTriggerDeploy's own doc comment carries).
type deployApprovalDecisionResponse struct {
	Approval deployApprovalResource `json:"approval"`
	App      appResource            `json:"app"`
	// Cleanup reports what an approved delete removed or kept outside the app.
	Cleanup []removalResult `json:"cleanup,omitempty"`
	// VolumesKept lists data an approved delete was asked to remove but could not.
	VolumesKept []unremovedVolume `json:"volumes_kept,omitempty"`
	// TeardownPending says the approved delete still has containers to remove; teardown retries on its own.
	TeardownPending bool `json:"teardown_pending,omitempty"`
}

// handleRejectDeployApproval handles
// POST /api/v1/deploy-approvals/{id}/reject: records the decision and
// leaves the app's desired state untouched, so a rejected request never
// proceeds through reconcile.
func (rt *Router) handleRejectDeployApproval(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	a, ok := rt.loadDecidableApproval(w, r, id)
	if !ok {
		return
	}
	var req rejectDeployApprovalRequest
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	if !rt.requireApprovalStepUp(w, r, req.StepUp, a.ServiceName, "reject this deploy", true) {
		return
	}

	deciderType, deciderID, deciderName, _ := rt.currentActor(r)
	resource, err := rt.rejectApproval(r.Context(), id, deciderType, deciderID, deciderName, req.Reason)
	if err != nil {
		rt.writeApprovalDecideError(w, "api: reject deploy approval failed", id, err)
		return
	}
	writeJSON(w, http.StatusOK, resource)
}

// rejectApproval records id as rejected, attributed to
// deciderType/deciderID/deciderName, and reloads it: the same function
// handleRejectDeployApproval (a session/token caller, already past
// loadDecidableApproval) and the chat-interaction webhook path
// (chat_interactions.go, already past its own signature check and
// loadDecidableApprovalAs) both call, matching applyAndDecideApproval's
// own "one shared function, two callers" shape for approve.
func (rt *Router) rejectApproval(ctx context.Context, id, deciderType, deciderID, deciderName, reason string) (deployApprovalResource, error) {
	decidedAt := store.FormatAuditTime(time.Now())
	ok, err := rt.deployApprovals.DecideDeployApproval(ctx, id, store.DeployApprovalStatusRejected, deciderType, deciderID, deciderName, reason, decidedAt)
	if err != nil {
		return deployApprovalResource{}, fmt.Errorf("api: reject deploy approval failed: %w", err)
	}
	if !ok {
		return deployApprovalResource{}, &deployApprovalDecisionError{http.StatusConflict, "deploy approval " + id + " is no longer pending"}
	}

	final, err := rt.deployApprovals.GetDeployApproval(ctx, id)
	if err != nil {
		return deployApprovalResource{}, fmt.Errorf("api: reject deploy approval: reload failed: %w", err)
	}
	if final.Action == store.DeployApprovalActionAgentHold {
		rt.auditSystemEvent(ctx, "agent:"+final.RequestedByName, "agent.action.denied", fmt.Sprintf("%s %s denied by %s (%s)", final.HeldMethod, final.HeldPath, deciderName, id))
	}
	why := "Rejected"
	if reason != "" {
		why += ": " + reason
	}
	rt.failAwaitingAttempt(ctx, final, why)
	rt.announceApprovalOutcome(ctx, final)
	return toDeployApprovalResource(final), nil
}

// StartDeployApprovalExpirySweep calls expireIfStale-style cleanup across
// every pending approval on interval until ctx is done, the same ticker
// shape RunAuditLogSweeper (audit_retention.go) already establishes. The
// lazy per-request expiry in expireIfStale already guarantees a stale
// request never proceeds; this sweep only matters for a pending row no
// one ever looks at again, so its own status reflects reality in the UI
// without waiting for a read that may never come.
func (rt *Router) StartDeployApprovalExpirySweep(ctx context.Context, interval time.Duration) {
	// Runs at boot too, so a claim a crash left behind is recovered early.
	footprint.After(ctx, 0, interval, func(ctx context.Context) {
		rt.logStaleClaimRecovery(ctx)
		n, err := rt.sweepExpiredDeployApprovals(ctx)
		if err != nil {
			rt.logger.Warn("api: deploy approval expiry sweep tick failed", slog.String("error", err.Error()))
		} else if n > 0 {
			rt.logger.Info("api: expired stale deploy approvals", slog.Int("count", n))
		}
	})
}

// deployApprovalClaimTimeout is how long an approving claim may stand before
// recovery treats its claimer as gone.
func (rt *Router) deployApprovalClaimTimeout(ctx context.Context) time.Duration {
	return time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDeployApprovalClaimTimeoutSec)) * time.Second
}

func (rt *Router) logStaleClaimRecovery(ctx context.Context) {
	n, err := rt.recoverStaleApprovalClaims(ctx)
	if err != nil {
		rt.logger.Warn("api: deploy approval claim recovery failed", slog.String("error", err.Error()))
	} else if n > 0 {
		rt.logger.Info("api: recovered stale deploy approval claims", slog.Int("count", n))
	}
}

// recoverStaleApprovalClaims settles approving rows older than the claim
// timeout: approved when the deploy or promote already landed (the target
// image is desired), otherwise back to pending so a person decides again.
func (rt *Router) recoverStaleApprovalClaims(ctx context.Context) (int, error) {
	claimed, err := rt.deployApprovals.ListDeployApprovals(ctx, store.DeployApprovalStatusApproving, "")
	if err != nil {
		return 0, err
	}
	cutoff := store.FormatAuditTime(time.Now().Add(-rt.deployApprovalClaimTimeout(ctx)))
	n := 0
	for _, a := range claimed {
		if a.DecidedAt >= cutoff {
			continue
		}
		if rt.approvalAlreadyApplied(ctx, a) {
			ok, err := rt.deployApprovals.FinishDeployApproval(ctx, a.ID, a.DecidedAt, store.FormatAuditTime(time.Now()))
			if err != nil {
				return n, err
			}
			if ok {
				rt.auditSystemEvent(ctx, "deploy-approval", "deploy_approval.recovered", a.ID+" approved: its change had already applied")
				done := a
				done.Status = store.DeployApprovalStatusApproved
				rt.announceApprovalOutcome(ctx, done)
				n++
			}
			continue
		}
		before := n
		rt.releaseApprovalClaim(ctx, a.ID, a.DecidedAt, "claim older than the claim timeout")
		if got, err := rt.deployApprovals.GetDeployApproval(ctx, a.ID); err == nil && got.Status == store.DeployApprovalStatusPending {
			n = before + 1
		}
	}
	return n, nil
}

// approvalAlreadyApplied reports whether a deploy or promote landed after
// its claim: its image is desired and an attempt for it started since. A
// desired image alone is not proof (a same-tag redeploy already matches);
// moves are idempotent, so they are simply decided again.
func (rt *Router) approvalAlreadyApplied(ctx context.Context, a store.DeployApproval) bool {
	if a.Action == store.DeployApprovalActionReplay {
		at, err := rt.deployAttempts.GetDeployAttempt(ctx, a.HeldAttemptID)
		return err == nil && at.Status != store.DeployAttemptStatusAwaitingApproval
	}
	if a.Action != store.DeployApprovalActionDeploy && a.Action != store.DeployApprovalActionPromote {
		return false
	}
	svc, err := rt.apps.GetDesiredService(ctx, a.ServiceName)
	if err != nil || svc.Image != a.Image {
		return false
	}
	claimed, err := time.Parse(time.RFC3339Nano, a.DecidedAt)
	if err != nil {
		return false
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, a.ServiceName)
	if err != nil {
		return false
	}
	for _, at := range attempts {
		if at.Image == a.Image && !at.StartedAt.Before(claimed) {
			return true
		}
	}
	return false
}

func (rt *Router) sweepExpiredDeployApprovals(ctx context.Context) (int, error) {
	pending, err := rt.deployApprovals.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, a := range pending {
		before := a.Status
		after := rt.expireIfStale(ctx, a)
		if before == store.DeployApprovalStatusPending && after.Status == store.DeployApprovalStatusExpired {
			n++
		}
	}
	return n, nil
}

// ApprovalActor is the principal a held deploy is requested as: a token or
// user, or a system actor for deploys that arrive from automatic paths.
type ApprovalActor struct {
	Type string
	ID   string
	Name string
}

// SystemApprovalActor is the requester of a deploy no person triggered. It
// resolves to no human, so any approver may decide it.
var SystemApprovalActor = ApprovalActor{Type: "system", ID: "system", Name: "system"}

// HoldForApproval parks a deploy as awaiting_approval and opens the replay
// approval that releases it, returning the approval id. It never uses the
// held status, so the freeze releaser leaves the attempt alone.
func (rt *Router) HoldForApproval(ctx context.Context, env store.Environment, serviceName, image, source string, req deploy.HeldRequest, actor ApprovalActor, barred ...string) (string, error) {
	if rt.deploySafety == nil {
		return "", errors.New("api: hold for approval: deploy safety store not configured")
	}
	req, err := rt.sealHeldBuildArgs(serviceName, req)
	if err != nil {
		return "", fmt.Errorf("api: hold %q for approval: %w", serviceName, err)
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return "", fmt.Errorf("api: hold %q for approval: marshal: %w", serviceName, err)
	}
	attemptID, err := store.NewDeployAttemptID()
	if err != nil {
		return "", fmt.Errorf("api: hold %q for approval: %w", serviceName, err)
	}
	approvalID, err := store.NewDeployApprovalID()
	if err != nil {
		return "", fmt.Errorf("api: hold %q for approval: %w", serviceName, err)
	}
	human, err := rt.approvalHuman(ctx, actor.Type, actor.ID)
	if err != nil {
		return "", fmt.Errorf("api: hold %q for approval: resolve requester: %w", serviceName, err)
	}
	// Barred people are saved first, so no approval exists without them.
	if err := rt.barFromApproval(ctx, approvalID, barred); err != nil {
		return "", fmt.Errorf("api: hold %q for approval: %w", serviceName, err)
	}
	target, err := rt.approvalTarget(ctx, store.DeployApprovalActionReplay, serviceName)
	if err != nil {
		return "", fmt.Errorf("api: hold %q for approval: identify target: %w", serviceName, err)
	}
	now := time.Now().UTC()
	if err := rt.deploySafety.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: attemptID, ServiceName: serviceName, Image: image, CommitSHA: req.CommitSHA,
		Source: source, Status: store.DeployAttemptStatusAwaitingApproval, StartedAt: now,
		Reason: "Waiting for approval " + approvalID, HeldRequest: string(payload),
	}); err != nil {
		return "", fmt.Errorf("api: hold %q for approval: %w", serviceName, err)
	}
	a := store.DeployApproval{
		ID: approvalID, ServiceName: serviceName, EnvironmentID: env.ID,
		Action: store.DeployApprovalActionReplay, Image: image, HeldAttemptID: attemptID, HeldState: target,
		Status:          store.DeployApprovalStatusPending,
		RequestedByType: actor.Type, RequestedBy: actor.ID, RequestedByName: actor.Name,
		RequesterUserID: human, RequesterRecorded: true,
		CreatedAt: store.FormatAuditTime(now),
		ExpiresAt: store.FormatAuditTime(now.Add(rt.effectiveDeployApprovalTTL())),
	}
	if err := rt.deployApprovals.SaveDeployApproval(ctx, a); err != nil {
		rt.failAwaitingAttempt(ctx, a, "Approval could not be created")
		return "", fmt.Errorf("api: hold %q for approval: save approval: %w", serviceName, err)
	}
	rt.notifyApprovalRequested(ctx, a)
	return approvalID, nil
}

// applyReplayApproval replays the awaiting attempt through the same release
// handlers the freeze releaser uses. The status swap makes it run once.
func (rt *Router) applyReplayApproval(ctx context.Context, a store.DeployApproval) (deployApprovalDecisionResponse, error) {
	if rt.deploySafety == nil {
		return deployApprovalDecisionResponse{}, errors.New("api: replay approval: deploy safety store not configured")
	}
	attempt, err := rt.deployAttempts.GetDeployAttempt(ctx, a.HeldAttemptID)
	if err != nil {
		return deployApprovalDecisionResponse{}, fmt.Errorf("api: replay approval: load attempt: %w", err)
	}
	var req deploy.HeldRequest
	if err := json.Unmarshal([]byte(attempt.HeldRequest), &req); err != nil {
		rt.failAwaitingAttempt(ctx, a, "held request unreadable")
		return deployApprovalDecisionResponse{}, &deployApprovalDecisionError{http.StatusConflict, "held deploy request is unreadable"}
	}
	handler, ok := rt.ReleaseHandlers()[req.Kind]
	if !ok {
		rt.failAwaitingAttempt(ctx, a, "no release handler for "+req.Kind)
		return deployApprovalDecisionResponse{}, &deployApprovalDecisionError{http.StatusConflict, "no release handler for " + req.Kind}
	}
	// Claimed before the row says running, so a cancel in between finds it.
	defer rt.OwnRelease(attempt.ID)()
	moved, err := rt.deploySafety.TransitionDeployAttempt(ctx, attempt.ID, store.DeployAttemptStatusAwaitingApproval, store.DeployAttemptStatusRunning, "Approved by "+a.ApprovedByName)
	if err != nil {
		return deployApprovalDecisionResponse{}, fmt.Errorf("api: replay approval: start attempt: %w", err)
	}
	if !moved {
		return deployApprovalDecisionResponse{}, &deployApprovalDecisionError{http.StatusConflict, "held deploy " + attempt.ID + " is no longer waiting for approval"}
	}
	to, reason := store.DeployAttemptStatusSucceeded, "Approved by "+a.ApprovedByName
	if req.Kind == deploy.HeldKindPush {
		// Keeps the held attempt id on the replayed build so it can be cancelled.
		ctx = withAdoptedAttempt(ctx, attempt.ID)
	}
	if err := handler(ctx, *attempt, req); err != nil {
		rt.logger.Warn("api: replay approved deploy failed", slog.String("attempt_id", attempt.ID), slog.String("error", err.Error()))
		to, reason = store.DeployAttemptStatusFailed, "Approved, replay failed: "+err.Error()
	}
	if _, err := rt.deploySafety.TransitionDeployAttempt(context.WithoutCancel(ctx), attempt.ID, store.DeployAttemptStatusRunning, to, reason); err != nil {
		rt.logger.Warn("api: finish replayed deploy failed", slog.String("attempt_id", attempt.ID), slog.String("error", err.Error()))
	}
	var resp deployApprovalDecisionResponse
	if svc, err := rt.apps.GetDesiredService(ctx, a.ServiceName); err == nil {
		resp.App = toAppResource(*svc)
	}
	return resp, nil
}

// failAwaitingAttempt closes a replay approval's attempt when the approval
// is rejected, expires or cannot be saved; other actions are ignored.
func (rt *Router) failAwaitingAttempt(ctx context.Context, a store.DeployApproval, reason string) {
	if a.Action == store.DeployApprovalActionReleaseGroup {
		rt.closeWaitingReleaseRun(context.WithoutCancel(ctx), a, reason)
		return
	}
	if a.Action != store.DeployApprovalActionReplay || a.HeldAttemptID == "" || rt.deploySafety == nil {
		return
	}
	if req, ok := rt.heldRequestOf(ctx, a.HeldAttemptID); ok {
		rt.dropHeldRef(req)
	}
	if _, err := rt.deploySafety.TransitionDeployAttempt(context.WithoutCancel(ctx), a.HeldAttemptID, store.DeployAttemptStatusAwaitingApproval, store.DeployAttemptStatusFailed, reason); err != nil {
		rt.logger.Warn("api: close awaiting deploy attempt failed", slog.String("attempt_id", a.HeldAttemptID), slog.String("error", err.Error()))
	}
}
