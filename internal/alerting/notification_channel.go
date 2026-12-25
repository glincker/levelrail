package alerting

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/email"
	"github.com/glincker/levelrail/kit/netguard"
)

// NotificationChannel is a global, connect-once notify destination
// (migrations/0003_notification_channels.sql's own doc comment), reused
// across apps' DeployTarget rows by ID instead of a fresh URL per app.
type NotificationChannel struct {
	ID        string
	Name      string
	Kind      NotifyKind
	NotifyURL string
	Enabled   bool
	// Off by default: it needs InteractiveSecret and a real Slack app or Discord application, not just a webhook URL.
	InteractiveApprovals bool
	// Verifies inbound button clicks came from this channel's app: a Slack signing secret or a Discord Ed25519 public key.
	InteractiveSecret string
	// NotifyDeviceLogin opts this channel into a link-only notice when a CLI
	// device login awaits approval. The notice never carries the code.
	NotifyDeviceLogin bool
	// NotifyDeviceLoginExpired opts this channel into a link-only notice when
	// a pending CLI login lapses unapproved.
	NotifyDeviceLoginExpired bool
	// ProjectID limits the channel to apps of one project; empty serves every app.
	ProjectID string
	// MessageTemplate replaces the text of deploy and alert messages on text channels; empty keeps the default.
	MessageTemplate string
	CreatedAt       string
	UpdatedAt       string
}

// ErrNotificationChannelNotFound is returned by GetNotificationChannel
// and DeleteNotificationChannel when id doesn't match any row.
var ErrNotificationChannelNotFound = errors.New("alerting: notification channel not found")

// ErrNoticeSkipped is returned by SendNotice when the channel's project scope excludes the notice. Callers count it as not sent, and it is not a failure.
var ErrNoticeSkipped = errors.New("alerting: notice skipped for a project scoped channel")

const notificationChannelIDPrefix = "chn_"

// NewNotificationChannelID mirrors NewDeployTargetID's exact shape.
func NewNotificationChannelID() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("alerting: generate notification channel id: %w", err)
	}
	return notificationChannelIDPrefix + hex.EncodeToString(b), nil
}

