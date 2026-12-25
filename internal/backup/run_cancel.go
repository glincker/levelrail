package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Run cancel errors.
var (
	// ErrRunCanceled is what a canceled backup, restore or drill returns.
	ErrRunCanceled = errors.New("canceled")
	// ErrRunNotRunning means this process is not doing that run, or it has just finished.
	ErrRunNotRunning = errors.New("nothing to cancel: this run has finished, or a restart already ended it")
	// ErrRestorePastSwap means data is being replaced, and stopping halfway would leave it broken.
	ErrRestorePastSwap = errors.New("the restore is already replacing data and can no longer be canceled")
)

// recoveryError means the app may still be paused, stopped or in backup mode. A cancel never hides it.
type recoveryError struct{ err error }

func (e *recoveryError) Error() string { return e.err.Error() }
func (e *recoveryError) Unwrap() error { return e.err }

type runKey struct {
	kind store.RunKind
	id   string
}

// RunCancels holds the runs of this process that a person may cancel. Share one between the
// backup, restore and drill runners; a runner without one runs to the end.
type RunCancels struct {
	mu   sync.Mutex
	runs map[runKey]*cancelableRun
}

type cancelableRun struct {
	owner    *RunCancels
	key      runKey
	stop     context.CancelFunc
	by       string
	swapping bool
}

type (
	cancelableRunKey struct{}
	uncancelableKey  struct{}
)

// WithoutRunCancel makes runs under ctx refuse a cancel, for a restore that itself undoes a failed change.
func WithoutRunCancel(ctx context.Context) context.Context {
	// ref: edc042b014bf
	return context.WithValue(ctx, uncancelableKey{}, true)
}

// begin registers a run and returns the context its work must use. Bookkeeping stays on the caller's context.
func (c *RunCancels) begin(ctx context.Context, kind store.RunKind, id string) (context.Context, *cancelableRun) {
	if c == nil || ctx.Value(uncancelableKey{}) != nil {
		return ctx, nil
	}
	runCtx, stop := context.WithCancel(ctx)
	run := &cancelableRun{owner: c, key: runKey{kind, id}, stop: stop}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.runs == nil {
		c.runs = map[runKey]*cancelableRun{}
	}
	c.runs[run.key] = run
	return context.WithValue(runCtx, cancelableRunKey{}, run), run
}

// Cancel asks a run to stop and returns at once; the run cleans up and then finishes its own row.
// Canceling twice is fine and keeps the first name.
func (c *RunCancels) Cancel(kind store.RunKind, id, by string) error {
	if c == nil {
		return ErrRunNotRunning
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	run, ok := c.runs[runKey{kind, id}]
	switch {
	case !ok:
		return ErrRunNotRunning
	case run.swapping:
		return ErrRestorePastSwap
	case run.by == "":
		run.by = by
		run.stop()
	}
	return nil
}

// end removes the run and returns who canceled it, if anyone.
func (run *cancelableRun) end() string {
	if run == nil {
		return ""
	}
	run.owner.mu.Lock()
	defer run.owner.mu.Unlock()
	if run.owner.runs[run.key] == run {
		delete(run.owner.runs, run.key)
	}
	run.stop()
	return run.by
}

// settle ends the run and turns its error into the one to record. Work that finished before the
// cancel landed counts as done, and an app that was not put back stays a plain failure.
func (run *cancelableRun) settle(ctx context.Context, st any, at time.Time, err error) error {
	by := run.end()
	if by == "" || err == nil {
		return err
	}
	var stuck *recoveryError
	if errors.As(err, &stuck) {
		return fmt.Errorf("canceled by %s, but the app was not put back as it was: %w", by, err)
	}
	if m, ok := st.(runCancelMarker); ok {
		if merr := m.MarkRunCanceled(context.WithoutCancel(ctx), run.key.kind, run.key.id, at); merr != nil {
			slog.Warn("backup: canceled run will show as failed", slog.String("id", run.key.id), slog.String("error", merr.Error()))
		}
	}
	if run.key.kind == store.RunKindRestore {
		return fmt.Errorf("%w by %s before any data was changed", ErrRunCanceled, by)
	}
	return fmt.Errorf("%w by %s before it finished", ErrRunCanceled, by)
}

// runCancelMarker is optional on the history stores so test fakes need not implement it.
type runCancelMarker interface {
	MarkRunCanceled(ctx context.Context, kind store.RunKind, id string, at time.Time) error
}

// startSwap must be called right before a restore replaces data: it fails when the run was
// canceled first, and closes the door on any later cancel.
func startSwap(ctx context.Context) error {
	run, ok := ctx.Value(cancelableRunKey{}).(*cancelableRun)
	if !ok || run.key.kind != store.RunKindRestore {
		return nil
	}
	run.owner.mu.Lock()
	defer run.owner.mu.Unlock()
	if run.by != "" {
		return ErrRunCanceled
	}
	run.swapping = true
	return nil
}

// cancelReader fails once its run has ended early, so a stream cut short is never stored as a whole backup.
type cancelReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *cancelReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if cerr := c.ctx.Err(); cerr != nil {
		return n, cerr
	}
	return n, err
}
