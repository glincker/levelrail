package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// Bulk environment promote: one diff of the whole source environment against
// the target, then one request that promotes every changed app. A protected
// target raises one approval batch that a single decision releases.

// Bulk promote result statuses.
const (
	bulkPromoteChanged   = "changed"
	bulkPromoteUnchanged = "unchanged"
	bulkPromoteUnmatched = "unmatched"
	bulkPromoteBlocked   = "blocked"
	bulkPromotePromoted  = "promoted"
	bulkPromotePending   = "pending_approval"
	bulkPromoteFailed    = "failed"
	bulkPromoteScheduled = "scheduled"
)

type environmentPromoteApp struct {
	SourceApp string `json:"source_app"`
	TargetApp string `json:"target_app,omitempty"`
	FromImage string `json:"from_image"`
	ToImage   string `json:"to_image,omitempty"`
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	// Vulnerabilities is the source image's latest finished scan, preview only.
	Vulnerabilities *promoteVuln `json:"vulnerabilities,omitempty"`
	SBOMURL         string       `json:"sbom_url,omitempty"`
	// Warnings names env contract keys the promotion goes past in warn mode, never values.
	Warnings []string `json:"warnings,omitempty"`
	// ScheduledDeployID is the target app's scheduled deploy when run_at was set.
	ScheduledDeployID string `json:"scheduled_deploy_id,omitempty"`
}

type environmentPromotePreview struct {
	ProjectID         string                    `json:"project_id"`
	From              environmentResource       `json:"from"`
	To                environmentResource       `json:"to"`
	Apps              []environmentPromoteApp   `json:"apps"`
	EnvDiff           []environmentEnvDiffEntry `json:"env_diff"`
	Changed           int                       `json:"changed"`
	NeedsApproval     bool                      `json:"needs_approval"`
	NeedsConfirmation bool                      `json:"needs_confirmation"`
}

type environmentPromoteRequest struct {
	From         string `json:"from"`
	To           string `json:"to"`
	Confirm      bool   `json:"confirm,omitempty"`
	IncludeEnv   bool   `json:"include_env,omitempty"`
	Force        bool   `json:"force,omitempty"`
	OverrideSoak bool   `json:"override_soak,omitempty"`
	// RunAt (RFC 3339) schedules one promotion per changed app instead of running them.
	RunAt string `json:"run_at,omitempty"`
}

type environmentPromoteResult struct {
	ProjectID string                  `json:"project_id"`
	BatchID   string                  `json:"batch_id,omitempty"`
	Apps      []environmentPromoteApp `json:"apps"`
	Promoted  int                     `json:"promoted"`
	Pending   int                     `json:"pending"`
	Scheduled int                     `json:"scheduled,omitempty"`
}

// promotePairKey strips the environment name from an app name so
// "shop-staging" and "shop-production" pair on "shop".
func promotePairKey(appName, envName string) string {
	n, e := strings.ToLower(appName), strings.ToLower(envName)
	if e == "" {
		return n
	}
	for _, sep := range []string{"-", "_", "."} {
		n = strings.TrimSuffix(n, sep+e)
		n = strings.TrimPrefix(n, e+sep)
	}
	return n
}

// pairPromoteApps matches each source app to one target app. Names pair on
// their environment-free stem; a lone app on each side always pairs.
func pairPromoteApps(sources, targets []store.DesiredService, fromName, toName string) (pairs [][2]store.DesiredService, unmatched []store.DesiredService) {
	byKey := map[string][]store.DesiredService{}
	for _, t := range targets {
		k := promotePairKey(t.Name, toName)
		byKey[k] = append(byKey[k], t)
	}
	if len(sources) == 1 && len(targets) == 1 {
		return [][2]store.DesiredService{{sources[0], targets[0]}}, nil
	}
	for _, s := range sources {
		c := byKey[promotePairKey(s.Name, fromName)]
		if len(c) == 1 {
			pairs = append(pairs, [2]store.DesiredService{s, c[0]})
			continue
		}
		unmatched = append(unmatched, s)
	}
	return pairs, unmatched
}

type bulkPromotePlan struct {
	project store.Project
	from    store.Environment
	to      store.Environment
	pairs   [][2]store.DesiredService
	missing []store.DesiredService
}

