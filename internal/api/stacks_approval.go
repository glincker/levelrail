package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Approval design: a stack with require_approval stores the validated, planned
// and rendered revision as pending_approval and applies nothing. Secrets are
// never stored, so the approver supplies them in the approve body. Approval
// applies the stored documents under the lease after re-checking the plan
// hash, and the requester can never approve their own request.

const (
	auditStackApprovalRequested = "stack.approval_requested"
	auditStackApprove           = "stack.approve"
	auditStackSoloSelfApprove   = "stack.solo_self_approve"
	auditStackReject            = "stack.reject"

	defaultStackApprovalTTL = 24 * time.Hour
)

func (rt *Router) stackApprovalTTL(ctx context.Context) time.Duration {
	if rt.runtimeSettings != nil {
		if d := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyStackApprovalTTL); d > 0 {
			return d
		}
	}
	return defaultStackApprovalTTL
}

// stackApprovalStore is the extra store surface approvals need.
type stackApprovalStore interface {
	SetPendingStackRevisionMeta(ctx context.Context, stackID string, number int, meta []byte) error
	FailPendingStackRevision(ctx context.Context, stackID string, number int, result []byte, now time.Time) (bool, error)
}

// failPending fails a revision only if it still awaits approval; ok=false
// means an approve already moved it on and its apply owns the outcome.
func failPending(ctx context.Context, ss StackStore, stackID string, number int, result []byte, now time.Time) (bool, error) {
	aps, ok := ss.(stackApprovalStore)
	if !ok {
		return false, errors.New("api: stack store cannot decide approvals")
	}
	return aps.FailPendingStackRevision(ctx, stackID, number, result, now)
}

// stackPendingMeta holds the non-secret apply options kept with a pending revision.
type stackPendingMeta struct {
	Prune           bool `json:"prune,omitempty"`
	AllowMassPrune  bool `json:"allow_mass_prune,omitempty"`
	Adopt           bool `json:"adopt,omitempty"`
	NoDeploy        bool `json:"no_deploy,omitempty"`
	ContinueOnError bool `json:"continue_on_error,omitempty"`
	// AllowWeaken travels with the revision so the approver sees it and must pass the same gate.
	AllowWeaken bool `json:"allow_weaken,omitempty"`
}

type stackApproveRequest struct {
	Secrets          map[string]string `json:"secrets,omitempty"`
	ExpectedPlanHash string            `json:"expected_plan_hash,omitempty"`
	// ConfirmStack is the stack name typed to allow a sole root user to approve their own change.
	ConfirmStack string `json:"confirm_stack,omitempty"`
	// ConfirmDestroy is the stack name typed to let the approved plan delete cloud resources or compose apps.
	ConfirmDestroy string `json:"confirm_destroy,omitempty"`
}

type stackRejectRequest struct {
	Reason string `json:"reason,omitempty"`
}

type stackRejectResponse struct {
	Stack    string               `json:"stack"`
	Revision stackRevisionSummary `json:"revision"`
	Reason   string               `json:"reason,omitempty"`
}

func (rt *Router) approvalExpiry(ctx context.Context, v store.StackRevisionRecord) time.Time {
	return v.CreatedAt.Add(rt.stackApprovalTTL(ctx))
}

func (rt *Router) approvalExpired(ctx context.Context, v store.StackRevisionRecord, now time.Time) bool {
	return v.Status == store.StackRevPendingApproval && !now.Before(rt.approvalExpiry(ctx, v))
}

func expiredResult() []byte {
	raw, _ := json.Marshal(map[string]string{"error": "approval expired before anyone approved it"})
	return raw
}

// expireStackApprovals marks stale pending revisions failed; reads call it so
// no background job is needed.
func (rt *Router) expireStackApprovals(ctx context.Context, ss StackStore, s store.StackRecord) {
	revs, err := ss.ListStackRevisions(ctx, s.ID, rt.stackHistoryLimit(ctx))
	if err != nil {
		return
	}
	now := time.Now()
	for _, v := range revs {
		if rt.approvalExpired(ctx, v, now) {
			_, _ = failPending(context.WithoutCancel(ctx), ss, s.ID, v.Number, expiredResult(), now)
		}
	}
}

