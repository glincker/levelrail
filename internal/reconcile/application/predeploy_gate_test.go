package application

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// gateRuntime can lose the re-inspect after a start or cut the pass during the command, and like Docker
// refuses a stop or remove on an ended context.
type gateRuntime struct {
	*fakeRuntime
	loseReinspect bool
	started       bool
	cutPass       context.CancelFunc
	die           bool
}

func (r *gateRuntime) Start(ctx context.Context, id string) error {
	r.started = true
	return r.fakeRuntime.Start(ctx, id)
}

func (r *gateRuntime) InspectByName(ctx context.Context, name string) (*docker.ContainerState, error) {
	if r.loseReinspect && r.started {
		r.loseReinspect = false
		return nil, errors.New("docker daemon unavailable")
	}
	return r.fakeRuntime.InspectByName(ctx, name)
}

func (r *gateRuntime) Exec(ctx context.Context, id string, cmd []string) (io.ReadCloser, error) {
	if r.die {
		panic("process killed")
	}
	if r.cutPass == nil {
		return r.fakeRuntime.Exec(ctx, id, cmd)
	}
	r.cutPass()
	r.cutPass = nil
	return ctxBlockedReader{ctx: ctx}, nil
}

func (r *gateRuntime) Stop(ctx context.Context, id string, grace time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return r.fakeRuntime.Stop(ctx, id, grace)
}

func (r *gateRuntime) Remove(ctx context.Context, id string, force bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return r.fakeRuntime.Remove(ctx, id, force)
}

func gateFixture(t *testing.T, strategy string) (*store.DB, *gateRuntime, string) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "levelrail.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.SaveDesiredService(ctx, store.DesiredService{
		Name: "web", Image: "img:v2", Port: 80, Strategy: strategy, Hooks: &store.ServiceHooks{PreDeploy: "migrate"},
	}); err != nil {
		t.Fatalf("save: %v", err)
	}
	return db, &gateRuntime{fakeRuntime: newFakeRuntime(0)}, ContainerName("web", "img:v2", "")
}

func assertGateBlocked(t *testing.T, res reconcile.Result, err error, reason string) {
	t.Helper()
	if cond := conditionOf(t, res); err == nil || cond.Status != reconcile.ConditionFalse || cond.Reason != reason {
		t.Fatalf("result = %+v, err = %v, want blocked with %s", cond, err, reason)
	}
}

func assertGatePassed(t *testing.T, res reconcile.Result, err error) {
	t.Helper()
	if cond := conditionOf(t, res); err != nil || cond.Status != reconcile.ConditionTrue {
		t.Fatalf("result = %+v, err = %v, want ready", cond, err)
	}
}

func TestPreDeployGate_LostReinspectRunsCommandInANewContainer(t *testing.T) {
	for _, strategy := range []string{strategyBlueGreen, strategyRecreate, strategyRolling} {
		t.Run(strategy, func(t *testing.T) {
			ctx := context.Background()
			db, rt, target := gateFixture(t, strategy)
			rt.loseReinspect = true
			res, err := New("web", db, rt).Reconcile(ctx)
			assertGateBlocked(t, res, err, "InspectFailed")
			first, _ := rt.InspectByName(ctx, target)
			if first == nil || !first.Running || len(rt.execCalls) != 0 {
				t.Fatalf("setup: container = %+v, execs = %d, want it running without its command", first, len(rt.execCalls))
			}

			for range 2 {
				res, err = New("web", db, rt).Reconcile(ctx)
				assertGatePassed(t, res, err)
			}
			second, _ := rt.InspectByName(ctx, target)
			if second == nil || second.ID == first.ID || len(rt.execCalls) != 1 || rt.execCalls[0].containerID != second.ID {
				t.Fatalf("container = %+v, execs = %+v, want one run in a new container", second, rt.execCalls)
			}
		})
	}
}

func TestPreDeployGate_StoppedContainerWithoutARunIsNotRestarted(t *testing.T) {
	ctx := context.Background()
	db, rt, target := gateFixture(t, strategyBlueGreen)
	rt.seedLabeled(target, false, map[string]string{preDeployLabelKey: commandHash("migrate")})
	res, err := New("web", db, rt).Reconcile(ctx)
	assertGatePassed(t, res, err)
	if rt.createCalls != 1 || len(rt.execCalls) != 1 {
		t.Fatalf("creates = %d, execs = %d, want a new container that ran its command", rt.createCalls, len(rt.execCalls))
	}
}

