package alerting

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
)

const digestWindow = 24 * time.Hour

// DigestSender is the slice of DeployDispatcher the digest needs.
type DigestSender interface {
	SendNotice(ctx context.Context, c NotificationChannel, text string) error
}

// DigestRunner sends each opted-in principal one summary of the last day's inbox.
type DigestRunner struct {
	DB     *DB
	Sender DigestSender
	// CanSee returns what a principal may read now; nil shows everything. An error skips that digest.
	CanSee func(ctx context.Context, principal string) (func(HistoryEntry) bool, error)
	Logger *slog.Logger
	Now    func() time.Time
	// DashboardURL returns the public base URL, empty when none is configured.
	DashboardURL func(ctx context.Context) string
}

// FormatDigest renders items as a short plain-text summary, or "" when there is nothing to say.
// base is the public dashboard URL; empty leaves the link out.
func FormatDigest(items []InboxItem, base string) string {
	return formatDigest(items, base, "")
}

// formatDigest takes "+" as more when the counts are only a lower bound.
func formatDigest(items []InboxItem, base, more string) string {
	if len(items) == 0 {
		return ""
	}
	var crit, warn, info, unread int
	for _, it := range items {
		switch it.Severity {
		case SeverityCritical:
			crit++
		case SeverityInfo:
			info++
		default:
			warn++
		}
		if !it.Read {
			unread++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Daily alert digest: %d%s events (%d critical, %d warning, %d info), %d unread.", len(items), more, crit, warn, info, unread)
	shown := items
	if len(shown) > 10 {
		shown = shown[:10]
	}
	for _, it := range shown {
		target := it.App
		if target == "" {
			target = it.Node
		}
		fmt.Fprintf(&b, "\n- %s UTC %s %s %s", it.At.UTC().Format("15:04"), it.Severity, it.Event, strings.TrimSpace(it.RuleName+" "+target))
	}
	if len(items) > len(shown) {
		fmt.Fprintf(&b, "\n...and %d%s more in the inbox.", len(items)-len(shown), more)
	}
	if base = strings.TrimRight(strings.TrimSpace(base), "/"); base != "" {
		b.WriteString("\nOpen: " + base + "/inbox")
	}
	return b.String()
}

// RunOnce sends every due digest and returns how many went out. A principal with an empty day is marked sent without a message.
func (r *DigestRunner) RunOnce(ctx context.Context) (int, error) {
	now := time.Now()
	if r.Now != nil {
		now = r.Now()
	}
	due, err := r.DB.DigestDue(ctx, now)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, p := range due {
		f := InboxFilter{Limit: inboxMaxLimit}
		if r.CanSee != nil {
			if f.CanSee, err = r.CanSee(ctx, p.Principal); err != nil {
				r.log().Error("alerting: digest visibility failed", slog.String("principal", p.Principal), slog.String("error", err.Error()))
				continue
			}
		}
		items, err := r.DB.ListInbox(ctx, p.Principal, f)
		if err != nil {
			r.log().Error("alerting: digest list failed", slog.String("principal", p.Principal), slog.String("error", err.Error()))
			continue
		}
		rows := 0
		for _, it := range items {
			rows += 1 + it.Repeats
		}
		// A full page whose oldest row is still in the window may have left events out.
		more := ""
		if rows >= inboxMaxLimit && now.Sub(items[len(items)-1].Oldest.At) <= digestWindow {
			more = "+"
		}
		recent := items[:0]
		for _, it := range items {
			if now.Sub(it.At) <= digestWindow {
				recent = append(recent, it)
			}
		}
		base := ""
		if r.DashboardURL != nil {
			base = r.DashboardURL(ctx)
		}
		if text := formatDigest(recent, base, more); text != "" {
			ch, err := r.DB.GetNotificationChannel(ctx, p.DigestChannelID)
			if err != nil {
				r.log().Error("alerting: digest channel missing", slog.String("principal", p.Principal), slog.String("error", err.Error()))
				continue
			}
			if err := r.Sender.SendNotice(WithPushAudience(ctx, PushAudience{UserID: strings.TrimPrefix(p.Principal, "user:")}), *ch, text); err != nil {
				if errors.Is(err, ErrNoticeSkipped) {
					continue
				}
				r.log().Error("alerting: digest send failed", slog.String("principal", p.Principal), slog.String("error", err.Error()))
				continue
			}
			sent++
		}
		if err := r.DB.MarkDigestSent(ctx, p.Principal, now); err != nil {
			return sent, err
		}
	}
	return sent, nil
}

// Run checks for due digests every interval until ctx is done.
func (r *DigestRunner) Run(ctx context.Context, interval time.Duration) error {
	loop := footprint.Track("inbox digest", interval)
	defer loop.Active()()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			if _, err := r.RunOnce(ctx); err != nil {
				r.log().Error("alerting: digest run failed", slog.String("error", err.Error()))
			}
		}
	}
}

func (r *DigestRunner) log() *slog.Logger { return cmp.Or(r.Logger, slog.Default()) }
