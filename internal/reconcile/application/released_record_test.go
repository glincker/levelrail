package application

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// createRuntime dies at, or fails, the create that follows the stop of the old release.
type createRuntime struct {
	*fakeRuntime
	die  bool
	fail error
}

func (r *createRuntime) Create(ctx context.Context, spec docker.ContainerSpec) (string, error) {
	if r.die {
		panic("process killed")
	}
	if r.fail != nil {
		return "", r.fail
	}
	return r.fakeRuntime.Create(ctx, spec)
}

// No pre-deploy command, so only the record made before the stop names the old release.
func TestReleasedRecord_KilledBetweenStopAndCreate(t *testing.T) {
	ctx := context.Background()
	db, gate, target := gateFixture(t, strategyBlueGreen)
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	svc.Hooks = nil
	svc.Volumes = []store.ServiceVolume{{Name: "data", ContainerPath: "/data"}}
	if err := db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	rt := &createRuntime{fakeRuntime: gate.fakeRuntime, die: true}
	// The same image under another nonce, which reviving by image never picks.
	old := ContainerName("web", "img:v2", "n1")
	rt.seed(old, true)
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("setup: the new release was never created")
			}
		}()
		_, _ = New("web", db, rt).Reconcile(ctx)
	}()
	rt.die = false
	if isRunning(rt.fakeRuntime, old) {
		t.Fatal("setup: the old release was not stopped")
	}
	if keep, err := db.ReleasedContainerNames(ctx); err != nil || len(keep) != 1 || keep[0] != old {
		t.Fatalf("kept from a prune = %v, %v, want %s", keep, err, old)
	}

	rt.fail = errors.New("no space left")
	if _, err := New("web", db, rt).Reconcile(ctx); err == nil {
		t.Fatal("failed create reported no error")
	}
	if !isRunning(rt.fakeRuntime, old) {
		t.Fatal("the stopped release was not started again")
	}

	rt.fail = nil
	res, err := New("web", db, rt).Reconcile(ctx)
	assertGatePassed(t, res, err)
	assertNames(t, "after the takeover", rt.names(), []string{target})
	if keep, err := db.ReleasedContainerNames(ctx); err != nil || len(keep) != 0 {
		t.Fatalf("kept after the takeover = %v, %v, want none", keep, err)
	}
}

// A failing record leaves the serving release alone.
type unrecordedStore struct{ *store.DB }

func (unrecordedStore) SaveReleasedContainers(context.Context, []store.ReleasedContainer) error {
	return errors.New("disk full")
}

func TestReleasedRecord_NoStopWithoutARecord(t *testing.T) {
	ctx := context.Background()
	db, rt, target := gateFixture(t, strategyBlueGreen)
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	svc.Volumes = []store.ServiceVolume{{Name: "data", ContainerPath: "/data"}}
	if err := db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	old := ContainerName("web", "img:v1", "")
	rt.seed(old, true)
	rollouts := &fakeRollouts{}
	if _, err := New("web", unrecordedStore{db}, rt, WithRolloutRecorder(rollouts)).Reconcile(ctx); err == nil {
		t.Fatal("deploy without a record reported no error")
	}
	if !isRunning(rt.fakeRuntime, old) || isRunning(rt.fakeRuntime, target) {
		t.Fatalf("containers = %v, want only the old release running", rt.names())
	}
	if len(rollouts.failed) == 0 {
		t.Fatal("the attempt still reads as succeeded")
	}
}

// recordStore is historyStore with the records of stopped releases.
type recordStore struct {
	*historyStore
	records []store.ReleasedContainer
	saveErr error
	listErr error
}

func (r *recordStore) SaveReleasedContainers(_ context.Context, in []store.ReleasedContainer) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	for _, rc := range in {
		_ = r.ForgetReleasedContainer(context.Background(), rc.ContainerID)
	}
	r.records = append(slices.Clone(in), r.records...)
	return nil
}

func (r *recordStore) ListReleasedContainers(context.Context, string) ([]store.ReleasedContainer, error) {
	return slices.Clone(r.records), r.listErr
}

func (r *recordStore) ForgetReleasedContainer(_ context.Context, id string) error {
	r.records = slices.DeleteFunc(r.records, func(rc store.ReleasedContainer) bool { return rc.ContainerID == id })
	return nil
}

func (r *recordStore) ForgetReleasedContainers(context.Context, string) error {
	r.records = nil
	return nil
}

// killRuntime dies right after a create or a start, and can refuse to start one container.
type killRuntime struct {
	*fakeRuntime
	afterCreate, afterStart bool
	refuse                  string
	stuck                   string
	overlap                 bool
}

func (r *killRuntime) isStuck(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	cs := r.containers[r.stuck]
	return cs != nil && cs.ID == id
}

func (r *killRuntime) Stop(ctx context.Context, id string, grace time.Duration) error {
	if r.isStuck(id) {
		return errors.New("stop failed")
	}
	return r.fakeRuntime.Stop(ctx, id, grace)
}