// SaveNotificationChannel creates or replaces a channel's configuration; secrets are sealed and a masked value
// keeps the stored one, or fails with ErrChannelCredentialRequired when the stored one does not fit the new kind.
func (db *DB) SaveNotificationChannel(ctx context.Context, c NotificationChannel) error {
	db.channelMu.Lock()
	defer db.channelMu.Unlock()
	prev, err := db.GetNotificationChannel(ctx, c.ID)
	if err != nil && !errors.Is(err, ErrNotificationChannelNotFound) {
		return err
	}
	if c, err = settleCredential(prev, c); err != nil {
		return err
	}
	cs := db.secretsOrNil()
	if cs == nil && IsPluginKind(c.Kind) && db.pluginIdentityOrNil() != nil {
		// It could be saved but never send: a plugin's credential is only released for its publisher.
		return ErrChannelSecretsUnavailable
	}
	if cs != nil {
		if c, err = db.sealForSave(ctx, cs, prev, c); err != nil {
			return err
		}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = db.ExecContext(ctx, `
		INSERT INTO notification_channels (
			id, name, kind, notify_url, enabled,
			interactive_approvals, interactive_secret, notify_device_login, notify_device_login_expired, project_id, message_template, created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			name = excluded.name,
			kind = excluded.kind,
			notify_url = excluded.notify_url,
			enabled = excluded.enabled,
			interactive_approvals = excluded.interactive_approvals,
			interactive_secret = excluded.interactive_secret,
			notify_device_login = excluded.notify_device_login,
			notify_device_login_expired = excluded.notify_device_login_expired,
			project_id = excluded.project_id,
			message_template = excluded.message_template,
			updated_at = excluded.updated_at
	`, c.ID, c.Name, string(c.Kind), c.NotifyURL, boolToInt(c.Enabled),
		boolToInt(c.InteractiveApprovals), c.InteractiveSecret, boolToInt(c.NotifyDeviceLogin), boolToInt(c.NotifyDeviceLoginExpired), c.ProjectID, c.MessageTemplate, now, now)
	if err != nil {
		return fmt.Errorf("alerting: save notification channel %q: %w", c.ID, err)
	}
	if cs != nil && prev != nil && !kindSealsTarget(c.Kind) {
		if err := cs.DeleteValue(ctx, NotificationChannelSecretsKey(c.ID), channelSecretNotifyURL); err != nil {
			return fmt.Errorf("alerting: delete unused credential of channel %q: %w", c.ID, err)
		}
	}
	return nil
}

// GetNotificationChannel returns the channel with this ID, or
// ErrNotificationChannelNotFound.
func (db *DB) GetNotificationChannel(ctx context.Context, id string) (*NotificationChannel, error) {
	row := db.QueryRowContext(ctx, notificationChannelSelectColumns+` WHERE id = ?`, id)
	c, err := scanNotificationChannel(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotificationChannelNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("alerting: get notification channel %q: %w", id, err)
	}
	return c, nil
}

// ListNotificationChannels returns every channel, oldest first (creation
// order, the same order the settings page listing them wants).
func (db *DB) ListNotificationChannels(ctx context.Context) ([]NotificationChannel, error) {
	rows, err := db.QueryContext(ctx, notificationChannelSelectColumns+` ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("alerting: list notification channels: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []NotificationChannel
	for rows.Next() {
		c, err := scanNotificationChannel(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("alerting: scan notification channel row: %w", err)
		}
		out = append(out, *c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alerting: iterate notification channel rows: %w", err)
	}
	return out, nil
}

// DeleteNotificationChannel removes a channel row. Attached
// deploy_notify_targets rows have channel_id cleared automatically by
// migrations/0004's ON DELETE SET NULL, never blocking this delete.
func (db *DB) DeleteNotificationChannel(ctx context.Context, id string) error {
	db.channelMu.Lock()
	defer db.channelMu.Unlock()
	res, err := db.ExecContext(ctx, `DELETE FROM notification_channels WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("alerting: delete notification channel %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("alerting: delete notification channel %q: %w", id, err)
	}
	if n == 0 {
		return ErrNotificationChannelNotFound
	}
	if cs := db.secretsOrNil(); cs != nil {
		if err := cs.DeleteAll(ctx, NotificationChannelSecretsKey(id)); err != nil {
			return fmt.Errorf("alerting: delete sealed secrets for channel %q: %w", id, err)
		}
	}
	return nil
}

const notificationChannelSelectColumns = `
	SELECT id, name, kind, notify_url, enabled,
		interactive_approvals, interactive_secret, notify_device_login, notify_device_login_expired, project_id, message_template, created_at, updated_at
	FROM notification_channels`

func scanNotificationChannel(scan func(dest ...any) error) (*NotificationChannel, error) {
	var (
		c                NotificationChannel
		kind             string
		enabledInt       int
		interactiveInt   int
		deviceLoginInt   int
		deviceExpiredInt int
	)
	if err := scan(&c.ID, &c.Name, &kind, &c.NotifyURL, &enabledInt,
		&interactiveInt, &c.InteractiveSecret, &deviceLoginInt, &deviceExpiredInt, &c.ProjectID, &c.MessageTemplate, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	c.Kind = NotifyKind(kind)
	c.Enabled = enabledInt != 0
	c.InteractiveApprovals = interactiveInt != 0
	c.NotifyDeviceLogin = deviceLoginInt != 0
	c.NotifyDeviceLoginExpired = deviceExpiredInt != 0
	return &c, nil
}

const testNotificationText = "Levelrail test notification. If you can see this, the connection works."

// sendTestNotification sends a fixed connectivity-check message via
// kind, reusing sendDeployOutcome's own per-channel payload logic.
func sendTestNotification(ctx context.Context, client *http.Client, sender email.Sender, pushSender PushSender, kind NotifyKind, notifyURL string) error {
	return sendTextNotification(ctx, client, sender, pushSender, kind, notifyURL, testNotificationText)
}

func sendTextNotification(ctx context.Context, client *http.Client, sender email.Sender, pushSender PushSender, kind NotifyKind, notifyURL, testText string) error {
	if IsPluginKind(kind) {
		return ErrPluginChannelUnsupported
	}
	if IsMaskedNotifyTarget(notifyURL) {
		return ErrChannelSecretNotRevealed
	}
	if client == nil {
		client = netguard.NewClient()
	}

	switch kind {
	case NotifySlack:
		return postJSON(ctx, client, notifyURL, slackPayload{Text: testText})
	case NotifyDiscord:
		return postJSON(ctx, client, notifyURL, discordPayload{Content: capRunes(testText, discordMaxContent)})
	case NotifyTelegram:
		chatID, err := parseTelegramChatID(notifyURL)
		if err != nil {
			return fmt.Errorf("alerting: test notification: %w", err)
		}
		thread, err := parseTelegramThreadID(notifyURL)
		if err != nil {
			return fmt.Errorf("alerting: test notification: %w", err)
		}
		return postJSON(ctx, client, notifyURL, telegramPayload{ChatID: chatID, ThreadID: thread, Text: capRunes(testText, telegramMaxText)})
	case NotifyPushover:
		token, user, err := parsePushoverCreds(notifyURL)
		if err != nil {
			return fmt.Errorf("alerting: test notification: %w", err)
		}
		return postJSON(ctx, client, notifyURL, pushoverPayload{Token: token, User: user, Message: testText})
	case NotifyPagerDuty:
		if notifyURL == "" {
			return fmt.Errorf("alerting: test notification: no notify_url (pagerduty routing key) configured")
		}
		return postJSON(ctx, client, pagerDutyEventsURL, pagerDutyPayload{
			RoutingKey: notifyURL, EventAction: "trigger",
			Payload: pagerDutyDetails{Summary: testText, Source: "notification-test", Severity: "info"},
		})
	case NotifyTeams:
		return postJSON(ctx, client, notifyURL, teamsPayload{
			Type: "MessageCard", Context: "http://schema.org/extensions", Summary: testText, Text: testText,
		})
	case NotifyMattermost:
		return postJSON(ctx, client, notifyURL, mattermostPayload{Text: testText})
	case NotifyLark:
		return postJSON(ctx, client, notifyURL, larkPayload{MsgType: "text", Content: larkContent{Text: testText}})
	case NotifyRocketChat:
		return postJSON(ctx, client, notifyURL, rocketChatPayload{Text: testText, Alias: "Levelrail", Emoji: ":white_check_mark:"})
	case NotifyWebex:
		return postJSON(ctx, client, notifyURL, webexPayload{Markdown: testText})
	case NotifyGoogleChat:
		return postJSON(ctx, client, notifyURL, googleChatPayload{Text: testText})
	case NotifyMatrix, NotifyZulip:
		return sendChatText(ctx, client, kind, notifyURL, testText)
	case NotifyOpsgenie:
		key, err := parseOpsgenieCreds(notifyURL)
		if err != nil {
			return fmt.Errorf("alerting: test notification: %w", err)
		}
		payload := opsgeniePayload{Message: "Levelrail test notification", Description: testText, Priority: "P5"}
		return postJSONWithAuth(ctx, client, opsgenieAPIURL, payload, "GenieKey "+key)
	case NotifyGotify:
		return postJSON(ctx, client, notifyURL, gotifyPayload{Title: "Levelrail", Message: testText, Priority: 5})
	case NotifyNtfy:
		token, cleanURL, err := extractNtfyToken(notifyURL)
		if err != nil {
			return fmt.Errorf("alerting: test notification: %w", err)
		}
		payload := ntfyPayload{Title: "Levelrail", Message: testText, Priority: 4}
		return postNtfy(ctx, client, cleanURL, token, payload)
	case NotifyResend:
		key, to, from, err := parseResendCreds(notifyURL)
		if err != nil {
			return fmt.Errorf("alerting: test notification: %w", err)
		}
		payload := resendPayload{From: from, To: []string{to}, Subject: "[Levelrail] test notification", Text: testText}
		return postJSONWithAuth(ctx, client, resendAPIURL, payload, bearerPrefix+key)
	case NotifyEmail:
		if sender == nil {
			return fmt.Errorf("alerting: test notification: email is not configured on this control plane")
		}
		if notifyURL == "" {
			return fmt.Errorf("alerting: test notification: no destination email address configured")
		}
		if err := sendEmailWithRetry(ctx, sender, notifyURL, "[Levelrail] test notification", testText); err != nil {
			return fmt.Errorf("alerting: test notification: %w", err)
		}
		return nil
	case NotifyWebpush:
		if pushSender == nil {
			return fmt.Errorf("alerting: test notification: browser push is not configured on this control plane")
		}
		if err := pushSender.Send(ctx, "Levelrail", testText, PushAudienceFrom(ctx)); err != nil {
			return fmt.Errorf("alerting: test notification: %w", err)
		}
		return nil
	default: // NotifyGeneric and any unknown/typo'd kind
		return postJSON(ctx, client, notifyURL, map[string]string{"message": testText})
	}
}

// SendTest reuses the dispatcher's HTTP client and email sender, so a passing test predicts a real send.
func (d *DeployDispatcher) SendTest(ctx context.Context, kind NotifyKind, notifyURL string) error {
	if IsPluginKind(kind) {
		n := pluginTestNotice()
		n.Unsaved = true
		return deliverToPlugin(ctx, d.plugins, PluginName(kind), notifyURL, n)
	}
	return sendTestNotification(ctx, d.client, d.sender, d.pushSender, kind, notifyURL)
}

// SendChannelTest fires a test notification through a saved channel,
// decrypting its credential only for this send.
func (d *DeployDispatcher) SendChannelTest(ctx context.Context, c NotificationChannel) error {
	revealed, err := d.db.RevealNotificationChannel(ctx, c)
	if err != nil {
		return err
	}
	if IsPluginKind(revealed.Kind) {
		return deliverToPlugin(ctx, d.plugins, PluginName(revealed.Kind), revealed.NotifyURL, pluginTestNotice())
	}
	return sendTestNotification(ctx, d.client, d.sender, d.pushSender, revealed.Kind, revealed.NotifyURL)
}

// SendNotice sends a plain-text notice through channel c, using the same
// per-kind payload logic and SSRF-guarded client as SendTest.
func (d *DeployDispatcher) SendNotice(ctx context.Context, c NotificationChannel, text string) error {
	// A project channel only carries notices about its own apps.
	if c.ProjectID != "" && PushAudienceFrom(ctx).AppName == "" {
		return ErrNoticeSkipped
	}
	return d.sendSystemNotice(ctx, c, text)
}

// Store is the alerting database the dispatcher sends from.
func (d *DeployDispatcher) Store() *DB { return d.db }

// SendSystemNotice skips the audience check for notices about the channels themselves; the caller must only pick channels of the failing channel's own project.
func (d *DeployDispatcher) SendSystemNotice(ctx context.Context, c NotificationChannel, text string) error {
	return d.sendSystemNotice(ctx, c, text)
}

func (d *DeployDispatcher) sendSystemNotice(ctx context.Context, c NotificationChannel, text string) error {
	revealed, err := d.db.RevealNotificationChannel(ctx, c)
	if err != nil {
		return err
	}
	if IsPluginKind(revealed.Kind) {
		return d.sendPluginNotice(ctx, revealed, text)
	}
	return sendTextNotification(ctx, d.client, d.sender, d.pushSender, revealed.Kind, revealed.NotifyURL, text)
}

// ChannelMessageTemplate returns the channel's custom message text, empty when none is set or the channel is gone.
func (db *DB) ChannelMessageTemplate(ctx context.Context, channelID string) string {
	if channelID == "" {
		return ""
	}
	var tpl string
	if err := db.QueryRowContext(ctx, `SELECT message_template FROM notification_channels WHERE id = ?`, channelID).Scan(&tpl); err != nil {
		return ""
	}
	return tpl
}
