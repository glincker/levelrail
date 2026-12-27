package api

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
)

const (
	ddnsNoticeRuleID   = "ddns_failing"
	ddnsNoticeRuleName = "Dynamic DNS update failing"
	ddnsNoticeResource = "ddns"

	platformNoticeSendTimeout = 15 * time.Second
)

type noticeHistoryWriter interface {
	RecordHistory(ctx context.Context, e alerting.HistoryEntry) error
}

type noticeSilenceReader interface {
	ListActiveSilences(ctx context.Context, now time.Time) ([]alerting.Silence, error)
}

type untrustedNoticeSender interface {
	SendUntrustedNotice(ctx context.Context, c alerting.NotificationChannel, text string) error
}

// NotifyDDNS records one inbox entry and channel message when updates start failing, and one on recovery.
// It reports whether anything was raised; a repeat of the current state is ignored, also after a restart.
func (rt *Router) NotifyDDNS(ctx context.Context, failing bool, msg string) bool {
	// ref: 2875cabee687
	hr, ok := rt.inbox.(ctHistoryReader)
	if !ok {
		return false
	}
	rows, err := hr.ListHistory(ctx, alerting.HistoryFilter{RuleID: ddnsNoticeRuleID, Limit: 1})
	if err != nil {
		rt.logger.Warn("api: ddns notice: read history failed", slog.String("error", err.Error()))
		return false
	}
	open := len(rows) > 0 && rows[0].Event == alerting.EventFired
	if open == failing {
		return false
	}
	e := alerting.HistoryEntry{
		RuleID: ddnsNoticeRuleID, RuleName: ddnsNoticeRuleName, RuleKind: ddnsNoticeRuleID,
		ResourceID: ddnsNoticeResource, Severity: alerting.SeverityCritical, Event: alerting.EventFired,
		Detail: "Domains may stop resolving to this server: " + safeNoticeError(msg),
	}
	if !failing {
		e.Event, e.Detail = alerting.EventResolved, "Dynamic DNS is updating again."
	}
	return rt.raisePlatformNotice(ctx, e)
}

// raisePlatformNotice sends e to every enabled platform channel unless silenced, then records it in the inbox.
func (rt *Router) raisePlatformNotice(ctx context.Context, e alerting.HistoryEntry) bool {
	h, ok := rt.inbox.(noticeHistoryWriter)
	if !ok {
		return false
	}
	if id := rt.noticeSilence(ctx, e); id != "" {
		e.Outcome, e.SilenceID = alerting.OutcomeSilenced, id
	} else {
		e.Outcome, e.Error = rt.sendPlatformNotice(ctx, e)
	}
	if err := h.RecordHistory(ctx, e); err != nil {
		rt.logger.Warn("api: platform notice: record failed", slog.String("rule", e.RuleID), slog.String("error", err.Error()))
		return false
	}
	return true
}

func (rt *Router) noticeSilence(ctx context.Context, e alerting.HistoryEntry) string {
	sr, ok := rt.inbox.(noticeSilenceReader)
	if !ok {
		return ""
	}
	silences, err := sr.ListActiveSilences(ctx, time.Now())
	if err != nil {
		// A broken silence read must not swallow the notice.
		rt.logger.Warn("api: platform notice: list silences failed", slog.String("error", err.Error()))
		return ""
	}
	c := alerting.AlertContext{RuleID: e.RuleID, Kind: e.RuleKind, App: e.App, Severity: e.Severity, WholeServer: e.App == ""}
	for _, s := range silences {
		if s.Matchers.Matches(c) {
			return s.ID
		}
	}
	return ""
}

// sendPlatformNotice returns the history outcome and, when no channel carried it, why.
func (rt *Router) sendPlatformNotice(ctx context.Context, e alerting.HistoryEntry) (outcome, reason string) {
	const none = "no notification channel carried this notice"
	sender, ok := rt.notificationChannelTester.(alerting.NoticeSender)
	if !ok || rt.notificationChannels == nil {
		return alerting.OutcomeFailed, none
	}
	channels, err := rt.notificationChannels.ListNotificationChannels(ctx)
	if err != nil {
		rt.logger.Warn("api: platform notice: list channels failed", slog.String("error", err.Error()))
		return alerting.OutcomeFailed, none
	}
	send := sender.SendSystemNotice
	if u, ok := rt.notificationChannelTester.(untrustedNoticeSender); ok {
		send = u.SendUntrustedNotice
	}
	state := "[FIRING] "
	if e.Event == alerting.EventResolved {
		state = "[RESOLVED] "
	}
	text := strings.Join([]string{state + e.RuleName, e.Detail}, "\n")
	sent := 0
	for _, c := range channels {
		// A project channel only carries notices about its own apps.
		if !c.Enabled || c.ProjectID != "" {
			continue
		}
		sctx, cancel := context.WithTimeout(ctx, platformNoticeSendTimeout)
		err := send(sctx, c, text)
		cancel()
		if err != nil {
			rt.logger.Warn("api: platform notice: send failed", slog.String("channel_id", c.ID), slog.String("error", safeNoticeError(err.Error())))
			continue
		}
		sent++
	}
	if sent == 0 {
		return alerting.OutcomeFailed, none
	}
	return alerting.OutcomeSent, ""
}
