package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/functions"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhookinbox"
)

// WebhookInboxStore is the persistence of the webhook inbox.
type WebhookInboxStore interface {
	CreateWebhookInboxHook(ctx context.Context, h store.WebhookInboxHook) error
	UpdateWebhookInboxHook(ctx context.Context, h store.WebhookInboxHook) error
	GetWebhookInboxHook(ctx context.Context, id string) (store.WebhookInboxHook, error)
	ListWebhookInboxHooks(ctx context.Context, app, incarnation string) ([]store.WebhookInboxHook, error)
	DeleteWebhookInboxHook(ctx context.Context, app, incarnation, id string) error
	AddWebhookInboxDelivery(ctx context.Context, d store.WebhookInboxDelivery, lim store.WebhookInboxLimits) (string, bool, error)
	ListWebhookInboxDeliveries(ctx context.Context, app, incarnation, hookID string, limit int) ([]store.WebhookInboxDelivery, error)
	GetWebhookInboxDelivery(ctx context.Context, app, incarnation, hookID, id string) (store.WebhookInboxDelivery, error)
	RecordWebhookInboxAttempt(ctx context.Context, id string, ok bool, code int, errMsg string, now time.Time) error
	BindWebhookInbox(ctx context.Context, app, from, to string) error
	DeleteServiceSecrets(ctx context.Context, serviceName string) error
}

type webhookInboxTarget interface {
	PrepareTarget(ctx context.Context, svc *store.DesiredService) (string, error)
}

// webhookInboxState is the router's inbox wiring, built on first use.
type webhookInboxState struct {
	once    sync.Once
	perIP   *apiRateLimiter
	perHook *apiRateLimiter
	client  *http.Client
	target  webhookInboxTarget // overrides the function queue's target
	refused webhookInboxRefusals
}

const (
	webhookInboxSecretKey     = "signing_secret"
	webhookInboxMinSecret     = 16
	webhookInboxMaxSecret     = 512
	webhookInboxListLimit     = 200
	webhookInboxNotFound      = "not found"
	webhookInboxDefaultTarget = "/"
	webhookInboxBadSecret     = "the secret for this mode must be the base64 signing token, usually starting with whsec_"
)

var webhookInboxName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

type webhookInboxHookInput struct {
	Name       string  `json:"name"`
	Mode       string  `json:"mode"`
	TargetPath *string `json:"target_path"`
	Enabled    *bool   `json:"enabled"`
	Secret     *string `json:"secret"`
}

type webhookInboxHookResource struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Mode       string    `json:"mode"`
	TargetPath string    `json:"target_path"`
	Enabled    bool      `json:"enabled"`
	CreatedAt  time.Time `json:"created_at"`
	// URLPath is set only in the create response.
	URLPath string `json:"url_path,omitempty"`
	// LastRefusal is kept in memory only and is set in the list response.
	LastRefusal *webhookInboxRefusal `json:"last_refusal,omitempty"`
}

type webhookInboxDeliveryResource struct {
	ID          string              `json:"id"`
	Status      string              `json:"status"`
	Size        int64               `json:"size"`
	Attempts    int                 `json:"attempts"`
	LastStatus  int                 `json:"last_status,omitempty"`
	LastError   string              `json:"last_error,omitempty"`
	ReceivedAt  time.Time           `json:"received_at"`
	DeliveredAt *time.Time          `json:"delivered_at,omitempty"`
	Headers     map[string][]string `json:"headers,omitempty"`
	Body        string              `json:"body,omitempty"`
	Binary      bool                `json:"binary,omitempty"`
}

func toWebhookInboxHook(h store.WebhookInboxHook) webhookInboxHookResource {
	// ref: 38a11faa3f44
	return webhookInboxHookResource{ID: h.ID, Name: h.Name, Mode: h.Mode, TargetPath: h.TargetPath, Enabled: h.Enabled, CreatedAt: h.CreatedAt}
}

func toWebhookInboxDelivery(d store.WebhookInboxDelivery) webhookInboxDeliveryResource {
	out := webhookInboxDeliveryResource{
		ID: d.ID, Status: d.Status, Size: d.Size, Attempts: d.Attempts,
		LastStatus: d.LastStatus, LastError: d.LastError, ReceivedAt: d.ReceivedAt,
	}
	if !d.DeliveredAt.IsZero() {
		at := d.DeliveredAt
		out.DeliveredAt = &at
	}
	return out
}

