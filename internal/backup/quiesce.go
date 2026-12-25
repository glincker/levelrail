package backup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// containerPauser is the optional docker.Runtime capability pause needs.
type containerPauser interface {
	PauseContainer(ctx context.Context, id string) error
	UnpauseContainer(ctx context.Context, id string) error
}

// AppContainerResolver finds the node runtime and running container of an app.
type AppContainerResolver func(ctx context.Context, serviceName string) (docker.Runtime, string, error)

// Hook budgets. The timeout and output cap come from env; the hard cap keeps
// a bad value from holding a game server with saving disabled for long.
const (
	EnvBackupHookTimeoutSec = "APP_BACKUP_HOOK_TIMEOUT_SECONDS"
	EnvBackupHookMaxSec     = "APP_BACKUP_HOOK_MAX_SECONDS"
	EnvBackupHookMaxOutput  = "APP_BACKUP_HOOK_MAX_OUTPUT_BYTES"
	// EnvBackupHookKillGrace is how long past the limit the control plane waits
	// for the in-container kill to end the exec before it reports the hook alive.
	EnvBackupHookKillGrace = "APP_BACKUP_HOOK_KILL_GRACE_SECONDS"

	defaultHookTimeout = 60 * time.Second
	defaultHookCap     = 600 * time.Second
	defaultHookOutput  = 64 << 10
	defaultKillGrace   = 5 * time.Second
	minKillGrace       = 2 * time.Second
)

// ErrPreHookFailed marks a backup aborted because its pre-hook failed or
// timed out; the post-hook has already run when it is returned.
var ErrPreHookFailed = errors.New("pre-backup hook failed")

// HookError is a failed hook. Error() is generic and safe for history rows and
// logs; Output holds the masked output, only for callers allowed to see hooks.
type HookError struct {
	Phase  string
	Msg    string
	Output string
}

func (e *HookError) Error() string { return e.Msg }

// errHookStillRunning means the exec did not end within the kill grace.
var errHookStillRunning = errors.New("timed out and may still be running")

// HookBudgets returns the live per-hook timeout and output cap; zero values
// fall back to the static budgets.
type HookBudgets func(ctx context.Context) (timeout time.Duration, maxOutput int64)

// ContainerQuiescer is the real Quiescer: hooks run with sh -c inside the
// app's container, pause freezes it for the duration of the archive.
type ContainerQuiescer struct {
	Resolve AppContainerResolver
	// Timeout bounds one hook; MaxTimeout is the hard cap on Timeout.
	Timeout    time.Duration
	MaxTimeout time.Duration
	// MaxOutput caps the bytes read from one hook.
	MaxOutput int64
	// Budgets, when set, reads Timeout and MaxOutput from live settings.
	Budgets HookBudgets
	// KillGrace is the wait past the limit for the in-container kill to land.
	KillGrace time.Duration
	// Owed keeps a post-hook on record until it ran; nil skips the record.
	Owed   PostHookLedger
	Logger *slog.Logger
}

// PostHookLedger remembers post-hooks that still have to run, across restarts.
type PostHookLedger interface {
	OwePostHook(ctx context.Context, h store.OwedPostHook) error
	ClaimOwedPostHook(ctx context.Context, h store.OwedPostHook) (bool, error)
	ClearOwedPostHook(ctx context.Context, h store.OwedPostHook) error
	ListOwedPostHooks(ctx context.Context) ([]store.OwedPostHook, error)
}

const (
	// owedPostHookInterval is how often owed post-hooks are tried.
	owedPostHookInterval = 15 * time.Second
	// maxOwedPostHookAttempts gives a slow starting app a few minutes before a failing hook is dropped.
	maxOwedPostHookAttempts = 20
)

// HookBudgetsFromEnv fills the hook budgets from the environment.
func (q *ContainerQuiescer) HookBudgetsFromEnv(lookup func(string) (string, bool)) {
	num := func(k string) int64 {
		v, ok := lookup(k)
		if !ok {
			return 0
		}
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil || n <= 0 {
			return 0
		}
		return n
	}
	q.Timeout = time.Duration(num(EnvBackupHookTimeoutSec)) * time.Second
	q.MaxTimeout = time.Duration(num(EnvBackupHookMaxSec)) * time.Second
	q.MaxOutput = num(EnvBackupHookMaxOutput)
	if g := time.Duration(num(EnvBackupHookKillGrace)) * time.Second; g > 0 {
		q.KillGrace = max(g, minKillGrace)
	}
}

