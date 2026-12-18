package application

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbadvisor/migrationlint"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// fakeHookRunRecorder captures every UpsertHookRun call, the same
// hand-written-fake-not-mocking-framework pattern fakeStore/fakeRuntime
// already establish in controller_test.go.
type fakeHookRunRecorder struct {
	runs []store.HookRun
	err  error
}

func (f *fakeHookRunRecorder) UpsertHookRun(_ context.Context, run store.HookRun) error {
	f.runs = append(f.runs, run)
	return f.err
}

func TestController_Reconcile_PreDeployHook_Success_RunsBeforeCutover(t *testing.T) {
	rt := newFakeRuntime(0)
	recorder := &fakeHookRunRecorder{}
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Hooks: &store.ServiceHooks{PreDeploy: "rails db:migrate"},
	}
	rt.execOutput = "migrated\n"
	c := New("web", &fakeStore{svc: desired}, rt, WithHookRunRecorder(recorder))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
	if len(rt.execCalls) != 1 {
		t.Fatalf("execCalls = %d, want 1", len(rt.execCalls))
	}
	if got := rt.execCalls[0].cmd; len(got) != 3 || got[0] != "sh" || got[1] != "-c" || got[2] != "rails db:migrate" {
		t.Errorf("exec cmd = %v, want [sh -c \"rails db:migrate\"]", got)
	}
	if rt.count() != 1 {
		t.Errorf("container count = %d, want 1 (the hook must not block a successful deploy)", rt.count())
	}
	if len(recorder.runs) != 1 {
		t.Fatalf("recorded runs = %d, want 1", len(recorder.runs))
	}
	run := recorder.runs[0]
	if run.ServiceName != "web" || run.HookType != store.HookTypePreDeploy || !run.Success || run.Output != "migrated\n" {
		t.Errorf("recorded run = %+v, want a successful pre_deploy run for web with output %q", run, "migrated\n")
	}
}

// TestController_Reconcile_PreDeployHook_Failure_BlocksCutover is the
// core safety property this feature exists for: a failing pre-deploy
// hook must never let the new container become the one serving traffic,
// so the old container must survive untouched and the new one must be
// rolled back.
func TestController_Reconcile_PreDeployHook_Failure_BlocksCutover(t *testing.T) {
	rt := newFakeRuntime(0)
	oldTarget := ContainerName("web", "img:v1", "")
	rt.seed(oldTarget, true)

	recorder := &fakeHookRunRecorder{}
	desired := &store.DesiredService{
		Name: "web", Image: "img:v2", Port: 80,
		Hooks: &store.ServiceHooks{PreDeploy: "rails db:migrate"},
	}
	rt.execExitCode = 1
	rt.execStderr = "migration failed: relation does not exist"
	c := New("web", &fakeStore{svc: desired}, rt, WithHookRunRecorder(recorder))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want an error")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "PreDeployHookFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=PreDeployHookFailed", cond)
	}

	names := rt.names()
	if len(names) != 1 || names[0] != oldTarget {
		t.Errorf("containers after failed pre-deploy hook = %v, want only the old container %q to survive", names, oldTarget)
	}
	newTarget := ContainerName("web", "img:v2", "")
	if state, _ := rt.InspectByName(context.Background(), newTarget); state != nil {
		t.Errorf("new container %q still exists, want it rolled back after the hook failed", newTarget)
	}

	if len(recorder.runs) != 1 || recorder.runs[0].Success {
		t.Errorf("recorded runs = %+v, want exactly one failed pre_deploy run", recorder.runs)
	}
	if got := recorder.runs[0].ExitCode; got != 1 {
		t.Errorf("recorded exit code = %d, want 1", got)
	}
}

// TestController_Reconcile_PreDeployHook_RunsOnceAcrossReplicas asserts
// the multi-replica semantics this design deliberately chose: a hook
// like a database migration must run exactly once per deploy, never once
// per replica, even though every replica gets a freshly created
// container from the same new image.
func TestController_Reconcile_PreDeployHook_RunsOnceAcrossReplicas(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80, Replicas: 3,
		Hooks: &store.ServiceHooks{PreDeploy: "migrate"},
	}
	c := New("web", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.count() != 3 {
		t.Fatalf("container count = %d, want 3", rt.count())
	}
	if len(rt.execCalls) != 1 {
		t.Errorf("execCalls = %d, want 1 (hook must run once per deploy, not once per replica)", len(rt.execCalls))
	}
}

