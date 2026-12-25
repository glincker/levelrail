package api

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/mail"
	"github.com/glincker/levelrail/internal/maildelivery"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	auditMailQueueRetry = "mail_queue.retry"
	auditMailQueueDrop  = "mail_queue.drop"
	// mailDropStepUpApp scopes the step-up grant; it is used up by one drop.
	mailDropStepUpApp = "mail-queue-drop"
)

type mailQueueRetryRequest struct {
	App   string `json:"app,omitempty"`
	Cause string `json:"cause"`
	// IDs narrows the retry to the messages the caller saw. Left out means every
	// message with the cause; an empty list is refused, not read as "all".
	IDs *[]int64 `json:"ids,omitempty"`
	// SenderDomain narrows the retry to mail from one domain, for example after its records were fixed.
	SenderDomain string `json:"sender_domain,omitempty"`
	// IncludeLastTry also sends messages the mail server gives up on after one more failure.
	IncludeLastTry bool `json:"include_last_try,omitempty"`
}

type mailQueueRetryResponse struct {
	App     string  `json:"app"`
	Cause   string  `json:"cause"`
	Changed int     `json:"changed"`
	IDs     []int64 `json:"ids"`
	// Skipped messages stay as they are.
	SkippedHeld    int       `json:"skipped_held"`
	SkippedLastTry int       `json:"skipped_last_try"`
	SkippedChanged int       `json:"skipped_changed"`
	SkippedRecent  int       `json:"skipped_recent"`
	RetryAt        time.Time `json:"retry_at"`
}

func (rt *Router) mailRetryWindow(ctx context.Context) time.Duration {
	// ref: 8f17d3468557
	return time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyMailDeliveryRetryWindow)) * time.Minute
}

// mailQueueTarget is the shared start of retry and drop: caller, app, engine and its optional calls.
func (rt *Router) mailQueueTarget(w http.ResponseWriter, r *http.Request, app string) (mail.Engine, mail.QueueActor, string, bool) {
	e, svc, ok := rt.mailDeliveryTarget(w, r, app)
	if !ok {
		return nil, nil, "", false
	}
	actor, ok := e.(mail.QueueActor)
	if !ok {
		writeError(w, http.StatusNotImplemented, "this mail server has no call to retry or give up on single messages")
		return nil, nil, "", false
	}
	return e, actor, svc.Name, true
}

// handleMailQueueRetry tries the waiting mail of one cause again now.
func (rt *Router) handleMailQueueRetry(w http.ResponseWriter, r *http.Request) {
	if rt.refuseMailAgent(w, r) {
		return
	}
	var req mailQueueRetryRequest
	if err := decodeJSONBodyLimit(r, &req, 1<<16); err != nil {
		writeError(w, http.StatusBadRequest, errBadBody)
		return
	}
	// Without a cause this would be the whole queue.
	if !maildelivery.KnownCause(req.Cause) {
		writeError(w, http.StatusBadRequest, "cause is required and must be one shown by the delivery view")
		return
	}
	var ids []int64
	if req.IDs != nil {
		if ids = uniqueQueueIDs(*req.IDs); len(ids) == 0 {
			writeError(w, http.StatusBadRequest, "ids is empty: list at least one queue id, or leave ids out to send every message of the cause again")
			return
		}
	}
	if limit := rt.mailDeliveryLimit(r.Context()); len(ids) > limit {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("at most %d messages can be sent again at once", limit))
		return
	}
	e, actor, app, ok := rt.mailQueueTarget(w, r, req.App)
	if !ok {
		return
	}
	// A domain the caller cannot read gets the same answer as one with no mail.
	sender := strings.ToLower(strings.TrimSpace(req.SenderDomain))
	hidden, err := rt.hiddenMailDomains(r)
	if err != nil {
		rt.internalError(w, "api: mail queue retry: domain visibility", err)
		return
	}
	var entries []mail.QueueEntry
	if len(ids) > 0 {
		entries, err = actor.QueueEntries(r.Context(), ids)
	} else {
		entries, err = mail.ListQueue(r.Context(), e, rt.mailDeliveryLimit(r.Context()))
	}
	if err != nil {
		rt.mailEngineError(w, "list the queue", err)
		return
	}
	out := mailQueueRetryResponse{App: app, Cause: req.Cause, IDs: []int64{}, SkippedChanged: max(0, len(ids)-len(entries))}
	var picked []maildelivery.Message
	for _, entry := range entries {
		m, stuck := maildelivery.Stuck(entry)
		switch {
		case sender != "" && (m.SenderDomain != sender || hidden[sender]):
		case !stuck || m.Cause != req.Cause:
			if len(ids) > 0 {
				out.SkippedChanged++
			}
		case m.Hold:
			out.SkippedHeld++
		case m.LastTry && !req.IncludeLastTry:
			out.SkippedLastTry++
		default:
			picked = append(picked, m)
			out.IDs = append(out.IDs, m.ID)
		}
	}
	if len(picked) == 0 {
		writeError(w, http.StatusConflict, fmt.Sprintf("nothing to send again for this cause: %d on hold, %d on their last try, %d changed since", out.SkippedHeld, out.SkippedLastTry, out.SkippedChanged))
		return
	}
	now := time.Now()
	window := rt.mailRetryWindow(r.Context())
	slot := retrySlot(req.Cause, sender)
	free, retryAt := rt.mail.delivery.reserveRetry(app, slot, out.IDs, now, window)
	out.SkippedRecent = len(out.IDs) - len(free)
	if len(free) == 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAt.Sub(now).Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "this mail was sent again a short while ago; trying too often makes receivers trust the server less. Next retry at "+retryAt.UTC().Format(time.RFC3339))
		return
	}
	out.IDs = free
	picked = slices.DeleteFunc(picked, func(m maildelivery.Message) bool { return !slices.Contains(free, m.ID) })
	// The client going away must not leave the change without its audit rows.
	ctx := context.WithoutCancel(r.Context())
	out.Changed, err = actor.RetryMessages(ctx, out.IDs)
	if err != nil {
		rt.auditMailQueue(r, auditMailQueueRetry, app, picked, changedUnknown, http.StatusBadGateway)
		// Only a clear refusal frees the slot. After a timeout the mail may well be on its way.
		var refusal *mail.Error
		if errors.As(err, &refusal) || errors.Is(err, mail.ErrInvalid) {
			rt.mail.delivery.releaseRetry(app, slot, free)
			rt.mailEngineError(w, "send the messages again", err)
			return
		}
		rt.mailEngineError(w, "confirm the retry; some messages may be on their way, look at the queue before trying again", err)
		return
	}
	rt.auditMailQueue(r, auditMailQueueRetry, app, picked, out.Changed, http.StatusOK)
	rt.refreshMailQueue(ctx, e, app)
	out.RetryAt = retryAt
	writeJSON(w, http.StatusOK, out)
}

