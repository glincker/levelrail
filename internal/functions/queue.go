package functions

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Headers sent on every queued call so the handler can correlate and deduplicate it.
const (
	HeaderInvocation = "X-Function-Invocation"
	HeaderAttempt    = "X-Function-Attempt"
	HeaderSource     = "X-Function-Source"
)

// QueueStore is the persistence the worker needs.
type QueueStore interface {
	ListDueFunctions(ctx context.Context, now time.Time) ([]string, error)
	ClaimFunctionInvocationFor(ctx context.Context, fn string, now time.Time) (store.FunctionInvocation, bool, error)
	ReturnFunctionInvocation(ctx context.Context, id string, now time.Time) error
	GiveUpFunctionQueue(ctx context.Context, fn, note string, now time.Time) (int, error)
	GiveUpFunctionOverflow(ctx context.Context, fn string, keep int, note string, now time.Time) (int, error)
	GiveUpFunctionOlderThan(ctx context.Context, fn string, cutoff time.Time, note string, now time.Time) (int, error)
	SettleFunctionInvocation(ctx context.Context, id, status string, next time.Time, code int, errMsg string, now time.Time) error
	RequeueRunningFunctionInvocations(ctx context.Context, now time.Time) (int64, error)
	PruneFunctionInvocations(ctx context.Context, cutoff time.Time) (int64, error)
}

// QueueApps resolves a function to its service.
type QueueApps interface {
	GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
}

// Target wakes a function and returns the base URL it answers on.
type Target interface {
	Prepare(ctx context.Context, svc *store.DesiredService) (string, error)
}

// Queue delivers queued calls to sleeping functions with retries and a dead-letter state.
type Queue struct {
	Store  QueueStore
	Apps   QueueApps
	Target Target
	Config TriggerConfig
	Logger *slog.Logger
	Client *http.Client
	Now    func() time.Time
	// Holds and Policy are optional: without them nothing is held and the default limits apply.
	Holds  HoldStore
	Policy func(context.Context) QueuePolicy
	wake   chan struct{}
	lanes  lanes
}

const (
	noteDeleted = "given up: the function was deleted"
	// drainTimeout bounds how long a call in flight may finish after shutdown starts.
	drainTimeout = 5 * time.Second
)

var noRedirectClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (q *Queue) now() time.Time {
	if q.Now != nil {
		return q.Now()
	}
	return time.Now()
}

func (q *Queue) client() *http.Client {
	if q.Client != nil {
		return q.Client
	}
	return noRedirectClient
}