// TestController_Reconcile_PreDeployHook_NotRunOnPlainRestart covers the
// "created is narrower than justDeployed" distinction ensureReplicaRunning's
// own comment documents: a container that merely needed Start (never
// destroyed, e.g. recovering from a crash) is not a new deploy, so a
// configured pre-deploy hook must not re-run.
func TestController_Reconcile_PreDeployHook_NotRunOnPlainRestart(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Hooks: &store.ServiceHooks{PreDeploy: "migrate"},
	}
	target := ContainerName("web", "img:v1", "")
	rt.seed(target, false) // exists, stopped: the crash-recovery case
	c := New("web", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if len(rt.execCalls) != 0 {
		t.Errorf("execCalls = %d, want 0 (an ordinary restart of an already-existing container must not re-run the pre-deploy hook)", len(rt.execCalls))
	}
}

func TestController_Reconcile_PostDeployHook_Success(t *testing.T) {
	rt := newFakeRuntime(0)
	recorder := &fakeHookRunRecorder{}
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Hooks: &store.ServiceHooks{PostDeploy: "notify-slack"},
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithHookRunRecorder(recorder))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
	if len(rt.execCalls) != 1 {
		t.Fatalf("execCalls = %d, want 1", len(rt.execCalls))
	}
	if len(recorder.runs) != 1 || recorder.runs[0].HookType != store.HookTypePostDeploy || !recorder.runs[0].Success {
		t.Errorf("recorded runs = %+v, want one successful post_deploy run", recorder.runs)
	}
}

// TestController_Reconcile_PostDeployHook_Failure_KeepsStatusTrueButReports
// is this feature's deliberate, documented asymmetry with a pre-deploy
// failure: the deploy already cut over successfully by the time the
// post-deploy hook runs, so a failure there must not tear the healthy
// container back down, only surface loudly (a real error, a non-True-
// staying Reason change) rather than being swallowed, matching the
// RunningStaleCleanupFailed/DeployedMetricRecordFailed precedent already
// established in this file.
func TestController_Reconcile_PostDeployHook_Failure_KeepsStatusTrueButReports(t *testing.T) {
	rt := newFakeRuntime(0)
	recorder := &fakeHookRunRecorder{}
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Hooks: &store.ServiceHooks{PostDeploy: "warm-cache"},
	}
	rt.execExitCode = 2
	rt.execStderr = "cache endpoint unreachable"
	c := New("web", &fakeStore{svc: desired}, rt, WithHookRunRecorder(recorder))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want an error")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue {
		t.Errorf("condition.Status = %v, want True: a failed post-deploy hook must not undo an already-successful cutover", cond.Status)
	}
	if cond.Reason != "PostDeployHookFailed" {
		t.Errorf("condition.Reason = %q, want PostDeployHookFailed", cond.Reason)
	}
	if rt.count() != 1 {
		t.Errorf("container count = %d, want 1: the healthy container must survive a post-deploy hook failure", rt.count())
	}
	if len(recorder.runs) != 1 || recorder.runs[0].Success {
		t.Errorf("recorded runs = %+v, want exactly one failed post_deploy run", recorder.runs)
	}
}

// TestController_Reconcile_HookRunRecorder_NotConfigured_StillGatesDeploy
// asserts WithHookRunRecorder's own doc comment: persistence is optional,
// the hook's actual gating behavior is not.
func TestController_Reconcile_HookRunRecorder_NotConfigured_StillGatesDeploy(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Hooks: &store.ServiceHooks{PreDeploy: "migrate"},
	}
	rt.execExitCode = 1
	c := New("web", &fakeStore{svc: desired}, rt) // no WithHookRunRecorder

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want an error")
	}
	cond := conditionOf(t, result)
	if cond.Reason != "PreDeployHookFailed" {
		t.Errorf("condition = %+v, want Reason=PreDeployHookFailed even with no recorder configured", cond)
	}
	if rt.count() != 0 {
		t.Errorf("container count = %d, want 0 (rolled back)", rt.count())
	}
}