// refreshMailQueue updates what the attention feed shows; the change itself already succeeded.
func (rt *Router) refreshMailQueue(ctx context.Context, e mail.Engine, app string) {
	if _, err := rt.readMailQueue(ctx, e, app); err != nil {
		rt.logger.Warn("api: mail queue: read after a change failed", slog.String("app", app), slog.String("error", err.Error()))
	}
}

// retrySlot separates a retry of one sender domain from one of the whole cause.
func retrySlot(cause, sender string) string {
	if sender == "" {
		return cause
	}
	return cause + "|" + sender
}

// reserveRetry takes the slot and every message that was not sent again within
// the window. A message keeps its own time, so an answer that changes the cause
// does not open a second try. With nothing free, retryAt is when to come back.
func (s *mailDeliveryState) reserveRetry(app, slot string, ids []int64, now time.Time, window time.Duration) (free []int64, retryAt time.Time) {
	s.with(app, func(a *mailDeliveryApp) {
		maps.DeleteFunc(a.retriedIDs, func(_ int64, at time.Time) bool { return !at.Add(window).After(now) })
		if at := a.retried[slot].Add(window); at.After(now) {
			retryAt = at
			return
		}
		for _, id := range ids {
			at, recent := a.retriedIDs[id]
			switch {
			case !recent:
				free = append(free, id)
			case retryAt.IsZero() || at.Add(window).Before(retryAt):
				retryAt = at.Add(window)
			}
		}
		if len(free) == 0 {
			return
		}
		a.retried[slot], retryAt = now, now.Add(window)
		for _, id := range free {
			a.retriedIDs[id] = now
		}
	})
	return free, retryAt
}

func (s *mailDeliveryState) releaseRetry(app, slot string, ids []int64) {
	s.with(app, func(a *mailDeliveryApp) {
		delete(a.retried, slot)
		for _, id := range ids {
			delete(a.retriedIDs, id)
		}
	})
}

type mailQueueDropRequest struct {
	App string  `json:"app,omitempty"`
	IDs []int64 `json:"ids"`
	// DryRun returns the plan and changes nothing.
	DryRun bool `json:"dry_run,omitempty"`
	// PlanHash must come from the plan that was shown.
	PlanHash string       `json:"plan_hash,omitempty"`
	StepUp   *stepUpProof `json:"step_up,omitempty"`
}

type mailQueueDropResponse struct {
	App      string                 `json:"app"`
	DryRun   bool                   `json:"dry_run"`
	Count    int                    `json:"count"`
	Held     int                    `json:"held"`
	Skipped  int                    `json:"skipped"`
	Messages []maildelivery.Message `json:"messages"`
	PlanHash string                 `json:"plan_hash"`
	Changed  int                    `json:"changed"`
}

