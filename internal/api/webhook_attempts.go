package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/eventhook"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/whlog"
)

// WebhookAttemptStore is the read surface for the outbound attempt log; *store.DB satisfies it.
type WebhookAttemptStore interface {
	ListWebhookAttempts(ctx context.Context, targetID string, limit int) ([]whlog.Attempt, error)
	GetWebhookAttempt(ctx context.Context, id string) (whlog.Attempt, error)
}

// SetWebhookAttempts enables the webhook delivery routes and, when the store also records, the bucket sender's log.
func (rt *Router) SetWebhookAttempts(s WebhookAttemptStore) { rt.webhookAttempts = s }

// WebhookAttemptSink returns the sink senders log through, or nil when the store cannot record.
func (rt *Router) WebhookAttemptSink() *whlog.Sink {
	// ref: a94443412e5d
	rec, ok := rt.webhookAttempts.(whlog.Recorder)
	if !ok {
		return nil
	}
	return &whlog.Sink{Recorder: rec, Keep: func(ctx context.Context) int {
		if rt.runtimeSettings == nil {
			return runtimesettings.WebhookAttemptLogKeepDef
		}
		return rt.runtimeSettings.Limit(ctx, runtimesettings.KeyWebhookAttemptLogKeep)
	}}
}

type webhookAttemptResource struct {
	ID            string    `json:"id"`
	Kind          string    `json:"kind"`
	TargetID      string    `json:"target_id"`
	DeliveryID    string    `json:"delivery_id"`
	Event         string    `json:"event"`
	Attempt       int       `json:"attempt"`
	StatusCode    int       `json:"status_code"`
	DurationMS    int64     `json:"duration_ms"`
	Error         string    `json:"error,omitempty"`
	PayloadSHA256 string    `json:"payload_sha256"`
	PayloadBytes  int       `json:"payload_bytes"`
	CreatedAt     time.Time `json:"created_at"`
}

type webhookRedeliverResource struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	TargetID   string `json:"target_id"`
	DeliveryID string `json:"delivery_id"`
	State      string `json:"state"`
}

func toWebhookAttemptResource(a whlog.Attempt) webhookAttemptResource {
	return webhookAttemptResource{ID: a.ID, Kind: a.Kind, TargetID: a.TargetID, DeliveryID: a.DeliveryID, Event: a.Event, Attempt: a.Attempt,
		StatusCode: a.StatusCode, DurationMS: a.DurationMS, Error: a.Error, PayloadSHA256: a.PayloadSHA256, PayloadBytes: a.PayloadBytes, CreatedAt: a.CreatedAt.UTC()}
}

func (rt *Router) webhookAttemptsReady(w http.ResponseWriter) (WebhookAttemptStore, bool) {
	if rt.webhookAttempts == nil {
		writeError(w, http.StatusNotImplemented, "webhook delivery log is not available on this control plane")
		return nil, false
	}
	return rt.webhookAttempts, true
}

// handleListWebhookAttempts lists a target's newest attempts; the route is root only because event and bucket targets are instance level.
func (rt *Router) handleListWebhookAttempts(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.webhookAttemptsReady(w)
	if !ok {
		return
	}
	target := r.URL.Query().Get("target")
	if target == "" {
		writeError(w, http.StatusBadRequest, "target is required")
		return
	}
	limit := 50
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 200 {
		limit = v
	}
	list, err := st.ListWebhookAttempts(r.Context(), target, limit)
	if err != nil {
		rt.internalError(w, "api: list webhook deliveries failed", err)
		return
	}
	out := make([]webhookAttemptResource, 0, len(list))
	for _, a := range list {
		out = append(out, toWebhookAttemptResource(a))
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) loadWebhookAttempt(w http.ResponseWriter, r *http.Request) (whlog.Attempt, bool) {
	st, ok := rt.webhookAttemptsReady(w)
	if !ok {
		return whlog.Attempt{}, false
	}
	a, err := st.GetWebhookAttempt(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrWebhookAttemptNotFound) {
		writeError(w, http.StatusNotFound, "delivery not found")
		return whlog.Attempt{}, false
	}
	if err != nil {
		rt.internalError(w, "api: get webhook delivery failed", err)
		return whlog.Attempt{}, false
	}
	return a, true
}

// handleGetWebhookAttempt returns one logged outbound webhook attempt with its status, duration and payload digest.
func (rt *Router) handleGetWebhookAttempt(w http.ResponseWriter, r *http.Request) {
	if a, ok := rt.loadWebhookAttempt(w, r); ok {
		writeJSON(w, http.StatusOK, toWebhookAttemptResource(a))
	}
}

// handleRedeliverWebhook re-queues the retained payload of the attempt's delivery; the sender signs it afresh.
func (rt *Router) handleRedeliverWebhook(w http.ResponseWriter, r *http.Request) {
	a, ok := rt.loadWebhookAttempt(w, r)
	if !ok {
		return
	}
	var err error
	switch a.Kind {
	case whlog.KindEvent:
		if rt.eventWebhooks == nil {
			writeError(w, http.StatusNotImplemented, "event webhooks are not configured on this control plane")
			return
		}
		_, err = rt.eventWebhooks.Replay(r.Context(), a.DeliveryID)
	case whlog.KindBucket:
		svc := rt.bucketWebhooksReady(w)
		if svc == nil {
			return
		}
		err = svc.Redeliver(r.Context(), a.DeliveryID)
	default:
		writeError(w, http.StatusConflict, "this delivery kind cannot be redelivered")
		return
	}
	if errors.Is(err, store.ErrEventDeliveryNotFound) || errors.Is(err, store.ErrWebhookAttemptNotFound) {
		writeError(w, http.StatusGone, "the payload for this delivery is no longer retained")
		return
	}
	if errors.Is(err, eventhook.ErrReplayPending) || errors.Is(err, eventhook.ErrReplayCooldown) {
		rt.writeEventWebhookError(w, "redeliver webhook", err)
		return
	}
	if err != nil {
		rt.internalError(w, "api: redeliver webhook failed", err)
		return
	}
	writeJSON(w, http.StatusAccepted, webhookRedeliverResource{ID: a.ID, Kind: a.Kind, TargetID: a.TargetID, DeliveryID: a.DeliveryID, State: "queued"})
}
