package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/statuswebhook"
	"github.com/glincker/levelrail/internal/store"
)

type webhookBacklogItem struct {
	ID        string    `json:"id"`
	EventType string    `json:"event_type"`
	Subject   string    `json:"subject,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type webhookBacklogResource struct {
	Paused bool                 `json:"paused"`
	Capped bool                 `json:"capped"`
	Missed []webhookBacklogItem `json:"missed"`
	Failed []webhookBacklogItem `json:"failed"`
}

type webhookCatchUpRequest struct {
	Action string   `json:"action"`
	IDs    []string `json:"ids"`
}

func toWebhookBacklogItems(list []store.StatusWebhookDelivery) []webhookBacklogItem {
	// ref: dd280ef85ee5
	out := make([]webhookBacklogItem, 0, len(list))
	for _, d := range list {
		_, name := statuswebhook.Subject(d.Payload)
		out = append(out, webhookBacklogItem{ID: d.ID, EventType: d.EventType, Subject: name, CreatedAt: d.CreatedAt.UTC()})
	}
	return out
}

// handleGetStatusWebhookBacklog lists the events a status page webhook did not receive, without the receiver address or its answers.
func (rt *Router) handleGetStatusWebhookBacklog(w http.ResponseWriter, r *http.Request) {
	if !rt.statusWebhooksReady(w) {
		return
	}
	hook, err := rt.statusHooksStore.GetStatusWebhook(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.webhookError(w, "backlog", err)
		return
	}
	b, err := rt.statusHooks.Backlog(r.Context(), hook.ID)
	if err != nil {
		rt.webhookError(w, "backlog", err)
		return
	}
	writeJSON(w, http.StatusOK, webhookBacklogResource{Paused: hook.Paused, Capped: b.Capped,
		Missed: toWebhookBacklogItems(b.Missed), Failed: toWebhookBacklogItems(b.Failed)})
}

// handleCatchUpStatusWebhook sends or skips the listed missed and failed events to the saved receiver, leaving out anything unpublished since.
func (rt *Router) handleCatchUpStatusWebhook(w http.ResponseWriter, r *http.Request) {
	if !rt.statusWebhooksReady(w) {
		return
	}
	req, ok := decodeJSON[webhookCatchUpRequest](w, r, 1<<16)
	if !ok {
		return
	}
	hook, err := rt.statusHooksStore.GetStatusWebhook(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.webhookError(w, "catch up", err)
		return
	}
	if req.Action != statuswebhook.CatchUpSkip && !rt.statusEventsOn(r.Context(), hook.PageID) {
		writeError(w, http.StatusConflict, "the status page is switched off, so no events are sent")
		return
	}
	res, err := rt.statusHooks.CatchUp(r.Context(), r.PathValue("id"), req.Action, req.IDs, rt.statusEventStillPublic(r.Context(), hook.PageID))
	if errors.Is(err, statuswebhook.ErrPaused) {
		writeError(w, http.StatusConflict, "resume the webhook first")
		return
	}
	if err != nil {
		rt.webhookError(w, "catch up", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// statusEventStillPublic reports whether a stored event may still leave: its incident or component is still shown.
func (rt *Router) statusEventStillPublic(ctx context.Context, pageID string) func(statuswebhook.Envelope) bool {
	return func(env statuswebhook.Envelope) bool {
		if env.Incident != nil {
			inc, err := rt.statusPage.GetPublicStatusIncident(ctx, env.Incident.ID)
			return err == nil && rt.onStatusPage(ctx, pageID, inc.ComponentIDs)
		}
		if env.Component != nil && !rt.onStatusPage(ctx, pageID, []string{env.Component.ID}) {
			return false
		}
		if env.Component == nil || env.Component.Change == "deleted" {
			return true
		}
		comps, err := rt.statusPage.ListStatusComponents(ctx)
		return err == nil && slices.ContainsFunc(comps, func(c store.StatusComponent) bool { return c.ID == env.Component.ID })
	}
}

type webhookResendResource struct {
	Queued int `json:"queued"`
}

// handleResendFailedBucketWebhook queues every retained failed delivery of a bucket webhook again, to its saved receiver.
func (rt *Router) handleResendFailedBucketWebhook(w http.ResponseWriter, r *http.Request) {
	svc := rt.bucketWebhooksReady(w)
	if svc == nil {
		return
	}
	_, b, ok := rt.loadBucketFor(w, r, AbilityWrite)
	if !ok {
		return
	}
	n, err := svc.ResendFailed(r.Context(), b.ID, r.PathValue("webhookId"))
	if err != nil {
		rt.bucketWebhookError(w, "resend", err)
		return
	}
	writeJSON(w, http.StatusAccepted, webhookResendResource{Queued: n})
}

type eventWebhookIntakeResource struct {
	Dropped int64 `json:"dropped"`
}

// handleGetEventWebhookIntake reports how many events were discarded since start because the intake buffer was full.
func (rt *Router) handleGetEventWebhookIntake(w http.ResponseWriter, _ *http.Request) {
	out := eventWebhookIntakeResource{}
	if c, ok := rt.eventWebhooks.(interface{ Dropped() int64 }); ok {
		out.Dropped = c.Dropped()
	}
	writeJSON(w, http.StatusOK, out)
}
