package application

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/instantundo"
	"github.com/glincker/levelrail/internal/store"
)

// Deploy v1, then v2, then outlive v1's hold: on says whether v1 is parked,
// and the step before the rollback says whether the parked one is started.
func TestInstantUndo(t *testing.T) {
	srv := alwaysHealthy()
	defer srv.Close()
	const hold = time.Minute
	for _, tt := range []struct {
		name       string
		enabled    bool
		before     func(tracker **DrainTracker, desired *store.DesiredService)
		wantParked bool
		wantReused bool
		stopFails  bool
	}{
		{name: "off removes the previous release"},
		{name: "failed park stop removes the previous release", enabled: true, stopFails: true},
		{name: "rollback starts the parked release", enabled: true, wantParked: true, wantReused: true},
		{
			name: "changed config recreates it", enabled: true, wantParked: true,
			before: func(_ **DrainTracker, d *store.DesiredService) { d.Env = map[string]string{"A": "b"} },
		},
		{
			name: "restart between park and rollback recreates it", enabled: true, wantParked: true,
			before: func(tr **DrainTracker, _ *store.DesiredService) { *tr = NewDrainTracker() },
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rt := newFakeRuntime(serverPort(t, srv))
			tracker := NewDrainTracker()
			desired := *gateDesiredTolerant()
			v1, v2 := ContainerName("web", "img:v1", ""), ContainerName("web", "img:v2", "")
			for _, name := range []string{v1, v2} {
				rt.setExitState(name, &docker.ExitState{Running: true})
			}
			run := func(at time.Time, image string) {
				t.Helper()
				desired.Image = image
				cp := desired
				c := New("web", &fakeStore{svc: &cp}, rt,
					WithStabilityGate(deploysafety.Effective{SuccessThreshold: 1, DrainTimeout: 15 * time.Second}, nil),
					WithGateRecorder(&fakeGateRecorder{}), WithGateTick(10*time.Millisecond), WithReadyBudget(2*time.Second),
					WithDrainTracker(tracker), WithPreviousReleaseHold(hold),
					WithInstantUndo(instantundo.Config{Enabled: tt.enabled, Window: time.Hour}))
				c.now = func() time.Time { return at }
				if _, err := c.Reconcile(context.Background()); err != nil {
					t.Fatalf("Reconcile() %s error = %v", image, err)
				}
			}
			inspect := func(name string) *docker.ContainerState {
				cs, _ := rt.InspectByName(context.Background(), name)
				return cs
			}
			t0 := time.Now().Truncate(time.Second)
			run(t0.Add(-time.Hour), "img:v1")
			run(t0, "img:v2")
			first := inspect(v1)
			if tt.stopFails {
				rt.stopErrOnCall = rt.stopCalls + 1
			}
			run(t0.Add(hold+time.Second), "img:v2")
			run(t0.Add(hold+2*time.Second), "img:v2")

			parked := inspect(v1)
			if got := parked != nil && !parked.Running; got != tt.wantParked {
				t.Fatalf("v1 = %+v, parked want %t", parked, tt.wantParked)
			}
			if !tt.wantParked {
				if parked != nil {
					t.Fatalf("v1 = %+v, want it removed", parked)
				}
				return
			}
			if tt.before != nil {
				tt.before(&tracker, &desired)
			}
			run(t0.Add(10*time.Minute), "img:v1")
			got := inspect(v1)
			if got == nil || !got.Running {
				t.Fatalf("v1 after rollback = %+v, want it running", got)
			}
			if !tt.wantReused && got.ID == first.ID {
				t.Fatalf("v1 was reused, want it recreated")
			}
			if tt.wantReused && got.ID != first.ID {
				t.Fatalf("v1 ID = %q, want the parked %q", got.ID, first.ID)
			}
		})
	}
}

// A restart loses the creation records; that alone must not recreate a
// finished job or a crashed serving container.
func TestInstantUndoNoRecordKeepsStoppedContainer(t *testing.T) {
	srv := alwaysHealthy()
	defer srv.Close()
	for _, job := range []bool{true, false} {
		t.Run(fmt.Sprintf("job=%t", job), func(t *testing.T) {
			rt := &exitOnStartRuntime{fakeRuntime: newFakeRuntime(serverPort(t, srv)), exitImg: "none"}
			desired := gateDesiredTolerant()
			desired.Image = "img:v1"
			if job {
				desired = oneShot("no")
				desired.Name, rt.exitImg = "web", "img:v1"
			}
			name := ContainerName("web", "img:v1", "")
			if !job {
				rt.setExitState(name, &docker.ExitState{Running: true})
			}
			run := func() {
				t.Helper()
				c := New("web", &fakeStore{svc: desired}, rt, append(gatedOpts(),
					WithDrainTracker(NewDrainTracker()),
					WithInstantUndo(instantundo.Config{Enabled: true, Window: time.Hour}))...)
				if _, err := c.Reconcile(context.Background()); err != nil {
					t.Fatalf("Reconcile() error = %v", err)
				}
			}
			run()
			first, _ := rt.InspectByName(context.Background(), name)
			if first == nil {
				t.Fatalf("%s was not created", name)
			}
			if job {
				// Another release running must not make the job look rolled back.
				if _, err := rt.Create(context.Background(), docker.ContainerSpec{Name: ContainerName("web", "img:v0", ""), Image: "img:v0"}); err != nil {
					t.Fatalf("Create() error = %v", err)
				}
				other, _ := rt.InspectByName(context.Background(), ContainerName("web", "img:v0", ""))
				if err := rt.Start(context.Background(), other.ID); err != nil {
					t.Fatalf("Start() error = %v", err)
				}
			} else if err := rt.Stop(context.Background(), first.ID, 0); err != nil {
				t.Fatalf("Stop() error = %v", err)
			}
			starts := rt.startCalls
			run()
			got, _ := rt.InspectByName(context.Background(), name)
			if got == nil || got.ID != first.ID {
				t.Fatalf("%s = %+v, want the same container %s", name, got, first.ID)
			}
			if job && rt.startCalls != starts {
				t.Fatalf("Start calls = %d, want %d (a finished job must not rerun)", rt.startCalls, starts)
			}
			if !job && !got.Running {
				t.Fatalf("%s = %+v, want it restarted", name, got)
			}
		})
	}
}
