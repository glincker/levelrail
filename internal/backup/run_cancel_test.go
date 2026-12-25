package backup

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// markedHistory is memHistory plus the cancel mark the real store keeps.
type markedHistory struct {
	*memHistory
	marked []string
}

func (h *markedHistory) MarkRunCanceled(_ context.Context, kind store.RunKind, id string, _ time.Time) error {
	h.marked = append(h.marked, string(kind)+":"+id)
	return nil
}

// pausingRuntime adds pause to hookRuntime and records it among the hook events.
type pausingRuntime struct {
	*hookRuntime
	unpauseErr error
	// unpauseFails is how many unpauses fail before unpauseErr applies.
	unpauseFails int
	onPause      func() error
	state        []docker.ContainerState
}

func (p *pausingRuntime) note(e string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	*p.events = append(*p.events, e)
}
func (p *pausingRuntime) PauseContainer(context.Context, string) error {
	p.note("pause")
	if p.onPause != nil {
		return p.onPause()
	}
	return nil
}
func (p *pausingRuntime) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return p.state, nil
}
func (p *pausingRuntime) UnpauseContainer(ctx context.Context, _ string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	p.note("unpause")
	if p.unpauseFails > 0 {
		p.unpauseFails--
		return errors.New("daemon busy")
	}
	return p.unpauseErr
}

// cutStream ends cleanly when its context does, like an exec stream closed by a cancel.
type cutStream struct {
	ctx     context.Context
	reading chan struct{}
	once    sync.Once
}

func (c *cutStream) Read([]byte) (int, error) {
	c.once.Do(func() { close(c.reading) })
	<-c.ctx.Done()
	return 0, io.EOF
}

type cutArchiver struct{ reading chan struct{} }

func (a cutArchiver) Archive(ctx context.Context, _ string) (io.ReadCloser, error) {
	return io.NopCloser(&cutStream{ctx: ctx, reading: a.reading}), nil
}

func fastRetries(t *testing.T) {
	t.Helper()
	saved := finishRetryDelays
	finishRetryDelays = []time.Duration{time.Millisecond}
	t.Cleanup(func() { finishRetryDelays = saved })
}

