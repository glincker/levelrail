package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

// Promotion history per target environment and undo of one promotion. Undo
// re-promotes each app's recorded previous image through the same gates a
// promote runs, so a protected environment still needs an approval.

const (
	promotionResultPromoted = "promoted"
	promotionResultRestored = "restored"
	promotionResultPending  = "pending_approval"
	promotionResultFailed   = "failed"
	promotionResultBlocked  = "blocked"

	auditPromotionUndo = "environment.promotion.undo"
)

// promotionStore is the store surface the history routes need.
type promotionStore interface {
	SaveEnvironmentPromotion(ctx context.Context, p store.EnvironmentPromotion) error
	GetEnvironmentPromotion(ctx context.Context, id string) (store.EnvironmentPromotion, error)
	ListEnvironmentPromotions(ctx context.Context, environmentID string, limit, offset int) ([]store.EnvironmentPromotion, int, error)
	MarkEnvironmentPromotionUndone(ctx context.Context, id, by, at string) (bool, error)
	ReleaseEnvironmentPromotionUndone(ctx context.Context, id string) error
}

func (rt *Router) promotions() promotionStore {
	// ref: d3aa06ee4cec
	s, _ := rt.apps.(promotionStore)
	return s
}

type promotionAppResource struct {
	App        string `json:"app"`
	FromImage  string `json:"from_image"`
	FromDigest string `json:"from_digest,omitempty"`
	ToImage    string `json:"to_image"`
	ToDigest   string `json:"to_digest,omitempty"`
	Result     string `json:"result"`
	Reason     string `json:"reason,omitempty"`
}

type promotionResource struct {
	ID         string                 `json:"id"`
	At         string                 `json:"at"`
	By         string                 `json:"by"`
	FromEnv    string                 `json:"from_env,omitempty"`
	ToEnv      string                 `json:"to_env"`
	Apps       []promotionAppResource `json:"apps"`
	ApprovalID string                 `json:"approval_id,omitempty"`
	UndoneBy   string                 `json:"undone_by,omitempty"`
	UndoOf     string                 `json:"undo_of,omitempty"`
}

type promotionListResponse struct {
	Items      []promotionResource `json:"items"`
	NextCursor string              `json:"next_cursor,omitempty"`
}

type promotionUndoRequest struct {
	DryRun  bool `json:"dry_run,omitempty"`
	Confirm bool `json:"confirm,omitempty"`
}

type promotionUndoResult struct {
	PromotionID   string                 `json:"promotion_id"`
	DryRun        bool                   `json:"dry_run"`
	NeedsApproval bool                   `json:"needs_approval"`
	BatchID       string                 `json:"batch_id,omitempty"`
	Apps          []promotionAppResource `json:"apps"`
	Restored      int                    `json:"restored"`
	Pending       int                    `json:"pending"`
}

func toPromotionResource(p store.EnvironmentPromotion) promotionResource {
	out := promotionResource{
		ID: p.ID, At: p.CreatedAt, By: p.ActorName, FromEnv: p.FromEnvironmentID, ToEnv: p.ToEnvironmentID,
		Apps: make([]promotionAppResource, 0, len(p.Apps)), ApprovalID: p.ApprovalID, UndoneBy: p.UndoneBy, UndoOf: p.UndoOf,
	}
	for _, a := range p.Apps {
		out.Apps = append(out.Apps, promotionAppResource{App: a.App, FromImage: a.FromImage, FromDigest: a.FromDigest, ToImage: a.ToImage, ToDigest: a.ToDigest, Result: a.Result, Reason: a.Reason})
	}
	return out
}

// promotionApp captures one app's before and after state for the history row.
func promotionApp(source, before, after store.DesiredService, result string) store.PromotionApp {
	return store.PromotionApp{
		App: after.Name, SourceApp: source.Name,
		FromImage: before.Image, FromDigest: appImageDigest(before),
		ToImage: after.Image, ToDigest: appImageDigest(after), Result: result,
	}
}

// promotionFailure records an app the run tried to move from current to image and could not.
func promotionFailure(sourceApp string, current store.DesiredService, image, result, reason string) store.PromotionApp {
	return store.PromotionApp{
		App: current.Name, SourceApp: sourceApp, FromImage: current.Image, FromDigest: appImageDigest(current),
		ToImage: image, Result: result, Reason: reason,
	}
}