// planMailDrop reads the listed messages again. Messages being sent or not yet tried are skipped.
func planMailDrop(ctx context.Context, actor mail.QueueActor, app string, ids []int64) (mailQueueDropResponse, error) {
	out := mailQueueDropResponse{App: app, Messages: []maildelivery.Message{}}
	entries, err := actor.QueueEntries(ctx, ids)
	if err != nil {
		return out, err
	}
	for _, entry := range entries {
		m, ok := maildelivery.Stuck(entry)
		if !ok {
			continue
		}
		if m.Hold {
			out.Held++
		}
		out.Messages = append(out.Messages, m)
	}
	slices.SortFunc(out.Messages, func(a, b maildelivery.Message) int { return cmp.Compare(a.ID, b.ID) })
	out.Count = len(out.Messages)
	out.Skipped = len(ids) - out.Count
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%q\n", app)
	for _, m := range out.Messages {
		_, _ = fmt.Fprintf(h, "%d %q %q %t\n", m.ID, m.Domain, m.Cause, m.Hold)
	}
	out.PlanHash = hex.EncodeToString(h.Sum(nil))
	return out, nil
}

// handleMailQueueDrop gives up on the listed messages. The mail server sends each sender a failure notice.
func (rt *Router) handleMailQueueDrop(w http.ResponseWriter, r *http.Request) {
	if rt.refuseMailAgent(w, r) {
		return
	}
	var req mailQueueDropRequest
	if err := decodeJSONBodyLimit(r, &req, 1<<16); err != nil {
		writeError(w, http.StatusBadRequest, errBadBody)
		return
	}
	ids := uniqueQueueIDs(req.IDs)
	limit := rt.mailDeliveryLimit(r.Context())
	switch {
	case len(ids) == 0:
		writeError(w, http.StatusBadRequest, "list at least one queue id; the whole queue cannot be given up at once")
		return
	case len(ids) > limit:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("at most %d messages can be given up at once", limit))
		return
	case !req.DryRun && req.PlanHash == "":
		writeError(w, http.StatusBadRequest, "plan_hash is required: ask for the plan with dry_run first")
		return
	}
	e, actor, app, ok := rt.mailQueueTarget(w, r, req.App)
	if !ok {
		return
	}
	plan, ok := rt.checkedMailDrop(w, r, actor, app, ids, req)
	if !ok {
		return
	}
	if req.DryRun {
		plan.DryRun = true
		writeJSON(w, http.StatusOK, plan)
		return
	}
	noun := fmt.Sprintf("giving up on %d messages", plan.Count)
	if !rt.stepUpOwnerOnce(w, r, req.StepUp, mailDropStepUpApp+":"+app, fmt.Sprintf("give up on %d messages", plan.Count), noun) {
		return
	}
	// The queue moves by itself, so the plan is compared again right before the change.
	if plan, ok = rt.checkedMailDrop(w, r, actor, app, ids, req); !ok {
		return
	}
	planned := make([]int64, 0, plan.Count)
	for _, m := range plan.Messages {
		planned = append(planned, m.ID)
	}
	ctx := context.WithoutCancel(r.Context())
	changed, err := actor.FailMessages(ctx, planned)
	if err != nil {
		rt.auditMailQueue(r, auditMailQueueDrop, app, plan.Messages, changedUnknown, http.StatusBadGateway)
		rt.mailEngineError(w, "give up on every message; look at the queue again before retrying", err)
		return
	}
	rt.auditMailQueue(r, auditMailQueueDrop, app, plan.Messages, changed, http.StatusOK)
	rt.refreshMailQueue(ctx, e, app)
	plan.Changed = changed
	writeJSON(w, http.StatusOK, plan)
}

// checkedMailDrop plans the drop and refuses an empty plan or one that is not the plan shown.
func (rt *Router) checkedMailDrop(w http.ResponseWriter, r *http.Request, actor mail.QueueActor, app string, ids []int64, req mailQueueDropRequest) (mailQueueDropResponse, bool) {
	plan, err := planMailDrop(r.Context(), actor, app, ids)
	switch {
	case err != nil:
		rt.mailEngineError(w, "read the messages", err)
		return plan, false
	case !req.DryRun && plan.PlanHash != req.PlanHash:
		writeJSON(w, http.StatusConflict, map[string]any{"error": "the queue changed since you looked, check the list again", "code": "plan_changed", "plan": plan})
		return plan, false
	case plan.Count == 0:
		writeError(w, http.StatusConflict, "none of these messages is stuck any more")
		return plan, false
	}
	return plan, true
}

// changedUnknown marks an audit row of a call the mail server did not confirm.
const changedUnknown = -1

// auditMailQueue writes one row per receiving domain with its queue ids, never
// an address. changed is what the mail server reported for the whole call.
func (rt *Router) auditMailQueue(r *http.Request, action, app string, msgs []maildelivery.Message, changed, status int) {
	byDomain := map[string][]int64{}
	var domains []string
	for _, m := range msgs {
		if byDomain[m.Domain] == nil {
			domains = append(domains, m.Domain)
		}
		byDomain[m.Domain] = append(byDomain[m.Domain], m.ID)
	}
	actorType, actorID, actorName, _ := rt.currentActor(r)
	for _, d := range domains {
		row := map[string]any{"app": app, "domain": d, "ids": byDomain[d], "confirmed": changed != changedUnknown}
		if changed != changedUnknown {
			row["changed"] = changed
		}
		detail, err := json.Marshal(row)
		if err != nil {
			continue
		}
		rt.recordAuditDetail(r.Context(), r, AbilityWriteSensitive, actorType, actorID, actorName, status, "", action, string(detail))
	}
}