// TestController_Reconcile_PreDeployHook_TransportFailure covers Exec
// itself failing (the exec session never started), distinct from the
// command running and exiting nonzero: both must block cutover, but this
// path never reaches a real ExecExitError.
func TestController_Reconcile_PreDeployHook_TransportFailure(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Hooks: &store.ServiceHooks{PreDeploy: "migrate"},
	}
	rt.execErr = errors.New("docker daemon unreachable")
	c := New("web", &fakeStore{svc: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want an error")
	}
	cond := conditionOf(t, result)
	if cond.Reason != "PreDeployHookFailed" {
		t.Errorf("condition = %+v, want Reason=PreDeployHookFailed", cond)
	}
	if rt.count() != 0 {
		t.Errorf("container count = %d, want 0 (rolled back)", rt.count())
	}
}

// TestController_Reconcile_NoHooks_NeverCallsExec is the baseline
// regression check: a service with no Hooks configured must behave
// exactly as it did before this feature existed, never touching Exec at
// all.
func TestController_Reconcile_NoHooks_NeverCallsExec(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	c := New("web", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if len(rt.execCalls) != 0 {
		t.Errorf("execCalls = %d, want 0", len(rt.execCalls))
	}
}

func TestController_Reconcile_PreDeployCheck(t *testing.T) {
	for _, mode := range []string{migrationlint.ModeWarn, migrationlint.ModeBlock} {
		t.Run(mode, func(t *testing.T) {
			rt := newFakeRuntime(0)
			oldTarget := ContainerName("web", "img:v1", "")
			rt.seed(oldTarget, true)
			recorder := &fakeHookRunRecorder{}
			desired := &store.DesiredService{
				Name: "web", Image: "img:v2", Port: 80,
				Hooks: &store.ServiceHooks{PreDeploy: `psql -c "drop table users"`},
			}
			c := New("web", &fakeStore{svc: desired}, rt, WithHookRunRecorder(recorder),
				WithPreDeployCheck(func(_ context.Context, command string) (string, error) {
					return migrationlint.CheckCommand(mode, command, 10)
				}))

			_, err := c.Reconcile(context.Background())
			blocked := mode == migrationlint.ModeBlock
			if blocked != errors.Is(err, migrationlint.ErrBlocked) {
				t.Fatalf("Reconcile() error = %v, blocked want %v", err, blocked)
			}
			if wantExec := map[bool]int{true: 0, false: 1}[blocked]; len(rt.execCalls) != wantExec {
				t.Errorf("execCalls = %d, want %d", len(rt.execCalls), wantExec)
			}
			if len(recorder.runs) != 1 || recorder.runs[0].Success == blocked || !strings.Contains(recorder.runs[0].Output, migrationlint.KindDropTable) {
				t.Errorf("recorded runs = %+v", recorder.runs)
			}
			if state, _ := rt.InspectByName(context.Background(), oldTarget); blocked && (state == nil || rt.count() != 1) {
				t.Errorf("containers = %v, want only the old one after a blocked hook", rt.names())
			}
		})
	}
}

// imageRuntime reports a fixed running image ID, as Docker does.
type imageRuntime struct {
	*fakeRuntime
	imageID string
}

func (r imageRuntime) InspectByName(ctx context.Context, name string) (*docker.ContainerState, error) {
	state, err := r.fakeRuntime.InspectByName(ctx, name)
	if state == nil {
		return state, err
	}
	cp := *state
	cp.ImageID = r.imageID
	return &cp, err
}

// Each step starts on an empty runtime, as after a host loss, with block mode switched on after the first.
func TestPreDeployBlockModeExemptions(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "levelrail.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	const original, changed = `psql -c "drop table a"`, `psql -c "drop table b"`
	mode := migrationlint.ModeWarn
	pass := func(image, imageID, hook string) (int, error) {
		t.Helper()
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: image, Port: 80, Hooks: &store.ServiceHooks{PreDeploy: hook}}); err != nil {
			t.Fatalf("save: %v", err)
		}
		rt := newFakeRuntime(0)
		c := New("web", db, imageRuntime{rt, imageID}, WithHookRunRecorder(db),
			WithPreDeployCheck(func(_ context.Context, command string) (string, error) {
				return migrationlint.CheckCommand(mode, command, 10)
			}))
		_, err := c.Reconcile(ctx)
		return len(rt.execCalls), err
	}
	serve := func(id, image, imageID string) {
		t.Helper()
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: id, ServiceName: "web", Image: image, Source: store.DeployAttemptSourceManual, Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now()}); err != nil {
			t.Fatalf("attempt: %v", err)
		}
		if err := db.RecordRollout(ctx, "web", image, store.RolloutStateServing, imageID); err != nil {
			t.Fatalf("rollout: %v", err)
		}
	}
	if n, err := pass("web:latest", "sha256:one", original); err != nil || n != 1 {
		t.Fatalf("first release: exec %d err %v", n, err)
	}
	serve("da_one", "web:latest", "sha256:one")
	if n, err := pass("web:v2", "sha256:two", "true"); err != nil || n != 1 {
		t.Fatalf("second release: exec %d err %v", n, err)
	}
	serve("da_two", "web:v2", "sha256:two")
	mode = migrationlint.ModeBlock

	tests := []struct {
		name, image, imageID, hook string
		execs                      int
		blocked                    bool
	}{
		{"host recovery of the same digest", "web:latest", "sha256:one", original, 1, false},
		{"rollback", "web:latest", "sha256:one", original, 1, false},
		{"changed command on a served release is not run", "web:latest", "sha256:one", changed, 0, false},
		{"moved tag", "web:latest", "sha256:three", original, 0, true},
		{"unknown digest", "web:latest", "", original, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n, err := pass(tt.image, tt.imageID, tt.hook)
			if n != tt.execs || errors.Is(err, migrationlint.ErrBlocked) != tt.blocked || (!tt.blocked && err != nil) {
				t.Fatalf("exec %d err %v", n, err)
			}
		})
	}
}

