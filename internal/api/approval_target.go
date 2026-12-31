package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// approvalTarget names the incarnation of what an approval is about, "" when there is none yet.
func (rt *Router) approvalTarget(ctx context.Context, action, name string) (string, error) {
	// ref: 85fc432c6684
	switch action {
	case store.DeployApprovalActionMoveDatabase:
		return rt.pipelineRefIdentity(ctx, databaseRef(name))
	case store.DeployApprovalActionRestoreApp:
		return rt.restoreTarget(ctx, name)
	case store.DeployApprovalActionDeploy, store.DeployApprovalActionPromote, store.DeployApprovalActionDeleteApp,
		store.DeployApprovalActionReplay, store.DeployApprovalActionMoveApp, store.DeployApprovalActionReleaseGroup:
	default:
		return "", nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err == nil {
		if action == store.DeployApprovalActionDeleteApp {
			return rt.deleteTarget(ctx, *svc)
		}
		return rt.serviceTarget(ctx, name)
	}
	if !errors.Is(err, store.ErrServiceNotFound) {
		return "", fmt.Errorf("load app %q: %w", name, err)
	}
	// A compose app has no service under its own name, only its app row.
	apps, ok := rt.apps.(interface {
		GetApp(ctx context.Context, id string) (store.App, error)
	})
	if !ok {
		return "", nil
	}
	app, err := apps.GetApp(ctx, name)
	if errors.Is(err, store.ErrAppNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("load app %q: %w", name, err)
	}
	return "app@" + app.CreatedAt, nil
}

func (rt *Router) serviceTarget(ctx context.Context, name string) (string, error) {
	ids, ok := rt.apps.(serviceIdentity)
	if !ok {
		return "", nil
	}
	return ids.ServiceInstanceID(ctx, name)
}

// deleteTarget adds the row's incarnation: the instance id alone survives a delete and restore.
func (rt *Router) deleteTarget(ctx context.Context, svc store.DesiredService) (string, error) {
	id, err := rt.serviceTarget(ctx, svc.Name)
	if err != nil {
		return "", err
	}
	incarnation := svc.Incarnation
	// A legacy row is filled now, or the reconciler filling it later would look like a new app.
	if st, ok := rt.apps.(interface {
		EnsureServiceIncarnation(ctx context.Context, name string) (string, error)
	}); ok && incarnation == "" {
		if incarnation, err = st.EnsureServiceIncarnation(ctx, svc.Name); errors.Is(err, store.ErrServiceNotFound) {
			return "", nil
		} else if err != nil {
			return "", fmt.Errorf("identify app %q: %w", svc.Name, err)
		}
	}
	return id + "/" + incarnation, nil
}

// restoreTarget names one deletion, so a later one of the same app never matches.
func (rt *Router) restoreTarget(ctx context.Context, name string) (string, error) {
	e, err := rt.liveDeleted(ctx, store.RecentlyDeletedApp, name)
	if errors.Is(err, store.ErrRecentlyDeletedNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("load deleted app %q: %w", name, err)
	}
	id, err := rt.serviceTarget(ctx, name)
	if err != nil {
		return "", err
	}
	return id + "/" + e.DeletedAt.UTC().Format(time.RFC3339Nano), nil
}

// checkApprovalTarget refuses an approval whose name now belongs to something created after the request.
// A delete or restore must match exactly, so one filed without a target is refused too.
func (rt *Router) checkApprovalTarget(ctx context.Context, a store.DeployApproval) error {
	exact := a.Action == store.DeployApprovalActionDeleteApp || a.Action == store.DeployApprovalActionRestoreApp
	if a.HeldState == "" && !exact {
		return nil
	}
	now, err := rt.approvalTarget(ctx, a.Action, a.ServiceName)
	if err != nil {
		return fmt.Errorf("api: approve deploy approval: %w", err)
	}
	if exact && (now == "" || now != a.HeldState) {
		return &deployApprovalDecisionError{http.StatusConflict, "not executed: " + a.ServiceName +
			" was deleted, restored or recreated after this approval was requested; reject it and request again"}
	}
	if now != "" && now != a.HeldState {
		return &deployApprovalDecisionError{http.StatusConflict, "not executed: " + a.ServiceName +
			" was created after this approval was requested; reject it and request again"}
	}
	return nil
}

// approvedTargetGuard repeats checkApprovalTarget under the name lock when ctx replays an approval, else nil.
func (rt *Router) approvedTargetGuard(ctx context.Context) func(store.DesiredService) error {
	a, ok := ctx.Value(riskyApprovedKey{}).(store.DeployApproval)
	if !ok {
		return nil
	}
	return func(store.DesiredService) error { return rt.checkApprovalTarget(ctx, a) }
}

// pendingOwnApproval finds an identical request by the same caller or the same person (their session or
// token), so a retry does not file another one. It never matches across people, which would dodge four eyes.
func (rt *Router) pendingOwnApproval(r *http.Request, want store.DeployApproval) (deployApprovalResource, bool, error) {
	ctx := r.Context()
	actorType, actorID, _, ok := rt.currentActor(r)
	if !ok {
		return deployApprovalResource{}, false, nil
	}
	pending, err := rt.deployApprovals.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, want.ServiceName)
	if err != nil {
		return deployApprovalResource{}, false, fmt.Errorf("list approvals: %w", err)
	}
	target, err := rt.approvalTarget(ctx, want.Action, want.ServiceName)
	if err != nil {
		return deployApprovalResource{}, false, fmt.Errorf("identify target: %w", err)
	}
	human, err := rt.approvalHuman(ctx, actorType, actorID)
	if err != nil {
		return deployApprovalResource{}, false, fmt.Errorf("resolve requester: %w", err)
	}
	for _, a := range pending {
		sameCaller := a.RequestedByType == actorType && a.RequestedBy == actorID
		samePerson := human != "" && a.RequesterUserID == human
		if a.Action != want.Action || a.EnvironmentID != want.EnvironmentID || a.Image != want.Image || (!sameCaller && !samePerson) || a.FreezeOverride != want.FreezeOverride || a.HeldPath != want.HeldPath || a.HeldState != target {
			continue
		}
		if a = rt.expireIfStale(ctx, a); a.Status == store.DeployApprovalStatusPending {
			return toDeployApprovalResource(a), true, nil
		}
	}
	return deployApprovalResource{}, false, nil
}

// closePendingApprovals ends the open requests for action on name: it just happened, so none can apply again.
func (rt *Router) closePendingApprovals(ctx context.Context, action, name string) {
	if rt.deployApprovals == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	pending, err := rt.deployApprovals.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, name)
	if err != nil {
		rt.logger.Warn("api: list approvals to close failed", slog.String("name", name), slog.String("error", err.Error()))
		return
	}
	now := store.FormatAuditTime(time.Now())
	for _, a := range pending {
		if a.Action != action {
			continue
		}
		ok, err := rt.deployApprovals.DecideDeployApproval(ctx, a.ID, store.DeployApprovalStatusExpired, "", "", "", "", now)
		if err != nil {
			rt.logger.Warn("api: close superseded approval failed", slog.String("id", a.ID), slog.String("error", err.Error()))
			continue
		}
		if ok {
			a.Status, a.DecidedAt = store.DeployApprovalStatusExpired, now
			rt.announceApprovalOutcome(ctx, a)
		}
	}
}