func waitFor(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func TestCancelVolumeBackupPutsAppBack(t *testing.T) {
	fastRetries(t)
	for name, tc := range map[string]struct {
		unpauseErr error
		sealed     bool
		wantErr    string
		wantMarked bool
	}{
		"sealed":        {sealed: true, wantErr: "canceled by dana before it finished", wantMarked: true},
		"unpause fails": {sealed: true, unpauseErr: errors.New("daemon gone"), wantErr: "the app was not put back"},
		"raw archive":   {wantErr: "canceled by dana before it finished", wantMarked: true},
	} {
		t.Run(name, func(t *testing.T) {
			var events []string
			var logs strings.Builder
			e := newVolTestEnv(t, Opts{attempts: 3})
			hist := &markedHistory{memHistory: e.hist}
			reading := make(chan struct{})
			rt := &pausingRuntime{hookRuntime: &hookRuntime{}, unpauseErr: tc.unpauseErr}
			q := newHookQuiescer(&events, rt.hookRuntime, &logs)
			q.Resolve = func(context.Context, string) (docker.Runtime, string, error) { return rt, "cid", nil }
			e.runner.Store, e.runner.VolumeArchiver, e.runner.Cancels = hist, cutArchiver{reading}, &RunCancels{}
			e.runner.Volume.Quiesce = q
			if !tc.sealed {
				e.runner.Volume = nil
			}
			e.hist.policies["web/data"] = store.VolumeBackupPolicy{PreHook: "save-off", PostHook: "save-on", Quiesce: store.VolumeQuiescePause}

			done := make(chan error, 1)
			go func() {
				done <- e.runner.RunVolumeBackup(context.Background(), "bkh_1", "web", "data", "app-web-data", "bkt_test", "")
			}()
			waitFor(t, reading, "the archive to stream")
			if err := e.runner.Cancels.Cancel(store.RunKindBackup, "bkh_1", "dana"); err != nil {
				t.Fatal(err)
			}
			err := <-done
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) || errors.Is(err, ErrRunCanceled) != tc.wantMarked {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
			if tc.sealed {
				if got := strings.Join(slices.Compact(events), ","); got != "hook:save-off,pause,unpause,hook:save-on" {
					t.Errorf("events = %s", got)
				}
			}
			row := e.hist.rows["bkh_1"]
			if row.Status != store.BackupStatusFailed || row.FinishedAt == "" || (len(hist.marked) == 1) != tc.wantMarked {
				t.Errorf("row = %+v marked = %v", row, hist.marked)
			}
			if len(e.objs.objects) != 0 {
				t.Error("a backup cut short was stored as a whole one")
			}
			if err := e.runner.Cancels.Cancel(store.RunKindBackup, "bkh_1", "dana"); !errors.Is(err, ErrRunNotRunning) {
				t.Errorf("cancel after the end = %v", err)
			}
		})
	}
}

func TestFailedPauseWithCancelReportsAppStillPaused(t *testing.T) {
	fastRetries(t)
	gone := errors.New("daemon gone")
	for name, tc := range map[string]struct {
		unpauseErr   error
		unpauseFails int
		state        []docker.ContainerState
		wantMarked   bool
		wantUnpauses int
	}{
		"retry works":     {unpauseFails: 1, wantMarked: true, wantUnpauses: 2},
		"never paused":    {unpauseErr: gone, state: []docker.ContainerState{{ID: "other"}, {ID: "cid", Running: true}}, wantMarked: true, wantUnpauses: 1},
		"still paused":    {unpauseErr: gone, state: []docker.ContainerState{{ID: "cid", Paused: true}}, wantUnpauses: 2},
		"state not known": {unpauseErr: gone, state: []docker.ContainerState{{ID: "other", Running: true}}, wantUnpauses: 2},
	} {
		t.Run(name, func(t *testing.T) {
			var events []string
			var logs strings.Builder
			e := newVolTestEnv(t, Opts{})
			hist := &markedHistory{memHistory: e.hist}
			rt := &pausingRuntime{hookRuntime: &hookRuntime{}, unpauseErr: tc.unpauseErr, unpauseFails: tc.unpauseFails, state: tc.state}
			q := newHookQuiescer(&events, rt.hookRuntime, &logs)
			q.Timeout = 5 * time.Second
			q.Resolve = func(context.Context, string) (docker.Runtime, string, error) { return rt, "cid", nil }
			e.runner.Store, e.runner.Cancels, e.runner.Volume.Quiesce = hist, &RunCancels{}, q
			e.hist.policies["web/data"] = store.VolumeBackupPolicy{PostHook: "save-on", Quiesce: store.VolumeQuiescePause}
			rt.onPause = func() error {
				if err := e.runner.Cancels.Cancel(store.RunKindBackup, "bkh_1", "dana"); err != nil {
					t.Error(err)
				}
				return errors.New("pause timed out")
			}
			err := e.runner.RunVolumeBackup(context.Background(), "bkh_1", "web", "data", "app-web-data", "bkt_test", "")
			if err == nil || errors.Is(err, ErrRunCanceled) != tc.wantMarked || (len(hist.marked) == 1) != tc.wantMarked {
				t.Fatalf("err = %v marked = %v, want marked %v", err, hist.marked, tc.wantMarked)
			}
			if !tc.wantMarked && !strings.Contains(err.Error(), "may still be paused") {
				t.Errorf("err = %v, want it to say the app may still be paused", err)
			}
			want := "pause" + strings.Repeat(",unpause", tc.wantUnpauses) + ",hook:save-on"
			if got := strings.Join(events, ","); got != want {
				t.Errorf("events = %s, want %s", got, want)
			}
		})
	}
}

func TestCancelDuringPreHookStillRunsPostHook(t *testing.T) {
	block := make(chan struct{})
	rt := &hookRuntime{block: block}
	var events []string
	var logs strings.Builder
	e := newVolTestEnv(t, Opts{})
	q := newHookQuiescer(&events, rt, &logs)
	q.Timeout = 5 * time.Second
	e.runner.Volume.Quiesce = q
	e.runner.VolumeArchiver = orderArchiver{inner: e.vols, events: &events}
	e.runner.Cancels = &RunCancels{}
	e.hist.policies["web/data"] = store.VolumeBackupPolicy{PreHook: "block-writes", PostHook: "save-on"}
	done := make(chan error, 1)
	go func() {
		done <- e.runner.RunVolumeBackup(context.Background(), "bkh_1", "web", "data", "app-web-data", "bkt_test", "")
	}()
	deadline := time.Now().Add(5 * time.Second)
	for started := false; !started; time.Sleep(time.Millisecond) {
		rt.mu.Lock()
		started = len(events) > 0
		rt.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatal("the pre-hook never started")
		}
	}
	if err := e.runner.Cancels.Cancel(store.RunKindBackup, "bkh_1", "dana"); err != nil {
		t.Fatal(err)
	}
	close(block)
	if err := <-done; !errors.Is(err, ErrRunCanceled) {
		t.Fatalf("err = %v", err)
	}
	if got := strings.Join(events, ","); got != "hook:block-writes,hook:save-on" {
		t.Errorf("events = %s, want no snapshot and the post-hook", got)
	}
}

