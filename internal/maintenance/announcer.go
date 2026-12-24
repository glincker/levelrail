package maintenance

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
)

// DefaultInterval is how often the announcer looks for windows entering
// their lead time.
const DefaultInterval = time.Minute

// AnnounceStore is the store surface the announcer needs.
type AnnounceStore interface {
	ListMaintenanceWindows(ctx context.Context, since time.Time) ([]store.MaintenanceWindow, error)
	MarkMaintenanceAnnounced(ctx context.Context, id string, at time.Time) error
}

// Channels lists notification channels. *alerting.DB satisfies it.
type Channels interface {
	ListNotificationChannels(ctx context.Context) ([]alerting.NotificationChannel, error)
}

// Notifier sends one plain-text notice. *alerting.DeployDispatcher satisfies it.
type Notifier interface {
	SendNotice(ctx context.Context, c alerting.NotificationChannel, text string) error
}

// Announcer sends each window's lead-time notice once.
type Announcer struct {
	Store    AnnounceStore
	Channels Channels
	Notifier Notifier
	Logger   *slog.Logger
	Now      func() time.Time
}

func (a *Announcer) now() time.Time {
	if a.Now != nil {
		return a.Now().UTC()
	}
	return time.Now().UTC()
}

// Run ticks until ctx is done.
func (a *Announcer) Run(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = DefaultInterval
	}
	return footprint.Every(ctx, "maintenance", interval, a.Logger, a.Tick)
}

// Tick announces every window whose lead time has begun. A window stays
// unmarked when no channel accepted the notice, so the next tick retries.
func (a *Announcer) Tick(ctx context.Context) error {
	now := a.now()
	windows, err := a.Store.ListMaintenanceWindows(ctx, now)
	if err != nil {
		return fmt.Errorf("maintenance: list windows: %w", err)
	}
	var due []store.MaintenanceWindow
	for _, w := range windows {
		if AnnounceDue(w, now) {
			due = append(due, w)
		}
	}
	if len(due) == 0 {
		return nil
	}
	channels, err := a.Channels.ListNotificationChannels(ctx)
	if err != nil {
		return fmt.Errorf("maintenance: list channels: %w", err)
	}
	for _, w := range due {
		sent, enabled := a.broadcast(ctx, channels, w.ID, NoticeText(w))
		if enabled > 0 && sent == 0 {
			continue
		}
		if err := a.Store.MarkMaintenanceAnnounced(ctx, w.ID, now); err != nil {
			return err
		}
	}
	return nil
}

// broadcast sends text to every enabled channel and counts who could and who did take it.
func (a *Announcer) broadcast(ctx context.Context, channels []alerting.NotificationChannel, windowID, text string) (sent, enabled int) {
	for _, c := range channels {
		if !c.Enabled {
			continue
		}
		enabled++
		if err := a.Notifier.SendNotice(ctx, c, text); err != nil {
			if errors.Is(err, alerting.ErrNoticeSkipped) {
				enabled--
				continue
			}
			a.Logger.Warn("maintenance: announce failed",
				slog.String("window_id", windowID), slog.String("channel_id", c.ID), slog.String("error", err.Error()))
			continue
		}
		sent++
	}
	return sent, enabled
}

// Broadcast sends one notice about a window now; enabled counts the channels that take notices.
func (a *Announcer) Broadcast(ctx context.Context, windowID, text string) (sent, enabled int, err error) {
	channels, err := a.Channels.ListNotificationChannels(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("maintenance: list channels: %w", err)
	}
	sent, enabled = a.broadcast(ctx, channels, windowID, text)
	return sent, enabled, nil
}

const noticeTimeLayout = "2006-01-02 15:04 MST"

// ChangedNoticeText tells people that w now ends at another time.
func ChangedNoticeText(w store.MaintenanceWindow) string {
	text := fmt.Sprintf("Maintenance changed: %s now ends %s.", w.Title, w.EndsAt.UTC().Format(noticeTimeLayout))
	if w.Freeze {
		text += " Automatic deploys are held until then."
	}
	return text
}

// FinishedNoticeText tells people that w is over.
func FinishedNoticeText(w store.MaintenanceWindow) string {
	return fmt.Sprintf("Maintenance finished: %s, ended %s.", w.Title, w.EndsAt.UTC().Format(noticeTimeLayout))
}

// NoticeText is the plain-text announcement for w.
func NoticeText(w store.MaintenanceWindow) string {
	text := fmt.Sprintf("Scheduled maintenance: %s, %s to %s.", w.Title,
		w.StartsAt.UTC().Format(noticeTimeLayout), w.EndsAt.UTC().Format(noticeTimeLayout))
	if w.Freeze {
		text += " Automatic deploys are held during the window."
	}
	if w.Message != "" {
		text += " " + w.Message
	}
	return text
}