func (q *ContainerQuiescer) killGrace() time.Duration {
	if q.KillGrace > 0 {
		return q.KillGrace
	}
	return defaultKillGrace
}

func (q *ContainerQuiescer) hookTimeout() time.Duration {
	return q.clampTimeout(q.Timeout)
}

func (q *ContainerQuiescer) budgets(ctx context.Context) (time.Duration, int64) {
	t, out := q.Timeout, q.MaxOutput
	if q.Budgets != nil {
		if lt, lo := q.Budgets(ctx); lt > 0 || lo > 0 {
			if lt > 0 {
				t = lt
			}
			if lo > 0 {
				out = lo
			}
		}
	}
	if out <= 0 {
		out = defaultHookOutput
	}
	return q.clampTimeout(t), out
}

func (q *ContainerQuiescer) clampTimeout(t time.Duration) time.Duration {
	limit := q.MaxTimeout
	if t <= 0 {
		t = defaultHookTimeout
	}
	if limit <= 0 {
		limit = defaultHookCap
	}
	if t > limit {
		t = limit
	}
	return t
}

// Begin implements Quiescer. A failed or timed out pre-hook aborts the backup:
// the post-hook runs first, so a pre-hook that froze writes never leaves the
// app frozen, and the error wraps ErrPreHookFailed. A cancel never cuts a hook
// or pause short: each has its own time limit, and what was done is undone.
func (q *ContainerQuiescer) Begin(ctx context.Context, serviceName string, p store.VolumeBackupPolicy) (func(context.Context) error, error) {
	rt, id, err := q.Resolve(ctx, serviceName)
	if err != nil {
		return nil, fmt.Errorf("find running container of %q: %w", serviceName, err)
	}
	owed := store.OwedPostHook{ServiceName: serviceName, VolumeName: p.VolumeName, PostHook: p.PostHook}
	if q.Owed != nil && p.PostHook != "" {
		if err := q.Owed.OwePostHook(ctx, owed); err != nil {
			return nil, fmt.Errorf("record the post-backup hook: %w", err)
		}
	}
	var pauser containerPauser
	var release func()
	end := func(ctx context.Context) error {
		var errs []error
		if pauser != nil {
			if err := thaw(ctx, rt, pauser, id); err != nil {
				errs = append(errs, err)
			}
			release()
		}
		if p.PostHook != "" {
			if err := q.runPostHook(ctx, rt, id, owed); err != nil {
				errs = append(errs, fmt.Errorf("post-backup hook failed: %w", err))
			}
		}
		return errors.Join(errs...)
	}
	undo := func() error {
		if err := end(context.WithoutCancel(ctx)); err != nil {
			return &recoveryError{err}
		}
		return nil
	}
	if p.PreHook != "" {
		if err := q.runHook(context.WithoutCancel(ctx), rt, id, serviceName, "pre", p.PreHook); err != nil {
			preErr := fmt.Errorf("%w: %w", ErrPreHookFailed, err)
			if eerr := undo(); eerr != nil {
				preErr = errors.Join(preErr, eerr)
			}
			return nil, preErr
		}
		if err := ctx.Err(); err != nil {
			return nil, errors.Join(err, undo())
		}
	}
	if p.Quiesce == store.VolumeQuiescePause {
		pp, ok := rt.(containerPauser)
		if !ok {
			return nil, errors.Join(errors.New("pausing the app is not supported on this node"), undo())
		}
		pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), q.hookTimeout())
		defer cancel()
		// Held before the pause, so the reconciler never sees a paused app without a reason.
		release = docker.HoldPause(id)
		if err := pp.PauseContainer(pctx, id); err != nil {
			defer release()
			// Docker may have paused the app before the call failed.
			tctx, stop := context.WithTimeout(context.WithoutCancel(ctx), q.hookTimeout())
			defer stop()
			if terr := thaw(tctx, rt, pp, id); terr != nil {
				err = errors.Join(err, &recoveryError{fmt.Errorf("the app may still be paused: %w", terr)})
			}
			return nil, errors.Join(err, undo())
		}
		pauser = pp
		if err := ctx.Err(); err != nil {
			return nil, errors.Join(err, undo())
		}
	}
	return end, nil
}