func (rt *Router) webhookInbox() *webhookInboxState {
	s := &rt.hookInbox
	s.once.Do(func() {
		limiter := func(key string) *apiRateLimiter {
			l := newAPIRateLimiter(rt.runtimeSettings.Int(context.Background(), key))
			l.source = func() int { return rt.runtimeSettings.Int(context.Background(), key) }
			return l
		}
		s.perIP = limiter(runtimesettings.KeyWebhookInboxRatePerIP)
		s.perHook = limiter(runtimesettings.KeyWebhookInboxRatePerHook)
		s.client = webhookinbox.NewClient()
	})
	return s
}

func (rt *Router) webhookInboxEnabled(ctx context.Context) bool {
	return rt.runtimeSettings.Bool(ctx, runtimesettings.KeyWebhookInboxEnabled)
}

func (rt *Router) webhookInboxStore(w http.ResponseWriter) (WebhookInboxStore, bool) {
	s, ok := rt.apps.(WebhookInboxStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "the webhook inbox is not available")
	}
	return s, ok
}

// webhookInboxApp loads the store, the app and its incarnation for a management route.
func (rt *Router) webhookInboxApp(w http.ResponseWriter, r *http.Request) (WebhookInboxStore, *store.DesiredService, string, bool) {
	inbox, ok := rt.webhookInboxStore(w)
	if !ok {
		return nil, nil, "", false
	}
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, nil, "", false
	}
	if err != nil {
		rt.internalError(w, "api: webhook inbox: load app failed", err, slog.String("name", name))
		return nil, nil, "", false
	}
	incarnation, err := rt.terminalRecordingIncarnation(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: webhook inbox: app incarnation failed", err, slog.String("name", name))
		return nil, nil, "", false
	}
	return inbox, svc, incarnation, true
}

// webhookInboxHook resolves {id} inside the route's app and incarnation.
func (rt *Router) webhookInboxHook(w http.ResponseWriter, r *http.Request) (WebhookInboxStore, *store.DesiredService, store.WebhookInboxHook, bool) {
	inbox, svc, incarnation, ok := rt.webhookInboxApp(w, r)
	if !ok {
		return nil, nil, store.WebhookInboxHook{}, false
	}
	h, err := inbox.GetWebhookInboxHook(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrWebhookInboxNotFound) || (err == nil && (h.AppName != svc.Name || h.Incarnation != incarnation)) {
		writeError(w, http.StatusNotFound, webhookInboxNotFound)
		return nil, nil, store.WebhookInboxHook{}, false
	}
	if err != nil {
		rt.internalError(w, "api: webhook inbox: load hook failed", err)
		return nil, nil, store.WebhookInboxHook{}, false
	}
	return inbox, svc, h, true
}

// handleListWebhookInboxHooks lists the webhook inbox addresses of an app.
func (rt *Router) handleListWebhookInboxHooks(w http.ResponseWriter, r *http.Request) {
	inbox, svc, incarnation, ok := rt.webhookInboxApp(w, r)
	if !ok {
		return
	}
	hooks, err := inbox.ListWebhookInboxHooks(r.Context(), svc.Name, incarnation)
	if err != nil {
		rt.internalError(w, "api: webhook inbox: list hooks failed", err)
		return
	}
	out := make([]webhookInboxHookResource, 0, len(hooks))
	for _, h := range hooks {
		item := toWebhookInboxHook(h)
		item.LastRefusal = rt.webhookInbox().refused.last(h.ID)
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, out)
}

func decodeWebhookInboxInput(w http.ResponseWriter, r *http.Request) (webhookInboxHookInput, bool) {
	var in webhookInboxHookInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return in, false
	}
	if in.TargetPath != nil {
		if err := webhookinbox.ValidPath(*in.TargetPath); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return in, false
		}
	}
	if in.Secret != nil && (len(*in.Secret) < webhookInboxMinSecret || len(*in.Secret) > webhookInboxMaxSecret) {
		writeError(w, http.StatusBadRequest, "secret must be between 16 and 512 characters")
		return in, false
	}
	return in, true
}

