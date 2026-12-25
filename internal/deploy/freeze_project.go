package deploy

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// ProjectMaintenanceStore is the optional source of project maintenance windows; *store.DB satisfies it.
type ProjectMaintenanceStore interface {
	ProjectFreezeMaintenanceWindows(ctx context.Context, projectID string, now time.Time) ([]store.DeployFreezeWindow, error)
}

// CheckProjectFreeze is CheckFreeze for work that runs in a project and has no app: instance wide
// windows, the project's maintenance and named freezes of env all apply.
func CheckProjectFreeze(ctx context.Context, fs FreezeStore, projectID string, env store.Environment, now time.Time) (FreezeStatus, error) {
	// ref: 6bd9f03f9b6b
	if fs == nil {
		return FreezeStatus{}, nil
	}
	st, err := CheckFreeze(ctx, fs, "", now)
	if err != nil || st.Locked {
		return st, err
	}
	if ps, ok := fs.(ProjectMaintenanceStore); ok {
		windows, err := ps.ProjectFreezeMaintenanceWindows(ctx, projectID, now)
		if err != nil {
			return FreezeStatus{}, fmt.Errorf("deploy: check maintenance freeze for project %q: %w", projectID, err)
		}
		if m := ActiveFreeze(windows, now); m.Frozen && (!st.Frozen || m.Until.After(st.Until)) {
			m.Named = st.Named
			st = m
		}
	}
	if nf, ok := fs.(NamedFreezeStore); ok {
		list, err := nf.ListDeployFreezes(ctx)
		if err != nil {
			return FreezeStatus{}, fmt.Errorf("deploy: check named freeze for project %q: %w", projectID, err)
		}
		st = withNamedFreeze(st, list, FreezeTarget{EnvID: env.ID, EnvName: env.Name}, now)
	}
	return st, nil
}
