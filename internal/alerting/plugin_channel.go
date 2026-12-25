package alerting

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/email"
	"github.com/glincker/levelrail/internal/envredact"
)

// NotifyPluginPrefix starts the channel kind of a notification_channel plugin,
// for example "plugin:example-notify".
const NotifyPluginPrefix = "plugin:"

// Plugin channel failures. A plugin kind never falls back to the generic webhook shape.
var (
	ErrPluginUnavailable        = errors.New("alerting: plugin channels are not available on this control plane")
	ErrPluginChannelUnsupported = errors.New("alerting: plugin channels are not supported for this notice yet")
	// ErrPluginCredentialStale means the installed plugin is not from the publisher the credential was entered for.
	ErrPluginCredentialStale = errors.New("the plugin's publisher is not the one this channel's credential was entered for. Edit the channel and enter the credential again")
	// ErrPluginNotInstalled means no plugin has the name in the channel's kind.
	ErrPluginNotInstalled = errors.New("the plugin of this channel is not installed. Install it under Settings, Plugins, or choose another channel type")
)

// PluginIdentity returns the publisher identity of the installed plugin called name, empty when there is none.
type PluginIdentity func(ctx context.Context, name string) (string, error)

// SetPluginIdentity ties plugin channel credentials to the publisher they were entered for.
func (db *DB) SetPluginIdentity(fn PluginIdentity) {
	db.secretsMu.Lock()
	defer db.secretsMu.Unlock()
	db.pluginIdentity = fn
}

func (db *DB) pluginIdentityOrNil() PluginIdentity {
	db.secretsMu.RLock()
	defer db.secretsMu.RUnlock()
	return db.pluginIdentity
}

// pluginBinding is a digest, because opened values are masked in logs and a plugin name must stay readable there.
func pluginBinding(name, identity string) string {
	sum := sha256.Sum256([]byte(name + "\x00" + identity))
	return hex.EncodeToString(sum[:])
}

// voidPluginBinding marks a credential as entered for no plugin. It is never adopted later.
func (db *DB) voidPluginBinding(ctx context.Context, cs ChannelSecrets, id string) error {
	if err := cs.SetValue(ctx, NotificationChannelSecretsKey(id), channelSecretPlugin, pluginBinding("", "")); err != nil {
		return fmt.Errorf("alerting: clear plugin binding of channel %q: %w", id, err)
	}
	return nil
}

func (db *DB) installedPluginBinding(ctx context.Context, kind NotifyKind) (string, error) {
	fn := db.pluginIdentityOrNil()
	if fn == nil {
		return "", ErrPluginUnavailable
	}
	identity, err := fn(ctx, PluginName(kind))
	if err != nil {
		return "", fmt.Errorf("alerting: read publisher of plugin %q: %w", PluginName(kind), err)
	}
	if identity == "" {
		return "", ErrPluginNotInstalled
	}
	return pluginBinding(PluginName(kind), identity), nil
}

// checkPluginBinding refuses a plugin channel whose credential was entered for another publisher, or for an unknown one.
func (db *DB) checkPluginBinding(ctx context.Context, id string, kind NotifyKind) error {
	cs := db.secretsOrNil()
	if cs == nil {
		return fmt.Errorf("channel %q: %w", id, ErrChannelSecretsUnavailable)
	}
	want, err := db.installedPluginBinding(ctx, kind)
	if err != nil {
		return err
	}
	bound, err := cs.Exists(ctx, NotificationChannelSecretsKey(id), channelSecretPlugin)
	if err != nil {
		return fmt.Errorf("alerting: read plugin binding of channel %q: %w", id, err)
	}
	if !bound {
		return ErrPluginCredentialStale
	}
	got, err := db.resolveChannelSecret(ctx, id, channelSecretPlugin)
	if err != nil {
		return err
	}
	if got != want {
		return ErrPluginCredentialStale
	}
	return nil
}