// recordPromotion saves one history row; a failure is logged because the
// promotion itself already happened.
func (rt *Router) recordPromotion(ctx context.Context, r *http.Request, projectID, fromEnv, toEnv, undoOf string, apps []store.PromotionApp) {
	st := rt.promotions()
	if st == nil || len(apps) == 0 {
		return
	}
	actorType, actorID, actorName, _ := rt.currentActor(r)
	rt.savePromotion(ctx, st, store.EnvironmentPromotion{
		ProjectID: projectID, FromEnvironmentID: fromEnv, ToEnvironmentID: toEnv,
		ActorType: actorType, ActorID: actorID, ActorName: actorName, UndoOf: undoOf, Apps: apps,
	})
}

func (rt *Router) savePromotion(ctx context.Context, st promotionStore, p store.EnvironmentPromotion) {
	ctx = context.WithoutCancel(ctx)
	id, err := store.NewEnvironmentPromotionID()
	if err != nil {
		rt.logger.Warn("api: record promotion: mint id failed", slog.String("error", err.Error()))
		return
	}
	p.ID, p.CreatedAt = id, store.FormatAuditTime(time.Now())
	if err := st.SaveEnvironmentPromotion(ctx, p); err != nil {
		rt.logger.Warn("api: record promotion failed", slog.String("error", err.Error()), slog.String("to_env", p.ToEnvironmentID))
	}
}

// recordApprovedPromotion logs a promotion that an approval just applied.
func (rt *Router) recordApprovedPromotion(ctx context.Context, a store.DeployApproval, before, after store.DesiredService) {
	st := rt.promotions()
	if st == nil {
		return
	}
	var source store.DesiredService
	if a.SourceServiceName != "" {
		if s, err := rt.apps.GetDesiredService(ctx, a.SourceServiceName); err == nil {
			source = *s
		}
	}
	rt.savePromotion(ctx, st, store.EnvironmentPromotion{
		ProjectID: after.ProjectID, FromEnvironmentID: source.EnvironmentID, ToEnvironmentID: a.EnvironmentID,
		ActorType: a.RequestedByType, ActorID: a.RequestedBy, ActorName: a.RequestedByName, ApprovalID: a.ID,
		Apps: []store.PromotionApp{promotionApp(source, before, after, promotionResultPromoted)},
	})
}

// handleListEnvironmentPromotions lists what was promoted into an environment, newest first, paged by limit and cursor.
func (rt *Router) handleListEnvironmentPromotions(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	st := rt.promotions()
	if st == nil {
		writeError(w, http.StatusNotImplemented, "promotion history is not available")
		return
	}
	if _, err := rt.environments.GetEnvironment(r.Context(), id); errors.Is(err, store.ErrEnvironmentNotFound) {
		writeError(w, http.StatusNotFound, "environment not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: list promotions: load environment failed", err, slog.String("environment_id", id))
		return
	}
	limit, offset := pageWindow(r, ctxListMaxLimit(r.Context()))
	if n, err := strconv.Atoi(r.URL.Query().Get("cursor")); err == nil && n > 0 {
		offset = n
	}
	rows, total, err := st.ListEnvironmentPromotions(r.Context(), id, limit, offset)
	if err != nil {
		rt.internalError(w, "api: list promotions failed", err, slog.String("environment_id", id))
		return
	}
	setTotalCount(w, total)
	out := promotionListResponse{Items: make([]promotionResource, 0, len(rows))}
	for _, p := range rows {
		out.Items = append(out.Items, toPromotionResource(p))
	}
	if next := offset + len(rows); next < total {
		out.NextCursor = strconv.Itoa(next)
	}
	writeJSON(w, http.StatusOK, out)
}

