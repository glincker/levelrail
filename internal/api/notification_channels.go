package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

// This file is global, connect-once notification channels (Settings ->
// Notification channels), attached by ID from deploy_notify_targets.go
// instead of retyping a URL per app. Mirrors backup_targets.go's shape.

// notificationChannelTestTimeout bounds the synchronous test-send
// handlers below, unlike the async dispatch paths elsewhere in this
// package which tolerate a slow target.
const notificationChannelTestTimeout = 10 * time.Second

var pluginKindName = lazyre.New(`^[a-z][a-z0-9-]{1,39}$`)

// NotificationChannels is the store surface the channel handlers need.
// *alerting.DB satisfies this structurally.
type NotificationChannels interface {
	SaveNotificationChannel(ctx context.Context, c alerting.NotificationChannel) error
	GetNotificationChannel(ctx context.Context, id string) (*alerting.NotificationChannel, error)
	ListNotificationChannels(ctx context.Context) ([]alerting.NotificationChannel, error)
	DeleteNotificationChannel(ctx context.Context, id string) error
	RevealNotificationChannel(ctx context.Context, c alerting.NotificationChannel) (alerting.NotificationChannel, error)
}

// NotificationChannelTester is the surface the test-send routes need: a
// real send through kind/notifyURL, not just a format check.
// *alerting.DeployDispatcher satisfies this structurally.
type NotificationChannelTester interface {
	SendTest(ctx context.Context, kind alerting.NotifyKind, notifyURL string) error
	SendChannelTest(ctx context.Context, c alerting.NotificationChannel) error
}

// NotificationDeliveryStore is the surface the delivery-history route and
// test-send recording need. *alerting.DB satisfies this structurally.
type NotificationDeliveryStore interface {
	RecordNotificationDelivery(ctx context.Context, d alerting.NotificationDelivery) error
	ListNotificationDeliveries(ctx context.Context, channelID string, limit int, before *time.Time) ([]alerting.NotificationDelivery, error)
}

