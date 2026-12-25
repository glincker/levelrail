package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/functions"
	"github.com/glincker/levelrail/internal/store"
)

// FunctionQueueStore reads and changes one function's waiting calls. *store.DB satisfies it.
type FunctionQueueStore interface {
	SummarizeFunctionQueue(ctx context.Context, fn string, since time.Time) (store.FunctionQueueSummary, error)
	ListFunctionQueueNames(ctx context.Context, since time.Time) ([]string, error)
	ReleaseFunctionQueue(ctx context.Context, fn string, now time.Time) (int, error)
	RetryDeadFunctionQueue(ctx context.Context, fn string, expect, limit int, now time.Time) (retried, left int, err error)
	SkipFunctionInvocation(ctx context.Context, fn, id, note string, now time.Time) (string, error)
	DropSeenFunctionQueue(ctx context.Context, fn, upToID string, expect int, note string, now time.Time) (int, error)
}

// FunctionQueueControl is the delivering side of the queue. *functions.Queue satisfies it.
type FunctionQueueControl interface {
	State(ctx context.Context, name string) (functions.QueueState, error)
	CurrentPolicy(ctx context.Context) functions.QueuePolicy
	Resume(name string)
}

// WithFunctionQueue enables the per function queue status and actions.
func WithFunctionQueue(q *functions.Queue) Option {
	// ref: 37b0e144ce01
	return func(rt *Router) {
		if q != nil {
			rt.functionQueue = q
		}
	}
}

const (
	functionQueueRecent        = 24 * time.Hour
	functionQueueLockedHint    = "lift the protection first to change its queued calls"
	functionQueueNearFullShare = 0.8
)

type functionQueueView struct {
	Function       string     `json:"function"`
	Waiting        int        `json:"waiting"`
	Running        int        `json:"running"`
	GivenUp        int        `json:"given_up"`
	Retryable      int        `json:"retryable"`
	GivenUpRecent  int        `json:"given_up_last_day"`
	Hold           string     `json:"hold,omitempty"`
	Reason         string     `json:"reason,omitempty"`
	OldestWaiting  *time.Time `json:"oldest_waiting_at,omitempty"`
	ProbeAt        *time.Time `json:"next_probe_at,omitempty"`
	LastGiveUpNote string     `json:"last_give_up_note,omitempty"`
	UpToID         string     `json:"up_to_id,omitempty"`
	HeldMax        int        `json:"held_max"`
	HoldMaxSeconds int        `json:"hold_max_seconds"`
}

func (rt *Router) functionQueueStore() (FunctionQueueStore, bool) {
	s, ok := rt.functionTriggers.(FunctionQueueStore)
	return s, ok && rt.functionQueue != nil
}

func (rt *Router) functionQueueOf(ctx context.Context, s FunctionQueueStore, name string, now time.Time) (functionQueueView, error) {
	sum, err := s.SummarizeFunctionQueue(ctx, name, now.Add(-functionQueueRecent))
	if err != nil {
		return functionQueueView{}, err
	}
	state, err := rt.functionQueue.State(ctx, name)
	if err != nil {
		return functionQueueView{}, err
	}
	policy := rt.functionQueue.CurrentPolicy(ctx)
	v := functionQueueView{
		Function: name, Waiting: sum.Waiting, Running: sum.Running, GivenUp: sum.GivenUp, Retryable: sum.Retryable, GivenUpRecent: sum.GivenUpRecent,
		Hold: state.Hold, LastGiveUpNote: sum.LastGiveUpNote, UpToID: sum.NewestWaiting,
		HeldMax: policy.HeldMax, HoldMaxSeconds: int(policy.HoldMaxAge.Seconds()),
	}
	if state.Hold != "" {
		v.Reason = fmt.Sprintf("%s %s; %d calls wait and use no tries", name, functions.HoldText(state.Hold), sum.Waiting)
	}
	if !sum.OldestWaiting.IsZero() {
		v.OldestWaiting = &sum.OldestWaiting
	}
	if !state.ProbeAt.IsZero() {
		v.ProbeAt = &state.ProbeAt
	}
	return v, nil
}

