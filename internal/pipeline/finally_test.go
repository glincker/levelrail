package pipeline

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type fakeOps struct {
	secretsDenied error
	jobs          []string
	releases      []ReleaseRequest
	grant         error
}

func (f *fakeOps) AuthorizeSecretRefs(context.Context, store.Pipeline) error {
	return f.secretsDenied
}

func (f *fakeOps) AuthorizeSaved(context.Context, store.Pipeline, Privileged) error {
	return f.grant
}

func (f *fakeOps) DraftRelease(_ context.Context, req ReleaseRequest, _ func(string)) (string, error) {
	f.releases = append(f.releases, req)
	return "https://git.example.com/r/" + req.Tag, nil
}

func (f *fakeOps) Backup(context.Context, string, string, string, func(string)) (string, error) {
	return "bkh_1", nil
}

func (f *fakeOps) RunJob(_ context.Context, app string, cmd []string, _ func(string)) error {
	f.jobs = append(f.jobs, app+"|"+cmd[2])
	return nil
}

func TestFinallyRunsAfterFailureAndKeepsResult(t *testing.T) {
	t.Parallel()
	h := newHarness(t, okHandler)
	run := h.start(h.save(`
version: 1
jobs:
  t:
    image: alpine
    steps:
      - run: exit 3
    finally:
      - run: echo cleanup
      - uses: notify
        with: { message: done, on: failure }
`), StartOptions{})
	got := h.done(run.ID)
	if got.Status != store.PipelineStatusFailed || !strings.Contains(got.Reason, "exit 3") {
		t.Fatalf("run = %s (%s)\n%s", got.Status, got.Reason, h.dump(run.ID))
	}
	if h.rt.ran("echo cleanup") != 1 || len(h.act.notifies) != 1 {
		t.Fatalf("finally did not run\n%s", h.dump(run.ID))
	}
	if h.rt.liveContainers() != 0 {
		t.Errorf("containers leaked: %d", h.rt.liveContainers())
	}
}

func TestOpsStepsAndPrivilegedTargets(t *testing.T) {
	t.Parallel()
	src := `
version: 1
jobs:
  t:
    steps:
      - uses: backup
        with: { database: main, target: tgt }
    finally:
      - uses: run-job
        with: { command: ./m.sh, app: worker }
`
	def, issues := Validate([]byte(src))
	if len(issues) > 0 {
		t.Fatalf("issues = %v", issues)
	}
	got := PrivilegedSteps(def, "web")
	apps, dbs := got.JobApps, got.Databases
	if strings.Join(apps, ",") != "worker" || strings.Join(dbs, ",") != "main" || strings.Join(TargetApps(def, "web"), ",") != "worker" {
		t.Fatalf("apps = %v dbs = %v", apps, dbs)
	}
	if _, issues := Validate([]byte(strings.Replace(src, "./m.sh", `"${{ inputs.cmd }}"`, 1))); len(issues) == 0 {
		t.Fatal("an expression command must be refused")
	}
	h := newHarness(t, okHandler)
	ops := &fakeOps{}
	h.e.cfg.Ops = ops
	run := h.start(h.save(src), StartOptions{})
	if got := h.done(run.ID); got.Status != store.PipelineStatusSucceeded || len(ops.jobs) != 1 {
		t.Fatalf("run = %s (%s) jobs = %v\n%s", got.Status, got.Reason, ops.jobs, h.dump(run.ID))
	}
}

func holdHandler(s string) execResult {
	if strings.Contains(s, "hold") {
		return execResult{Block: true}
	}
	return okHandler(s)
}

const heldFinally = `
version: 1
jobs:
  t:
    image: alpine
    steps:
      - run: echo hold-main
      - run: echo later
    finally:
      - run: echo hold-fin
      - run: echo after
`

