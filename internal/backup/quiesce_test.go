package backup

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const testRconSecret = "hunter2-rcon"

// hookRuntime records every hook in order and fails or hangs chosen ones.
type hookRuntime struct {
	*fakeExecRuntime
	mu     sync.Mutex
	events *[]string
	fail   map[string]bool
	hang   map[string]bool
	// failOut hooks print out and then exit non-zero.
	failOut map[string]bool
	// killed hooks honour the in-container limit: they end at argv's seconds.
	killed map[string]bool
	// block hooks wait on this channel.
	block chan struct{}
	out   string
}

func (h *hookRuntime) Exec(ctx context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	c := cmd[len(cmd)-1]
	h.mu.Lock()
	*h.events = append(*h.events, "hook:"+strings.Fields(c)[0])
	h.mu.Unlock()
	if h.hang[c] {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if h.killed[c] {
		secs, _ := strconv.Atoi(cmd[4])
		select {
		case <-time.After(time.Duration(secs) * time.Second):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		h.mu.Lock()
		*h.events = append(*h.events, "killed")
		h.mu.Unlock()
		return io.NopCloser(errReader{err: &docker.ExecExitError{ExitCode: 137, Stderr: c}}), nil
	}
	if h.block != nil && strings.HasPrefix(c, "block") {
		<-h.block
	}
	if h.failOut[c] {
		return io.NopCloser(io.MultiReader(strings.NewReader(h.out), errReader{err: &docker.ExecExitError{ExitCode: 3, Stderr: c}})), nil
	}
	if h.fail[c] {
		return nil, errors.New("exec failed with " + testRconSecret + " in " + c)
	}
	return io.NopCloser(strings.NewReader(h.out)), nil
}

func newHookQuiescer(events *[]string, rt *hookRuntime, buf *strings.Builder) *ContainerQuiescer {
	rt.fakeExecRuntime = &fakeExecRuntime{}
	rt.events = events
	return &ContainerQuiescer{
		Resolve: func(context.Context, string) (docker.Runtime, string, error) { return rt, "cid", nil },
		Timeout: 50 * time.Millisecond, MaxTimeout: 5 * time.Second, KillGrace: 50 * time.Millisecond,
		Logger: slog.New(slog.NewTextHandler(buf, nil)),
	}
}

type orderArchiver struct {
	inner  VolumeArchiver
	events *[]string
}

func (o orderArchiver) Archive(ctx context.Context, v string) (io.ReadCloser, error) {
	*o.events = append(*o.events, "snapshot")
	return o.inner.Archive(ctx, v)
}

func runHooked(t *testing.T, rt *hookRuntime, policy store.VolumeBackupPolicy) (*volTestEnv, []string, string, error) {
	t.Helper()
	var events []string
	var logs strings.Builder
	e := newVolTestEnv(t, Opts{})
	e.runner.VolumeArchiver = orderArchiver{inner: e.vols, events: &events}
	e.runner.Volume.Quiesce = newHookQuiescer(&events, rt, &logs)
	e.hist.policies["web/data"] = policy
	err := e.runner.RunVolumeBackup(context.Background(), "bkh_1", "web", "data", "app-web-data", "bkt_test", "")
	return e, events, logs.String(), err
}

func TestHooks_SuccessOrder(t *testing.T) {
	e, ev, _, err := runHooked(t, &hookRuntime{}, store.VolumeBackupPolicy{PreHook: "save-off", PostHook: "save-on"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(ev, ",") != "hook:save-off,snapshot,hook:save-on" {
		t.Fatalf("events = %v", ev)
	}
	if row := e.hist.rows["bkh_1"]; row.Status != store.BackupStatusSucceeded || row.Error != "" {
		t.Fatalf("row = %+v", row)
	}
}

func TestHooks_NoHooksUnchanged(t *testing.T) {
	_, ev, _, err := runHooked(t, &hookRuntime{}, store.VolumeBackupPolicy{})
	if err != nil || strings.Join(ev, ",") != "snapshot" {
		t.Fatalf("events = %v err = %v", ev, err)
	}
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

// hookOutputHistory records saved hook outputs next to the in-memory rows.
type hookOutputHistory struct {
	*memHistory
	outs map[string]string
}

func (h *hookOutputHistory) SaveBackupHookOutput(_ context.Context, id, phase, out string) error {
	h.outs[id] = phase + ":" + out
	return nil
}

func TestHooks_PreFailureAbortsAndPostRuns(t *testing.T) {
	rt := &hookRuntime{fail: map[string]bool{"save-off " + testRconSecret: true}}
	e, ev, logs, err := runHooked(t, rt, store.VolumeBackupPolicy{PreHook: "save-off " + testRconSecret, PostHook: "save-on " + testRconSecret})
	if !errors.Is(err, ErrPreHookFailed) {
		t.Fatalf("err = %v", err)
	}
	if strings.Join(ev, ",") != "hook:save-off,hook:save-on" {
		t.Fatalf("events = %v", ev)
	}
	row := e.hist.rows["bkh_1"]
	if row.Status != store.BackupStatusFailed || !strings.Contains(row.Error, "pre-backup hook failed") {
		t.Fatalf("row = %+v", row)
	}
	if strings.Contains(row.Error, testRconSecret) || strings.Contains(logs, testRconSecret) {
		t.Fatalf("secret leaked: %q / %q", row.Error, logs)
	}
}

func TestHooks_PreUnkilledReportsStillRunningAndPostRuns(t *testing.T) {
	rt := &hookRuntime{hang: map[string]bool{"save-off": true}}
	e, ev, _, err := runHooked(t, rt, store.VolumeBackupPolicy{PreHook: "save-off", PostHook: "save-on"})
	if !errors.Is(err, ErrPreHookFailed) {
		t.Fatalf("err = %v", err)
	}
	if strings.Join(ev, ",") != "hook:save-off,hook:save-on" {
		t.Fatalf("events = %v", ev)
	}
	if row := e.hist.rows["bkh_1"]; row.Status != store.BackupStatusFailed || !strings.Contains(row.Error, "may still be running") {
		t.Fatalf("row = %+v", row)
	}
}

func TestHooks_PreKilledAtLimitBeforePostRuns(t *testing.T) {
	rt := &hookRuntime{killed: map[string]bool{"save-off": true}}
	var events []string
	var logs strings.Builder
	e := newVolTestEnv(t, Opts{})
	q := newHookQuiescer(&events, rt, &logs)
	q.Timeout, q.KillGrace = time.Second, 700*time.Millisecond
	e.runner.Volume.Quiesce = q
	e.hist.policies["web/data"] = store.VolumeBackupPolicy{PreHook: "save-off", PostHook: "save-on"}
	err := e.runner.RunVolumeBackup(context.Background(), "bkh_1", "web", "data", "app-web-data", "bkt_test", "")
	if !errors.Is(err, ErrPreHookFailed) {
		t.Fatalf("err = %v", err)
	}
	if strings.Join(events, ",") != "hook:save-off,killed,hook:save-on" {
		t.Fatalf("post must start only after the kill landed: %v", events)
	}
	if row := e.hist.rows["bkh_1"]; row.Error != "prepare volume for backup: pre-backup hook failed: timed out" {
		t.Fatalf("row = %+v", row)
	}
}

func TestHooks_ConcurrentRunOfSameVolumeRejected(t *testing.T) {
	block := make(chan struct{})
	rt := &hookRuntime{block: block}
	var events []string
	var logs strings.Builder
	e := newVolTestEnv(t, Opts{})
	q := newHookQuiescer(&events, rt, &logs)
	q.Timeout = 5 * time.Second
	e.runner.Volume.Quiesce = q
	e.hist.policies["web/data"] = store.VolumeBackupPolicy{PreHook: "block-writes", PostHook: "save-on"}
	first := make(chan error, 1)
	go func() {
		first <- e.runner.RunVolumeBackup(context.Background(), "bkh_1", "web", "data", "app-web-data", "bkt_test", "")
	}()
	deadline := time.Now().Add(2 * time.Second)
	for !e.runner.VolumeBackupRunning("web", "data") {
		if time.Now().After(deadline) {
			t.Fatal("first run never took the lock")
		}
		time.Sleep(5 * time.Millisecond)
	}
	err := e.runner.RunVolumeBackup(context.Background(), "bkh_2", "web", "data", "app-web-data", "bkt_test", "")
	if !errors.Is(err, ErrVolumeBackupBusy) {
		t.Fatalf("second run err = %v", err)
	}
	if row := e.hist.rows["bkh_2"]; row.Status != store.BackupStatusFailed || row.Error != ErrVolumeBackupBusy.Error() {
		t.Fatalf("second row = %+v", row)
	}
	close(block)
	if err := <-first; err != nil {
		t.Fatalf("first run: %v", err)
	}
	if e.runner.VolumeBackupRunning("web", "data") {
		t.Fatal("lock not released")
	}
}

func TestHooks_FailureOutputTruncatedAndRedacted(t *testing.T) {
	cmd := "dump --password " + testRconSecret
	out := "token=" + testRconSecret + " ran " + cmd + " " + strings.Repeat("y", 4096)
	rt := &hookRuntime{failOut: map[string]bool{cmd: true}, out: out}
	var events []string
	var logs strings.Builder
	e := newVolTestEnv(t, Opts{})
	q := newHookQuiescer(&events, rt, &logs)
	q.Budgets = func(context.Context) (time.Duration, int64) { return 0, 128 }
	e.runner.Volume.Quiesce = q
	hs := &hookOutputHistory{memHistory: e.hist, outs: map[string]string{}}
	e.runner.Store = hs
	e.hist.policies["web/data"] = store.VolumeBackupPolicy{PreHook: cmd}
	err := e.runner.RunVolumeBackup(context.Background(), "bkh_1", "web", "data", "app-web-data", "bkt_test", "")
	if !errors.Is(err, ErrPreHookFailed) {
		t.Fatalf("err = %v", err)
	}
	if row := e.hist.rows["bkh_1"]; row.Error != "prepare volume for backup: pre-backup hook failed: exit 3" || strings.Contains(logs.String(), "ran") {
		t.Fatalf("history error and logs must stay generic: %q / %q", row.Error, logs.String())
	}
	saved := hs.outs["bkh_1"]
	if !strings.HasPrefix(saved, "pre:") || strings.Contains(saved, testRconSecret) || strings.Contains(saved, "--password") || !strings.Contains(saved, "ran") {
		t.Fatalf("saved output = %q", saved)
	}
	if len(saved) > 200 {
		t.Fatalf("output not truncated: %d bytes", len(saved))
	}
}

func TestHooks_ArgvKeepsCommandOutOfScript(t *testing.T) {
	argv := hookArgv(`echo "$HOME"; rm -rf /x`, 2500*time.Millisecond)
	if argv[0] != "sh" || argv[2] != hookWrapper || argv[4] != "2" || argv[5] != `echo "$HOME"; rm -rf /x` {
		t.Fatalf("argv = %q", argv)
	}
}

func TestHooks_LiveBudgetsClamped(t *testing.T) {
	q := &ContainerQuiescer{MaxTimeout: 2 * time.Second, Budgets: func(context.Context) (time.Duration, int64) { return time.Hour, 64 }}
	if to, out := q.budgets(context.Background()); to != 2*time.Second || out != 64 {
		t.Fatalf("budgets = %v %d", to, out)
	}
}

func TestHooks_PostRunsWhenBackupFails(t *testing.T) {
	var events []string
	var logs strings.Builder
	e := newVolTestEnv(t, Opts{})
	e.runner.Volume.Quiesce = newHookQuiescer(&events, &hookRuntime{}, &logs)
	e.runner.Volume.MaxBytes = 10
	e.hist.policies["web/data"] = store.VolumeBackupPolicy{PreHook: "save-off", PostHook: "save-on"}
	if err := e.runner.RunVolumeBackup(context.Background(), "bkh_1", "web", "data", "app-web-data", "bkt_test", ""); err == nil {
		t.Fatal("expected the oversize backup to fail")
	}
	if strings.Join(events, ",") != "hook:save-off,hook:save-on" {
		t.Fatalf("events = %v", events)
	}
}

func TestHooks_PostFailureNeverLeaksSecret(t *testing.T) {
	rt := &hookRuntime{fail: map[string]bool{"save-on " + testRconSecret: true}}
	e, _, logs, err := runHooked(t, rt, store.VolumeBackupPolicy{PostHook: "save-on " + testRconSecret})
	if err == nil {
		t.Fatal("a failing post-hook must surface")
	}
	if strings.Contains(err.Error(), testRconSecret) || strings.Contains(logs, testRconSecret) || strings.Contains(e.hist.rows["bkh_1"].Error, testRconSecret) {
		t.Fatalf("secret leaked: %v / %q", err, logs)
	}
}

func TestHooks_TimeoutClampedToHardCap(t *testing.T) {
	q := &ContainerQuiescer{Timeout: time.Hour, MaxTimeout: 2 * time.Second}
	if q.hookTimeout() != 2*time.Second {
		t.Fatalf("timeout = %v", q.hookTimeout())
	}
	q.HookBudgetsFromEnv(func(k string) (string, bool) {
		return map[string]string{EnvBackupHookTimeoutSec: "5", EnvBackupHookMaxSec: "3", EnvBackupHookMaxOutput: "128"}[k], true
	})
	if q.hookTimeout() != 3*time.Second || q.MaxOutput != 128 {
		t.Fatalf("budgets = %v %d", q.hookTimeout(), q.MaxOutput)
	}
}

func TestHooks_OutputCappedNotBlocking(t *testing.T) {
	rt := &hookRuntime{out: strings.Repeat("x", 1<<20)}
	_, ev, _, err := runHooked(t, rt, store.VolumeBackupPolicy{PreHook: "noisy"})
	if err != nil || len(ev) != 2 {
		t.Fatalf("events = %v err = %v", ev, err)
	}
}

// memLedger is an in-memory PostHookLedger that notes a new debt among the hook events.
type memLedger struct {
	owed   map[store.OwedPostHook]int
	events *[]string
	oweErr error
}

func newMemLedger(events *[]string) *memLedger {
	return &memLedger{owed: map[store.OwedPostHook]int{}, events: events}
}

func ledgerKey(h store.OwedPostHook) store.OwedPostHook { h.Attempts = 0; return h }

func (l *memLedger) OwePostHook(_ context.Context, h store.OwedPostHook) error {
	if l.oweErr != nil {
		return l.oweErr
	}
	*l.events = append(*l.events, "owe")
	l.owed[ledgerKey(h)] = 0
	return nil
}

func (l *memLedger) ClaimOwedPostHook(_ context.Context, h store.OwedPostHook) (bool, error) {
	n, ok := l.owed[ledgerKey(h)]
	if ok {
		l.owed[ledgerKey(h)] = n + 1
	}
	return ok, nil
}

func (l *memLedger) ClearOwedPostHook(_ context.Context, h store.OwedPostHook) error {
	delete(l.owed, ledgerKey(h))
	return nil
}

func (l *memLedger) ListOwedPostHooks(context.Context) ([]store.OwedPostHook, error) {
	var out []store.OwedPostHook
	for h, n := range l.owed {
		h.Attempts = n
		out = append(out, h)
	}
	return out, nil
}

// idRuntime records which container each hook ran in.
type idRuntime struct {
	*pausingRuntime
	ranIn []string
}

func (r *idRuntime) Exec(ctx context.Context, id string, cmd []string) (io.ReadCloser, error) {
	r.ranIn = append(r.ranIn, id)
	return r.pausingRuntime.Exec(ctx, id, cmd)
}

func newOwedSetup(t *testing.T) (q *ContainerQuiescer, rt *idRuntime, l *memLedger, current *string, events *[]string) {
	t.Helper()
	saved := finishRetryDelays
	finishRetryDelays = []time.Duration{time.Millisecond}
	t.Cleanup(func() { finishRetryDelays = saved })
	events, current = &[]string{}, new(string)
	*current = "old"
	hooks := &hookRuntime{}
	q = newHookQuiescer(events, hooks, &strings.Builder{})
	rt = &idRuntime{pausingRuntime: &pausingRuntime{hookRuntime: hooks, state: []docker.ContainerState{{ID: "old", Running: true}}}}
	l = newMemLedger(events)
	q.Owed = l
	q.Resolve = func(context.Context, string) (docker.Runtime, string, error) {
		if *current == "" {
			return nil, "", errors.New("app is not running")
		}
		return rt, *current, nil
	}
	return q, rt, l, current, events
}

var owedPolicy = store.VolumeBackupPolicy{ServiceName: "web", VolumeName: "data", PreHook: "save-off", PostHook: "save-on"}

func TestPostHookRunsInReplacementContainer(t *testing.T) {
	q, rt, l, current, events := newOwedSetup(t)
	end, err := q.Begin(context.Background(), "web", owedPolicy)
	if err != nil {
		t.Fatal(err)
	}
	*current, rt.state = "new", []docker.ContainerState{{ID: "new", Running: true}}
	if err := end(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(rt.ranIn, ","); got != "old,new" {
		t.Fatalf("hooks ran in %s", got)
	}
	if got := strings.Join(*events, ","); got != "owe,hook:save-off,hook:save-on" || len(l.owed) != 0 {
		t.Fatalf("events = %s owed = %v", got, l.owed)
	}
}

func TestPostHookStaysWithCapturedContainerWhileItRuns(t *testing.T) {
	q, rt, _, current, _ := newOwedSetup(t)
	end, err := q.Begin(context.Background(), "web", owedPolicy)
	if err != nil {
		t.Fatal(err)
	}
	*current = "new"
	if err := end(context.Background()); err != nil || strings.Join(rt.ranIn, ",") != "old,old" {
		t.Fatalf("ran in %v, err = %v", rt.ranIn, err)
	}
}

func TestPostHookOwedUntilAppIsBack(t *testing.T) {
	q, rt, l, current, _ := newOwedSetup(t)
	end, err := q.Begin(context.Background(), "web", owedPolicy)
	if err != nil {
		t.Fatal(err)
	}
	*current, rt.state = "", nil
	if err := end(context.Background()); err == nil || len(l.owed) != 1 {
		t.Fatalf("err = %v owed = %v", err, l.owed)
	}
	// A new runner over the same ledger is what a restarted control plane has.
	r := &Runner{Volume: &VolumeBackupOptions{Quiesce: q}}
	r.deliverOwedPostHooks(context.Background())
	if len(l.owed) != 1 || len(rt.ranIn) != 1 {
		t.Fatalf("a stopped app must keep its hook owed: owed = %v ran in %v", l.owed, rt.ranIn)
	}
	*current, rt.state = "new", []docker.ContainerState{{ID: "new", Running: true}}
	release, _ := r.locks().tryLock("web", "data")
	r.deliverOwedPostHooks(context.Background())
	if len(rt.ranIn) != 1 {
		t.Fatal("an owed hook must not run during a backup of the volume")
	}
	release()
	r.deliverOwedPostHooks(context.Background())
	if len(l.owed) != 0 || strings.Join(rt.ranIn, ",") != "old,new" {
		t.Fatalf("owed = %v ran in %v", l.owed, rt.ranIn)
	}
}

func TestOwedPostHookGivesUpOrFollowsDeletedApp(t *testing.T) {
	h := store.OwedPostHook{ServiceName: "web", VolumeName: "data", PostHook: "save-on"}
	q, rt, l, _, _ := newOwedSetup(t)
	rt.fail = map[string]bool{"save-on": true}
	l.owed[h] = 0
	r := &Runner{Volume: &VolumeBackupOptions{Quiesce: q}}
	for range maxOwedPostHookAttempts + 1 {
		r.deliverOwedPostHooks(context.Background())
	}
	if len(l.owed) != 0 || len(rt.ranIn) != maxOwedPostHookAttempts {
		t.Fatalf("owed = %v attempts = %d", l.owed, len(rt.ranIn))
	}

	l.owed[h] = 0
	q.Resolve = func(context.Context, string) (docker.Runtime, string, error) {
		return nil, "", store.ErrServiceNotFound
	}
	r.deliverOwedPostHooks(context.Background())
	if len(l.owed) != 0 {
		t.Fatal("a deleted app must not keep a hook owed")
	}
}

func TestPreHookNeverRunsWhenPostHookCannotBeRecorded(t *testing.T) {
	q, rt, l, _, _ := newOwedSetup(t)
	l.oweErr = errors.New("disk full")
	if _, err := q.Begin(context.Background(), "web", owedPolicy); err == nil || len(rt.ranIn) != 0 {
		t.Fatalf("err = %v ran in %v", err, rt.ranIn)
	}
}

func TestPauseIsHeldForTheBackup(t *testing.T) {
	q, rt, _, current, _ := newOwedSetup(t)
	*current, rt.state = "held-1", []docker.ContainerState{{ID: "held-1", Running: true}}
	atPause := false
	rt.onPause = func() error { atPause = docker.PauseHeld("held-1"); return nil }
	pause := store.VolumeBackupPolicy{Quiesce: store.VolumeQuiescePause}
	end, err := q.Begin(context.Background(), "web", pause)
	if err != nil {
		t.Fatal(err)
	}
	if !atPause || !docker.PauseHeld("held-1") {
		t.Fatalf("held at pause = %v during backup = %v", atPause, docker.PauseHeld("held-1"))
	}
	if err := end(context.Background()); err != nil || docker.PauseHeld("held-1") {
		t.Fatalf("err = %v, the hold must end with the backup", err)
	}
	rt.onPause = func() error { return errors.New("daemon busy") }
	if _, err := q.Begin(context.Background(), "web", pause); err == nil || docker.PauseHeld("held-1") {
		t.Fatalf("err = %v, a failed pause must not keep the hold", err)
	}
}

// hookRestoreStore is a restore history store that also knows the backup's hook.
type hookRestoreStore struct {
	*fakeRestoreHistoryStore
	*memLedger
	hook   string
	known  bool
	policy store.VolumeBackupPolicy
}

func (s *hookRestoreStore) GetBackupPostHook(context.Context, string) (string, bool, error) {
	return s.hook, s.known, nil
}

func (s *hookRestoreStore) GetVolumeBackupPolicy(context.Context, string, string) (store.VolumeBackupPolicy, error) {
	return s.policy, nil
}

func TestVolumeRestoreOwesSavedPostHook(t *testing.T) {
	for name, tt := range map[string]struct {
		hook   string
		known  bool
		broken bool
		want   string
	}{
		"saved hook":            {hook: "save-on", known: true, want: "stop,owe,resume"},
		"taken without a hook":  {known: true, want: "stop,resume"},
		"older than the column": {want: "stop,owe,resume"},
		"failed restore":        {hook: "save-on", known: true, broken: true, want: "stop,resume"},
	} {
		t.Run(name, func(t *testing.T) {
			var events []string
			l := newMemLedger(&events)
			hs := &hookRestoreStore{memLedger: l, hook: tt.hook, known: tt.known, policy: store.VolumeBackupPolicy{PostHook: "save-on"},
				fakeRestoreHistoryStore: &fakeRestoreHistoryStore{
					backups: map[string]store.BackupHistory{"bkh_1": newTestVolumeBackup()},
					targets: map[string]store.BackupTarget{"bkt_test": newTestTarget()},
				}}
			ctx := WithAppStopper(context.Background(), func(context.Context, string) (func(context.Context) error, error) {
				events = append(events, "stop")
				return func(context.Context) error { events = append(events, "resume"); return nil }, nil
			})
			rt := &fakeSafetyRuntime{found: "1 3"}
			if tt.broken {
				rt.extractErr = errors.New("short read")
			}
			r := &RestoreRunner{Store: hs, Secrets: newTestSecrets(), Downloader: &fakeDownloader{content: string(testTar(t))}, VolumeRestorer: &ContainerVolumeRestorer{Runtime: rt}}
			if err := r.RunVolumeRestore(ctx, "rsh_1", "web", "data", "app-web-data", "bkh_1"); (err != nil) != tt.broken {
				t.Fatalf("err = %v", err)
			}
			if got := strings.Join(events, ","); got != tt.want {
				t.Fatalf("events = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestBackupKeepsItsPostHook(t *testing.T) {
	e, _, _, err := runHooked(t, &hookRuntime{}, store.VolumeBackupPolicy{PostHook: "save-on"})
	if err != nil || e.hist.postHooks["bkh_1"] != "save-on" {
		t.Fatalf("saved = %v err = %v", e.hist.postHooks, err)
	}
}