type notificationChannelResource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	NotifyURL string `json:"notify_url"`
	Enabled   bool   `json:"enabled"`
	// InteractiveApprovals and HasInteractiveSecret describe the
	// Slack/Discord-only opt-in (chat_interactions.go): the secret
	// itself is write-only, the same "never echo a credential back"
	// rule WebhookSecret's own doc comment establishes for git sources.
	InteractiveApprovals bool `json:"interactive_approvals"`
	HasInteractiveSecret bool `json:"has_interactive_secret"`
	// NotifyDeviceLogin opts the channel into a link-only notice when a
	// CLI device login is waiting for approval.
	NotifyDeviceLogin bool `json:"notify_device_login"`
	// NotifyDeviceLoginExpired opts the channel into a link-only notice when
	// a pending CLI login expires unapproved.
	NotifyDeviceLoginExpired bool `json:"notify_device_login_expired"`
	// ProjectID, when set, limits the channel to alert rules and deploy targets of that project's apps.
	ProjectID string `json:"project_id"`
	// MessageTemplate is the custom message text with {{app}} style variables, empty for the default.
	MessageTemplate string `json:"message_template"`
	// FailingStreak is the run of failed deliveries at the newest end of the history, 0 when the last send worked.
	FailingStreak int    `json:"failing_streak"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

// channelStreakReader is the optional delivery-store surface that counts a failing run.
type channelStreakReader interface {
	ChannelFailStreak(ctx context.Context, channelID string, limit int) (int, string, error)
}

type channelStreaksReader interface {
	ChannelFailStreaks(ctx context.Context, limit int) (map[string]int, error)
}

// channelStreakLookup reads every streak in one query when the store can. A failed read shows no streak.
func (rt *Router) channelStreakLookup(ctx context.Context) func(string) int {
	if sr, ok := rt.notificationDeliveries.(channelStreaksReader); ok {
		all, _ := sr.ChannelFailStreaks(ctx, alerting.MaxChannelFailStreak)
		return func(id string) int { return all[id] }
	}
	sr, ok := rt.notificationDeliveries.(channelStreakReader)
	return func(id string) int {
		if !ok {
			return 0
		}
		n, _, err := sr.ChannelFailStreak(ctx, id, alerting.MaxChannelFailStreak)
		if err != nil {
			return 0
		}
		return n
	}
}

func toNotificationChannelResource(c alerting.NotificationChannel) notificationChannelResource {
	return notificationChannelResource{
		ID: c.ID, Name: c.Name, Kind: string(c.Kind), NotifyURL: c.NotifyURL,
		Enabled: c.Enabled, InteractiveApprovals: c.InteractiveApprovals,
		HasInteractiveSecret:     c.InteractiveSecret != "",
		NotifyDeviceLogin:        c.NotifyDeviceLogin,
		NotifyDeviceLoginExpired: c.NotifyDeviceLoginExpired, ProjectID: c.ProjectID, MessageTemplate: c.MessageTemplate,
		CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

// notificationChannelResourceFor applies the caller's redaction. A sealed
// channel only ever holds its masked target here, never the plaintext.
func (rt *Router) notificationChannelResourceFor(r *http.Request, c alerting.NotificationChannel) notificationChannelResource {
	res := toNotificationChannelResource(c)
	res.NotifyURL = rt.notifyTargetFor(r, c.Kind, c.NotifyURL)
	return res
}

// createNotificationChannelRequest is POST /api/v1/notification-channels'
// request body. Enabled defaults to true when omitted (a pointer so
// "false" and "not sent" are distinguishable).
type createNotificationChannelRequest struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	NotifyURL string `json:"notify_url"`
	Enabled   *bool  `json:"enabled,omitempty"`
	// InteractiveApprovals/InteractiveSecret are the Slack/Discord-only
	// opt-in (chat_interactions.go). Unlike every other field here, a
	// blank InteractiveSecret on an update keeps the channel's existing
	// one rather than clearing it: see toChannel's own doc comment.
	InteractiveApprovals bool   `json:"interactive_approvals,omitempty"`
	InteractiveSecret    string `json:"interactive_secret,omitempty"`
	NotifyDeviceLogin    bool   `json:"notify_device_login,omitempty"`
	// NotifyDeviceLoginExpired opts into a notice when a pending login lapses.
	NotifyDeviceLoginExpired bool `json:"notify_device_login_expired,omitempty"`
	// ProjectID limits the channel to one project; a blank value makes it instance wide.
	ProjectID string `json:"project_id,omitempty"`
	// MessageTemplate replaces the text of deploy and alert messages; variables are {{app}}, {{author}}, {{commit}}, {{url}}, {{status}}, {{image}}, {{error}}, {{rule}}, {{resource}}, {{value}}.
	MessageTemplate string `json:"message_template,omitempty"`
}

// notificationChannelsSupportingInteractiveApprovals is InteractiveApprovals'
// own allow-list: a Slack signing secret or Discord Ed25519 public key
// means nothing for any other channel kind.
var notificationChannelsSupportingInteractiveApprovals = []alerting.NotifyKind{alerting.NotifySlack, alerting.NotifyDiscord}

// validNotifyKinds is shared by validateNotifyKind and every place that
// needs to list them (usage strings, error messages).
var validNotifyKinds = []alerting.NotifyKind{
	alerting.NotifyGeneric, alerting.NotifySlack, alerting.NotifyDiscord, alerting.NotifyTelegram,
	alerting.NotifyEmail, alerting.NotifyPushover, alerting.NotifyPagerDuty, alerting.NotifyTeams,
	alerting.NotifyResend, alerting.NotifyNtfy, alerting.NotifyGotify, alerting.NotifyMattermost, alerting.NotifyLark,
	alerting.NotifyRocketChat, alerting.NotifyOpsgenie, alerting.NotifyWebex, alerting.NotifyGoogleChat,
	alerting.NotifyMatrix, alerting.NotifyZulip, alerting.NotifyWebpush,
}

// validateNotifyKind is shared by channel creation and the test-send
// routes below.
func validateNotifyKind(kind string) (alerting.NotifyKind, error) {
	k := alerting.NotifyKind(kind)
	if alerting.IsPluginKind(k) {
		if !experimental.Enabled(experimental.Plugins) || !pluginKindName.MatchString(alerting.PluginName(k)) {
			return "", errors.New("plugin channel kinds need the plugins feature and the form plugin:<name>")
		}
		return k, nil
	}
	for _, valid := range validNotifyKinds {
		if k == valid {
			return k, nil
		}
	}
	return "", fmt.Errorf("kind must be one of %q", validNotifyKinds)
}

// kindsWithoutDestinationURL post to a fixed vendor endpoint (or send mail
// or push), so notify_url holds a key or address rather than a URL to dial.
var kindsWithoutDestinationURL = map[alerting.NotifyKind]bool{
	alerting.NotifyEmail: true, alerting.NotifyPagerDuty: true, alerting.NotifyOpsgenie: true,
	alerting.NotifyResend: true, alerting.NotifyWebpush: true,
}

// validateChannelDestination is validateNotifyDestination plus the plugin check: a plugin
// channel's notify_url is an opaque credential for the plugin, not a URL this process dials.
func (rt *Router) validateChannelDestination(ctx context.Context, kind alerting.NotifyKind, notifyURL string) error {
	if alerting.IsPluginKind(kind) {
		return rt.pluginKindError(ctx, kind)
	}
	return validateNotifyDestination(ctx, kind, notifyURL)
}

// validateNotifyDestination refuses, at save time, a webhook URL the SSRF
// guard would reject on every send, so the operator hears about it now.
func validateNotifyDestination(ctx context.Context, kind alerting.NotifyKind, notifyURL string) error {
	if kindsWithoutDestinationURL[kind] {
		return nil
	}
	if err := netguard.ValidateURL(ctx, notifyURL); err != nil {
		if errors.Is(err, netguard.ErrBlockedAddress) {
			return fmt.Errorf("notify_url points at an internal address and would never be delivered: %w", err)
		}
		return errors.New("notify_url must be an absolute http or https URL")
	}
	return nil
}

// toChannel validates req and builds the channel to save.
// existingSecret is "" on create, or the channel's own already-stored
// InteractiveSecret on update; a blank req.InteractiveSecret then means
// "keep what's already there," not "clear it," unlike every other field
// here.
func (req createNotificationChannelRequest) toChannel(id, existingSecret string) (alerting.NotificationChannel, error) {
	if req.Name == "" {
		return alerting.NotificationChannel{}, errors.New("name is required")
	}
	kind, err := validateNotifyKind(req.Kind)
	if err != nil {
		return alerting.NotificationChannel{}, err
	}
	// Browser push has no per-channel destination URL: every registered
	// browser subscription (Settings -> Notification channels -> Browser
	// push) is the destination, managed separately from this row.
	if req.NotifyURL == "" && kind != alerting.NotifyWebpush {
		return alerting.NotificationChannel{}, errors.New("notify_url is required")
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	secret := req.InteractiveSecret
	if secret == "" {
		secret = existingSecret
	}
	if req.InteractiveApprovals {
		supported := false
		for _, k := range notificationChannelsSupportingInteractiveApprovals {
			if kind == k {
				supported = true
				break
			}
		}
		if !supported {
			return alerting.NotificationChannel{}, fmt.Errorf("interactive_approvals is only supported for %q", notificationChannelsSupportingInteractiveApprovals)
		}
		if secret == "" {
			return alerting.NotificationChannel{}, errors.New("interactive_secret is required when interactive_approvals is true")
		}
	} else {
		secret = ""
	}
	tpl := strings.TrimSpace(req.MessageTemplate)
	if len([]rune(tpl)) > alerting.MaxMessageTemplateLen {
		return alerting.NotificationChannel{}, fmt.Errorf("message_template is longer than %d characters", alerting.MaxMessageTemplateLen)
	}
	return alerting.NotificationChannel{
		ID: id, Name: req.Name, Kind: kind, NotifyURL: req.NotifyURL, Enabled: enabled,
		InteractiveApprovals: req.InteractiveApprovals, InteractiveSecret: secret,
		NotifyDeviceLogin: req.NotifyDeviceLogin, NotifyDeviceLoginExpired: req.NotifyDeviceLoginExpired,
		ProjectID: strings.TrimSpace(req.ProjectID), MessageTemplate: tpl,
	}, nil
}

// handleListNotificationChannels handles GET /api/v1/notification-channels.
func (rt *Router) handleListNotificationChannels(w http.ResponseWriter, r *http.Request) {
	if rt.notificationChannels == nil {
		writeError(w, http.StatusNotImplemented, "notification channels are not configured on this control plane")
		return
	}

	channels, err := rt.notificationChannels.ListNotificationChannels(r.Context())
	if err != nil {
		rt.internalError(w, "api: list notification channels failed", err)
		return
	}
	streak := rt.channelStreakLookup(r.Context())
	out := make([]notificationChannelResource, 0, len(channels))
	for _, c := range channels {
		res := rt.notificationChannelResourceFor(r, c)
		res.FailingStreak = streak(c.ID)
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCreateNotificationChannel handles POST /api/v1/notification-channels.
func (rt *Router) handleCreateNotificationChannel(w http.ResponseWriter, r *http.Request) {
	if rt.notificationChannels == nil {
		writeError(w, http.StatusNotImplemented, "notification channels are not configured on this control plane")
		return
	}

	var req createNotificationChannelRequest
	if !decodeReq(w, r, &req) {
		return
	}

	id, err := alerting.NewNotificationChannelID()
	if err != nil {
		rt.internalError(w, "api: create notification channel: generate id failed", err)
		return
	}

	if req.InteractiveApprovals && !rt.requireRootForChatApprovals(w, r) {
		return
	}
	if (req.NotifyDeviceLogin || req.NotifyDeviceLoginExpired) && !rt.requireRootForSecurityNotices(w, r) {
		return
	}
	channel, err := req.toChannel(id, "")
	if err == nil && channel.InteractiveApprovals {
		err = validateInteractiveShape(channel.Kind, channel.NotifyURL, channel.InteractiveSecret)
	}
	if err == nil {
		err = rt.validateChannelDestination(r.Context(), channel.Kind, channel.NotifyURL)
	}
	if err == nil {
		err = rt.validateChannelProject(r.Context(), channel.ProjectID)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := rt.notificationChannels.SaveNotificationChannel(r.Context(), channel); err != nil {
		if writeChannelCredentialError(w, err) {
			return
		}
		rt.internalError(w, "api: create notification channel failed", err, slog.String("id", id))
		return
	}

	saved, err := rt.notificationChannels.GetNotificationChannel(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: create notification channel: reload after save failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, rt.notificationChannelResourceFor(r, *saved))
}

// handleUpdateNotificationChannel handles PUT
// /api/v1/notification-channels/{id}: a full replace of a channel's
// configuration, reusing createNotificationChannelRequest.toChannel (the
// same validation handleCreateNotificationChannel already runs) and
// SaveNotificationChannel, which already upserts without touching
// created_at (that method's own doc comment), so this needs no separate
// store-layer update method.
func (rt *Router) handleUpdateNotificationChannel(w http.ResponseWriter, r *http.Request) {
	if rt.notificationChannels == nil {
		writeError(w, http.StatusNotImplemented, "notification channels are not configured on this control plane")
		return
	}

	id := r.PathValue("id")
	existing, err := rt.notificationChannels.GetNotificationChannel(r.Context(), id)
	if errors.Is(err, alerting.ErrNotificationChannelNotFound) {
		writeError(w, http.StatusNotFound, "notification channel not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: update notification channel: load channel failed", err, slog.String("id", id))
		return
	}

	var req createNotificationChannelRequest
	if !decodeReq(w, r, &req) {
		return
	}

	if req.NotifyURL != existing.NotifyURL && req.NotifyURL == redactNotifyTarget(existing.Kind, existing.NotifyURL) {
		req.NotifyURL = existing.NotifyURL
	}
	if handsCredentialToPlugin(*existing, req) {
		writeError(w, http.StatusBadRequest, alerting.ErrChannelCredentialRequired.Error())
		return
	}
	setupChanged := chatApprovalSetupChanged(*existing, req)
	if (setupChanged || chatApprovalScopeChanged(*existing, req)) && !rt.requireRootForChatApprovals(w, r) {
		return
	}
	if securityNoticeFlagTurnedOn(*existing, req) && !rt.requireRootForSecurityNotices(w, r) {
		return
	}
	channel, err := req.toChannel(id, existing.InteractiveSecret)
	// Only a changed setup is re-checked, so renaming a channel root set up earlier keeps working.
	if err == nil && setupChanged {
		err = validateInteractiveShape(channel.Kind, channel.NotifyURL, channel.InteractiveSecret)
	}
	if err == nil {
		err = rt.validateChannelDestination(r.Context(), channel.Kind, channel.NotifyURL)
	}
	if err == nil && channel.ProjectID != existing.ProjectID {
		err = rt.validateChannelProject(r.Context(), channel.ProjectID)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := rt.notificationChannels.SaveNotificationChannel(r.Context(), channel); err != nil {
		if writeChannelCredentialError(w, err) {
			return
		}
		rt.internalError(w, "api: update notification channel failed", err, slog.String("id", id))
		return
	}

	updated, err := rt.notificationChannels.GetNotificationChannel(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: update notification channel: reload after save failed", err, slog.String("id", id))
		return
	}

	writeJSON(w, http.StatusOK, rt.notificationChannelResourceFor(r, *updated))
}

// handleDeleteNotificationChannel handles DELETE
// /api/v1/notification-channels/{id}. Unlike handleDeleteBackupTarget,
// this never 409s: the FK's ON DELETE SET NULL clears channel_id instead.
func (rt *Router) handleDeleteNotificationChannel(w http.ResponseWriter, r *http.Request) {
	if rt.notificationChannels == nil {
		writeError(w, http.StatusNotImplemented, "notification channels are not configured on this control plane")
		return
	}

	id := r.PathValue("id")
	err := rt.notificationChannels.DeleteNotificationChannel(r.Context(), id)
	if errors.Is(err, alerting.ErrNotificationChannelNotFound) {
		writeError(w, http.StatusNotFound, "notification channel not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete notification channel failed", err, slog.String("id", id))
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// testNotificationChannelRequest is POST
// /api/v1/notification-channels/test's body: kind+notify_url tested
// before the channel is ever saved.
type testNotificationChannelRequest struct {
	Kind      string `json:"kind"`
	NotifyURL string `json:"notify_url"`
}

// handleTestNotificationChannel handles
// POST /api/v1/notification-channels/test: fires one real test message
// via kind/notify_url without requiring the channel to exist yet.
func (rt *Router) handleTestNotificationChannel(w http.ResponseWriter, r *http.Request) {
	if rt.notificationChannelTester == nil {
		writeError(w, http.StatusNotImplemented, "notification channel testing is not configured on this control plane")
		return
	}

	var req testNotificationChannelRequest
	if !decodeReq(w, r, &req) {
		return
	}
	kind, err := validateNotifyKind(req.Kind)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.NotifyURL == "" && kind != alerting.NotifyWebpush {
		writeError(w, http.StatusBadRequest, "notify_url is required")
		return
	}

	// This runs synchronously in the request handler, unlike the async
	// dispatch paths, so an unresponsive-but-connectable target can't
	// hang this goroutine indefinitely.
	ctx, cancel := context.WithTimeout(r.Context(), notificationChannelTestTimeout)
	defer cancel()
	if typ, id, _, ok := rt.currentActor(r); ok && typ == store.PrincipalTypeUser {
		ctx = alerting.WithPushAudience(ctx, alerting.PushAudience{UserID: id})
	}
	if err := rt.notificationChannelTester.SendTest(ctx, kind, req.NotifyURL); err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("test notification failed: %s", alerting.RedactDeliveryError(err.Error())))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleTestExistingNotificationChannel handles POST
// /api/v1/notification-channels/{id}/test: the same real send, against
// an already-saved channel's own kind/notify_url.
func (rt *Router) handleTestExistingNotificationChannel(w http.ResponseWriter, r *http.Request) {
	if rt.notificationChannels == nil || rt.notificationChannelTester == nil {
		writeError(w, http.StatusNotImplemented, "notification channel testing is not configured on this control plane")
		return
	}

	id := r.PathValue("id")
	channel, err := rt.notificationChannels.GetNotificationChannel(r.Context(), id)
	if errors.Is(err, alerting.ErrNotificationChannelNotFound) {
		writeError(w, http.StatusNotFound, "notification channel not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: test notification channel: load channel failed", err, slog.String("id", id))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), notificationChannelTestTimeout)
	defer cancel()
	sendErr := rt.notificationChannelTester.SendChannelTest(ctx, *channel)
	rt.recordNotificationDelivery(r.Context(), id, "test", "", sendErr)
	if sendErr != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("test notification failed: %s", alerting.RedactDeliveryError(sendErr.Error())))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// recordNotificationDelivery persists one delivery-history row for an
// existing-channel send (currently only the test-send route above; real
// deploy-outcome and alert-rule sends record their own history directly
// in internal/alerting, since those dispatch loops never pass through
// this package). retried is the delivery being sent again, empty otherwise. No-op, logged not returned, when notificationDeliveries
// isn't configured or the write itself fails: a history-tracking failure
// must never affect the response this handler already sent.
func (rt *Router) recordNotificationDelivery(ctx context.Context, channelID, trigger, retried string, sendErr error) {
	if rt.notificationDeliveries == nil {
		return
	}
	newID := alerting.NewNotificationDeliveryID
	if retried != "" {
		newID = func() (string, error) { return alerting.NewRetryDeliveryID(retried) }
	}
	id, err := newID()
	if err != nil {
		rt.logger.Error("api: generate notification delivery id failed", slog.String("error", err.Error()))
		return
	}
	errMsg := ""
	if sendErr != nil {
		errMsg = sendErr.Error()
	}
	d := alerting.NotificationDelivery{ID: id, ChannelID: channelID, Trigger: trigger, Success: sendErr == nil, Error: errMsg}
	if err := rt.notificationDeliveries.RecordNotificationDelivery(ctx, d); err != nil {
		rt.logger.Error("api: record notification delivery failed", slog.String("channel_id", channelID), slog.String("error", err.Error()))
	}
}

// notificationDeliveryResource is the wire shape for one delivery-history
// row, mirroring alerting.NotificationDelivery field-for-field.
type notificationDeliveryResource struct {
	ID        string `json:"id"`
	ChannelID string `json:"channel_id"`
	Trigger   string `json:"trigger"`
	Success   bool   `json:"success"`
	Error     string `json:"error,omitempty"`
	CreatedAt string `json:"created_at"`
	RetryOf   string `json:"retry_of,omitempty"`
}

func toNotificationDeliveryResource(d alerting.NotificationDelivery) notificationDeliveryResource {
	return notificationDeliveryResource{
		ID: d.ID, ChannelID: d.ChannelID, Trigger: d.Trigger,
		Success: d.Success, Error: alerting.RedactDeliveryError(d.Error), CreatedAt: d.CreatedAt,
		RetryOf: alerting.RetryOrigin(d.ID),
	}
}

const (
	defaultNotificationDeliveryLimit = 50
	maxNotificationDeliveryLimit     = 200
)

// handleListNotificationDeliveries handles GET
// /api/v1/notification-channels/{id}/deliveries: every recorded send
// attempt for this channel, newest first, cursor-paginated by ?before
// (an RFC3339 timestamp) the same way GET /api/v1/audit-log already is.
// ?limit defaults to defaultNotificationDeliveryLimit, capped at
// maxNotificationDeliveryLimit.
func (rt *Router) handleListNotificationDeliveries(w http.ResponseWriter, r *http.Request) {
	if rt.notificationChannels == nil || rt.notificationDeliveries == nil {
		writeError(w, http.StatusNotImplemented, "notification delivery history is not configured on this control plane")
		return
	}

	id := r.PathValue("id")
	if _, err := rt.notificationChannels.GetNotificationChannel(r.Context(), id); errors.Is(err, alerting.ErrNotificationChannelNotFound) {
		writeError(w, http.StatusNotFound, "notification channel not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: list notification deliveries: load channel failed", err, slog.String("id", id))
		return
	}

	limit := defaultNotificationDeliveryLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		limit = n
	}
	if limit > maxNotificationDeliveryLimit {
		limit = maxNotificationDeliveryLimit
	}

	var before *time.Time
	if raw := r.URL.Query().Get("before"); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "before must be an RFC3339 timestamp")
			return
		}
		before = &t
	}

	deliveries, err := rt.notificationDeliveries.ListNotificationDeliveries(r.Context(), id, limit, before)
	if err != nil {
		rt.internalError(w, "api: list notification deliveries failed", err, slog.String("id", id))
		return
	}

	out := make([]notificationDeliveryResource, len(deliveries))
	for i, d := range deliveries {
		out[i] = toNotificationDeliveryResource(d)
	}
	writeJSON(w, http.StatusOK, out)
}

const chatApprovalsRootMsg = "setting up chat approvals needs the root ability: anyone in the channel can approve a protected deploy"

// writeChannelCredentialError answers a save the caller can put right, and reports whether it did.
func writeChannelCredentialError(w http.ResponseWriter, err error) bool {
	for _, known := range []error{alerting.ErrChannelCredentialRequired, alerting.ErrPluginNotInstalled, alerting.ErrChannelSecretsUnavailable} {
		if errors.Is(err, known) {
			writeError(w, http.StatusBadRequest, known.Error())
			return true
		}
	}
	return false
}

// handsCredentialToPlugin is true when a change to, from or between plugin kinds asks to keep the stored credential.
// The store enforces the same rule; this answers before the other checks.
func handsCredentialToPlugin(existing alerting.NotificationChannel, req createNotificationChannelRequest) bool {
	kind := alerting.NotifyKind(req.Kind)
	if kind == alerting.NotifyWebpush || !alerting.CrossesPlugin(existing.Kind, kind) {
		return false
	}
	return alerting.IsMaskedNotifyTarget(req.NotifyURL) || (req.NotifyURL != "" && req.NotifyURL == existing.NotifyURL)
}

// chatApprovalSetupChanged is true when an update turns interactive approvals
// on, replaces its secret, or repoints a channel that already has them on.
func chatApprovalSetupChanged(existing alerting.NotificationChannel, req createNotificationChannelRequest) bool {
	if !req.InteractiveApprovals {
		return false
	}
	return !existing.InteractiveApprovals ||
		string(existing.Kind) != req.Kind ||
		(req.InteractiveSecret != "" && req.InteractiveSecret != existing.InteractiveSecret) ||
		req.NotifyURL != existing.NotifyURL
}

// chatApprovalScopeChanged is true when a channel that keeps approvals on moves
// project: clearing or changing it widens what the chat can decide and see.
func chatApprovalScopeChanged(existing alerting.NotificationChannel, req createNotificationChannelRequest) bool {
	return existing.InteractiveApprovals && req.InteractiveApprovals && strings.TrimSpace(req.ProjectID) != existing.ProjectID
}

// discordPublicKeyHex matches an ed25519 public key as Discord shows it.
var discordPublicKeyHex = lazyre.New(`^[0-9a-fA-F]{64}$`)

// validateInteractiveShape ties the channel kind to its webhook URL and the
// interactive secret, so the stored secret is only read the way it was set up.
func validateInteractiveShape(kind alerting.NotifyKind, notifyURL, secret string) error {
	u, err := url.Parse(notifyURL)
	if err != nil || u.Scheme != "https" {
		return errors.New("notify_url must be an https webhook URL for this kind when interactive_approvals is true")
	}
	switch kind {
	case alerting.NotifySlack:
		if u.Hostname() != "hooks.slack.com" || !strings.HasPrefix(u.Path, "/services/") {
			return errors.New("notify_url must be a Slack incoming webhook URL when kind is slack")
		}
	case alerting.NotifyDiscord:
		if (u.Hostname() != "discord.com" && u.Hostname() != "discordapp.com") || !strings.HasPrefix(u.Path, "/api/webhooks/") {
			return errors.New("notify_url must be a Discord webhook URL when kind is discord")
		}
		if !discordPublicKeyHex.MatchString(secret) {
			return errors.New("interactive_secret must be the 64 character hex public key for discord")
		}
	}
	return nil
}

// requireRootForChatApprovals writes a 403 unless the caller holds root.
func (rt *Router) requireRootForChatApprovals(w http.ResponseWriter, r *http.Request) bool {
	abilities, err := rt.callerAbilities(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, msgAuthRequired)
		return false
	}
	if !hasAbility(abilities, AbilityRoot) {
		writeError(w, http.StatusForbidden, chatApprovalsRootMsg)
		return false
	}
	return true
}

const securityNoticesRootMsg = "subscribing a channel to sign-in notices needs the root ability: they carry other users' emails, browsers and IP addresses"

// securityNoticeFlagTurnedOn is true when an update newly enables a flag that
// feeds instance security notices; turning one off or leaving it stays open.
func securityNoticeFlagTurnedOn(existing alerting.NotificationChannel, req createNotificationChannelRequest) bool {
	return (req.NotifyDeviceLogin && !existing.NotifyDeviceLogin) ||
		(req.NotifyDeviceLoginExpired && !existing.NotifyDeviceLoginExpired)
}

// requireRootForSecurityNotices writes a 403 unless the caller holds root.
func (rt *Router) requireRootForSecurityNotices(w http.ResponseWriter, r *http.Request) bool {
	abilities, err := rt.callerAbilities(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, msgAuthRequired)
		return false
	}
	if !hasAbility(abilities, AbilityRoot) {
		writeError(w, http.StatusForbidden, securityNoticesRootMsg)
		return false
	}
	return true
}