func TestSecondCancelAbortsFinally(t *testing.T) {
	t.Parallel()
	for name, cancel := range map[string]func(*harness, string) error{
		"run": func(h *harness, id string) error { return h.e.Cancel(context.Background(), id) },
		"job": func(h *harness, id string) error { return h.e.CancelJob(context.Background(), id, "t") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, holdHandler)
			run := h.start(h.save(heldFinally), StartOptions{})
			h.until(run.ID, func(store.PipelineRun) bool { return h.rt.ran("hold-main") == 1 })
			if err := cancel(h, run.ID); err != nil {
				t.Fatal(err)
			}
			h.until(run.ID, func(store.PipelineRun) bool { return h.rt.ran("hold-fin") == 1 })
			if err := cancel(h, run.ID); err != nil {
				t.Fatal(err)
			}
			got := h.done(run.ID)
			if got.Status != store.PipelineStatusCancelled || h.rt.ran("echo after") != 0 || h.rt.ran("echo later") != 0 {
				t.Fatalf("run = %s (%s)\n%s", got.Status, got.Reason, h.dump(run.ID))
			}
		})
	}
}

func TestFinallyOnTimeoutAndClampedLimit(t *testing.T) {
	t.Parallel()
	h := newHarness(t, holdHandler)
	h.e.cfg.FinallyLimit = func(context.Context) time.Duration { return 200 * time.Millisecond }
	run := h.start(h.save(`
version: 1
jobs:
  t:
    image: alpine
    timeout: 200ms
    finally_timeout: 24h
    steps:
      - run: echo hold-main
    finally:
      - run: echo cleanup
      - run: echo hold-fin
`), StartOptions{})
	got := h.done(run.ID)
	if got.Status != store.PipelineStatusFailed || !strings.Contains(got.Reason, "timed out") || h.rt.ran("echo cleanup") != 1 {
		t.Fatalf("run = %s (%s)\n%s", got.Status, got.Reason, h.dump(run.ID))
	}
}

func TestRestartDuringFinallyKeepsMainResult(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ main, want string }{
		"failed":    {"exit 3", store.PipelineStatusFailed},
		"cancelled": {"echo hold-main", store.PipelineStatusCancelled},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var restarted atomic.Bool
			h := newHarness(t, func(s string) execResult {
				if restarted.Load() {
					return okHandler(s)
				}
				return holdHandler(s)
			})
			run := h.start(h.save(strings.Replace(heldFinally, "echo hold-main", tc.main, 1)), StartOptions{})
			if tc.want == store.PipelineStatusCancelled {
				h.until(run.ID, func(store.PipelineRun) bool { return h.rt.ran("hold-main") == 1 })
				if err := h.e.Cancel(context.Background(), run.ID); err != nil {
					t.Fatal(err)
				}
			}
			h.until(run.ID, func(store.PipelineRun) bool { return h.rt.ran("hold-fin") == 1 })
			h.e.Close()
			restarted.Store(true)
			h.e = h.newEngine()
			got := h.done(run.ID)
			if got.Status != tc.want || h.rt.ran(tc.main) != 1 || h.rt.ran("echo later") != 0 || h.rt.ran("echo after") != 1 {
				t.Fatalf("run = %s (%s)\n%s", got.Status, got.Reason, h.dump(run.ID))
			}
		})
	}
}

func TestUnattendedTriggerRechecksSavedAuthority(t *testing.T) {
	t.Parallel()
	h := newHarness(t, okHandler)
	ops := &fakeOps{grant: errors.New("author lost root")}
	h.e.cfg.Ops = ops
	p := h.save("version: 1\non:\n  push:\n    branches: [main]\n  manual: {}\njobs:\n  t:\n    steps:\n      - uses: run-job\n        with: { command: ./m.sh }\n")
	run := h.start(p, StartOptions{Trigger: TriggerPush, Ref: "refs/heads/main"})
	got := h.done(run.ID)
	if got.Status != store.PipelineStatusFailed || !strings.Contains(got.Reason, "author lost root") || len(ops.jobs) != 0 {
		t.Fatalf("run = %s (%s) jobs = %v", got.Status, got.Reason, ops.jobs)
	}
	if got = h.done(h.start(p, StartOptions{}).ID); got.Status != store.PipelineStatusSucceeded {
		t.Fatalf("manual run = %s (%s)", got.Status, got.Reason)
	}
}