// requestStackApproval validates and plans, then stores a pending revision.
func (rt *Router) requestStackApproval(w http.ResponseWriter, r *http.Request, ss StackStore, run stackRun, res []*iac.Resource, opts iac.Options) {
	ctx := r.Context()
	aps, ok := ss.(stackApprovalStore)
	if !ok {
		writeIaCError(w, http.StatusNotImplemented, iac.CodeUnavailable, "approvals are not available on this store", nil)
		return
	}
	stack, req := run.stack, run.req
	project := rt.projectName(ctx, stack.ProjectID)
	lctx, err := rt.stackLedgerContext(ctx, ss, stack.ID, stack.Name, project, stack.Scope, res, req)
	if err != nil {
		rt.writeStackError(w, run.action, err)
		return
	}
	st, err := iac.Load(lctx, rt.iacDoer(r), res, opts)
	if err != nil {
		rt.internalError(w, "api: stack approval load failed", err)
		return
	}
	plan := iac.PlanFor(st, res, opts)
	if keys := iac.LedgerConflicts(plan); len(keys) > 0 {
		rt.writeStackError(w, run.action, fmt.Errorf("%w: %v", iac.ErrLedgerConflict, keys))
		return
	}
	if iac.MassPruneBlocked(plan) {
		rt.writeStackError(w, run.action, fmt.Errorf("%w: it exceeds the mass-prune guard; plan to review, then pass allow_mass_prune", iac.ErrPruneNotAllowed))
		return
	}
	if err := iac.CheckPlanHash(req.ExpectedPlanHash, plan); err != nil {
		rt.writeStackError(w, run.action, err)
		return
	}
	caller := rt.stackCaller(r)
	rendered, _ := json.Marshal(renderStackFiles(req.Files, req.Vars))
	planJSON, _ := json.Marshal(plan)
	requester := caller
	if held, ok := heldRequester(ctx); ok {
		requester = held
	}
	rev, err := ss.AppendStackRevision(ctx, store.NewStackRevision{
		StackID: stack.ID, Status: store.StackRevPendingApproval, PlanHash: plan.Hash, PlanJSON: planJSON, RenderedDocs: rendered,
		RollbackOf: run.rollbackOf, IdempotencyKey: req.IdempotencyKey, Actor: caller.name, TokenID: requester.tokenID(), RequesterUserID: requester.userID,
		GitRepo: req.GitRepo, GitRef: req.GitRef, GitSHA: req.GitSHA, CIRunURL: req.CIRunURL, Secrets: req.Secrets,
	}, time.Now())
	if err != nil {
		rt.writeStackError(w, run.action, err)
		return
	}
	if rev.Replayed {
		s := rt.summarizeRevision(ctx, rev)
		writeJSON(w, http.StatusOK, stackApplyResponse{Stack: stack.Name, Revision: &s, Replayed: true})
		return
	}
	meta, _ := json.Marshal(stackPendingMeta{Prune: req.Prune, AllowMassPrune: req.AllowMassPrune, Adopt: req.Adopt, NoDeploy: req.NoDeploy, ContinueOnError: req.ContinueOnError, AllowWeaken: req.AllowWeaken})
	if err := aps.SetPendingStackRevisionMeta(ctx, stack.ID, rev.Number, meta); err != nil {
		rt.writeStackError(w, run.action, err)
		return
	}
	rt.auditStack(r, auditStackApprovalRequested, map[string]any{
		"stack": stack.Name, "revision": rev.Number, "plan_hash": plan.Hash, "git_sha": req.GitSHA, "rollback_of": run.rollbackOf, "allow_weaken": req.AllowWeaken,
	})
	rt.emitStackPlanEvent(ctx, stackEventApprovalRequested, stack.Name, caller.name, plan, rev.Number)
	warnings := append(run.warnings, "approval required: nothing was applied; an administrator other than the requester must approve this revision and supply any secrets")
	if req.AllowWeaken {
		warnings = append(warnings, "this revision weakens a security protection (allow_weaken); only a human root session can approve it")
	}
	s := rt.summarizeRevision(ctx, rev)
	writeJSON(w, http.StatusAccepted, stackApplyResponse{
		Stack: stack.Name, Revision: &s, Plan: &plan, PendingApproval: true, ExpiresAt: fmtStackTime(rt.approvalExpiry(ctx, rev)),
		Warnings: warnings,
	})
}

