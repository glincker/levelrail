package alerting

import (
	"context"
	"errors"
	"fmt"
	"github.com/glincker/levelrail/internal/store"
	"log/slog"
	"slices"
	"strings"
	"time"
)

// KindChannelCatchup is the history kind that claims the one summary of a repaired channel. It is not a user rule.
const KindChannelCatchup Kind = "channel_catchup"

const (
	channelCatchupRulePrefix = "channel-catchup:"
	catchupNames             = 3
	catchupRows              = 500
	catchupInboxCommand      = "levelrail-cli alerts inbox list"
)

type untrustedNoticeSender interface {
	SendUntrustedNotice(ctx context.Context, c NotificationChannel, text string) error
}

// WithAppOwners wires the app ownership lookup a project channel's summary needs; without it such a summary names nothing.
func (w *ChannelWatch) WithAppOwners(src AlertRouteSource) *ChannelWatch {
	w.owners = src
	return w
}

// mayName holds a summary to the limit of live delivery: a project channel hears only of its own apps. A failed lookup drops the row.
func (w *ChannelWatch) mayName(ctx context.Context, ch NotificationChannel, r HistoryEntry) bool {
	if ch.ProjectID == "" {
		return true
	}
	if w.owners == nil {
		return false
	}
	rule := Rule{ID: r.RuleID, Kind: Kind(r.RuleKind), ResourceID: r.ResourceID}
	// History keeps no owner of a database rule, so it comes from the rule; a deleted one is left out.
	if strings.HasPrefix(r.ResourceID, store.DatabaseResourcePrefix) {
		cur, err := w.store.GetRule(ctx, r.RuleID)
		if err != nil {
			w.logger.Warn("alerting: missed alert left out of summary", slog.String("channel_id", ch.ID), slog.String("error", err.Error()))
			return false
		}
		rule.OwnerApp = cur.OwnerApp
	}
	s, err := SubjectForRule(ctx, w.owners, rule)
	if err != nil {
		w.logger.Warn("alerting: missed alert left out of summary", slog.String("channel_id", ch.ID), slog.String("error", err.Error()))
		return false
	}
	return ChannelMayCarry(ch, s)
}

// channelSummary is what one failing period kept from a channel. An empty text means nothing to tell.
type channelSummary struct {
	text   string
	missed int
}

// catchupHeld reports whether the channel must not be written to right now.
func (w *ChannelWatch) catchupHeld(ctx context.Context, ch NotificationChannel) (bool, error) {
	// ref: 40f20be9f337
	if !ch.Enabled {
		return true, nil
	}
	q, err := w.store.GetChannelQuietHours(ctx, ch.ID)
	if err != nil {
		return false, err
	}
	return q != nil && q.ActiveAt(time.Now()), nil
}

// lastCatchup is when the channel's last summary was claimed, zero when never.
func (w *ChannelWatch) lastCatchup(ctx context.Context, channelID string) (time.Time, error) {
	rows, err := w.store.ListHistory(ctx, HistoryFilter{RuleID: channelCatchupRulePrefix + channelID, Limit: 1})
	if err != nil || len(rows) == 0 {
		return time.Time{}, err
	}
	return rows[0].At, nil
}

// failingSince is the last success before the oldest failing period that has no summary yet.
func (w *ChannelWatch) failingSince(ctx context.Context, channelID string) (time.Time, error) {
	rows, err := w.store.ListHistory(ctx, HistoryFilter{RuleID: channelFailingRulePrefix + channelID, Limit: catchupRows})
	if err != nil {
		return time.Time{}, err
	}
	claimed, err := w.lastCatchup(ctx, channelID)
	if err != nil {
		return time.Time{}, err
	}
	var fired time.Time
	for i, r := range rows {
		if r.Event == EventFired {
			fired = r.At
		} else if i > 0 && (r.Outcome != OutcomeQuiet || !r.At.After(claimed)) {
			break
		}
	}
	if fired.IsZero() {
		return time.Time{}, nil
	}
	before, err := w.store.ListNotificationDeliveries(ctx, channelID, catchupRows, &fired)
	if err != nil {
		return time.Time{}, err
	}
	for _, d := range before {
		if d.Success {
			return time.Parse(time.RFC3339Nano, d.CreatedAt)
		}
	}
	return time.Time{}, nil
}