// sealWebhookInboxSecret stores the signing secret, which is never read back to a caller.
func (rt *Router) sealWebhookInboxSecret(w http.ResponseWriter, r *http.Request, hookID, secret string) bool {
	if rt.gitSourceSecrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured, so a signing secret cannot be stored")
		return false
	}
	if err := rt.gitSourceSecrets.SetValue(r.Context(), store.WebhookInboxSecretsKey(hookID), webhookInboxSecretKey, secret); err != nil {
		rt.internalError(w, "api: webhook inbox: seal secret failed", err, slog.String("hook_id", hookID))
		return false
	}
	return true
}

// handleCreateWebhookInboxHook creates a webhook inbox address for an app.
func (rt *Router) handleCreateWebhookInboxHook(w http.ResponseWriter, r *http.Request) {
	if !rt.webhookInboxEnabled(r.Context()) {
		writeError(w, http.StatusConflict, "the webhook inbox is turned off")
		return
	}
	inbox, svc, incarnation, ok := rt.webhookInboxApp(w, r)
	if !ok {
		return
	}
	in, ok := decodeWebhookInboxInput(w, r)
	if !ok {
		return
	}
	if !webhookInboxName.MatchString(in.Name) || !webhookinbox.ValidMode(in.Mode) || in.Secret == nil {
		writeError(w, http.StatusBadRequest, "name (lowercase letters, digits, dashes), mode (github, timestamped, stripe, slack, gitlab or standard-webhooks) and secret are required")
		return
	}
	if !webhookinbox.ValidSecret(in.Mode, *in.Secret) {
		writeError(w, http.StatusBadRequest, webhookInboxBadSecret)
		return
	}
	now := time.Now().UTC()
	id := newPipelineID()
	token, err := randomToken()
	if err != nil {
		rt.internalError(w, "api: webhook inbox: new address failed", err)
		return
	}
	h := store.WebhookInboxHook{
		ID: id, AppName: svc.Name, Incarnation: incarnation, Name: in.Name, Mode: in.Mode,
		TargetPath: webhookInboxDefaultTarget, TokenHash: hashToken(token), Enabled: in.Enabled == nil || *in.Enabled,
		CreatedAt: now, UpdatedAt: now,
	}
	if in.TargetPath != nil {
		h.TargetPath = *in.TargetPath
	}
	if !rt.sealWebhookInboxSecret(w, r, h.ID, *in.Secret) {
		return
	}
	err = inbox.CreateWebhookInboxHook(r.Context(), h)
	if err != nil {
		if derr := inbox.DeleteServiceSecrets(context.WithoutCancel(r.Context()), store.WebhookInboxSecretsKey(h.ID)); derr != nil {
			rt.logger.Warn("api: webhook inbox: remove unused secret failed", slog.String("hook_id", h.ID), slog.String("error", derr.Error()))
		}
	}
	if errors.Is(err, store.ErrWebhookInboxNameTaken) {
		writeError(w, http.StatusConflict, "a hook with this name already exists")
		return
	}
	if err != nil {
		rt.internalError(w, "api: webhook inbox: create hook failed", err)
		return
	}
	out := toWebhookInboxHook(h)
	out.URLPath = "/api/v1/hooks/inbox/" + h.ID + "/" + token
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, out)
}

// handleUpdateWebhookInboxHook changes a webhook inbox address.
func (rt *Router) handleUpdateWebhookInboxHook(w http.ResponseWriter, r *http.Request) {
	inbox, _, h, ok := rt.webhookInboxHook(w, r)
	if !ok {
		return
	}
	in, ok := decodeWebhookInboxInput(w, r)
	if !ok {
		return
	}
	if in.Secret != nil && !webhookinbox.ValidSecret(h.Mode, *in.Secret) {
		writeError(w, http.StatusBadRequest, webhookInboxBadSecret)
		return
	}
	if in.Secret != nil && !rt.sealWebhookInboxSecret(w, r, h.ID, *in.Secret) {
		return
	}
	if in.Secret != nil {
		rt.webhookInbox().refused.forget(h.ID)
	}
	if in.TargetPath != nil {
		h.TargetPath = *in.TargetPath
	}
	if in.Enabled != nil {
		h.Enabled = *in.Enabled
	}
	h.UpdatedAt = time.Now().UTC()
	if err := inbox.UpdateWebhookInboxHook(r.Context(), h); err != nil {
		rt.internalError(w, "api: webhook inbox: update hook failed", err)
		return
	}
	writeJSON(w, http.StatusOK, toWebhookInboxHook(h))
}