type cutDownloader struct{ reading chan struct{} }

func (d cutDownloader) Download(ctx context.Context, _ Destination, _ string) (io.ReadCloser, error) {
	return io.NopCloser(&cutStream{ctx: ctx, reading: d.reading}), nil
}

// swapRuntime tries to cancel the restore while it is replacing the files.
type swapRuntime struct {
	*fakeSafetyRuntime
	cancel func() error
	got    error
}

func (s *swapRuntime) ExecWithInput(ctx context.Context, id string, cmd []string, in io.Reader) (io.ReadCloser, error) {
	s.got = s.cancel()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return s.fakeSafetyRuntime.ExecWithInput(ctx, id, cmd, in)
}

func TestCancelVolumeRestoreOnlyBeforeSwap(t *testing.T) {
	setup := func(rt docker.Runtime, d Downloader) (*RestoreRunner, *fakeRestoreHistoryStore, context.Context, *[]string) {
		calls := &[]string{}
		ctx := WithAppStopper(context.Background(), func(context.Context, string) (func(context.Context) error, error) {
			*calls = append(*calls, "stop")
			return func(ctx context.Context) error { *calls = append(*calls, "resume"); return ctx.Err() }, nil
		})
		hs := &fakeRestoreHistoryStore{
			backups: map[string]store.BackupHistory{"bkh_1": newTestVolumeBackup()},
			targets: map[string]store.BackupTarget{"bkt_test": newTestTarget()},
		}
		return &RestoreRunner{Store: hs, Secrets: newTestSecrets(), Downloader: d, VolumeRestorer: &ContainerVolumeRestorer{Runtime: rt}, Cancels: &RunCancels{}}, hs, ctx, calls
	}

	t.Run("before", func(t *testing.T) {
		rt, reading := &fakeSafetyRuntime{found: "1 3"}, make(chan struct{})
		r, hs, ctx, calls := setup(rt, cutDownloader{reading})
		done := make(chan error, 1)
		go func() { done <- r.RunVolumeRestore(ctx, "rsh_1", "web", "data", "app-web-data", "bkh_1") }()
		waitFor(t, reading, "the download")
		if err := r.Cancels.Cancel(store.RunKindRestore, "rsh_1", "dana"); err != nil {
			t.Fatal(err)
		}
		if err := <-done; !errors.Is(err, ErrRunCanceled) || !strings.Contains(err.Error(), "before any data was changed") {
			t.Fatalf("err = %v", err)
		}
		if rt.extracted || strings.Join(*calls, ",") != "stop,resume" || len(hs.finished) != 1 {
			t.Errorf("extracted = %v calls = %v finished = %v", rt.extracted, *calls, hs.finished)
		}
	})

	t.Run("during", func(t *testing.T) {
		rt := &swapRuntime{fakeSafetyRuntime: &fakeSafetyRuntime{found: "1 3"}}
		r, hs, ctx, _ := setup(rt, &fakeDownloader{content: string(testTar(t))})
		rt.cancel = func() error { return r.Cancels.Cancel(store.RunKindRestore, "rsh_1", "dana") }
		if err := r.RunVolumeRestore(ctx, "rsh_1", "web", "data", "app-web-data", "bkh_1"); err != nil {
			t.Fatalf("a refused cancel broke the restore: %v", err)
		}
		if !errors.Is(rt.got, ErrRestorePastSwap) || hs.finished[0].status != store.BackupStatusSucceeded {
			t.Errorf("cancel = %v row = %+v", rt.got, hs.finished[0])
		}
	})
}

