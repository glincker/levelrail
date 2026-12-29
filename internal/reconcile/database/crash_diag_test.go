package database

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbprovision"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type crashRuntime struct {
	*fakeRuntime
	restarts int
	tail     string
}

func (r *crashRuntime) InspectExitState(context.Context, string) (*docker.ExitState, error) {
	return &docker.ExitState{ExitCode: 1, RestartCount: r.restarts}, nil
}

func (r *crashRuntime) TailLogs(context.Context, string, int) (string, error) { return r.tail, nil }

func TestProvision_CrashLoopStopsWithClassifiedReason(t *testing.T) {
	t.Setenv(EnvCrashLoopRestarts, "3")
	rt := &crashRuntime{fakeRuntime: newFakeRuntime(), restarts: 3, tail: "setpriv: apply bounding set: Operation not permitted"}
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	rt.containers[containerName("main")] = &docker.ContainerState{
		ID: "c1", Name: containerName("main"), Image: ImageRef(store.EngineRedis, "7"), Running: true,
		Created:  time.Now(),
		Networks: []docker.ContainerNetwork{{Name: "n", IPAddress: "10.0.0.5"}},
	}
	c, ms := gateFixture(t, rt, desired, WithReadyProbe(func(context.Context, string) error { return errors.New("refused") }))

	res, _ := c.Reconcile(context.Background())
	if res.Conditions[0].Reason != dbprovision.ReasonCrashLoop {
		t.Fatalf("reason = %s, want CrashLoop", res.Conditions[0].Reason)
	}
	f := dbprovision.View("prov_test", ms.events).Failure
	if f == nil || f.Cause == nil || f.Cause.Kind != dbprovision.CausePermission || f.LogTail == "" {
		t.Fatalf("failure = %+v, want permission cause and log tail", f)
	}
}

func TestProvision_FewRestartsKeepWaiting(t *testing.T) {
	rt := &crashRuntime{fakeRuntime: newFakeRuntime(), restarts: 1}
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	rt.containers[containerName("main")] = &docker.ContainerState{
		ID: "c1", Name: containerName("main"), Image: ImageRef(store.EngineRedis, "7"), Running: true,
		Created:  time.Now(),
		Networks: []docker.ContainerNetwork{{Name: "n", IPAddress: "10.0.0.5"}},
	}
	c, _ := gateFixture(t, rt, desired, WithReadyProbe(func(context.Context, string) error { return errors.New("refused") }))
	res, _ := c.Reconcile(context.Background())
	if res.Conditions[0].Reason != "Starting" {
		t.Fatalf("reason = %s, want Starting below the threshold", res.Conditions[0].Reason)
	}
}

type restartedRuntime struct {
	*fakeRuntime
	started time.Time
}

func (r *restartedRuntime) InspectExitState(context.Context, string) (*docker.ExitState, error) {
	return &docker.ExitState{Running: true, RestartCount: 1, StartedAt: r.started}, nil
}

func TestController_Reconcile_JustRestartedContainerIsNotReady(t *testing.T) {
	for name, tc := range map[string]struct {
		age  time.Duration
		want string
	}{"just restarted": {time.Second, "Starting"}, "settled": {time.Hour, "AlreadyRunning"}} {
		t.Run(name, func(t *testing.T) {
			rt := &restartedRuntime{fakeRuntime: newFakeRuntime(), started: time.Now().Add(-tc.age)}
			rt.seed(containerName("main"), ImageRef(store.EngineRedis, "7"), true)
			desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
			c := New("main", &fakeStore{db: desired}, rt)
			if _, err := c.Reconcile(context.Background()); err != nil {
				t.Fatalf("first Reconcile() error = %v", err)
			}
			res, err := c.Reconcile(context.Background())
			if err != nil {
				t.Fatalf("Reconcile() error = %v", err)
			}
			if got := res.Conditions[0].Reason; got != tc.want {
				t.Errorf("reason = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestRestartsWithinCountsOnlyTheWindow(t *testing.T) {
	s := NewSharedState()
	now := time.Now()
	for _, step := range []struct {
		after       time.Duration
		total, want int
	}{{0, 7, 1}, {time.Second, 10, 3}, {time.Hour, 11, 1}, {time.Hour + time.Second, 0, 1}} {
		if got := s.restartsWithin("main", step.total, now.Add(step.after), time.Minute); got != step.want {
			t.Errorf("restartsWithin(total %d) = %d, want %d", step.total, got, step.want)
		}
	}
}