// thaw unpauses a container, retrying until it works or the container is seen running.
// Unpausing a running container is an error too, so the error alone does not tell.
func thaw(ctx context.Context, rt docker.Runtime, p containerPauser, id string) error {
	return finishHistoryWithRetry(ctx, func() error {
		err := p.UnpauseContainer(ctx, id)
		if err == nil {
			return nil
		}
		running, lerr := containerRunning(ctx, rt, id)
		if lerr != nil {
			return errors.Join(err, lerr)
		}
		if running {
			return nil
		}
		return err
	})
}

func containerRunning(ctx context.Context, rt docker.Runtime, id string) (bool, error) {
	all, err := rt.ListByPrefix(ctx, "")
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(all, func(s docker.ContainerState) bool { return s.ID == id && s.Running && !s.Paused }), nil
}

// runPostHook runs a post-hook in the container the backup began with, or in the app's current
// one when a deploy or restart replaced it. The hook stays owed when neither is there to run it.
func (q *ContainerQuiescer) runPostHook(ctx context.Context, rt docker.Runtime, id string, h store.OwedPostHook) error {
	if running, err := containerRunning(ctx, rt, id); err == nil && !running {
		if err := finishHistoryWithRetry(ctx, func() (rerr error) {
			rt, id, rerr = q.Resolve(ctx, h.ServiceName)
			return rerr
		}); err != nil {
			return fmt.Errorf("find running container of %q: %w", h.ServiceName, err)
		}
	}
	err := q.runHook(ctx, rt, id, h.ServiceName, "post", h.PostHook)
	if err != nil {
		if running, lerr := containerRunning(ctx, rt, id); lerr != nil || !running {
			return err
		}
	}
	q.clearOwed(ctx, h)
	return err
}

// clearOwed only logs a failure: the hook ran, and running it once more is harmless.
func (q *ContainerQuiescer) clearOwed(ctx context.Context, h store.OwedPostHook) {
	if q.Owed == nil {
		return
	}
	if err := q.Owed.ClearOwedPostHook(ctx, h); err != nil && q.Logger != nil {
		q.Logger.Error("backup: clear owed post-backup hook failed", slog.String("service", h.ServiceName), slog.String("error", err.Error()))
	}
}

// RunOwedPostHooks delivers post-hooks left by a restart, a replaced container or a restore until ctx ends.
func (r *Runner) RunOwedPostHooks(ctx context.Context) {
	for {
		r.deliverOwedPostHooks(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(owedPostHookInterval):
		}
	}
}

func (r *Runner) deliverOwedPostHooks(ctx context.Context) {
	if r.Volume == nil {
		return
	}
	q, ok := r.Volume.Quiesce.(*ContainerQuiescer)
	if !ok || q.Owed == nil {
		return
	}
	hooks, err := q.Owed.ListOwedPostHooks(ctx)
	if err != nil {
		if q.Logger != nil && ctx.Err() == nil {
			q.Logger.Warn("backup: list owed post-backup hooks failed", slog.String("error", err.Error()))
		}
		return
	}
	for _, h := range hooks {
		// A running backup of the volume still needs the app quiet and runs its own post-hook.
		// The short lock makes a backup that starts now wait instead of failing.
		release, ok := r.locks().acquire(h.ServiceName, h.VolumeName, true)
		if !ok {
			continue
		}
		q.deliverOwed(ctx, h)
		release()
	}
}

func (q *ContainerQuiescer) deliverOwed(ctx context.Context, h store.OwedPostHook) {
	rt, id, err := q.Resolve(ctx, h.ServiceName)
	if errors.Is(err, store.ErrServiceNotFound) {
		q.clearOwed(ctx, h)
		return
	}
	if err != nil {
		return // The app is not running: the hook waits for it.
	}
	if owed, err := q.Owed.ClaimOwedPostHook(ctx, h); err != nil || !owed {
		return
	}
	err = q.runHook(ctx, rt, id, h.ServiceName, "post", h.PostHook)
	if err == nil {
		q.clearOwed(ctx, h)
		return
	}
	if h.Attempts+1 < maxOwedPostHookAttempts || ctx.Err() != nil {
		return
	}
	if q.Logger != nil {
		q.Logger.Error("backup: owed post-backup hook keeps failing, giving up", slog.String("service", h.ServiceName), slog.String("volume", h.VolumeName), slog.String("error", err.Error()))
	}
	q.clearOwed(ctx, h)
}