func TestPreDeployGate_CutOffCommandWaitsForRetry(t *testing.T) {
	db, rt, target := gateFixture(t, strategyBlueGreen)
	old := ContainerName("web", "img:v1", "")
	rt.seed(old, true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt.cutPass = cancel
	if _, err := New("web", db, rt).Reconcile(ctx); err == nil {
		t.Fatal("cut off pass reported no error")
	}
	assertNames(t, "after the cut", rt.names(), []string{old})

	ctx = context.Background()
	for range 2 {
		res, err := New("web", db, rt).Reconcile(ctx)
		assertGateBlocked(t, res, err, reasonPreDeployFailed)
		if !strings.Contains(conditionOf(t, res).Message, "--retry-release") {
			t.Fatalf("message = %q, want the retry command", conditionOf(t, res).Message)
		}
	}
	if len(rt.execCalls) != 0 || rt.createCalls != 1 {
		t.Fatalf("execs = %d, creates = %d, want nothing rerun before the retry", len(rt.execCalls), rt.createCalls)
	}

	if ok, err := db.ClearInterruptedPreDeployRuns(ctx, "web", "img:v2"); err != nil || !ok {
		t.Fatalf("clear = %v, %v", ok, err)
	}
	res, err := New("web", db, rt).Reconcile(ctx)
	assertGatePassed(t, res, err)
	if len(rt.execCalls) != 1 {
		t.Fatalf("execs after the retry = %d, want 1", len(rt.execCalls))
	}
	assertNames(t, "after the retry", rt.names(), []string{target})
}

func TestPreDeployGate_BlockedReleaseRestoresTheStoppedOne(t *testing.T) {
	for _, strategy := range []string{strategyBlueGreen, strategyRolling} {
		t.Run(strategy, func(t *testing.T) {
			db, rt, target := gateFixture(t, strategy)
			svc, err := db.GetDesiredService(context.Background(), "web")
			if err != nil {
				t.Fatal(err)
			}
			svc.Volumes = []store.ServiceVolume{{Name: "data", ContainerPath: "/data"}}
			if err := db.SaveDesiredService(context.Background(), *svc); err != nil {
				t.Fatal(err)
			}
			// The same image under another nonce, as after a settings change.
			old := ContainerName("web", "img:v2", "n1")
			rt.seed(old, true)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			rt.cutPass = func() {
				// The process ends before the old release is started again.
				rt.startErr = errors.New("control plane stopped")
				cancel()
			}
			if _, err := New("web", db, rt).Reconcile(ctx); err == nil {
				t.Fatal("cut off pass reported no error")
			}
			assertNames(t, "after the cut", rt.names(), []string{old})
			if isRunning(rt.fakeRuntime, old) {
				t.Fatal("setup: the old release was already restored")
			}

			ctx = context.Background()
			res, err := New("web", db, rt).Reconcile(ctx)
			assertGateBlocked(t, res, err, reasonPreDeployFailed)
			if msg := conditionOf(t, res).Message; !strings.Contains(msg, "control plane stopped") {
				t.Fatalf("message = %q, want the failed restore", msg)
			}
			rt.startErr = nil
			starts := rt.startCalls
			for range 2 {
				res, err = New("web", db, rt).Reconcile(ctx)
				assertGateBlocked(t, res, err, reasonPreDeployFailed)
				if !isRunning(rt.fakeRuntime, old) || rt.startCalls != starts+1 {
					t.Fatalf("old running = %v, starts = %d, want it started once", isRunning(rt.fakeRuntime, old), rt.startCalls-starts)
				}
			}

			if ok, err := db.ClearInterruptedPreDeployRuns(ctx, "web", "img:v2"); err != nil || !ok {
				t.Fatalf("clear = %v, %v", ok, err)
			}
			res, err = New("web", db, rt).Reconcile(ctx)
			assertGatePassed(t, res, err)
			assertNames(t, "after the retry", rt.names(), []string{target})
		})
	}
}

// The process dies during the command, so nothing cleans up, and a prune runs before the time limit ends.
func TestPreDeployGate_KilledProcessRestoresTheStoppedRelease(t *testing.T) {
	for _, strategy := range []string{strategyBlueGreen, strategyRolling} {
		t.Run(strategy, func(t *testing.T) {
			ctx := context.Background()
			db, rt, target := gateFixture(t, strategy)
			svc, err := db.GetDesiredService(ctx, "web")
			if err != nil {
				t.Fatal(err)
			}
			svc.Volumes = []store.ServiceVolume{{Name: "data", ContainerPath: "/data"}}
			if err := db.SaveDesiredService(ctx, *svc); err != nil {
				t.Fatal(err)
			}
			if err := db.UpsertHookRun(ctx, store.HookRun{
				ServiceName: "web", HookType: store.HookTypePreDeploy, Command: "migrate", Success: true, RanAt: time.Now(),
			}); err != nil {
				t.Fatal(err)
			}
			old := ContainerName("web", "img:v1", "")
			rt.seed(old, true)
			rt.die = true
			func() {
				defer func() {
					if recover() == nil {
						t.Fatal("setup: the command never started")
					}
				}()
				_, _ = New("web", db, rt).Reconcile(ctx)
			}()
			rt.die = false
			if isRunning(rt.fakeRuntime, old) || !isRunning(rt.fakeRuntime, target) {
				t.Fatalf("setup: containers = %v, want only the new one running", rt.names())
			}

			keep, err := db.ReleasedContainerNames(ctx)
			if err != nil {
				t.Fatal(err)
			}
			stopped, err := rt.InspectByName(ctx, old)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(keep, old) {
				if err := rt.Remove(ctx, stopped.ID, true); err != nil {
					t.Fatal(err)
				}
			}
			restarted := func(limit time.Duration) *Controller {
				return New("web", db, rt, WithHookRunRecorder(db),
					WithHookTimeoutSource(func(context.Context) time.Duration { return limit }))
			}
			res, err := restarted(time.Hour).Reconcile(ctx)
			assertGateBlocked(t, res, err, reasonPreDeployRunning)
			for range 2 {
				res, err = restarted(time.Nanosecond).Reconcile(ctx)
				assertGateBlocked(t, res, err, reasonPreDeployFailed)
				assertNames(t, "after the time limit", rt.names(), []string{old})
				if !isRunning(rt.fakeRuntime, old) {
					t.Fatal("the stopped release was not started again")
				}
			}
			runs, err := db.GetHookRuns(ctx, "web")
			if err != nil || len(runs) != 1 || runs[0].Success {
				t.Fatalf("hook runs = %+v, %v, want the cut off command shown as failed", runs, err)
			}
		})
	}
}

func TestPreDeployGate_RestoreLeavesAnotherRunningReleaseAlone(t *testing.T) {
	rt := newFakeRuntime(0)
	old, other := ContainerName("web", "img:v1", ""), ContainerName("web", "img:v0", "")
	rt.seed(old, false)
	rt.seed(other, true)
	desired := &store.DesiredService{Name: "web", Image: "img:v2"}
	if err := New("web", &fakeStore{}, rt).restoreNamed(context.Background(), desired, old); err != nil || rt.startCalls != 0 {
		t.Fatalf("restore = %v, starts = %d, want nothing started beside %s", err, rt.startCalls, other)
	}
}

func TestPreDeployGate_RestoreNeverRerunsAOneShot(t *testing.T) {
	old := ContainerName("web", "img:v1", "")
	for _, restart := range []string{"", store.RestartPolicyNo} {
		rt := newFakeRuntime(0)
		rt.seed(old, false)
		desired := &store.DesiredService{Name: "web", Image: "img:v2", Health: &store.ServiceHealth{Restart: restart}}
		want := 1
		if desired.RunsToCompletion() {
			want = 0
		}
		if err := New("web", &fakeStore{}, rt).restoreNamed(context.Background(), desired, old); err != nil || rt.startCalls != want {
			t.Errorf("restart %q: restore = %v, starts = %d, want %d", restart, err, rt.startCalls, want)
		}
	}
}

func TestPreDeployGate_RestartDuringCommand(t *testing.T) {
	ctx := context.Background()
	db, rt, target := gateFixture(t, strategyRecreate)
	rt.seedLabeled(target, true, map[string]string{preDeployLabelKey: commandHash("migrate")})
	state, _ := rt.InspectByName(ctx, target)
	if err := db.SavePreDeployContainerRun(ctx, store.PreDeployContainerRun{
		ContainerID: state.ID, ServiceName: "web", ReleaseID: "img:v2", CommandHash: commandHash("migrate"),
		Status: store.PreDeployStarted, StartedAt: time.Now().Add(-time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	limit := func(d time.Duration) Option {
		return WithHookTimeoutSource(func(context.Context) time.Duration { return d })
	}
	res, err := New("web", db, rt, limit(time.Hour)).Reconcile(ctx)
	assertGateBlocked(t, res, err, reasonPreDeployRunning)
	if !isRunning(rt.fakeRuntime, target) {
		t.Fatal("container removed while its command may still be running")
	}
	res, err = New("web", db, rt, limit(time.Second)).Reconcile(ctx)
	assertGateBlocked(t, res, err, reasonPreDeployFailed)
	if rt.count() != 0 || len(rt.execCalls) != 0 {
		t.Fatalf("containers = %v, execs = %d, want it removed and nothing rerun", rt.names(), len(rt.execCalls))
	}
}

// finishFails loses the write that records a finished command.
type finishFails struct{ *store.DB }

func (f finishFails) FinishPreDeployContainerRun(context.Context, string, string) error {
	return errors.New("disk full")
}

func TestPreDeployGate_UnrecordedSuccessDoesNotTakeOver(t *testing.T) {
	ctx := context.Background()
	db, rt, _ := gateFixture(t, strategyBlueGreen)
	old := ContainerName("web", "img:v1", "")
	rt.seed(old, true)
	res, err := New("web", finishFails{db}, rt).Reconcile(ctx)
	assertGateBlocked(t, res, err, reasonPreDeployFailed)
	assertNames(t, "after the lost write", rt.names(), []string{old})
	res, err = New("web", db, rt).Reconcile(ctx)
	assertGateBlocked(t, res, err, reasonPreDeployFailed)
	if len(rt.execCalls) != 1 {
		t.Fatalf("execs = %d, want no automatic rerun", len(rt.execCalls))
	}
}

func TestPreDeployGate_FailedCommandStillRetriesByItself(t *testing.T) {
	ctx := context.Background()
	db, rt, _ := gateFixture(t, strategyBlueGreen)
	rt.execExitCode = 1
	res, err := New("web", db, rt).Reconcile(ctx)
	assertGateBlocked(t, res, err, reasonPreDeployFailed)
	rt.execExitCode = 0
	res, err = New("web", db, rt).Reconcile(ctx)
	assertGatePassed(t, res, err)
}

func TestPreDeployGate_ContainersFromBeforeTheLabelStay(t *testing.T) {
	for _, running := range []bool{true, false} {
		db, rt, target := gateFixture(t, strategyBlueGreen)
		rt.seed(target, running)
		res, err := New("web", db, rt).Reconcile(context.Background())
		assertGatePassed(t, res, err)
		if rt.createCalls != 0 || rt.removeCalls != 0 || len(rt.execCalls) != 0 {
			t.Fatalf("running=%v: creates = %d, removes = %d, execs = %d, want it left alone", running, rt.createCalls, rt.removeCalls, len(rt.execCalls))
		}
	}
}

func TestPreDeployGate_KilledCommandIsNotRerun(t *testing.T) {
	ctx := context.Background()
	db, rt, _ := gateFixture(t, strategyBlueGreen)
	rt.execExitCode = 137
	first := New("web", db, rt)
	res, err := first.Reconcile(ctx)
	assertGateBlocked(t, res, err, reasonPreDeployFailed)
	if !first.PreDeployPending() {
		t.Fatal("a failed command must keep other nodes waiting")
	}
	rt.execExitCode = 0
	res, err = New("web", db, rt).Reconcile(ctx)
	assertGateBlocked(t, res, err, reasonPreDeployFailed)
	if len(rt.execCalls) != 1 {
		t.Fatalf("execs = %d, want no automatic rerun", len(rt.execCalls))
	}
}

func TestHookKilledOnlyBySignalCodes(t *testing.T) {
	rt := newFakeRuntime(0)
	target := ContainerName("web", "img:v1", "")
	rt.seed(target, true)
	state, _ := rt.InspectByName(context.Background(), target)
	c := New("web", &fakeStore{}, rt)
	for code, want := range map[int]bool{1: false, 128: false, 129: true, 192: true, 193: false, 255: false} {
		if got := c.hookKilled(context.Background(), state.ID, code); got != want {
			t.Errorf("hookKilled(%d) = %v, want %v", code, got, want)
		}
	}
	if !c.hookKilled(context.Background(), "gone", 1) {
		t.Error("a container gone during the command must count as killed")
	}
}

// limitRuntime calls during while a deploy command runs.
type limitRuntime struct {
	*fakeRuntime
	during func()
}

func (r limitRuntime) Exec(ctx context.Context, id string, cmd []string) (io.ReadCloser, error) {
	r.during()
	return r.fakeRuntime.Exec(ctx, id, cmd)
}

func (r limitRuntime) RunToCompletion(context.Context, docker.ContainerSpec, int) (docker.RunOutcome, error) {
	r.during()
	return docker.RunOutcome{OutputCaptured: true}, nil
}

func TestDeployCommandsKeepTheirOwnTimeLimit(t *testing.T) {
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	commands := map[string]func(*Controller, context.Context) error{
		"release": func(c *Controller, ctx context.Context) error {
			_, err := c.runRelease(ctx, desired, appspec.Process{Command: []string{"migrate"}})
			return err
		},
		"init container": func(c *Controller, ctx context.Context) error {
			return c.runInitContainer(ctx, desired, desired.Image, "setup", []string{"setup"}, nil, time.Hour)
		},
		"post-deploy hook": func(c *Controller, ctx context.Context) error {
			return c.runHook(ctx, "cid", store.HookTypePostDeploy, "notify", "")
		},
	}
	for name, run := range commands {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := reconcile.NewRunContext(context.Background(), time.Minute)
			defer cancel()
			call := &spreadCall{cancel: cancel}
			ctx = context.WithValue(ctx, spreadShieldKey{}, spreadShield{state: NewSpreadNodeState(context.Background()), call: call})
			ran := false
			rt := limitRuntime{fakeRuntime: newFakeRuntime(0), during: func() {
				ran = true
				if end, ok := ctx.Deadline(); !ok || time.Until(end) < 30*time.Minute || !call.shielded {
					t.Errorf("pass ends in %v, shielded = %v, want the command's own hour", time.Until(end), call.shielded)
				}
			}}
			c := New("web", &fakeStore{svc: desired}, rt, WithHookTimeoutSource(func(context.Context) time.Duration { return time.Hour }))
			if err := run(c, ctx); err != nil || !ran || call.shielded {
				t.Fatalf("err = %v, ran = %v, still shielded = %v", err, ran, call.shielded)
			}
		})
	}
}

func TestPreDeployGate_RunningContainerWithoutARecordIsKept(t *testing.T) {
	ctx := context.Background()
	for _, proven := range []bool{true, false} {
		db, rt, target := gateFixture(t, strategyRecreate)
		rec := &provenRecorder{}
		pass := func() (reconcile.Result, error) { return New("web", db, rt, WithGateRecorder(rec)).Reconcile(ctx) }
		res, err := pass()
		assertGatePassed(t, res, err)
		state, _ := rt.InspectByName(ctx, target)
		if err := db.ForgetPreDeployContainerRun(ctx, state.ID); err != nil {
			t.Fatal(err)
		}
		if !proven {
			rec.proven = ""
		}
		for range 2 {
			res, err = pass()
			if proven {
				assertGatePassed(t, res, err)
			} else {
				assertGateBlocked(t, res, err, reasonPreDeployFailed)
			}
			if now, _ := rt.InspectByName(ctx, target); now == nil || now.ID != state.ID || !now.Running {
				t.Fatalf("proven=%v: container = %+v, want it left running", proven, now)
			}
		}
		if proven {
			continue
		}
		if ok, err := db.ClearInterruptedPreDeployRuns(ctx, "web", "img:v2"); err != nil || !ok {
			t.Fatalf("clear = %v, %v", ok, err)
		}
		res, err = pass()
		assertGatePassed(t, res, err)
		if len(rt.execCalls) != 2 {
			t.Fatalf("execs = %d, want the retry to run the command again", len(rt.execCalls))
		}
	}
}

func TestPreDeployGate_RestoreReportsARefusedRelease(t *testing.T) {
	ctx := context.Background()
	db, rt, target := gateFixture(t, strategyBlueGreen)
	rt.seedLabeled(target, false, map[string]string{preDeployLabelKey: "h"})
	state, _ := rt.InspectByName(ctx, target)
	c := New("web", db, rt)
	if err := c.restoreReleased(ctx, []docker.ContainerState{*state}); err != nil || rt.startCalls != 1 {
		t.Fatalf("restore without a record = %v, starts = %d, want it started", err, rt.startCalls)
	}
	if err := db.SavePreDeployContainerRun(ctx, store.PreDeployContainerRun{
		ContainerID: state.ID, ServiceName: "web", Status: store.PreDeployInterrupted, StartedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.restoreReleased(ctx, []docker.ContainerState{*state}); err == nil || rt.startCalls != 1 {
		t.Fatalf("restore of a cut off release = %v, starts = %d, want an error and no start", err, rt.startCalls)
	}
}

func TestSpreadHoldsOtherNodesUntilThePreDeployCommandFinished(t *testing.T) {
	svc := spreadSvc(2)
	svc.Hooks = &store.ServiceHooks{PreDeploy: "migrate"}
	h := newSpreadHarness(svc, []string{"", "n1"})
	h.rts[""] = newFakeRuntime(0)
	h.rts[""].execExitCode = 1
	if _, err := h.controller().Reconcile(context.Background()); err == nil {
		t.Fatal("failed command reported no error")
	}
	if rt := h.rts["n1"]; rt != nil && rt.count() != 0 {
		t.Fatalf("n1 containers = %v, want none before the command finished", rt.names())
	}
	h.rts[""].execExitCode = 0
	if _, err := h.controller().Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt := h.rts["n1"]; rt == nil || rt.count() != 1 {
		t.Fatal("n1 got no replica after the command finished")
	}
}

func TestSpreadObserveSparesARunningPreDeployCommand(t *testing.T) {
	state := NewSpreadNodeState(context.Background())
	svc := *spreadSvc(1)
	state.Observe([]store.DesiredService{svc})
	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	call := state.start("web", "n1", cancel)
	done := shieldSpreadCall(context.WithValue(runCtx, spreadShieldKey{}, spreadShield{state: state, call: call}))
	state.detach(call)
	svc.Image = "img:v2"
	state.Observe([]store.DesiredService{svc})
	if runCtx.Err() != nil {
		t.Fatal("a settings save cut the running command")
	}
	done()
	if runCtx.Err() == nil {
		t.Fatal("stale call still open after the command finished")
	}
}

func TestPreDeployGate_WakeIsRecordedAsSkipped(t *testing.T) {
	ctx := context.Background()
	db, rt, target := gateFixture(t, strategyBlueGreen)
	rec := &provenRecorder{}
	pass := func(opts ...Option) {
		t.Helper()
		res, err := New("web", db, rt, append(opts, WithGateRecorder(rec))...).Reconcile(ctx)
		assertGatePassed(t, res, err)
	}
	pass()
	state, _ := rt.InspectByName(ctx, target)
	if err := rt.Remove(ctx, state.ID, true); err != nil {
		t.Fatal(err)
	}
	pass(WithWakeProbe(wokeAt{time.Now()}, time.Millisecond))
	state, _ = rt.InspectByName(ctx, target)
	run, err := db.GetPreDeployContainerRun(ctx, state.ID)
	if err != nil || run == nil || run.Status != store.PreDeploySkipped {
		t.Fatalf("run = %+v, %v, want skipped", run, err)
	}
	pass()
	if len(rt.execCalls) != 1 {
		t.Fatalf("execs = %d, want only the first deploy's", len(rt.execCalls))
	}
}
