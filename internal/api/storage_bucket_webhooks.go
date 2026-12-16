package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/bucketwebhook"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type bucketWebhookResource struct {
	ID        string    `json:"id"`
	URL       string    `json:"url"`
	Events    []string  `json:"events"`
	Prefix    string    `json:"prefix"`
	CreatedAt time.Time `json:"created_at"`
}

// bucketWebhookSecretResource is returned only by create, the one time the secret is shown.
type bucketWebhookSecretResource struct {
	bucketWebhookResource
	SigningSecret string `json:"signing_secret"`
}

type bucketWebhookRequest struct {
	URL    string   `json:"url"`
	Events []string `json:"events"`
	Prefix string   `json:"prefix"`
}

type bucketWebhookDeliveryResource struct {
	ID          string     `json:"id"`
	EventID     string     `json:"event_id"`
	EventType   string     `json:"event_type"`
	State       string     `json:"state"`
	Attempts    int        `json:"attempts"`
	StatusCode  int        `json:"status_code"`
	LastError   string     `json:"last_error,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	DeliveredAt *time.Time `json:"delivered_at,omitempty"`
}

func toBucketWebhookResource(w store.BucketWebhook) bucketWebhookResource {
	// ref: 74c487e5e484
	ev := w.Events
	if ev == nil {
		ev = []string{}
	}
	return bucketWebhookResource{ID: w.ID, URL: w.URL, Events: ev, Prefix: w.KeyPrefix, CreatedAt: w.CreatedAt.UTC()}
}

func (rt *Router) bucketWebhookSealer() bucketwebhook.Sealer {
	s, _ := rt.secrets.(bucketwebhook.Sealer)
	return s
}

func (rt *Router) bucketHookLimits(ctx context.Context) bucketwebhook.Limits {
	get := func(key string, def int) int {
		if rt.runtimeSettings == nil {
			return def
		}
		return rt.runtimeSettings.Limit(ctx, key)
	}
	return bucketwebhook.Limits{
		MaxAttempts: get(runtimesettings.KeyBucketWebhookMaxAttempts, runtimesettings.BucketWebhookMaxAttemptsDef),
		Timeout:     time.Duration(get(runtimesettings.KeyBucketWebhookTimeout, runtimesettings.BucketWebhookTimeoutDef)) * time.Second,
		RetryBase:   time.Duration(get(runtimesettings.KeyBucketWebhookRetryBase, runtimesettings.BucketWebhookRetryBaseDef)) * time.Second,
		PerBucket:   get(runtimesettings.KeyBucketWebhookPerBucket, runtimesettings.BucketWebhookPerBucketDef),
		LogKeep:     get(runtimesettings.KeyBucketWebhookLogKeep, runtimesettings.BucketWebhookLogKeepDef),
	}
}

// bucketHookService builds the delivery service on first use, after every option has been applied.
func (rt *Router) bucketHookService() *bucketwebhook.Service {
	rt.bucketHooksOnce.Do(func() {
		if rt.storage == nil || rt.storage.Buckets == nil {
			return
		}
		if st, ok := any(rt.storage.Buckets).(bucketwebhook.Store); ok {
			rt.bucketHooks = bucketwebhook.New(st, rt.bucketWebhookSealer, rt.bucketHookLimits, rt.logger)
			rt.bucketHooks.SetAttemptSink(rt.WebhookAttemptSink())
		}
	})
	return rt.bucketHooks
}

// RunBucketWebhooks delivers queued bucket events until ctx ends; it returns nil at once when bucket storage is not configured.
func (rt *Router) RunBucketWebhooks(ctx context.Context) error {
	svc := rt.bucketHookService()
	if svc == nil {
		return nil
	}
	if u := rt.uploadWatcher(); u != nil {
		go u.run(ctx)
	}
	return svc.Run(ctx)
}

// emitBucketEvent queues an event after the object change succeeded; a queue failure never fails the upload or delete.
func (rt *Router) emitBucketEvent(ctx context.Context, b store.StorageBucket, eventType, key string, size int64) {
	svc := rt.bucketHookService()
	if svc == nil {
		return
	}
	err := svc.Emit(ctx, bucketwebhook.Event{Type: eventType, BucketID: b.ID, BucketName: b.Name, Key: key, Size: size})
	if err != nil {
		rt.logger.Warn("api: queue bucket webhook event failed", slog.String("bucket_id", b.ID), slog.String("error", err.Error()))
	}
}

func (rt *Router) bucketWebhooksReady(w http.ResponseWriter) *bucketwebhook.Service {
	svc := rt.bucketHookService()
	if svc == nil {
		writeError(w, http.StatusNotImplemented, "bucket webhooks are not available on this control plane")
	}
	return svc
}

func (rt *Router) bucketWebhookError(w http.ResponseWriter, what string, err error) {
	var ve bucketwebhook.ValidationError
	switch {
	case errors.As(err, &ve):
		writeError(w, http.StatusBadRequest, ve.Error())
	case errors.Is(err, store.ErrBucketWebhookNotFound):
		writeError(w, http.StatusNotFound, "webhook not found")
	case errors.Is(err, store.ErrBucketWebhookLimit):
		writeError(w, http.StatusConflict, "too many webhooks on this bucket")
	default:
		rt.internalError(w, "api: bucket webhook "+what+" failed", err)
	}
}

// handleListBucketWebhooks lists a bucket's webhooks; callers without write access get the URL path masked.
func (rt *Router) handleListBucketWebhooks(w http.ResponseWriter, r *http.Request) {
	svc := rt.bucketWebhooksReady(w)
	if svc == nil {
		return
	}
	_, b, ok := rt.loadBucketFor(w, r, AbilityRead)
	if !ok {
		return
	}
	list, err := svc.List(r.Context(), b.ID)
	if err != nil {
		rt.bucketWebhookError(w, "list", err)
		return
	}
	full := rt.callerHasAbility(r, AbilityWrite)
	out := make([]bucketWebhookResource, 0, len(list))
	for _, x := range list {
		res := toBucketWebhookResource(x)
		if !full {
			res.URL = redactWebhookURL(res.URL)
		}
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCreateBucketWebhook registers a webhook on a bucket and returns its signing secret once.
func (rt *Router) handleCreateBucketWebhook(w http.ResponseWriter, r *http.Request) {
	svc := rt.bucketWebhooksReady(w)
	if svc == nil {
		return
	}
	_, b, ok := rt.loadBucketFor(w, r, AbilityWrite)
	if !ok {
		return
	}
	req, ok := decodeJSON[bucketWebhookRequest](w, r, 1<<14)
	if !ok {
		return
	}
	hook, secret, err := svc.Create(r.Context(), b.ID, req.URL, req.Events, req.Prefix)
	if err != nil {
		rt.bucketWebhookError(w, "create", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, bucketWebhookSecretResource{bucketWebhookResource: toBucketWebhookResource(hook), SigningSecret: secret})
}

// handleDeleteBucketWebhook removes a bucket webhook together with its delivery log.
func (rt *Router) handleDeleteBucketWebhook(w http.ResponseWriter, r *http.Request) {
	svc := rt.bucketWebhooksReady(w)
	if svc == nil {
		return
	}
	_, b, ok := rt.loadBucketFor(w, r, AbilityWrite)
	if !ok {
		return
	}
	if err := svc.Delete(r.Context(), b.ID, r.PathValue("webhookId")); err != nil {
		rt.bucketWebhookError(w, "delete", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleListBucketWebhookDeliveries returns a webhook's delivery log, newest first, with attempts and receiver status.
func (rt *Router) handleListBucketWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	svc := rt.bucketWebhooksReady(w)
	if svc == nil {
		return
	}
	_, b, ok := rt.loadBucketFor(w, r, AbilityRead)
	if !ok {
		return
	}
	list, err := svc.Deliveries(r.Context(), b.ID, r.PathValue("webhookId"))
	if err != nil {
		rt.bucketWebhookError(w, "deliveries", err)
		return
	}
	out := make([]bucketWebhookDeliveryResource, 0, len(list))
	for _, d := range pageQueryDefault(w, r, list, ctxListMaxLimit(r.Context())) {
		out = append(out, bucketWebhookDeliveryResource{ID: d.ID, EventID: d.EventID, EventType: d.EventType, State: d.State, Attempts: d.Attempts,
			StatusCode: d.LastStatus, LastError: d.LastError, CreatedAt: d.CreatedAt.UTC(), DeliveredAt: d.DeliveredAt})
	}
	writeJSON(w, http.StatusOK, out)
}