// BindPluginChannels ties plugin channels from older releases to the publisher installed now, once per channel.
// Run it at startup before a plugin can be replaced. A channel without its plugin needs its credential entered again.
func (db *DB) BindPluginChannels(ctx context.Context) error {
	db.channelMu.Lock()
	defer db.channelMu.Unlock()
	channels, err := db.ListNotificationChannels(ctx)
	if err != nil {
		return err
	}
	cs := db.secretsOrNil()
	if cs == nil && slices.ContainsFunc(channels, func(c NotificationChannel) bool { return IsPluginKind(c.Kind) }) {
		return ErrChannelSecretsUnavailable
	}
	var errs []error
	for _, c := range channels {
		if IsPluginKind(c.Kind) {
			errs = append(errs, db.adoptPluginChannel(ctx, cs, c))
		}
	}
	return errors.Join(errs...)
}

func (db *DB) adoptPluginChannel(ctx context.Context, cs ChannelSecrets, c NotificationChannel) error {
	key := NotificationChannelSecretsKey(c.ID)
	bound, err := cs.Exists(ctx, key, channelSecretPlugin)
	if err != nil {
		return fmt.Errorf("alerting: read plugin binding of channel %q: %w", c.ID, err)
	}
	if bound {
		return nil
	}
	binding, err := db.installedPluginBinding(ctx, c.Kind)
	if errors.Is(err, ErrPluginNotInstalled) {
		return db.voidPluginBinding(ctx, cs, c.ID)
	}
	if err != nil {
		return err
	}
	if err := cs.SetValue(ctx, key, channelSecretPlugin, binding); err != nil {
		return fmt.Errorf("alerting: bind credential of channel %q: %w", c.ID, err)
	}
	return nil
}

// IsPluginKind reports whether k names a plugin channel.
func IsPluginKind(k NotifyKind) bool { return strings.HasPrefix(string(k), NotifyPluginPrefix) }

// CrossesPlugin reports whether a change of kind moves a channel to, from or between plugins.
func CrossesPlugin(from, to NotifyKind) bool {
	return from != to && (IsPluginKind(from) || IsPluginKind(to))
}

// PluginName returns the plugin a plugin kind points at.
func PluginName(k NotifyKind) string { return strings.TrimPrefix(string(k), NotifyPluginPrefix) }

// PluginNotice is the event handed to a plugin: only what it needs to deliver one message.
type PluginNotice struct {
	ID         string
	Title      string
	Body       string
	Status     string
	Severity   string
	ResourceID string
	At         time.Time
	// LogLines are log excerpts the plugin runtime releases only to plugins
	// approved for read:sensitive.
	LogLines []string
	// Unsaved marks a test of a channel that is not saved, so a mistyped credential does not pause the plugin.
	Unsaved bool
}

// PluginSender delivers a notice through an installed plugin. secret is the
// channel's stored credential, passed for this call only.
type PluginSender interface {
	SendPlugin(ctx context.Context, plugin, secret string, n PluginNotice) error
}

// NewNotifierWithPlugins is NewNotifier plus plugin channel support. plugins may be nil.
func NewNotifierWithPlugins(client *http.Client, sender email.Sender, pushSender PushSender, plugins PluginSender, r Rule) Notifier {
	if IsPluginKind(r.NotifyKind) {
		return pluginNotifier{plugins: plugins, plugin: PluginName(r.NotifyKind), secret: r.NotifyURL}
	}
	return NewNotifier(client, sender, pushSender, r)
}

type pluginNotifier struct {
	plugins PluginSender
	plugin  string
	secret  string
}

