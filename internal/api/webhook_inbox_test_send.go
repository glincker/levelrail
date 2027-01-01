package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type webhookInboxTestResult struct {
	Delivered  bool   `json:"delivered"`
	StatusCode int    `json:"status_code,omitempty"`
	Error      string `json:"error,omitempty"`
}

type webhookInboxSample struct {
	Test   bool      `json:"test"`
	Hook   string    `json:"hook"`
	SentAt time.Time `json:"sent_at"`
}

// handleTestWebhookInboxHook signs a sample and sends it to the app. Nothing is stored.
func (rt *Router) handleTestWebhookInboxHook(w http.ResponseWriter, r *http.Request) {
	// ref: b26689a9c105
	if !rt.webhookInboxEnabled(r.Context()) {
		writeError(w, http.StatusConflict, "the webhook inbox is turned off")
		return
	}
	_, svc, h, ok := rt.webhookInboxHook(w, r)
	if !ok {
		return
	}
	if !h.Enabled {
		writeError(w, http.StatusConflict, "this hook is disabled")
		return
	}
	state := rt.webhookInbox()
	target := state.target
	if target == nil {
		target, _ = rt.functionQueue.(webhookInboxTarget)
	}
	if target == nil || rt.gitSourceSecrets == nil {
		writeError(w, http.StatusNotImplemented, "test sends are not configured")
		return
	}
	reason, err := rt.webhookInboxHoldReason(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: webhook inbox: hold check failed", err)
		return
	}
	if reason != "" {
		writeError(w, http.StatusConflict, reason)
		return
	}
	secret, err := rt.gitSourceSecrets.Resolve(r.Context(), store.WebhookInboxSecretsKey(h.ID), webhookInboxSecretKey)
	if err != nil || secret == "" {
		writeError(w, http.StatusServiceUnavailable, "the signing secret cannot be read")
		return
	}
	body, err := json.Marshal(webhookInboxSample{Test: true, Hook: h.Name, SentAt: time.Now().UTC()})
	if err != nil {
		rt.internalError(w, "api: webhook inbox: build sample failed", err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyWebhookInboxDeliveryTimeout))
	defer cancel()
	code, sendErr := rt.sendWebhookInbox(ctx, target, svc, h, store.WebhookInboxDelivery{
		ID: "test-" + newPipelineID(), Headers: map[string][]string{"Content-Type": {"application/json"}}, Body: body,
	}, []byte(secret))
	out := webhookInboxTestResult{Delivered: sendErr == nil, StatusCode: code}
	if sendErr != nil {
		out.Error = sendErr.Error()
	}
	writeJSON(w, http.StatusOK, out)
}