// undoPlan resolves what an undo would restore, or the 409 reason it cannot run.
func (rt *Router) undoPlan(ctx context.Context, p store.EnvironmentPromotion) ([]promotionAppResource, []store.DesiredService, string, error) {
	if p.UndoOf != "" {
		return nil, nil, "an undo cannot be undone; promote again instead", nil
	}
	if p.UndoneBy != "" {
		return nil, nil, "promotion already undone by " + p.UndoneBy, nil
	}
	var rows []promotionAppResource
	var current []store.DesiredService
	for _, a := range p.Apps {
		if a.Result != promotionResultPromoted {
			continue
		}
		svc, err := rt.apps.GetDesiredService(ctx, a.App)
		if errors.Is(err, store.ErrServiceNotFound) {
			return nil, nil, "app " + a.App + " no longer exists", nil
		}
		if err != nil {
			return nil, nil, "", err
		}
		if svc.Image != a.ToImage {
			return nil, nil, "promotion superseded: " + a.App + " now runs " + svc.Image + " instead of " + a.ToImage, nil
		}
		if a.FromImage == "" {
			return nil, nil, "no previous image was recorded for " + a.App, nil
		}
		rows = append(rows, promotionAppResource{App: a.App, FromImage: svc.Image, FromDigest: appImageDigest(*svc), ToImage: a.FromImage, ToDigest: a.FromDigest, Result: "restore"})
		current = append(current, *svc)
	}
	if len(rows) == 0 {
		return nil, nil, "this promotion changed no apps", nil
	}
	return rows, current, "", nil
}

// appProtectedReason says why a protected app may not be redeployed, or "". A failed lookup refuses, like the other gates.
func (rt *Router) appProtectedReason(ctx context.Context, app string) string {
	st, ok := rt.apps.(appProtectionStore)
	if !ok {
		return ""
	}
	return deploy.LockReason(ctx, st, app)
}

// undoGate says why one app may not be restored now, or "".
func (rt *Router) undoGate(r *http.Request, app, image string) (string, error) {
	denied, err := rt.firstDeniedRef(r, AbilityDeploy, []resourceRef{appRef(app)})
	if err != nil {
		return "", err
	}
	if denied != nil {
		return "your account lacks deploy rights on " + app, nil
	}
	if msg := rt.appProtectedReason(r.Context(), app); msg != "" {
		return msg, nil
	}
	frozen, reason, err := rt.freezeCheck(r.Context(), app)
	if err != nil {
		return "", err
	}
	if frozen {
		return "deploy freeze: " + reason, nil
	}
	if status, msg := rt.enforceImageSignatureFor(r.Context(), app, image); status != 0 {
		return msg, nil
	}
	return "", nil
}

// handleUndoEnvironmentPromotion restores each app's previous image from one recorded promotion, with dry_run returning the per-app plan.
// A protected environment raises approvals instead of deploying; an undone or superseded promotion is a 409.
func (rt *Router) handleUndoEnvironmentPromotion(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st := rt.promotions()
	if st == nil {
		writeError(w, http.StatusNotImplemented, "promotion history is not available")
		return
	}
	req, ok := decodeJSON[promotionUndoRequest](w, r, 1<<12, decodeAllowEmpty())
	if !ok {
		return
	}
	env, err := rt.environments.GetEnvironment(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		writeError(w, http.StatusNotFound, "environment not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: undo promotion: load environment failed", err)
		return
	}
	promo, err := st.GetEnvironmentPromotion(ctx, r.PathValue("promotionId"))
	if err == nil && promo.ToEnvironmentID != env.ID {
		err = store.ErrEnvironmentPromotionNotFound
	}
	if errors.Is(err, store.ErrEnvironmentPromotionNotFound) {
		writeError(w, http.StatusNotFound, "promotion not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: undo promotion: load promotion failed", err)
		return
	}
	rows, current, conflict, err := rt.undoPlan(ctx, promo)
	if err != nil {
		rt.internalError(w, "api: undo promotion: plan failed", err, slog.String("promotion_id", promo.ID))
		return
	}
	if conflict != "" {
		skipIdempotencyRecord(r)
		writeError(w, http.StatusConflict, conflict)
		return
	}
	out := promotionUndoResult{PromotionID: promo.ID, DryRun: req.DryRun, NeedsApproval: rt.deployNeedsApproval(ctx, env), Apps: rows}
	if req.DryRun {
		writeJSON(w, http.StatusOK, out)
		return
	}
	if promoteNeedsConfirmation(env, req.Confirm) {
		writeEnvironmentConfirmationRequired(w, env)
		return
	}
	for i := range rows {
		reason, err := rt.undoGate(r, rows[i].App, rows[i].ToImage)
		if err != nil {
			rt.internalError(w, "api: undo promotion: gate failed", err, slog.String("app", rows[i].App))
			return
		}
		if reason != "" {
			writeError(w, http.StatusConflict, rows[i].App+": "+reason)
			return
		}
	}
	if out.NeedsApproval {
		rt.requestUndoApprovals(w, r, env, promo, rows, out)
		return
	}
	rt.applyUndo(r, env, promo, rows, current, out, w)
}

