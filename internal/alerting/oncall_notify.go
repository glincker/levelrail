package alerting

import (
	"context"
	"errors"
)

// NotifyChannel sends a firing alert to one channel under a caller-chosen name, skipping alert routes; used by on-call escalation.
func (e *Engine) NotifyChannel(ctx context.Context, channelID, label string, r Rule) error {
	// ref: 7c866ccdf2da
	src, ok := e.rules.(escalationChannelSource)
	if !ok {
		return errors.New("alerting: channel lookup unavailable")
	}
	ch, err := src.GetNotificationChannel(ctx, channelID)
	if err != nil {
		return err
	}
	if !ch.Enabled {
		return errors.New("alerting: notification channel is disabled")
	}
	r.Name = label + r.Name
	r.ChannelID, r.NotifyURL, r.NotifyKind = ch.ID, ch.NotifyURL, ch.Kind
	return e.sendEvent(ctx, Event{Rule: r, skipRoutes: true})
}