// handleDeleteWebhookInboxHook removes a webhook inbox address.
func (rt *Router) handleDeleteWebhookInboxHook(w http.ResponseWriter, r *http.Request) {
	inbox, _, h, ok := rt.webhookInboxHook(w, r)
	if !ok {
		return
	}
	if err := inbox.DeleteWebhookInboxHook(r.Context(), h.AppName, h.Incarnation, h.ID); err != nil && !errors.Is(err, store.ErrWebhookInboxNotFound) {
		rt.internalError(w, "api: webhook inbox: delete hook failed", err)
		return
	}
	rt.webhookInbox().refused.forget(h.ID)
	w.WriteHeader(http.StatusNoContent)
}

// handleListWebhookInboxDeliveries lists the stored webhooks of an inbox address.
func (rt *Router) handleListWebhookInboxDeliveries(w http.ResponseWriter, r *http.Request) {
	inbox, _, h, ok := rt.webhookInboxHook(w, r)
	if !ok {
		return
	}
	rows, err := inbox.ListWebhookInboxDeliveries(r.Context(), h.AppName, h.Incarnation, h.ID, webhookInboxListLimit)
	if err != nil {
		rt.internalError(w, "api: webhook inbox: list deliveries failed", err)
		return
	}
	out := make([]webhookInboxDeliveryResource, 0, len(rows))
	for _, d := range rows {
		out = append(out, toWebhookInboxDelivery(d))
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) webhookInboxDelivery(w http.ResponseWriter, r *http.Request, inbox WebhookInboxStore, h store.WebhookInboxHook) (store.WebhookInboxDelivery, bool) {
	d, err := inbox.GetWebhookInboxDelivery(r.Context(), h.AppName, h.Incarnation, h.ID, r.PathValue("delivery"))
	if errors.Is(err, store.ErrWebhookInboxNotFound) {
		writeError(w, http.StatusNotFound, webhookInboxNotFound)
		return d, false
	}
	if err != nil {
		rt.internalError(w, "api: webhook inbox: load delivery failed", err)
		return d, false
	}
	return d, true
}

// handleGetWebhookInboxDelivery shows one stored webhook with its content.
func (rt *Router) handleGetWebhookInboxDelivery(w http.ResponseWriter, r *http.Request) {
	inbox, _, h, ok := rt.webhookInboxHook(w, r)
	if !ok {
		return
	}
	d, ok := rt.webhookInboxDelivery(w, r, inbox, h)
	if !ok {
		return
	}
	out := toWebhookInboxDelivery(d)
	out.Headers = webhookinbox.MaskHeaders(d.Headers)
	body, text := webhookinbox.MaskBody(d.Body)
	out.Body, out.Binary = body, !text
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// bindWebhookInbox carries the hooks of a restored app over from its deleted life.
func (rt *Router) bindWebhookInbox(ctx context.Context, name, from string) error {
	inbox, ok := rt.apps.(WebhookInboxStore)
	if !ok || from == "" {
		return nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return fmt.Errorf("api: bind webhook inbox: %w", err)
	}
	to, err := rt.terminalRecordingIncarnation(ctx, svc)
	if err != nil {
		return fmt.Errorf("api: bind webhook inbox: %w", err)
	}
	return inbox.BindWebhookInbox(ctx, name, from, to)
}

// webhookInboxHoldReason says why a replay must not be sent now.
func (rt *Router) webhookInboxHoldReason(ctx context.Context, svc *store.DesiredService) (string, error) {
	if rt.functionQueue != nil {
		state, err := rt.functionQueue.State(ctx, svc.Name)
		if err != nil {
			return "", err
		}
		if state.Gone {
			return "the app no longer exists", nil
		}
		if state.Hold != "" && state.Hold != functions.HoldTimeouts {
			return "the app " + functions.HoldText(state.Hold), nil
		}
	}
	if !svc.Suspended {
		return "", nil
	}
	if !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyWebhookInboxWakeEnabled) {
		return "the app is not running and waking it for webhooks is turned off", nil
	}
	code, detail, err := rt.wakeHold(ctx, svc.Name)
	if err != nil || code == "" {
		return "", err
	}
	if detail == "" {
		detail = "the app cannot be woken now (" + code + ")"
	}
	return detail, nil
}

// handleReplayWebhookInboxDelivery sends one stored webhook to the app again.
func (rt *Router) handleReplayWebhookInboxDelivery(w http.ResponseWriter, r *http.Request) {
	if !rt.webhookInboxEnabled(r.Context()) {
		writeError(w, http.StatusConflict, "the webhook inbox is turned off")
		return
	}
	inbox, svc, h, ok := rt.webhookInboxHook(w, r)
	if !ok {
		return
	}
	d, ok := rt.webhookInboxDelivery(w, r, inbox, h)
	if !ok {
		return
	}
	state := rt.webhookInbox()
	target := state.target
	if target == nil {
		target, _ = rt.functionQueue.(webhookInboxTarget)
	}
	if target == nil || rt.gitSourceSecrets == nil {
		writeError(w, http.StatusNotImplemented, "replay is not configured")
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
	ctx, cancel := context.WithTimeout(r.Context(), rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyWebhookInboxDeliveryTimeout))
	defer cancel()
	code, sendErr := rt.sendWebhookInbox(ctx, target, svc, h, d, []byte(secret))
	msg := ""
	if sendErr != nil {
		msg = sendErr.Error()
	}
	now := time.Now().UTC()
	if err := inbox.RecordWebhookInboxAttempt(context.WithoutCancel(r.Context()), d.ID, sendErr == nil, code, msg, now); err != nil {
		rt.internalError(w, "api: webhook inbox: record attempt failed", err)
		return
	}
	d.Attempts++
	d.LastStatus, d.LastError = code, msg
	if sendErr == nil {
		d.Status, d.DeliveredAt = store.WebhookDeliveryDelivered, now
	}
	d.Headers, d.Body = nil, nil
	writeJSON(w, http.StatusOK, toWebhookInboxDelivery(d))
}

func (rt *Router) sendWebhookInbox(ctx context.Context, target webhookInboxTarget, svc *store.DesiredService, h store.WebhookInboxHook, d store.WebhookInboxDelivery, secret []byte) (int, error) {
	base, err := target.PrepareTarget(ctx, svc)
	if err != nil {
		rt.logger.Warn("api: webhook inbox: app not reachable", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return 0, errors.New("the app is not reachable")
	}
	url, err := webhookinbox.TargetURL(base, h.TargetPath)
	if err != nil {
		return 0, err
	}
	return webhookinbox.Send(ctx, rt.webhookInbox().client, webhookinbox.Call{
		URL: url, DeliveryID: d.ID, Attempt: d.Attempts + 1, Secret: secret, Headers: d.Headers, Body: d.Body,
	}, time.Now())
}

// handleWebhookInboxIntake is the public route. It commits before answering 202.
func (rt *Router) handleWebhookInboxIntake(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	notFound := func() { writeError(w, http.StatusNotFound, webhookInboxNotFound) }
	inbox, ok := rt.apps.(WebhookInboxStore)
	if !ok || !rt.webhookInboxEnabled(ctx) {
		notFound()
		return
	}
	state := rt.webhookInbox()
	if allowed, retry := state.perIP.allow(clientIP(r)); !allowed {
		writeRateLimited(w, retry)
		return
	}
	id := r.PathValue("id")
	h, err := inbox.GetWebhookInboxHook(ctx, id)
	if err != nil && !errors.Is(err, store.ErrWebhookInboxNotFound) {
		rt.internalError(w, "api: webhook inbox: load hook failed", err)
		return
	}
	if subtle.ConstantTimeCompare([]byte(hashToken(r.PathValue("token"))), []byte(h.TokenHash)) != 1 || err != nil || !h.Enabled {
		notFound()
		return
	}
	svc, err := rt.apps.GetDesiredService(ctx, h.AppName)
	if errors.Is(err, store.ErrServiceNotFound) || (err == nil && svc.Incarnation != h.Incarnation) {
		notFound()
		return
	}
	if err != nil {
		rt.internalError(w, "api: webhook inbox: load app failed", err)
		return
	}
	if allowed, retry := state.perHook.allow(h.ID); !allowed {
		state.refused.record(h.ID, inboxRefusedRate)
		writeRateLimited(w, retry)
		return
	}
	rt.storeWebhookInbox(w, r, inbox, h)
}

func (rt *Router) storeWebhookInbox(w http.ResponseWriter, r *http.Request, inbox WebhookInboxStore, h store.WebhookInboxHook) {
	ctx := r.Context()
	refused := func(reason string) { rt.webhookInbox().refused.record(h.ID, reason) }
	secret := ""
	var err error
	if rt.gitSourceSecrets != nil {
		secret, err = rt.gitSourceSecrets.Resolve(ctx, store.WebhookInboxSecretsKey(h.ID), webhookInboxSecretKey)
	}
	if err != nil || secret == "" {
		rt.logger.Error("api: webhook inbox: signing secret unavailable, webhook refused", slog.String("hook_id", h.ID))
		refused(inboxRefusedSecret)
		writeError(w, http.StatusServiceUnavailable, "webhook intake is unavailable")
		return
	}
	if webhookinbox.HeaderBytes(r.Header) > rt.runtimeSettings.Int(ctx, runtimesettings.KeyWebhookInboxMaxHeaderBytes) {
		refused(inboxRefusedHeaders)
		writeError(w, http.StatusRequestHeaderFieldsTooLarge, "request headers too large")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, int64(rt.runtimeSettings.Int(ctx, runtimesettings.KeyWebhookInboxMaxBodyBytes))))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		refused(inboxRefusedBody)
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read the request body")
		return
	}
	now := time.Now().UTC()
	// The signature is checked on the raw bytes and headers, before any filtering.
	dedupe, ok := webhookinbox.Verify(h.Mode, []byte(secret), r.Header, body, now,
		rt.runtimeSettings.Duration(ctx, runtimesettings.KeyWebhookInboxSignatureTolerance))
	if !ok {
		refused(inboxRefusedSignature)
		writeError(w, http.StatusUnauthorized, "bad signature")
		return
	}
	headers := webhookinbox.FilterHeaders(r.Header)
	size := int64(len(body))
	for name, values := range headers {
		size += int64(len(name) + len(strings.Join(values, "")))
	}
	stored, duplicate, err := inbox.AddWebhookInboxDelivery(ctx, store.WebhookInboxDelivery{
		ID: newPipelineID(), HookID: h.ID, AppName: h.AppName, Incarnation: h.Incarnation, DedupeKey: dedupe,
		Size: size, ReceivedAt: now, Headers: headers, Body: body,
	}, store.WebhookInboxLimits{
		AppPending:      rt.runtimeSettings.Int(ctx, runtimesettings.KeyWebhookInboxAppMaxPending),
		AppPendingBytes: int64(rt.runtimeSettings.Int(ctx, runtimesettings.KeyWebhookInboxAppMaxPendingBytes)),
		GlobalBytes:     int64(rt.runtimeSettings.Int(ctx, runtimesettings.KeyWebhookInboxGlobalMaxBytes)),
	})
	switch {
	case errors.Is(err, store.ErrWebhookInboxAppFull):
		refused(inboxRefusedAppFull)
		writeError(w, http.StatusTooManyRequests, "inbox full")
	case errors.Is(err, store.ErrWebhookInboxGlobalFull):
		refused(inboxRefusedFull)
		writeError(w, http.StatusServiceUnavailable, "inbox full")
	case errors.Is(err, store.ErrWebhookInboxNotFound):
		writeError(w, http.StatusNotFound, webhookInboxNotFound)
	case err != nil:
		rt.internalError(w, "api: webhook inbox: store failed", err, slog.String("hook_id", h.ID))
	default:
		writeJSON(w, http.StatusAccepted, map[string]any{"id": stored, "duplicate": duplicate})
	}
}