func TestReleaseCommandBlockedByCheck(t *testing.T) {
	ctx := context.Background()
	db, rt := processFixture(t)
	procs := map[string]appspec.Process{"release": {Command: []string{"/bin/sh", "-c", `psql -c "drop table a"`}}}
	if err := db.SaveServiceProcesses(ctx, "shop", "shop:v2", procs); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "shop", Image: "shop:v2", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	ctrl := New("shop", db, rt, WithPreDeployCheck(func(_ context.Context, command string) (string, error) {
		return migrationlint.CheckCommand(migrationlint.ModeBlock, command, 10)
	}))
	for range 2 {
		res, err := ctrl.Reconcile(ctx)
		if err == nil || res.Conditions[0].Reason != reasonReleaseFailed {
			t.Fatalf("result = %+v, err = %v", res, err)
		}
	}
	run, err := db.GetReleaseRun(ctx, "shop", "shop:v2")
	if err != nil || run == nil || run.Status != store.ReleaseFailed || rt.runs != 0 {
		t.Fatalf("run = %+v, runs = %d, err = %v", run, rt.runs, err)
	}
}

// blockingExecRuntime makes Exec hang until its context ends, like a stuck migration.
type blockingExecRuntime struct{ *fakeRuntime }

type ctxBlockedReader struct{ ctx context.Context }

func (r ctxBlockedReader) Read([]byte) (int, error) { <-r.ctx.Done(); return 0, r.ctx.Err() }
func (ctxBlockedReader) Close() error               { return nil }

func (blockingExecRuntime) Exec(ctx context.Context, _ string, _ []string) (io.ReadCloser, error) {
	return ctxBlockedReader{ctx: ctx}, nil
}

func TestController_HookTimeoutSourceReadLive(t *testing.T) {
	short := func(context.Context) time.Duration { return 10 * time.Millisecond }
	c := New("web", &fakeStore{}, blockingExecRuntime{newFakeRuntime(0)}, WithHookTimeoutSource(short))
	start := time.Now()
	err := c.runHook(context.Background(), "cid", store.HookTypePreDeploy, "sleep 999", "")
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Errorf("runHook err = %v after %v, want a deadline error after about 10ms", err, time.Since(start))
	}

	zero := New("web", &fakeStore{}, newFakeRuntime(0), WithHookTimeoutSource(func(context.Context) time.Duration { return 0 }))
	if got := zero.hookLimit(context.Background()); got != defaultHookTimeout {
		t.Errorf("hookLimit with a zero source = %v, want the default", got)
	}
}