// Kick asks idle workers to look for work now instead of at the next poll.
func (q *Queue) Kick() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// Run dispatches due calls until ctx ends, then waits for the calls in flight.
func (q *Queue) Run(ctx context.Context) error {
	q.wake = make(chan struct{}, 1)
	if n, err := q.Store.RequeueRunningFunctionInvocations(ctx, q.now()); err != nil {
		return fmt.Errorf("functions: recover queue: %w", err)
	} else if n > 0 {
		q.Logger.Info("functions: requeued interrupted invocations", slog.Int64("count", n))
	}
	tick := time.NewTicker(q.Config.PollInterval)
	defer tick.Stop()
	defer q.lanes.wg.Wait()
	// Trimming and pruning run on the timer only, not after every finished call.
	timer := true
	for {
		q.dispatch(ctx, timer)
		if timer {
			if _, err := q.Store.PruneFunctionInvocations(ctx, q.now().Add(-q.Config.DoneRetention)); err != nil && ctx.Err() == nil {
				q.Logger.Warn("functions: prune finished invocations failed", slog.String("error", err.Error()))
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
			timer = true
		case <-q.wake:
			timer = false
		}
	}
}

// errUnsent marks a failure before the request left, so the try can be given back.
var errUnsent = errors.New("not sent")

// deliver sends one claimed call and records the outcome; false means it went back unsent.
func (q *Queue) deliver(ctx context.Context, inv store.FunctionInvocation) bool {
	log := q.Logger.With(slog.String("invocation_id", inv.ID), slog.String("function", inv.Function), slog.Int("attempt", inv.Attempts))
	svc, err := q.Apps.GetDesiredService(ctx, inv.Function)
	if errors.Is(err, store.ErrServiceNotFound) || (err == nil && svc == nil) {
		q.settle(ctx, log, inv.ID, store.FunctionInvocationDead, q.now(), 0, noteDeleted, q.now())
		return true
	}
	if err != nil {
		log.Warn("functions: load function failed, call kept", slog.String("error", err.Error()))
		q.giveBack(ctx, log, inv.ID)
		return false
	}
	code, retryable, err := q.attempt(ctx, svc, inv)
	if errors.Is(err, errUnsent) {
		state, serr := q.State(context.WithoutCancel(ctx), inv.Function)
		if ctx.Err() != nil || (serr == nil && state.Hold != "" && state.Hold != HoldTimeouts) {
			q.giveBack(ctx, log, inv.ID)
			return false
		}
	}
	now := q.now()
	q.lanes.result(inv.Function, errors.Is(err, context.DeadlineExceeded), now, now.Add(q.CurrentPolicy(context.WithoutCancel(ctx)).ProbeInterval))
	switch {
	case err == nil:
		q.settle(ctx, log, inv.ID, store.FunctionInvocationDone, now, code, "", now)
	case q.replaced(ctx, svc):
		q.settle(ctx, log, inv.ID, store.FunctionInvocationDead, now, code, noteDeleted, now)
	case !retryable || inv.Attempts >= inv.MaxAttempts:
		log.Warn("functions: invocation moved to dead letters", slog.String("error", err.Error()), slog.Int("status", code))
		q.settle(ctx, log, inv.ID, store.FunctionInvocationDead, now, code, err.Error(), now)
	default:
		next := now.Add(q.Config.Backoff(inv.Attempts))
		log.Info("functions: invocation will retry", slog.String("error", err.Error()), slog.Time("next_attempt_at", next))
		q.settle(ctx, log, inv.ID, store.FunctionInvocationQueued, next, code, err.Error(), now)
	}
	return true
}

// replaced reports whether the app a call was sent to was deleted or made anew meanwhile.
func (q *Queue) replaced(ctx context.Context, was *store.DesiredService) bool {
	now, err := q.Apps.GetDesiredService(context.WithoutCancel(ctx), was.Name)
	if errors.Is(err, store.ErrServiceNotFound) {
		return true
	}
	return err == nil && now != nil && now.Incarnation != was.Incarnation
}

func (q *Queue) giveBack(ctx context.Context, log *slog.Logger, id string) {
	if err := q.Store.ReturnFunctionInvocation(context.WithoutCancel(ctx), id, q.now()); err != nil {
		log.Error("functions: return invocation failed", slog.String("error", err.Error()))
	}
}

func (q *Queue) settle(ctx context.Context, log *slog.Logger, id, status string, next time.Time, code int, msg string, now time.Time) {
	sctx := context.WithoutCancel(ctx)
	if err := q.Store.SettleFunctionInvocation(sctx, id, status, next, code, msg, now); err != nil {
		log.Error("functions: settle invocation failed", slog.String("error", err.Error()))
	}
}

// withoutURL drops the request URL from an error: a path or query may carry a token.
func withoutURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// attempt makes one call and reports the status code, whether a failure is worth retrying, and the failure.
func (q *Queue) attempt(ctx context.Context, svc *store.DesiredService, inv store.FunctionInvocation) (int, bool, error) {
	deadline := time.Now().Add(q.Config.AttemptTimeout)
	pctx, pcancel := context.WithDeadline(ctx, deadline)
	defer pcancel()
	base, err := q.Target.Prepare(pctx, svc)
	if err != nil {
		return 0, true, fmt.Errorf("wake function: %w: %w", errUnsent, err)
	}
	// A call already sent gets a short time to finish at shutdown, so its result is recorded.
	drain, dcancel := context.WithCancel(context.WithoutCancel(ctx))
	defer dcancel()
	defer context.AfterFunc(ctx, func() { time.AfterFunc(drainTimeout, dcancel) })()
	actx, cancel := context.WithDeadline(drain, deadline)
	defer cancel()
	req, err := http.NewRequestWithContext(actx, inv.Method, base+inv.Path, bytes.NewReader(inv.Body))
	if err != nil {
		return 0, false, fmt.Errorf("build request: %w", withoutURL(err))
	}
	if inv.ContentType != "" {
		req.Header.Set("Content-Type", inv.ContentType)
	}
	req.Header.Set(HeaderInvocation, inv.ID)
	req.Header.Set(HeaderAttempt, fmt.Sprint(inv.Attempts))
	req.Header.Set(HeaderSource, inv.Source)
	resp, err := q.client().Do(req) //nolint:gosec // G704: the target is the operator's own function
	if err != nil {
		return 0, true, fmt.Errorf("request failed: %w", withoutURL(err))
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.StatusCode, false, nil
	}
	retryable := resp.StatusCode >= 500 || resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusTooManyRequests
	return resp.StatusCode, retryable, fmt.Errorf("function answered HTTP %d", resp.StatusCode)
}
