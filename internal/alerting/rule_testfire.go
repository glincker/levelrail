package alerting

import (
	"context"
	"errors"
)

// ErrRuleTestNoChannel means the rule has nowhere to send a test.
var ErrRuleTestNoChannel = errors.New("alerting: rule has no notification channel")

// RuleTestPrefix marks the rule name in a test message so nobody mistakes it for a real alert.
const RuleTestPrefix = "[TEST] "

// SendRuleTest sends one synthetic fired event through the rule's own notify path, now.
// It works on a copy, so rule state, silences, grouping and rate limits are never touched.
func (d *DeployDispatcher) SendRuleTest(ctx context.Context, r Rule) error {
	// ref: 706b040cbc5a
	if !hasOwnDestination(r) {
		return ErrRuleTestNoChannel
	}
	target, err := d.db.RevealChannelTarget(ctx, r.ChannelID, r.NotifyKind, r.NotifyURL)
	if err != nil {
		return err
	}
	r.NotifyURL = target
	if IsMaskedNotifyTarget(r.NotifyURL) && r.NotifyKind != NotifyEmail {
		return ErrChannelSecretNotRevealed
	}
	r.Name = RuleTestPrefix + r.Name
	r.Firing = true
	return NewNotifierWithPlugins(d.client, d.sender, d.pushSender, d.plugins, r).Notify(ctx, Event{Rule: r, skipRoutes: true})
}