// runHook errors never carry the command, and their text never carries the
// output: hooks routinely hold credentials (an RCON password) and the error
// text lands in history rows readers can see and in logs.
func (q *ContainerQuiescer) runHook(ctx context.Context, rt docker.Runtime, containerID, service, phase, command string) error {
	timeout, limit := q.budgets(ctx)
	// The container kills the hook at timeout; the wait runs a grace longer so
	// a clean end proves the kill landed before the post-hook starts.
	hctx, cancel := context.WithTimeout(ctx, timeout+q.killGrace())
	defer cancel()
	start := time.Now()
	out, err := execDrain(hctx, rt, containerID, hookArgv(command, timeout), limit)
	took := time.Since(start)
	if q.Logger != nil {
		q.Logger.Info("backup: hook finished", slog.String("service", service), slog.String("phase", phase),
			slog.Bool("ok", err == nil), slog.Duration("took", took))
	}
	if err == nil {
		return nil
	}
	he := &HookError{Phase: phase, Msg: err.Error(), Output: redactHookOutput(out, command)}
	if !errors.Is(err, errHookStillRunning) && took >= timeout {
		he.Msg = "timed out"
	}
	return he
}

// hookWrapper runs the hook in its own session when setsid exists and kills
// the whole process group at the limit, polling each second so nothing of the
// watchdog outlives the hook by more than a second.
const hookWrapper = `t="$1"; c="$2"
if command -v setsid >/dev/null 2>&1; then setsid sh -c "$c" & else sh -c "$c" & fi
p=$!
( i=0; while [ "$i" -lt "$t" ]; do sleep 1; kill -0 "$p" 2>/dev/null || exit 0; i=$((i+1)); done
  kill -KILL -"$p" 2>/dev/null || kill -KILL "$p" 2>/dev/null ) >/dev/null 2>&1 &
wait "$p"; s=$?
exit "$s"`

// hookArgv passes the command as a positional argument, never spliced into
// the wrapper script, so no quoting of the stored command is needed.
func hookArgv(command string, timeout time.Duration) []string {
	secs := int64(timeout / time.Second)
	if secs < 1 {
		secs = 1
	}
	return []string{"sh", "-c", hookWrapper, "levelrail-hook", strconv.FormatInt(secs, 10), command}
}

// redactHookOutput keeps a stored copy of hook output safer: the command text
// is cut out and known secret shapes are masked. It cannot catch a secret the
// hook expanded at runtime, which is why the output is gated separately.
func redactHookOutput(out []byte, command string) string {
	s := strings.TrimSpace(strings.ToValidUTF8(string(out), "?"))
	if s == "" {
		return ""
	}
	if c := strings.TrimSpace(command); c != "" {
		s = strings.ReplaceAll(s, c, "[hook command]")
		for _, f := range strings.Fields(c) {
			if len(f) >= 6 {
				s = strings.ReplaceAll(s, f, "***")
			}
		}
	}
	return telemetry.RedactLine(secretmask.Mask(s))
}

// hookExitError turns an exec failure into text without the command or stderr.
func hookExitError(err error) error {
	var ee *docker.ExecExitError
	if errors.As(err, &ee) {
		return fmt.Errorf("exit %d", ee.ExitCode)
	}
	return errors.New("exited with an error")
}

// execDrain returns when the hook ends or ctx expires, with up to limit bytes
// of output. After the cap the rest is drained so the exec cannot block.
func execDrain(ctx context.Context, rt docker.Runtime, containerID string, argv []string, limit int64) ([]byte, error) {
	type result struct {
		out []byte
		err error
	}
	done := make(chan result, 1)
	go func() {
		rc, err := rt.Exec(ctx, containerID, argv)
		if err != nil {
			done <- result{err: errors.New("could not be started")}
			return
		}
		defer func() { _ = rc.Close() }()
		var buf bytes.Buffer
		if _, err := io.Copy(&buf, io.LimitReader(rc, limit)); err != nil {
			done <- result{out: buf.Bytes(), err: hookExitError(err)}
			return
		}
		if _, err := io.Copy(io.Discard, rc); err != nil {
			done <- result{out: buf.Bytes(), err: hookExitError(err)}
			return
		}
		done <- result{}
	}()
	select {
	case r := <-done:
		return r.out, r.err
	case <-ctx.Done():
		// The caller's cancel tears the exec stream down, which ends the goroutine.
		return nil, errHookStillRunning
	}
}