// handleGetFunctionQueue shows how many calls of one function wait and why, never their bodies.
func (rt *Router) handleGetFunctionQueue(w http.ResponseWriter, r *http.Request) {
	name, ok := rt.requireFunction(w, r)
	if !ok {
		return
	}
	s, ok := rt.functionQueueStore()
	if !ok {
		writeError(w, http.StatusNotImplemented, "the function queue is not available on this control plane")
		return
	}
	v, err := rt.functionQueueOf(r.Context(), s, name, time.Now())
	if err != nil {
		rt.internalError(w, "api: get function queue failed", err, slog.String("function", name))
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// changeFunctionQueue runs the gates every queue change shares: a person, an existing and unprotected function.
func (rt *Router) changeFunctionQueue(w http.ResponseWriter, r *http.Request) (string, FunctionQueueStore, bool) {
	agent, err := rt.callerAgentToken(r)
	if err != nil || agent != nil || rt.callerIsAgent(r) {
		writeError(w, http.StatusForbidden, "agent tokens cannot change queued calls, ask a person to do it")
		return "", nil, false
	}
	name, ok := rt.requireFunction(w, r)
	if !ok {
		return "", nil, false
	}
	s, ok := rt.functionQueueStore()
	if !ok {
		writeError(w, http.StatusNotImplemented, "the function queue is not available on this control plane")
		return "", nil, false
	}
	if rt.refuseIfProtected(w, r, name) || rt.refuseIfProtectedEnvironment(w, r, name, functionQueueLockedHint) {
		return "", nil, false
	}
	return name, s, true
}

// refuseHeldSend answers 409 when the function cannot take calls, so sending them would do nothing.
func (rt *Router) refuseHeldSend(w http.ResponseWriter, r *http.Request, name string) bool {
	state, err := rt.functionQueue.State(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: check function queue failed", err, slog.String("function", name))
		return true
	}
	if state.Hold != "" && state.Hold != functions.HoldTimeouts {
		writeError(w, http.StatusConflict, fmt.Sprintf("%s %s, its calls are sent when that ends", name, functions.HoldText(state.Hold)))
		return true
	}
	return false
}

type functionQueueResult struct {
	Function string `json:"function"`
	Calls    int    `json:"calls"`
	Left     int    `json:"left,omitempty"`
}

// handleReleaseFunctionQueue sends a function's waiting calls now, ending a pause after timeouts.
func (rt *Router) handleReleaseFunctionQueue(w http.ResponseWriter, r *http.Request) {
	name, s, ok := rt.changeFunctionQueue(w, r)
	if !ok || rt.refuseHeldSend(w, r, name) {
		return
	}
	if _, err := s.ReleaseFunctionQueue(r.Context(), name, time.Now()); err != nil {
		rt.internalError(w, "api: release function queue failed", err, slog.String("function", name))
		return
	}
	sum, err := s.SummarizeFunctionQueue(r.Context(), name, time.Now())
	if err != nil {
		rt.internalError(w, "api: release function queue failed", err, slog.String("function", name))
		return
	}
	rt.functionQueue.Resume(name)
	writeJSON(w, http.StatusAccepted, functionQueueResult{Function: name, Calls: sum.Waiting})
}

type retryFunctionQueueRequest struct {
	Count int `json:"count"`
}

// handleRetryFunctionQueue queues the given up calls the caller was shown, up to the queue limit.
func (rt *Router) handleRetryFunctionQueue(w http.ResponseWriter, r *http.Request) {
	name, s, ok := rt.changeFunctionQueue(w, r)
	if !ok || rt.refuseHeldSend(w, r, name) {
		return
	}
	req, ok := decodeJSON[retryFunctionQueueRequest](w, r, maxPolicyBody, decodeMessage("name count, the retryable number from the queue status"))
	if !ok {
		return
	}
	if req.Count < 1 {
		writeError(w, http.StatusBadRequest, "name count, the retryable number from the queue status")
		return
	}
	n, left, err := s.RetryDeadFunctionQueue(r.Context(), name, req.Count, rt.functionCfg.MaxQueued, time.Now())
	if errors.Is(err, store.ErrFunctionQueueChanged) {
		writeError(w, http.StatusConflict, "the given up calls changed since you looked, check them again")
		return
	}
	if err != nil {
		rt.internalError(w, "api: retry function queue failed", err, slog.String("function", name))
		return
	}
	rt.functionQueue.Resume(name)
	writeJSON(w, http.StatusAccepted, functionQueueResult{Function: name, Calls: n, Left: left})
}

type skipFunctionCallRequest struct {
	ID string `json:"id"`
}

// handleSkipFunctionQueue gives up one waiting call, the oldest unless an id is named.
func (rt *Router) handleSkipFunctionQueue(w http.ResponseWriter, r *http.Request) {
	name, s, ok := rt.changeFunctionQueue(w, r)
	if !ok {
		return
	}
	var req skipFunctionCallRequest
	if r.ContentLength != 0 {
		var ok bool
		if req, ok = decodeJSON[skipFunctionCallRequest](w, r, maxPolicyBody); !ok {
			return
		}
	}
	if _, err := s.SkipFunctionInvocation(r.Context(), name, req.ID, store.FunctionSkippedNote, time.Now()); err != nil {
		if errors.Is(err, store.ErrFunctionInvocationNotFound) {
			writeError(w, http.StatusNotFound, "no such waiting call")
			return
		}
		rt.internalError(w, "api: skip function call failed", err, slog.String("function", name))
		return
	}
	writeJSON(w, http.StatusOK, functionQueueResult{Function: name, Calls: 1})
}

type dropFunctionQueueRequest struct {
	UpToID  string `json:"up_to_id"`
	Waiting int    `json:"waiting"`
}

// handleDropFunctionQueue gives up the waiting calls the caller was shown; they stay in the dead letters.
func (rt *Router) handleDropFunctionQueue(w http.ResponseWriter, r *http.Request) {
	name, s, ok := rt.changeFunctionQueue(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[dropFunctionQueueRequest](w, r, maxPolicyBody, decodeMessage("name up_to_id and waiting from the queue status"))
	if !ok {
		return
	}
	if req.UpToID == "" || req.Waiting < 1 {
		writeError(w, http.StatusBadRequest, "name up_to_id and waiting from the queue status")
		return
	}
	n, err := s.DropSeenFunctionQueue(r.Context(), name, req.UpToID, req.Waiting, store.FunctionDroppedNote, time.Now())
	if errors.Is(err, store.ErrFunctionQueueChanged) {
		writeError(w, http.StatusConflict, "the queue changed since you looked, check it again")
		return
	}
	if err != nil {
		rt.internalError(w, "api: drop function queue failed", err, slog.String("function", name))
		return
	}
	writeJSON(w, http.StatusOK, functionQueueResult{Function: name, Calls: n})
}

// functionQueueAttentionItems lists functions whose calls are held too long, nearly fill the queue or were given up.
func (rt *Router) functionQueueAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	s, ok := rt.functionQueueStore()
	if !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	canRead, filtered, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: function queue visibility failed", slog.String("error", err.Error()))
		return nil
	}
	names, err := s.ListFunctionQueueNames(ctx, now.Add(-functionQueueRecent))
	if err != nil {
		rt.logger.Warn("api: attention feed: list function queues failed", slog.String("error", err.Error()))
		return nil
	}
	after := rt.functionQueue.CurrentPolicy(ctx).AttentionAfter
	var items []attention.Item
	for _, name := range names {
		if filtered && !canRead(name) {
			continue
		}
		v, err := rt.functionQueueOf(ctx, s, name, now)
		if err != nil {
			rt.logger.Warn("api: attention feed: read function queue failed", slog.String("function", name), slog.String("error", err.Error()))
			continue
		}
		detail := ""
		switch {
		case v.Hold != "" && v.OldestWaiting != nil && now.Sub(*v.OldestWaiting) >= after:
			detail = v.Reason
		case float64(v.Waiting) >= functionQueueNearFullShare*float64(min(v.HeldMax, rt.functionCfg.MaxQueued)):
			detail = fmt.Sprintf("%d calls wait, the queue of %s is nearly full", v.Waiting, name)
		case v.GivenUpRecent > 0:
			detail = fmt.Sprintf("%d calls of %s were given up in the last day", v.GivenUpRecent, name)
		default:
			continue
		}
		it := feedItem(attention.Warning, attention.KindFunctionQueue, name, detail, map[string]string{"app": name})
		it.Title = "Function calls need attention: " + name
		items = append(items, it)
	}
	return items
}