// loadBulkPromotePlan resolves both environments and their paired apps,
// writing the response itself on failure.
func (rt *Router) loadBulkPromotePlan(w http.ResponseWriter, r *http.Request, fromID, toID string) (bulkPromotePlan, bool) {
	var plan bulkPromotePlan
	var ok bool
	project, err := rt.projects.GetProject(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrProjectNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return plan, false
	}
	if err != nil {
		rt.internalError(w, "api: bulk promote: load project failed", err)
		return plan, false
	}
	if fromID == "" || toID == "" || fromID == toID {
		writeError(w, http.StatusBadRequest, "from and to must be two different environment ids")
		return plan, false
	}
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "environment not found"), environmentRef(fromID), environmentRef(toID)) {
		return plan, false
	}
	if plan.from, ok = rt.loadProjectEnvironmentForCompare(w, r, project, fromID, "a"); !ok {
		return plan, false
	}
	if plan.to, ok = rt.loadProjectEnvironmentForCompare(w, r, project, toID, "b"); !ok {
		return plan, false
	}
	all, err := rt.apps.ListDesiredServices(r.Context())
	if err == nil {
		all, err = rt.authorizeReadableServices(r, all)
	}
	if err != nil {
		rt.internalError(w, "api: bulk promote: list apps failed", err)
		return plan, false
	}
	var sources, targets []store.DesiredService
	for _, s := range all {
		if s.ProjectID != project.ID {
			continue
		}
		switch s.EnvironmentID {
		case plan.from.ID:
			sources = append(sources, s)
		case plan.to.ID:
			targets = append(targets, s)
		}
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].Name < sources[j].Name })
	plan.project = project
	plan.pairs, plan.missing = pairPromoteApps(sources, targets, plan.from.Name, plan.to.Name)
	return plan, true
}

func bulkPromoteRows(plan bulkPromotePlan) []environmentPromoteApp {
	rows := make([]environmentPromoteApp, 0, len(plan.pairs)+len(plan.missing))
	for _, p := range plan.pairs {
		src, dst := p[0], p[1]
		row := environmentPromoteApp{SourceApp: src.Name, TargetApp: dst.Name, FromImage: src.Image, ToImage: dst.Image, Status: bulkPromoteChanged}
		if promoteImageRef(src) == promoteImageRef(dst) {
			row.Status = bulkPromoteUnchanged
		}
		rows = append(rows, row)
	}
	for _, m := range plan.missing {
		rows = append(rows, environmentPromoteApp{SourceApp: m.Name, FromImage: m.Image, Status: bulkPromoteUnmatched, Reason: "no single matching app in the target environment"})
	}
	return rows
}