func (n pluginNotifier) Notify(ctx context.Context, ev Event) error {
	status := "firing"
	if ev.Resolved {
		ev.LogLines, status = nil, "resolved"
	}
	lines := ev.LogLines
	ev.LogLines = nil
	return deliverToPlugin(ctx, n.plugins, n.plugin, n.secret, PluginNotice{
		ID: ev.Rule.ID, Title: fmt.Sprintf("%s %s", strings.ToUpper(status), ev.Rule.Name), Body: summaryBody(ev),
		Status: status, Severity: ev.Rule.Severity, ResourceID: ev.Rule.ResourceID, At: time.Now().UTC(), LogLines: lines,
	})
}

// WithPlugins lets test sends and deploy notices use plugin channels. plugins may be nil.
func (d *DeployDispatcher) WithPlugins(plugins PluginSender) *DeployDispatcher {
	d.plugins = plugins
	return d
}

// deliverToPlugin makes one call with no retry: the plugin runtime owns approval, audit and the breaker.
func deliverToPlugin(ctx context.Context, plugins PluginSender, name, secret string, n PluginNotice) error {
	if plugins == nil {
		return ErrPluginUnavailable
	}
	if IsMaskedNotifyTarget(secret) {
		return ErrChannelSecretNotRevealed
	}
	err := plugins.SendPlugin(ctx, name, secret, n)
	if err == nil {
		return nil
	}
	reason := err.Error()
	// The message below already names the plugin and the failed send.
	for _, prefix := range []string{"plugin: ", fmt.Sprintf("send via %q failed: ", name), fmt.Sprintf("plugin %q did not deliver: ", name)} {
		reason = strings.TrimPrefix(reason, prefix)
	}
	msg := fmt.Sprintf("plugin %q could not send: %s. Check under Settings, Plugins that it is installed, enabled and approved", name, envredact.Secrets(reason, secret))
	return &pluginSendError{msg: msg, cause: err}
}

// pluginSendError keeps errors.Is working while the message has the credential removed.
type pluginSendError struct {
	msg   string
	cause error
}

func (e *pluginSendError) Error() string { return e.msg }
func (e *pluginSendError) Unwrap() error { return e.cause }

func pluginTestNotice() PluginNotice {
	return PluginNotice{
		ID: "test", Title: "Levelrail test notification", Body: testNotificationText,
		Status: "firing", Severity: "info", At: time.Now().UTC(),
	}
}

// sendPluginNotice sends a plain-text notice through a revealed plugin channel.
func (d *DeployDispatcher) sendPluginNotice(ctx context.Context, revealed NotificationChannel, text string) error {
	id, err := NewNotificationDeliveryID()
	if err != nil {
		return err
	}
	return deliverToPlugin(ctx, d.plugins, PluginName(revealed.Kind), revealed.NotifyURL, PluginNotice{
		ID: id, Title: "Levelrail notice", Body: text, Status: "firing", Severity: "info", At: time.Now().UTC(),
	})
}

// sendPluginDeploy sends a deploy outcome. The error, the summary and log lines can quote build output,
// so they travel apart and the runtime can gate them on read:sensitive.
func (d *DeployDispatcher) sendPluginDeploy(ctx context.Context, t DeployTarget, ev DeployOutcome) error {
	status, severity, title := "resolved", "info", "Deploy succeeded: "
	var sensitive []string
	if !ev.Succeeded {
		status, severity, title = "firing", "warning", "Deploy failed: "
		for _, s := range []string{ev.Error, ev.AISummary} {
			if s != "" {
				sensitive = append(sensitive, s)
			}
		}
	}
	sensitive = append(sensitive, ev.LogLines...)
	ev.Error, ev.AISummary, ev.LogLines, ev.ActionLines = "", "", nil, ""
	id := ev.AttemptID
	if id == "" {
		id = t.ID
	}
	return deliverToPlugin(ctx, d.plugins, PluginName(t.NotifyKind), t.NotifyURL, PluginNotice{
		ID: id, Title: title + ev.AppName, Body: deployText(t.NotifyKind, ev),
		Status: status, Severity: severity, ResourceID: t.ResourceID, At: time.Now().UTC(), LogLines: sensitive,
	})
}
