package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// approvalTarget names the incarnation of what an approval is about, "" when there is none yet.
func (rt *Router) approvalTarget(ctx context.Context, action, name string) (string, error) {
	// ref: 85fc432c6684
	switch action {
	case store.DeployApprovalActionMoveDatabase:
		return rt.pipelineRefIdentity(ctx, databaseRef(name))
	case store.DeployApprovalActionRestoreApp:
		return rt.serviceTarget(ctx, name)
	case store.DeployApprovalActionDeploy, store.DeployApprovalActionPromote, store.DeployApprovalActionDeleteApp,
		store.DeployApprovalActionReplay, store.DeployApprovalActionMoveApp, store.DeployApprovalActionReleaseGroup:
	default:
		return "", nil
	}
	_, err := rt.apps.GetDesiredService(ctx, name)
	if err == nil {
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

// checkApprovalTarget refuses an approval whose name now belongs to something created after the request.
func (rt *Router) checkApprovalTarget(ctx context.Context, a store.DeployApproval) error {
	if a.HeldState == "" {
		return nil
	}
	now, err := rt.approvalTarget(ctx, a.Action, a.ServiceName)
	if err != nil {
		return fmt.Errorf("api: approve deploy approval: %w", err)
	}
	if now != "" && now != a.HeldState {
		return &deployApprovalDecisionError{http.StatusConflict, "not executed: " + a.ServiceName +
			" was created after this approval was requested; reject it and request again"}
	}
	return nil
}