func TestCancelDrillIsNotAFailure(t *testing.T) {
	hist := &markedHistory{memHistory: newMemHistory()}
	hist.rows["bkh_1"] = store.BackupHistory{ID: "bkh_1", ResourceKind: store.BackupResourceKindDatabase, DatabaseName: "main", TargetID: "bkt_test", ObjectKey: "k", Status: store.BackupStatusSucceeded}
	r := &DrillRunner{
		Store: hist, Secrets: newTestSecrets(), Downloader: newMemObjects(), Prober: blockingProber{}, Cancels: &RunCancels{},
		OnFailure: func(context.Context, store.BackupDrill) { t.Error("a canceled drill raised the failure alert") },
	}
	type result struct {
		d   store.BackupDrill
		err error
	}
	done := make(chan result, 1)
	go func() {
		d, err := r.RunDrill(context.Background(), "bkd1", "bkh_1", store.DrillTriggerManual)
		done <- result{d, err}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for r.Cancels.Cancel(store.RunKindDrill, "bkd1", "dana") != nil {
		if time.Now().After(deadline) {
			t.Fatal("the drill never became cancelable")
		}
		time.Sleep(time.Millisecond)
	}
	got := <-done
	if !errors.Is(got.err, ErrRunCanceled) || got.d.Status != store.DrillStatusCanceled || len(hist.marked) != 1 {
		t.Fatalf("drill = %+v err = %v marked = %v", got.d, got.err, hist.marked)
	}
	if hist.drills["bkd1"].FinishedAt == "" {
		t.Error("the drill row was never finished")
	}
	if _, err := r.Reserve("bkh_1"); err != nil {
		t.Errorf("reservation leaked: %v", err)
	}
}

func TestRunCancelsEdges(t *testing.T) {
	c := &RunCancels{}
	ctx, run := c.begin(context.Background(), store.RunKindBackup, "a")
	if err := c.Cancel(store.RunKindRestore, "a", "x"); !errors.Is(err, ErrRunNotRunning) {
		t.Errorf("cancel under another kind = %v", err)
	}
	if err := c.Cancel(store.RunKindBackup, "a", "dana"); err != nil || ctx.Err() == nil {
		t.Fatalf("cancel = %v ctx = %v", err, ctx.Err())
	}
	if err := run.settle(context.Background(), nil, time.Now(), nil); err != nil {
		t.Errorf("work that finished before the cancel landed must count as done, got %v", err)
	}

	if _, run := c.begin(WithoutRunCancel(context.Background()), store.RunKindRestore, "rollback"); run != nil {
		t.Error("a rollback restore must not be cancelable")
	}

	ctx, run = c.begin(context.Background(), store.RunKindRestore, "r")
	defer run.end()
	if err := c.Cancel(store.RunKindRestore, "r", "dana"); err != nil {
		t.Fatal(err)
	}
	if err := startSwap(ctx); !errors.Is(err, ErrRunCanceled) {
		t.Errorf("swap after a cancel = %v", err)
	}
}
