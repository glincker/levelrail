package database

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestDatabaseOomScoreAdj(t *testing.T) {
	for raw, want := range map[string]int{"": -400, "-700": -700, "0": 0, "500": -400, "-899": -899, "-900": -400, "-1000": -400, "x": -400} {
		t.Run("value "+raw, func(t *testing.T) {
			t.Setenv(EnvOomScoreAdj, raw)
			rt := newFakeRuntime()
			desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
			c := New("main", &fakeStore{db: desired}, rt)
			if _, err := c.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := rt.lastCreateSpec.OomScoreAdj; got != want {
				t.Errorf("OomScoreAdj = %d, want %d", got, want)
			}

			// A running database is left alone when the setting changes.
			t.Setenv(EnvOomScoreAdj, "-100")
			created := rt.createCalls
			if _, err := c.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			if rt.createCalls != created {
				t.Errorf("creates = %d, want %d", rt.createCalls, created)
			}
		})
	}
}

func TestDatabaseOomScoreAdjSetting(t *testing.T) {
	for setting, want := range map[int]int{-700: -700, 0: 0, -900: -400, 500: -400} {
		t.Run(strconv.Itoa(setting), func(t *testing.T) {
			t.Setenv(EnvOomScoreAdj, "-100")
			rt := newFakeRuntime()
			desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
			c := New("main", &fakeStore{db: desired}, rt, WithOomScoreAdj(func() int { return setting }))
			if _, err := c.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := rt.lastCreateSpec.OomScoreAdj; got != want {
				t.Errorf("OomScoreAdj = %d, want %d", got, want)
			}
		})
	}
}

// oomRefusingRuntime fails to start a container created with a negative score, as an unprivileged LXC may.
type oomRefusingRuntime struct{ *fakeRuntime }

func (r oomRefusingRuntime) Start(ctx context.Context, id string) error {
	if r.lastCreateSpec.OomScoreAdj < 0 {
		return errors.New("write /proc/self/oom_score_adj: permission denied")
	}
	return r.fakeRuntime.Start(ctx, id)
}

func TestDatabaseOomScoreRefused(t *testing.T) {
	for name, leftover := range map[string]bool{"new database": false, "stopped leftover": true} {
		t.Run(name, func(t *testing.T) {
			rt := newFakeRuntime()
			desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
			c := New("main", &fakeStore{db: desired}, oomRefusingRuntime{rt})
			if leftover {
				rt.startErr = errors.New("daemon busy")
				if _, err := c.Reconcile(context.Background()); err == nil {
					t.Fatal("want the first start to fail")
				}
				rt.startErr = nil
			}
			if _, err := c.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			state, err := rt.InspectByName(context.Background(), containerName("main"))
			if err != nil || state == nil || !state.Running {
				t.Fatalf("state = %+v, err = %v, want a running database", state, err)
			}
			if got := rt.lastCreateSpec.OomScoreAdj; got != 0 {
				t.Errorf("OomScoreAdj = %d, want 0", got)
			}
		})
	}
}

func TestOomScoreRefused(t *testing.T) {
	negative := docker.ContainerSpec{OomScoreAdj: -400}
	if oomScoreRefused(negative, errors.New("volume: permission denied")) {
		t.Error("an unrelated permission error must not drop the score")
	}
	if oomScoreRefused(docker.ContainerSpec{}, errors.New("oom_score_adj: permission denied")) {
		t.Error("a spec without a score has nothing to drop")
	}
}