// startStackRevision opens the revision an apply runs under: a new applying row,
// or the pending row moved to applying (the store refuses a second approve).
func (rt *Router) startStackRevision(ctx context.Context, w http.ResponseWriter, ss StackStore, run stackRun, caller stackCaller, plan iac.Plan) (store.StackRevisionRecord, bool) {
	stack, req := run.stack, run.req
	if run.pending != nil {
		if err := ss.SetStackRevisionStatus(ctx, stack.ID, run.pending.Number, store.StackRevApplying, nil, time.Now()); err != nil {
			rt.writeStackError(w, run.action, err)
			return store.StackRevisionRecord{}, false
		}
		rev := *run.pending
		rev.Status = store.StackRevApplying
		return rev, true
	}
	rendered, _ := json.Marshal(renderStackFiles(req.Files, req.Vars))
	planJSON, _ := json.Marshal(plan)
	rev, err := ss.AppendStackRevision(ctx, store.NewStackRevision{
		StackID: stack.ID, Status: store.StackRevApplying, PlanHash: plan.Hash, PlanJSON: planJSON, RenderedDocs: rendered,
		RollbackOf: run.rollbackOf, IdempotencyKey: req.IdempotencyKey, Actor: caller.name, TokenID: caller.tokenID(), RequesterUserID: caller.userID,
		GitRepo: req.GitRepo, GitRef: req.GitRef, GitSHA: req.GitSHA, CIRunURL: req.CIRunURL, Secrets: req.Secrets,
	}, time.Now())
	if err != nil {
		rt.writeStackError(w, run.action, err)
		return store.StackRevisionRecord{}, false
	}
	rt.pruneStackRevisions(ctx, ss, stack.ID)
	return rev, true
}

// pendingStillApprovable re-reads the revision under the lease so a reject or
// an expiry that landed while waiting wins.
func (rt *Router) pendingStillApprovable(ctx context.Context, w http.ResponseWriter, ss StackStore, stack store.StackRecord, n int) bool {
	cur, err := ss.GetStackRevision(ctx, stack.ID, n)
	if err != nil {
		rt.writeStackError(w, "approve", err)
		return false
	}
	return rt.checkApprovable(ctx, w, ss, stack, cur)
}

func (rt *Router) checkApprovable(ctx context.Context, w http.ResponseWriter, ss StackStore, stack store.StackRecord, v store.StackRevisionRecord) bool {
	if v.Status == store.StackRevFailed && bytes.Equal(v.ResultJSON, expiredResult()) {
		writeIaCError(w, http.StatusGone, iac.CodePlanStale, fmt.Sprintf("the approval for revision %d expired; request a new apply", v.Number), nil)
		return false
	}
	if revisionSuperseded(v) {
		writePlanSuperseded(w, v.Number)
		return false
	}
	if v.Status != store.StackRevPendingApproval {
		writeIaCError(w, http.StatusConflict, iac.CodeOwnershipConflict, fmt.Sprintf("revision %d is %s, not awaiting approval", v.Number, v.Status), nil)
		return false
	}
	if rt.approvalExpired(ctx, v, time.Now()) {
		_, _ = failPending(context.WithoutCancel(ctx), ss, stack.ID, v.Number, expiredResult(), time.Now())
		writeIaCError(w, http.StatusGone, iac.CodePlanStale, fmt.Sprintf("the approval for revision %d expired; request a new apply", v.Number), nil)
		return false
	}
	return true
}

func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxIaCBodyBytes)).Decode(out)
	if err != nil && !errors.Is(err, io.EOF) {
		writeIaCError(w, http.StatusBadRequest, iac.CodeInvalidRequest, "invalid request body: "+err.Error(), nil)
		return false
	}
	return true
}