// requestUndoApprovals raises one approval per app; nothing is deployed
// until the approvals are decided.
func (rt *Router) requestUndoApprovals(w http.ResponseWriter, r *http.Request, env store.Environment, promo store.EnvironmentPromotion, rows []promotionAppResource, out promotionUndoResult) {
	pending, err := rt.deployApprovals.ListDeployApprovals(r.Context(), store.DeployApprovalStatusPending, "")
	if err != nil {
		rt.internalError(w, "api: undo promotion: list approvals failed", err)
		return
	}
	for _, a := range pending {
		for _, row := range rows {
			if a.ServiceName == row.App && a.EnvironmentID == env.ID && a.Action == store.DeployApprovalActionPromote && a.Image == row.ToImage {
				writeError(w, http.StatusConflict, "an undo of "+row.App+" is already awaiting approval")
				return
			}
		}
	}
	batchID, err := store.NewDeployApprovalID()
	if err != nil {
		rt.internalError(w, "api: undo promotion: mint batch id failed", err)
		return
	}
	out.BatchID = batchID
	for i, row := range rows {
		if _, ok := rt.requestDeployApproval(w, r, env, row.App, "", store.DeployApprovalActionPromote, row.ToImage, deployApprovalOptions{batchID: batchID}); !ok {
			return
		}
		rows[i].Result = promotionResultPending
		out.Pending++
	}
	out.Apps = rows
	rt.auditNamedChange(r, auditPromotionUndo, "/api/v1/environments/"+env.ID+"/promotions/"+promo.ID+"/undo", http.StatusAccepted)
	writeJSON(w, http.StatusAccepted, out)
}

// applyUndo restores each app's previous image on an unprotected environment.
func (rt *Router) applyUndo(r *http.Request, env store.Environment, promo store.EnvironmentPromotion, rows []promotionAppResource, current []store.DesiredService, out promotionUndoResult, w http.ResponseWriter) {
	ctx := r.Context()
	st := rt.promotions()
	_, actorID, actorName, _ := rt.currentActor(r)
	claimed, err := st.MarkEnvironmentPromotionUndone(ctx, promo.ID, actorName, store.FormatAuditTime(time.Now()))
	if err != nil {
		rt.internalError(w, "api: undo promotion: claim failed", err, slog.String("promotion_id", promo.ID))
		return
	}
	if !claimed {
		skipIdempotencyRecord(r)
		writeError(w, http.StatusConflict, "promotion already undone")
		return
	}
	var recorded []store.PromotionApp
	for i, row := range rows {
		rows[i].Result = promotionResultFailed
		if err := rt.verifyPromotionDigest(ctx, row.ToImage); err != nil {
			rows[i].Reason = "previous image is no longer in its registry"
			recorded = append(recorded, promotionFailure("", current[i], row.ToImage, promotionResultFailed, rows[i].Reason))
			continue
		}
		updated, err := rt.setDesiredImage(ctx, current[i], row.ToImage)
		if err != nil {
			rt.logger.Warn("api: undo promotion: apply failed", slog.String("app", row.App), slog.String("error", err.Error()), slog.String("actor", actorID))
			rows[i].Reason = "restore failed; see the app's deploys"
			recorded = append(recorded, promotionFailure("", current[i], row.ToImage, promotionResultFailed, rows[i].Reason))
			continue
		}
		rt.recordInstantDeployAttempt(ctx, updated, row.ToImage, store.DeployAttemptSourcePromote)
		rows[i].Result = promotionResultRestored
		out.Restored++
		recorded = append(recorded, promotionApp(store.DesiredService{}, current[i], updated, promotionResultRestored))
	}
	out.Apps = rows
	if out.Restored == 0 {
		if err := st.ReleaseEnvironmentPromotionUndone(ctx, promo.ID); err != nil {
			rt.logger.Warn("api: undo promotion: release claim failed", slog.String("error", err.Error()))
		}
		writeJSON(w, http.StatusAccepted, out)
		return
	}
	rt.recordPromotion(ctx, r, promo.ProjectID, env.ID, env.ID, promo.ID, recorded)
	rt.auditNamedChange(r, auditPromotionUndo, "/api/v1/environments/"+env.ID+"/promotions/"+promo.ID+"/undo", http.StatusAccepted)
	rt.nudgeReconciler()
	writeJSON(w, http.StatusAccepted, out)
}
