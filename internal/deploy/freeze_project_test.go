package deploy

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type projectFreezeStore struct {
	named []store.DeployFreeze
	// maintenance is keyed by project id.
	maintenance map[string][]store.DeployFreezeWindow
}

func (projectFreezeStore) ListDeployFreezeWindows(context.Context, ...string) ([]store.DeployFreezeWindow, error) {
	return nil, nil
}

func (s projectFreezeStore) ListDeployFreezes(context.Context) ([]store.DeployFreeze, error) {
	return s.named, nil
}

func (projectFreezeStore) AppEnvironment(context.Context, string) (string, string, error) {
	return "", "", nil
}

func (s projectFreezeStore) ProjectFreezeMaintenanceWindows(_ context.Context, project string, _ time.Time) ([]store.DeployFreezeWindow, error) {
	return s.maintenance[project], nil
}

func TestCheckProjectFreeze(t *testing.T) {
	now := time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)
	prod := store.DeployFreeze{ID: "f", Name: "prod freeze", Kind: store.FreezeKindOnce, StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour),
		Scope: store.FreezeScopeEnv, Environment: "env_prod", Enabled: true}
	fs := projectFreezeStore{
		named: []store.DeployFreeze{prod},
		maintenance: map[string][]store.DeployFreezeWindow{
			"p_maint": {{ID: "m", Cron: "0 12 * * *", Duration: time.Hour, Timezone: "UTC"}},
		},
	}
	for _, tt := range []struct {
		name, project, env string
		want               bool
	}{
		{"frozen environment", "p", "env_prod", true},
		{"other environment", "p", "env_dev", false},
		{"no environment", "p", "", false},
		{"project maintenance", "p_maint", "env_dev", true},
	} {
		st, err := CheckProjectFreeze(context.Background(), fs, tt.project, store.Environment{ID: tt.env, Name: tt.env}, now)
		if err != nil || st.Frozen != tt.want {
			t.Errorf("%s: frozen = %v, err %v, want %v", tt.name, st.Frozen, err, tt.want)
		}
	}
}