// handleEnvironmentPromotePreview handles
// GET /api/v1/projects/{id}/environments/promote-preview?from=&to=.
func (rt *Router) handleEnvironmentPromotePreview(w http.ResponseWriter, r *http.Request) {
	plan, ok := rt.loadBulkPromotePlan(w, r, r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if !ok {
		return
	}
	effA, err := rt.resolveEffectiveSharedEnv(r.Context(), plan.project, plan.from)
	if err == nil {
		var effB map[string]effectiveSharedEnvEntry
		if effB, err = rt.resolveEffectiveSharedEnv(r.Context(), plan.project, plan.to); err == nil {
			rows := bulkPromoteRows(plan)
			out := environmentPromotePreview{
				ProjectID: plan.project.ID, From: toEnvironmentResource(plan.from), To: toEnvironmentResource(plan.to),
				Apps: rows, EnvDiff: diffEffectiveEnv(effA, effB),
				NeedsApproval: rt.deployNeedsApproval(r.Context(), plan.to), NeedsConfirmation: promoteNeedsConfirmation(plan.to, false),
			}
			for i, row := range rows {
				if row.Status == bulkPromoteChanged {
					out.Changed++
					rows[i].Vulnerabilities = rt.promoteVulnReport(r.Context(), row.SourceApp, row.FromImage, plan.to.Protected)
					rows[i].SBOMURL = rt.promoteSBOMURL(r.Context(), row.SourceApp, row.FromImage)
				}
			}
			writeJSON(w, http.StatusOK, out)
			return
		}
	}
	rt.internalError(w, "api: bulk promote preview: resolve env failed", err, slog.String("project_id", plan.project.ID))
}

// bulkPromoteGate says why one pair may not be promoted, or "".
func (rt *Router) bulkPromoteGate(r *http.Request, req environmentPromoteRequest, src, dst store.DesiredService, protected bool) (string, *PromoteSoak, error) {
	denied, err := rt.firstDeniedRef(r, AbilityDeploy, []resourceRef{appRef(dst.Name)})
	if err != nil {
		return "", nil, err
	}
	if denied != nil {
		return "your account lacks deploy rights on " + dst.Name, nil, nil
	}
	if msg := rt.appProtectedReason(r.Context(), dst.Name); msg != "" {
		return msg, nil, nil
	}
	if len(dst.BindMounts) > 0 && !rt.callerHasAbility(r, AbilityRoot) {
		return msgBindMountRun, nil, nil
	}
	if !req.Force {
		blockers, err := rt.promoteBlockers(r.Context(), src)
		if err != nil {
			return "", nil, err
		}
		blockers = append(blockers, rt.promoteVulnBlockers(r.Context(), src.Name, promoteImageRef(src), protected)...)
		if len(blockers) > 0 {
			return strings.Join(blockers, "; "), nil, nil
		}
	}
	soak, err := rt.promoteSoak(r.Context(), src.Name)
	if err != nil {
		return "", nil, err
	}
	if soak != nil && soak.RemainingSeconds > 0 && !req.OverrideSoak {
		return soak.Message(src.Name), nil, nil
	}
	frozen, reason, err := rt.freezeCheck(r.Context(), dst.Name)
	if err != nil {
		return "", nil, err
	}
	if frozen {
		return "deploy freeze: " + reason, nil, nil
	}
	if status, msg := rt.enforceImageSignatureFor(r.Context(), dst.Name, promoteImageRef(src)); status != 0 {
		return msg, nil, nil
	}
	return "", soak, nil
}

// handleEnvironmentPromote handles POST /api/v1/projects/{id}/environments/promote.
func (rt *Router) handleEnvironmentPromote(w http.ResponseWriter, r *http.Request) {
	var req environmentPromoteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	sched, ok := rt.promotionScheduleFor(w, r, req.RunAt, req.Force || req.OverrideSoak)
	if !ok {
		return
	}
	plan, ok := rt.loadBulkPromotePlan(w, r, req.From, req.To)
	if !ok {
		return
	}
	if promoteNeedsConfirmation(plan.to, req.Confirm) {
		writeEnvironmentConfirmationRequired(w, plan.to)
		return
	}
	batchID := ""
	needsApproval := rt.deployNeedsApproval(r.Context(), plan.to)
	if needsApproval || sched != nil {
		id, err := store.NewDeployApprovalID()
		if err != nil {
			rt.internalError(w, "api: bulk promote: mint batch id failed", err)
			return
		}
		batchID = id
	}
	out := environmentPromoteResult{ProjectID: plan.project.ID, BatchID: batchID, Apps: []environmentPromoteApp{}}
	var recorded []store.PromotionApp
	for _, row := range bulkPromoteRows(plan) {
		if row.Status != bulkPromoteChanged {
			out.Apps = append(out.Apps, row)
			continue
		}
		src, dst := pairByNames(plan.pairs, row.SourceApp)
		if sched != nil {
			rt.scheduleBulkPromotion(r, *sched, promoteResolution{source: src, target: dst, env: plan.to}, req.IncludeEnv, batchID, &row)
			if row.Status == bulkPromoteScheduled {
				out.Scheduled++
			}
			out.Apps = append(out.Apps, row)
			continue
		}
		reason, gateSoak, err := rt.bulkPromoteGate(r, req, src, dst, plan.to.Protected)
		if err != nil {
			rt.internalError(w, "api: bulk promote: gate failed", err, slog.String("source", src.Name))
			return
		}
		if reason != "" {
			row.Status, row.Reason = bulkPromoteBlocked, reason
			recorded = append(recorded, promotionFailure(src.Name, dst, src.Image, promotionResultBlocked, row.Reason))
			out.Apps = append(out.Apps, row)
			continue
		}
		contractReason, contractDone := rt.bulkContractGate(r, src, dst, req.IncludeEnv)
		if contractReason != "" {
			row.Status, row.Reason = bulkPromoteBlocked, contractReason
			recorded = append(recorded, promotionFailure(src.Name, dst, src.Image, promotionResultBlocked, row.Reason))
			out.Apps = append(out.Apps, row)
			continue
		}
		soakUnmet := bulkSoakOverridden(req, gateSoak)
		if needsApproval {
			snapshot, err := rt.promoteEnvSnapshot(r.Context(), src, dst, req.IncludeEnv)
			if err != nil {
				rt.internalError(w, "api: bulk promote: snapshot env failed", err, slog.String("source", src.Name))
				return
			}
			if _, ok := rt.requestDeployApproval(w, r, plan.to, dst.Name, src.Name, store.DeployApprovalActionPromote, rt.promotionPinnedImage(r.Context(), src),
				deployApprovalOptions{includeEnv: req.IncludeEnv, promoteEnv: snapshot, batchID: batchID}); !ok {
				return
			}
			row.Status = bulkPromotePending
			out.Pending++
			row.Warnings = contractDone()
			if soakUnmet != nil {
				rt.auditPromoteSoakOverride(r, src.Name, dst.Name, *soakUnmet)
			}
		} else if updated, err := rt.applyBulkPromote(r, req, src, dst); err != nil {
			rt.logger.Warn("api: bulk promote: apply failed", slog.String("source", src.Name), slog.String("target", dst.Name), slog.String("error", err.Error()))
			row.Status, row.Reason = bulkPromoteFailed, "promotion failed; see the app's deploys"
			if msg, ok := snapshotRefusal(err); ok {
				row.Reason = msg
			}
			recorded = append(recorded, promotionFailure(src.Name, dst, src.Image, promotionResultFailed, row.Reason))
		} else {
			row.Status = bulkPromotePromoted
			out.Promoted++
			recorded = append(recorded, promotionApp(src, dst, updated, bulkPromotePromoted))
			row.Warnings = contractDone()
			if soakUnmet != nil {
				rt.auditPromoteSoakOverride(r, src.Name, dst.Name, *soakUnmet)
			}
		}
		out.Apps = append(out.Apps, row)
	}
	if out.Promoted > 0 {
		rt.recordPromotion(r.Context(), r, plan.project.ID, plan.from.ID, plan.to.ID, "", recorded)
		rt.nudgeReconciler()
	}
	writeJSON(w, http.StatusAccepted, out)
}

// bulkContractGate runs the same env contract guard as a single promote on the
// target, with the env the promotion would apply. A refusal returns its message.
func (rt *Router) bulkContractGate(r *http.Request, src, dst store.DesiredService, includeEnv bool) (string, func() []string) {
	gateTarget := envContractTarget(&dst)
	if includeEnv {
		applyPromoteEnv(gateTarget, src, buildPromoteDiff(src, dst))
	}
	rec := httptest.NewRecorder()
	done, ok := rt.envContractDeployGuard(rec, r, gateTarget, true)
	if ok {
		// done writes the warn header, so the key names are read after it runs.
		return "", func() []string {
			done()
			if h := rec.Header().Get(envContractWarningHeader); h != "" {
				return strings.Split(h, ",")
			}
			return nil
		}
	}
	var body struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.Error == "" {
		body.Error = envContractUnreadableMessage
	}
	return body.Error, nil
}

// bulkSoakOverridden returns the unmet soak a pair is promoting past, or nil.
func bulkSoakOverridden(req environmentPromoteRequest, soak *PromoteSoak) *PromoteSoak {
	if !req.OverrideSoak || soak == nil || soak.RemainingSeconds <= 0 {
		return nil
	}
	return soak
}

func pairByNames(pairs [][2]store.DesiredService, source string) (store.DesiredService, store.DesiredService) {
	for _, p := range pairs {
		if p[0].Name == source {
			return p[0], p[1]
		}
	}
	return store.DesiredService{}, store.DesiredService{}
}

// applyBulkPromote is the unprotected single-app promote path: same digest
// check, same desired-image write, same deploy attempt and audit rows.
func (rt *Router) applyBulkPromote(r *http.Request, req environmentPromoteRequest, src, dst store.DesiredService) (store.DesiredService, error) {
	ctx := r.Context()
	image := promoteImageRef(src)
	if err := rt.verifyPromotionDigest(ctx, image); err != nil {
		return store.DesiredService{}, err
	}
	target := dst
	if req.IncludeEnv {
		d := buildPromoteDiff(src, dst)
		applyPromoteEnv(&target, src, d)
		if err := rt.protectPromotedEnv(ctx, src.Name, dst.Name, d.EnvAdded, nil); err != nil {
			return store.DesiredService{}, err
		}
	}
	updated, err := rt.promoteImage(ctx, target, image)
	if err != nil {
		return store.DesiredService{}, err
	}
	rt.recordPromoteAudit(ctx, r, src.Name, dst.Name)
	return updated, nil
}

type approvalBatchResult struct {
	BatchID  string                   `json:"batch_id"`
	Approved []deployApprovalResource `json:"approved"`
	Waiting  []deployApprovalResource `json:"waiting,omitempty"`
	Failed   []approvalBatchFailure   `json:"failed,omitempty"`
}

type approvalBatchFailure struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

// handleApproveDeployApprovalBatch handles
// POST /api/v1/deploy-approvals/batches/{batch}/approve: one decision for
// every pending approval a bulk promote raised, each applied through the
// same path as a single approval.
func (rt *Router) handleApproveDeployApprovalBatch(w http.ResponseWriter, r *http.Request) {
	batch := r.PathValue("batch")
	deciderType, deciderID, deciderName, ok := rt.currentActor(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	pending, err := rt.deployApprovals.ListDeployApprovals(r.Context(), store.DeployApprovalStatusPending, "")
	if err != nil {
		rt.internalError(w, "api: approve batch: list failed", err)
		return
	}
	scope, _ := callerTeamScope(r.Context())
	var abilities []string
	if scope != nil {
		if _, _, abilities, err = rt.callerPrincipal(r); err != nil {
			rt.internalError(w, "api: approve batch: resolve caller failed", err)
			return
		}
	}
	var body struct {
		StepUp *stepUpProof `json:"step_up,omitempty"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	// Step up for every visible row's app before deciding any row, so a partial grant cannot approve part of a batch.
	// Each row's scope verdict is computed once and reused, so ownership changing mid-request cannot skip a step-up.
	type rowScope struct {
		status int
		msg    string
		err    error
	}
	verdicts := make([]rowScope, len(pending))
	checked := map[string]bool{}
	// A sent proof is verified once for the whole batch: a grant must not stand in for it, and one request is one attempt.
	proofVerified := false
	for i, a := range pending {
		if a.BatchID != batch || batch == "" {
			continue
		}
		if scope != nil {
			v := &verdicts[i]
			v.status, v.msg, v.err = rt.approvalScopeStatus(r.Context(), scope, a, AbilityDeploy, abilities)
			if v.err == nil && v.status == http.StatusNotFound {
				continue
			}
		}
		if checked[a.ServiceName] {
			continue
		}
		checked[a.ServiceName] = true
		if proofVerified {
			continue
		}
		if !rt.requireApprovalStepUp(w, r, body.StepUp, a.ServiceName, "approve this batch", body.StepUp.empty()) {
			return
		}
		proofVerified = !body.StepUp.empty()
	}
	out := approvalBatchResult{BatchID: batch, Approved: []deployApprovalResource{}}
	found := 0
	for i, a := range pending {
		if a.BatchID != batch || batch == "" {
			continue
		}
		// Same team check the gate runs for a single approval; rows the caller cannot see stay invisible.
		if scope != nil {
			v := verdicts[i]
			if v.err != nil {
				rt.internalError(w, "api: approve batch: scope check failed", v.err)
				return
			}
			if v.status == http.StatusNotFound {
				continue
			}
			if v.status != 0 {
				found++
				out.Failed = append(out.Failed, approvalBatchFailure{ID: a.ID, Error: v.msg})
				continue
			}
		}
		found++
		rt.decideBatchRow(r.Context(), a.ID, deciderType, deciderID, deciderName, &out)
	}
	if found == 0 {
		writeError(w, http.StatusNotFound, "no pending approvals in this batch")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// decideBatchRow decides one row and records the outcome in out.
func (rt *Router) decideBatchRow(ctx context.Context, id, deciderType, deciderID, deciderName string, out *approvalBatchResult) {
	a, err := rt.loadDecidableApprovalAs(ctx, id, deciderType, deciderID)
	if err == nil {
		var resp deployApprovalDecisionResponse
		if resp, err = rt.applyAndDecideApproval(ctx, a, deciderType, deciderID, deciderName); err == nil {
			if resp.Approval.Status == store.DeployApprovalStatusPending {
				out.Waiting = append(out.Waiting, resp.Approval)
				return
			}
			out.Approved = append(out.Approved, resp.Approval)
			return
		}
	}
	msg := "approval failed"
	var de *deployApprovalDecisionError
	if errors.As(err, &de) {
		msg = de.reason
	} else {
		rt.logger.Warn("api: approve batch: row failed", slog.String("id", id), slog.String("error", err.Error()))
	}
	out.Failed = append(out.Failed, approvalBatchFailure{ID: id, Error: msg})
}