// missedSummary names the alerts that failed to reach ch and were not delivered later. Alerts only, no details.
func (w *ChannelWatch) missedSummary(ctx context.Context, ch NotificationChannel) (channelSummary, error) {
	since, err := w.failingSince(ctx, ch.ID)
	if err != nil {
		return channelSummary{}, err
	}
	rows, err := w.store.ListHistory(ctx, HistoryFilter{ChannelID: ch.ID, Event: EventFired, Since: since, Limit: catchupRows})
	if err != nil {
		return channelSummary{}, err
	}
	var missed []HistoryEntry
	seen, failedRows := map[string]bool{}, 0
	for _, r := range rows {
		if r.RuleKind == string(KindChannelFailing) || r.RuleKind == string(KindChannelCatchup) {
			continue
		}
		key := r.RuleID + "\x00" + r.ResourceID
		switch r.Outcome {
		case OutcomeSent, OutcomeGrouped:
			seen[key] = true
		case OutcomeFailed:
			failedRows++
			if !seen[key] && w.mayName(ctx, ch, r) {
				seen[key] = true
				missed = append(missed, r)
			}
		}
	}
	deliveries, err := w.store.ListNotificationDeliveries(ctx, ch.ID, catchupRows, nil)
	if err != nil {
		return channelSummary{}, err
	}
	failedSends := 0
	for _, d := range deliveries {
		at, err := time.Parse(time.RFC3339Nano, d.CreatedAt)
		if err == nil && !d.Success && d.Trigger == "alert-fired" && at.After(since) {
			failedSends++
		}
	}
	// Routed alerts carry no channel id in the history, so a total is only given when every failed send has a row.
	complete := failedSends <= failedRows && len(rows) < catchupRows
	if len(missed) == 0 && (complete || failedSends == 0) {
		return channelSummary{}, nil
	}

	var newest, firing []string
	stillFiring := 0
	for _, r := range missed {
		name := r.RuleName
		if r.App != "" {
			name += " (" + r.App + ")"
		}
		if len(newest) < catchupNames {
			newest = append(newest, name)
		}
		rule, err := w.store.GetRule(ctx, r.RuleID)
		if errors.Is(err, ErrRuleNotFound) {
			continue
		}
		if err != nil {
			return channelSummary{}, err
		}
		if rule.Firing {
			stillFiring++
			if len(firing) < catchupNames && !slices.Contains(firing, name) {
				firing = append(firing, name)
			}
		}
	}

	// A message on a paging service opens an incident, so it needs something that is still wrong.
	if (ch.Kind == NotifyPagerDuty || ch.Kind == NotifyOpsgenie) && stillFiring == 0 {
		return channelSummary{}, nil
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Channel %s works again. ", ch.Name)
	switch {
	case !complete:
		b.WriteString("Some alerts did not reach it while it was failing.")
	case len(missed) == 1:
		b.WriteString("1 alert did not reach it while it was failing.")
	default:
		fmt.Fprintf(&b, "%d alerts did not reach it while it was failing.", len(missed))
	}
	if stillFiring > 0 {
		b.WriteString(" Still firing: " + strings.Join(firing, ", ") + moreNames(stillFiring, len(firing)) + ".")
	}
	if len(newest) > 0 {
		b.WriteString(" Newest: " + strings.Join(newest, ", ") + ".")
	}
	b.WriteString(" See them all: " + catchupInboxCommand)
	return channelSummary{text: b.String(), missed: len(missed)}, nil
}

func moreNames(total, shown int) string {
	if total <= shown {
		return ""
	}
	return fmt.Sprintf(" and %d more", total-shown)
}

// sendCatchup claims the summary in the history before sending, so it goes out at most once.
// The send records no delivery, so it can neither count as a missed alert nor start another summary.
func (w *ChannelWatch) sendCatchup(ctx context.Context, ch NotificationChannel, s channelSummary) error {
	entry := HistoryEntry{
		RuleID: channelCatchupRulePrefix + ch.ID, RuleName: "Missed alerts summary", RuleKind: string(KindChannelCatchup),
		ResourceID: ch.ID, Severity: "info", ChannelID: ch.ID, Event: EventGroupFlush, Outcome: OutcomeGrouped,
		Detail: fmt.Sprintf("One summary for channel %s after it recovered (%d alerts named in history)", ch.Name, s.missed),
	}
	if err := w.store.RecordHistory(ctx, entry); err != nil {
		return err
	}
	ctx = adminOnlyPush(ctx)
	var err error
	if u, ok := w.sender.(untrustedNoticeSender); ok {
		err = u.SendUntrustedNotice(ctx, ch, s.text)
	} else {
		err = w.sender.SendSystemNotice(ctx, ch, neutralizeNotice(ch.Kind, s.text))
	}
	if err == nil {
		return nil
	}
	w.logger.Warn("alerting: missed alerts summary failed, not retried",
		slog.String("channel_id", ch.ID), slog.String("error", RedactDeliveryError(err.Error())))
	entry.ID, entry.Outcome, entry.Error = "", OutcomeFailed, err.Error()
	return w.store.RecordHistory(ctx, entry)
}

// recovered closes the failing item on the first success and sends the summary, or holds it
// while the channel is disabled or in quiet hours until a later success.
func (w *ChannelWatch) recovered(ctx context.Context, ch NotificationChannel, entry HistoryEntry) error {
	rows, err := w.store.ListHistory(ctx, HistoryFilter{RuleID: channelFailingRulePrefix + ch.ID, Limit: 1})
	if err != nil || len(rows) == 0 {
		return err
	}
	firing := rows[0].Event == EventFired
	if !firing {
		if rows[0].Outcome != OutcomeQuiet {
			return nil
		}
		claimed, err := w.lastCatchup(ctx, ch.ID)
		if err != nil || claimed.After(rows[0].At) {
			return err
		}
	}
	held, err := w.catchupHeld(ctx, ch)
	if err != nil {
		return err
	}
	if held && !firing {
		return nil
	}
	summary, err := w.missedSummary(ctx, ch)
	if err != nil {
		return err
	}
	if firing {
		entry.Event, entry.Outcome = EventResolved, OutcomeSent
		if held && summary.text != "" {
			entry.Outcome = OutcomeQuiet
		}
		entry.Detail = fmt.Sprintf("Channel %s (%s) delivered again", ch.Name, ch.Kind)
		if err := w.store.RecordHistory(ctx, entry); err != nil {
			return err
		}
	}
	if held || summary.text == "" {
		return nil
	}
	return w.sendCatchup(ctx, ch, summary)
}