func (rt *Router) handleStackApprove(w http.ResponseWriter, r *http.Request) {
	if !rt.refuseApplyDisabled(w, r) {
		return
	}
	ss, ok := rt.stackStoreOr501(w)
	if !ok {
		return
	}
	s, ok := rt.loadStack(w, r, ss)
	if !ok {
		return
	}
	n, ok := revisionNumber(w, r)
	if !ok {
		return
	}
	var body stackApproveRequest
	if !decodeOptionalJSON(w, r, &body) {
		return
	}
	rev, err := ss.GetStackRevision(r.Context(), s.ID, n)
	if err != nil {
		rt.writeStackError(w, "approve", err)
		return
	}
	caller := rt.stackCaller(r)
	if caller.isCI {
		writeIaCError(w, http.StatusForbidden, iac.CodePermissionDenied, "a CI token cannot approve a stack revision", nil)
		return
	}
	if !rt.checkApprovable(r.Context(), w, ss, s, rev) {
		return
	}
	if rev.RequesterUserID == "" && rev.TokenID != "" {
		owner, err := rt.tokenOwnerOf(r.Context(), rev.TokenID)
		if errors.Is(err, errApprovalOwnerUnknown) {
			writeIaCError(w, http.StatusForbidden, iac.CodePermissionDenied, "the requester cannot approve their own revision; another administrator must approve it", nil)
			return
		}
		if err != nil {
			rt.internalError(w, "api: stack approve: resolve requester failed", err)
			return
		}
		rev.RequesterUserID = owner
	}
	cloudPlan, isCloud := revisionCloudPlan(rev)
	if !distinctApprover(caller, rev) {
		if !rt.soloSelfApprove(r.Context(), caller, rev, s.Name, body.ConfirmStack) {
			writeIaCError(w, http.StatusForbidden, iac.CodePermissionDenied, "the requester cannot approve their own revision; another administrator must approve it", nil)
			return
		}
		detail := map[string]any{"stack": s.Name, "revision": rev.Number, "plan_hash": rev.PlanHash}
		if isCloud {
			detail["kind"] = "cloud"
		}
		rt.auditStack(r, auditStackSoloSelfApprove, detail)
	}
	if isCloud && rt.cloudApprovalTooOld(r.Context(), w, rev) {
		return
	}
	if isCloud {
		replaced, err := rt.cloudPlanReplaced(r.Context(), ss, s, rev, cloudPlan)
		if err != nil {
			rt.writeStackError(w, "approve", err)
			return
		}
		if replaced {
			writePlanSuperseded(w, rev.Number)
			return
		}
	}
	if body.ExpectedPlanHash != "" && body.ExpectedPlanHash != rev.PlanHash {
		writeIaCError(w, http.StatusConflict, iac.CodePlanStale, "the plan changed since it was reviewed; re-plan and request approval again", nil)
		return
	}
	files, err := decodeRenderedFiles(rev.RenderedDocs)
	if err != nil {
		rt.internalError(w, "api: stack revision documents unreadable", err)
		return
	}
	var meta stackPendingMeta
	if len(rev.ResultJSON) > 0 {
		_ = json.Unmarshal(rev.ResultJSON, &meta)
	}
	req := stackRequest{
		Files: files, Secrets: body.Secrets, Prune: meta.Prune, AllowMassPrune: meta.AllowMassPrune, Adopt: meta.Adopt,
		NoDeploy: meta.NoDeploy, ContinueOnError: meta.ContinueOnError, AllowWeaken: meta.AllowWeaken, ExpectedPlanHash: rev.PlanHash,
		// The approver types it again, as for cloud deletes; without it the compose delete plan no longer matches.
		ConfirmDestroy: body.ConfirmDestroy,
		GitRepo:        rev.GitRepo, GitRef: rev.GitRef, GitSHA: rev.GitSHA, CIRunURL: rev.CIRunURL,
	}
	run := stackRun{stack: s, req: req, rollbackOf: rev.RollbackOf, action: auditStackApprove, pending: &rev,
		cloud: cloudApprovalOf(cloudPlan, body.ConfirmDestroy != "" && body.ConfirmDestroy == s.Name)}
	if rev.RollbackOf > 0 {
		run.warnings = []string{rollbackWarning}
	}
	rt.runStack(w, r, ss, run)
}