func (r *killRuntime) Remove(ctx context.Context, id string, force bool) error {
	if r.isStuck(id) {
		return errors.New("remove failed")
	}
	return r.fakeRuntime.Remove(ctx, id, force)
}

func (r *killRuntime) Create(ctx context.Context, spec docker.ContainerSpec) (string, error) {
	id, err := r.fakeRuntime.Create(ctx, spec)
	if r.afterCreate {
		panic("process killed")
	}
	return id, err
}

func (r *killRuntime) Start(ctx context.Context, id string) error {
	refused := false
	r.mu.Lock()
	for name, cs := range r.containers {
		r.overlap = r.overlap || (cs.ID != id && cs.Running)
		refused = refused || (cs.ID == id && name == r.refuse)
	}
	r.mu.Unlock()
	if refused {
		return errors.New("start refused")
	}
	err := r.fakeRuntime.Start(ctx, id)
	if r.afterStart {
		panic("process killed")
	}
	return err
}

type killRig struct {
	st *recordStore
	rt *killRuntime
	v1 string

	opts []Option
}

func newKillRig(t *testing.T, g *gateServer, desired *store.DesiredService) *killRig {
	t.Helper()
	r := newTakeoverRig(t, g, desired, false)
	return &killRig{st: &recordStore{historyStore: r.st}, rt: &killRuntime{fakeRuntime: r.rt}, v1: r.v1}
}

func (r *killRig) reconcile() (reconcile.Result, error) {
	return New("web", r.st, r.rt, r.opts...).Reconcile(context.Background())
}

// killed runs one pass that dies on the way, then lets later passes live.
func (r *killRig) killed(t *testing.T) {
	t.Helper()
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("setup: the pass did not die")
			}
		}()
		_, _ = r.reconcile()
	}()
	r.rt.afterCreate, r.rt.afterStart = false, false
	if isRunning(r.rt.fakeRuntime, r.v1) || len(r.st.records) != 1 {
		t.Fatalf("setup: containers = %v, records = %+v, want the old release stopped and recorded", r.rt.names(), r.st.records)
	}
}

func TestReleasedRecord_KilledAfterCreate(t *testing.T) {
	for _, tc := range []struct {
		name, image, nonce string
		refuse             bool
	}{
		{"same image fails", "img:v1", "n2", true},
		{"same image starts", "img:v1", "n2", false},
		{"other image fails", "img:v2", "", true},
		{"other image starts", "img:v2", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			desired := takeoverDesired(tc.image, time.Minute)
			desired.RestartNonce = tc.nonce
			target := replicaContainerName("web", tc.image, tc.nonce, 0)
			r := newKillRig(t, newGateServer(t, true), desired)
			r.rt.afterCreate = true
			r.killed(t)

			if tc.refuse {
				r.rt.refuse = target
				if _, err := r.reconcile(); err == nil {
					t.Fatal("refused start reported no error")
				}
				if !isRunning(r.rt.fakeRuntime, r.v1) || isRunning(r.rt.fakeRuntime, target) {
					t.Fatalf("running = %v, want the old release back", runningNames(r.rt.fakeRuntime))
				}
				r.rt.refuse = ""
			}
			res, err := r.reconcile()
			assertGatePassed(t, res, err)
			assertNames(t, "after the takeover", r.rt.names(), []string{target})
			if r.rt.overlap || len(r.st.records) != 0 {
				t.Fatalf("overlap = %v, records = %+v, want one writer at a time and no record left", r.rt.overlap, r.st.records)
			}
		})
	}
}

func TestReleasedRecord_KilledWhileWaitingForReadiness(t *testing.T) {
	for _, tc := range []struct {
		name     string
		age      time.Duration
		settled  bool
		restored bool
	}{
		{"inside the budget", time.Second, false, false},
		{"past the budget", time.Hour, false, true},
		{"release that served before", time.Hour, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := replicaContainerName("web", "img:v2", "", 0)
			r := newKillRig(t, newGateServer(t, false), takeoverDesired("img:v2", time.Minute))
			r.rt.afterStart = true
			r.killed(t)
			r.rt.setExitState(target, &docker.ExitState{Running: true, StartedAt: time.Now().Add(-tc.age)})
			if tc.settled {
				r.st.records = nil
			}
			if _, err := r.reconcile(); err == nil {
				t.Fatal("unready release reported no error")
			}
			if isRunning(r.rt.fakeRuntime, r.v1) != tc.restored || isRunning(r.rt.fakeRuntime, target) == tc.restored || r.rt.overlap {
				t.Fatalf("running = %v, overlap = %v, want restored = %v", runningNames(r.rt.fakeRuntime), r.rt.overlap, tc.restored)
			}
		})
	}
}

