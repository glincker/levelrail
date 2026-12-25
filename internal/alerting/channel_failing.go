package alerting

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
)

// KindChannelFailing is the history kind of the inbox item raised when a notification channel keeps failing. It is not a user rule.
const KindChannelFailing Kind = "channel_failing"

// Bounds of the alerts.channel_fail_streak setting.
const (
	MinChannelFailStreak = 1
	MaxChannelFailStreak = 50
)

const channelFailingRulePrefix = "channel-failing:"

var urlInText = regexp.MustCompile(`(?i)"[a-z][a-z0-9+.-]*://[^"]*"|'[a-z][a-z0-9+.-]*://[^']*'|\b[a-z][a-z0-9+.-]*://\S*[^\s\"':,;.)]`)

type channelWatchStore interface {
	GetNotificationChannel(ctx context.Context, id string) (*NotificationChannel, error)
	ListNotificationChannels(ctx context.Context) ([]NotificationChannel, error)
	ChannelFailStreak(ctx context.Context, channelID string, limit int) (int, string, error)
	RecordHistory(ctx context.Context, e HistoryEntry) error
	ListHistory(ctx context.Context, f HistoryFilter) ([]HistoryEntry, error)
	ListNotificationDeliveries(ctx context.Context, channelID string, limit int, before *time.Time) ([]NotificationDelivery, error)
	GetChannelQuietHours(ctx context.Context, channelID string) (*QuietHours, error)
	GetRule(ctx context.Context, id string) (*Rule, error)
}

// NoticeSender sends a plain-text notice through one channel. *DeployDispatcher satisfies it.
type NoticeSender interface {
	SendSystemNotice(ctx context.Context, c NotificationChannel, text string) error
}

// ChannelWatch raises an inbox item when a channel fails a run of deliveries and tells the owner through another channel.
type ChannelWatch struct {
	store     channelWatchStore
	sender    NoticeSender
	owners    AlertRouteSource
	threshold func(ctx context.Context) int
	logger    *slog.Logger
	mu        sync.Mutex
	running   map[string]bool
}

// NewChannelWatch builds the watch. threshold reads the live alerts.channel_fail_streak value.
func NewChannelWatch(store channelWatchStore, sender NoticeSender, threshold func(ctx context.Context) int, logger *slog.Logger) *ChannelWatch {
	// ref: bee3fdbc37a1
	return &ChannelWatch{store: store, sender: sender, threshold: threshold, logger: logger, running: map[string]bool{}}
}

// Attach makes db call Check after each delivery record, off the delivery path.
func (w *ChannelWatch) Attach(db *DB) {
	db.SetDeliveryNotifier(func(ctx context.Context, channelID string) {
		go func() {
			if err := w.Check(context.WithoutCancel(ctx), channelID); err != nil {
				w.logger.Error("alerting: channel failure check failed", slog.String("channel_id", channelID), slog.String("error", err.Error()))
			}
		}()
	})
}

func (w *ChannelWatch) limit(ctx context.Context) int {
	n := MaxChannelFailStreak
	if w.threshold != nil {
		n = w.threshold(ctx)
	}
	return min(max(n, MinChannelFailStreak), MaxChannelFailStreak)
}

func (w *ChannelWatch) isFiring(ctx context.Context, channelID string) (bool, error) {
	rows, err := w.store.ListHistory(ctx, HistoryFilter{RuleID: channelFailingRulePrefix + channelID, Limit: 1})
	if err != nil || len(rows) == 0 {
		return false, err
	}
	return rows[0].Event == EventFired, nil
}

// Check raises, or clears, the failing item for channelID from its delivery records.
// Clearing it also tells the channel which alerts it missed.
func (w *ChannelWatch) Check(ctx context.Context, channelID string) error {
	w.mu.Lock()
	if w.running[channelID] {
		w.mu.Unlock()
		return nil
	}
	w.running[channelID] = true
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		delete(w.running, channelID)
		w.mu.Unlock()
	}()
	// The timeout starts once this check owns the channel slot.
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	need := w.limit(ctx)
	streak, lastErr, err := w.store.ChannelFailStreak(ctx, channelID, need)
	if err != nil {
		return err
	}
	firing, err := w.isFiring(ctx, channelID)
	if err != nil {
		return err
	}
	ch, err := w.store.GetNotificationChannel(ctx, channelID)
	if errors.Is(err, ErrNotificationChannelNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	entry := HistoryEntry{
		RuleID: channelFailingRulePrefix + channelID, RuleName: "Notification channel failing", RuleKind: string(KindChannelFailing),
		ResourceID: channelID, Severity: "warning", ChannelID: channelID,
	}
	if streak == 0 {
		return w.recovered(ctx, *ch, entry)
	}
	if streak < need || firing {
		return nil
	}
	text := fmt.Sprintf("Notification channel %s (%s) failed %d deliveries in a row.%s", ch.Name, ch.Kind, streak, redactedLastError(lastErr))
	entry.Event, entry.Detail = EventFired, text
	if via := w.sendFallback(ctx, *ch, text); via != "" {
		entry.Outcome = OutcomeSent
		entry.Detail += " Notice sent through " + via + "."
	} else {
		entry.Outcome, entry.Error = OutcomeFailed, "no healthy channel could carry the notice"
	}
	return w.store.RecordHistory(ctx, entry)
}

// sendFallback tries the other enabled channels of the same scope in order and returns the name that carried the notice.
func (w *ChannelWatch) sendFallback(ctx context.Context, failing NotificationChannel, text string) string {
	all, err := w.store.ListNotificationChannels(ctx)
	if err != nil {
		return ""
	}
	for _, c := range all {
		if c.ID == failing.ID || !c.Enabled || c.ProjectID != failing.ProjectID {
			continue
		}
		if bad, err := w.isFiring(ctx, c.ID); err != nil || bad {
			continue
		}
		if err := w.sender.SendSystemNotice(adminOnlyPush(ctx), c, text); err == nil {
			return c.Name
		}
	}
	return ""
}

// adminOnlyPush drops the audience and link of the delivery that triggered a notice about a channel.
func adminOnlyPush(ctx context.Context) context.Context {
	return WithPushLink(WithPushAudience(ctx, PushAudience{}), PushLink{})
}

// redactedLastError keeps a short error with URLs and secrets removed, so a webhook address never reaches the inbox.
func redactedLastError(msg string) string {
	if msg == "" {
		return ""
	}
	msg = urlInText.ReplaceAllString(secretmask.Mask(msg), "[url]")
	if r := []rune(msg); len(r) > 160 {
		msg = string(r[:160])
	}
	return " Last error: " + msg
}