// distinctApprover compares stable user ids, never display or token names. The
// approver must be a known user; a requester is known by user or, for an
// ownerless CI token, by that token alone. Anything else is refused.
func distinctApprover(caller stackCaller, rev store.StackRevisionRecord) bool {
	if caller.userID == "" || (rev.RequesterUserID == "" && rev.TokenID == "") {
		return false
	}
	if caller.userID == rev.RequesterUserID {
		return false
	}
	return caller.tokenID() == "" || caller.tokenID() != rev.TokenID
}

// tokenOwnerOf returns the owner of a stored token id, "" for an ownerless
// one, errApprovalOwnerUnknown when neither token store has it, and any
// store error as is, so approval checks fail closed.
func (rt *Router) tokenOwnerOf(ctx context.Context, tokenID string) (string, error) {
	found := false
	if rt.tokens != nil {
		rec, err := rt.tokens.GetAPITokenByID(ctx, tokenID)
		switch {
		case err == nil:
			if rec.OwnerUserID != "" {
				return rec.OwnerUserID, nil
			}
			found = true
		case !errors.Is(err, store.ErrAPITokenNotFound):
			return "", err
		}
	}
	if rt.authLib.tokens != nil {
		rec, err := rt.authLib.tokens.GetToken(ctx, tokenID)
		switch {
		case err == nil:
			if rec.OwnerLegacyID != "" {
				return rec.OwnerLegacyID, nil
			}
			found = true
		case !errors.Is(err, authengine.ErrTokenUnknown):
			return "", err
		}
	}
	if !found {
		return "", errApprovalOwnerUnknown
	}
	return "", nil
}

// stackRejectAfterRead is a test seam between a reject's status read and its
// write, where a concurrent approve can move the revision to applying.
var stackRejectAfterRead func()

func (rt *Router) handleStackReject(w http.ResponseWriter, r *http.Request) {
	ss, ok := rt.stackStoreOr501(w)
	if !ok {
		return
	}
	s, ok := rt.loadStack(w, r, ss)
	if !ok {
		return
	}
	n, ok := revisionNumber(w, r)
	if !ok {
		return
	}
	var body stackRejectRequest
	if !decodeOptionalJSON(w, r, &body) {
		return
	}
	rev, err := ss.GetStackRevision(r.Context(), s.ID, n)
	if err != nil {
		rt.writeStackError(w, "reject", err)
		return
	}
	if rev.Status != store.StackRevPendingApproval {
		writeIaCError(w, http.StatusConflict, iac.CodeOwnershipConflict, fmt.Sprintf("revision %d is %s, not awaiting approval", n, rev.Status), nil)
		return
	}
	if stackRejectAfterRead != nil {
		stackRejectAfterRead()
	}
	caller := rt.stackCaller(r)
	result, _ := json.Marshal(map[string]string{"error": "rejected", "rejected_by": caller.name, "reason": body.Reason})
	ok, err = failPending(r.Context(), ss, s.ID, n, result, time.Now())
	if err != nil {
		rt.writeStackError(w, "reject", err)
		return
	}
	if !ok {
		writeIaCError(w, http.StatusConflict, iac.CodeOwnershipConflict, fmt.Sprintf("revision %d is no longer awaiting approval", n), nil)
		return
	}
	rev.Status = store.StackRevFailed
	now := time.Now()
	rev.FinishedAt = &now
	rt.auditStack(r, auditStackReject, map[string]any{"stack": s.Name, "revision": n, "plan_hash": rev.PlanHash, "requested_by": rev.Actor, "reason": body.Reason})
	writeJSON(w, http.StatusOK, stackRejectResponse{Stack: s.Name, Revision: rt.summarizeRevision(r.Context(), rev), Reason: body.Reason})
}

// soloSelfApprove lets the only root user approve their own change, and only
// when the setting is on and the stack name was typed to confirm it.
func (rt *Router) soloSelfApprove(ctx context.Context, caller stackCaller, rev store.StackRevisionRecord, stack, confirm string) bool {
	if rt.runtimeSettings == nil || rt.roles == nil || !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyStacksSoloSelfApprove) {
		return false
	}
	if caller.userID == "" || caller.userID != rev.RequesterUserID || confirm != stack {
		return false
	}
	others, err := rt.roles.CountRootUsersExcept(ctx, caller.userID)
	return err == nil && others == 0
}