// v2 never served, so a failing v3 goes back to v1.
func TestReleasedRecord_NewDeployOverAnUnprovenOne(t *testing.T) {
	v2 := replicaContainerName("web", "img:v2", "", 0)
	r := newKillRig(t, newGateServer(t, false), takeoverDesired("img:v2", time.Minute))
	r.rt.afterStart = true
	r.killed(t)
	r.st.svc = takeoverDesired("img:v3", time.Minute)
	r.rt.createErr = errors.New("no space left")
	if _, err := r.reconcile(); err == nil {
		t.Fatal("failed create reported no error")
	}
	if !isRunning(r.rt.fakeRuntime, r.v1) || isRunning(r.rt.fakeRuntime, v2) || r.rt.overlap {
		t.Fatalf("running = %v, overlap = %v, want only the last good release", runningNames(r.rt.fakeRuntime), r.rt.overlap)
	}
	if len(r.st.records) != 1 || r.st.records[0].ContainerName != r.v1 {
		t.Fatalf("records = %+v, want only %s", r.st.records, r.v1)
	}
}

// Neither a startup probe nor the default port check is part of the steady recheck.
func TestReleasedRecord_KilledBeforeAnImpliedGatePassed(t *testing.T) {
	for _, gate := range []string{"startup probe", "default port"} {
		for _, age := range []time.Duration{time.Millisecond, 24 * time.Hour} {
			t.Run(gate+" "+age.String(), func(t *testing.T) {
				desired := takeoverDesired("img:v2", 0)
				desired.Health = nil
				g := newGateServer(t, false)
				r := newKillRig(t, g, desired)
				if gate == "startup probe" {
					desired.Health = &store.ServiceHealth{Startup: &store.ServiceProbe{Path: "/healthz", Interval: 5 * time.Millisecond, Timeout: 50 * time.Millisecond}}
				} else {
					r.opts = []Option{WithStabilityGate(gateDefaultsFor(0), nil)}
					g.srv.Close()
				}
				r.rt.afterStart = true
				r.killed(t)
				target := replicaContainerName("web", "img:v2", "", 0)
				r.rt.setExitState(target, &docker.ExitState{Running: true, StartedAt: time.Now().Add(-age)})
				if res, err := r.reconcile(); err == nil || isReady(res) {
					t.Fatalf("result = %+v, %v, want the unproven release not ready", res, err)
				}
				if restored := age > time.Hour; isRunning(r.rt.fakeRuntime, r.v1) != restored || isRunning(r.rt.fakeRuntime, target) == restored || r.rt.overlap {
					t.Fatalf("running = %v, overlap = %v, want restored = %v", runningNames(r.rt.fakeRuntime), r.rt.overlap, restored)
				}
				if len(r.st.records) != 1 {
					t.Fatalf("records = %+v, want the handoff still open", r.st.records)
				}
			})
		}
	}
}

// v3 is refused before anything stops, which must not cost v1, the only release that ever served.
func TestReleasedRecord_RefusedDeployKeepsTheLastGoodRelease(t *testing.T) {
	for _, tc := range []struct {
		name   string
		refuse func(*recordStore, error)
	}{
		{"record not saved", func(st *recordStore, err error) { st.saveErr = err }},
		{"records not readable", func(st *recordStore, err error) { st.listErr = err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newKillRig(t, newGateServer(t, false), takeoverDesired("img:v2", time.Minute))
			r.rt.afterStart = true
			r.killed(t)
			r.st.svc = takeoverDesired("img:v3", time.Minute)
			tc.refuse(r.st, errors.New("disk full"))
			if _, err := r.reconcile(); err == nil {
				t.Fatal("refused deploy reported no error")
			}
			if !slices.Contains(r.rt.names(), r.v1) {
				t.Fatalf("containers = %v, want %s kept", r.rt.names(), r.v1)
			}
			tc.refuse(r.st, nil)
			r.rt.createErr = errors.New("no space left")
			if _, err := r.reconcile(); err == nil {
				t.Fatal("failed create reported no error")
			}
			if got := runningNames(r.rt.fakeRuntime); !slices.Equal(got, []string{r.v1}) || r.rt.overlap {
				t.Fatalf("running = %v, overlap = %v, want only %s", got, r.rt.overlap, r.v1)
			}
		})
	}
}

func TestReleasedRecord_NoRestoreBesideAStuckCandidate(t *testing.T) {
	target := replicaContainerName("web", "img:v2", "", 0)
	r := newKillRig(t, newGateServer(t, false), takeoverDesired("img:v2", 30*time.Millisecond))
	r.rt.stuck = target
	if _, err := r.reconcile(); err == nil {
		t.Fatal("unready release reported no error")
	}
	if isRunning(r.rt.fakeRuntime, r.v1) || r.rt.overlap {
		t.Fatalf("running = %v, want nothing started beside %s", runningNames(r.rt.fakeRuntime), target)
	}
	r.rt.stuck = ""
	r.rt.setExitState(target, &docker.ExitState{Running: true, StartedAt: time.Now().Add(-time.Hour)})
	if _, err := r.reconcile(); err == nil {
		t.Fatal("unready release reported no error")
	}
	if got := runningNames(r.rt.fakeRuntime); !slices.Equal(got, []string{r.v1}) || r.rt.overlap {
		t.Fatalf("running = %v, overlap = %v, want only %s", got, r.rt.overlap, r.v1)
	}
}
