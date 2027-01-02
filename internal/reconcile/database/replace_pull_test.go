package database

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// prePullingRuntime is a fakeRuntime that can pre-pull, like the local Docker client.
type prePullingRuntime struct {
	*fakeRuntime
	pullErr error
	onPull  func()
}

func (r *prePullingRuntime) PullImage(context.Context, string, *docker.RegistryAuth) error {
	if r.onPull != nil {
		r.onPull()
	}
	return r.pullErr
}

func TestController_Reconcile_PullBeforeReplace(t *testing.T) {
	tests := []struct {
		name      string
		running   bool
		pullErr   error
		wantErr   bool
		wantImage string
	}{
		{"pull fails, running database kept", true, errors.New("manifest unknown"), true, "redis:6"},
		{"pull fails, stopped database kept", false, errors.New("manifest unknown"), true, "redis:6"},
		{"agent too old to pull still replaces", true, fmt.Errorf("agent too old: %w", docker.ErrCannotPrePull), false, "redis:7"},
		{"runtime that cannot pull still replaces", true, docker.ErrCannotPrePull, false, "redis:7"},
		{"pull succeeds", true, nil, false, "redis:7"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt := &prePullingRuntime{fakeRuntime: newFakeRuntime(), pullErr: tt.pullErr}
			rt.seed(containerName("main"), "redis:6", tt.running)
			c := New("main", &fakeStore{db: &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}}, rt)

			res, err := c.Reconcile(context.Background())
			if (err != nil) != tt.wantErr {
				t.Fatalf("Reconcile() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				if cond := conditionOf(t, res); cond.Reason != "ReplaceFailed" {
					t.Fatalf("reason = %q, want ReplaceFailed", cond.Reason)
				}
			}
			st, _ := rt.InspectByName(context.Background(), containerName("main"))
			if st == nil || st.Image != tt.wantImage {
				t.Fatalf("database container = %+v, want image %s", st, tt.wantImage)
			}
			if tt.wantErr && st.Running != tt.running {
				t.Fatalf("running = %v, want untouched %v", st.Running, tt.running)
			}
		})
	}
}

func TestController_Reconcile_DesiredStateChangedDuringPull_KeepsOld(t *testing.T) {
	db := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	rt := &prePullingRuntime{fakeRuntime: newFakeRuntime(), onPull: func() { db.Suspended = true }}
	rt.seed(containerName("main"), "redis:6", true)

	if _, err := New("main", &fakeStore{db: db}, rt).Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v, want the pass to end quietly", err)
	}
	st, _ := rt.InspectByName(context.Background(), containerName("main"))
	if st == nil || st.Image != "redis:6" || !st.Running {
		t.Fatalf("database container = %+v, want the old one untouched", st)
	}
}
