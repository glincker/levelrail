package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const maintenanceStateEnded = "ended"

// maintenanceRange reads --start with --end or --duration.
func maintenanceRange(start, end string, duration time.Duration) (from, until time.Time, err error) {
	// ref: 8fe5d01c2321
	if from, err = time.Parse(time.RFC3339, start); err != nil {
		return from, until, newValidationError("--start must be RFC 3339, for example 2026-11-01T02:00:00Z")
	}
	if end != "" {
		if until, err = time.Parse(time.RFC3339, end); err != nil {
			return from, until, newValidationError("--end must be RFC 3339")
		}
		return from, until, nil
	}
	if duration <= 0 {
		return from, until, newValidationError("give --end or --duration")
	}
	return from, from.Add(duration), nil
}

// createMaintenance sends a key, so a retry after a lost answer finds the first window.
func createMaintenance(ctx context.Context, c *Client, lookupEnv func(string) (string, bool), req apiclient.ScheduledMaintenanceRequest) (apiclient.ScheduledMaintenanceResource, error) {
	key := idempotencyKey(lookupEnv, time.Now(), "maintenance create", req.Title, req.Message, req.Scope, req.Target,
		req.StartsAt.UTC().Format(time.RFC3339), req.EndsAt.UTC().Format(time.RFC3339),
		fmt.Sprint(req.Freeze, req.SilenceAlerts, req.AnnounceLeadMins))
	return c.CreateScheduledMaintenance(apiclient.WithIdempotencyKey(ctx, key), req)
}

func maintenanceStartCommand(lookupEnv func(string) (string, bool)) apiCmd {
	var (
		title, message, scope, target string
		length                        time.Duration
		freeze, silence               bool
	)
	return apiCmd{
		label: "maintenance start",
		usage: maintenanceUsage,
		setup: func(fs *flag.FlagSet) {
			fs.DurationVar(&length, "for", 0, "how long maintenance lasts from now (required)")
			fs.StringVar(&title, "title", "Maintenance", "window title")
			fs.StringVar(&message, "message", "", "details shown on the banner and status page")
			fs.StringVar(&scope, "scope", "all", "all, project or app")
			fs.StringVar(&target, "target", "", "project id or app name, for --scope project or app")
			fs.BoolVar(&freeze, "freeze", false, "hold automatic deploys during the window")
			fs.BoolVar(&silence, "silence-alerts", false, "mute down, domain, certificate, request, crash loop and monitor alerts during the window")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			if length <= 0 {
				return nil, nil, newValidationError("--for must be a positive duration such as 1h")
			}
			// A whole minute start keeps a repeat of the same command on the same idempotency key.
			from := time.Now().UTC().Truncate(time.Minute)
			w, err := createMaintenance(ctx, c, lookupEnv, apiclient.ScheduledMaintenanceRequest{
				Title: title, Message: message, Scope: scope, Target: target, StartsAt: from, EndsAt: from.Add(length),
				Freeze: freeze, SilenceAlerts: silence,
			})
			return w, func(out io.Writer) {
				_, _ = fmt.Fprintf(out, "maintenance window %s is running until %s\n", sanitizeServerText(w.ID), w.EndsAt.Format(time.RFC3339))
			}, err
		},
	}
}

func maintenancePlanCommand() apiCmd {
	var (
		scope, target, start, end string
		duration                  time.Duration
	)
	return apiCmd{
		label: "maintenance plan",
		usage: maintenanceUsage,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&scope, "scope", "all", "all, project or app")
			fs.StringVar(&target, "target", "", "project id or app name, for --scope project or app")
			fs.StringVar(&start, "start", "", "start time, RFC 3339 (required)")
			fs.StringVar(&end, "end", "", "end time, RFC 3339")
			fs.DurationVar(&duration, "duration", 0, "length of the window, instead of --end")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			from, until, err := maintenanceRange(start, end, duration)
			if err != nil {
				return nil, nil, err
			}
			plan, err := c.PlanScheduledMaintenance(ctx, apiclient.MaintenancePlanRequest{Scope: scope, Target: target, StartsAt: from, EndsAt: until})
			return plan, func(out io.Writer) { printMaintenancePlan(out, plan) }, err
		},
	}
}

func maintenanceExtendCommand() apiCmd {
	var (
		by     time.Duration
		notify bool
	)
	return apiCmd{
		label: "maintenance extend",
		usage: maintenanceUsage,
		args:  1,
		setup: func(fs *flag.FlagSet) {
			fs.DurationVar(&by, "by", 0, "how much later the window ends (required)")
			fs.BoolVar(&notify, "notify", false, "tell the notification channels about the new end")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if by <= 0 {
				return nil, nil, newValidationError("--by must be a positive duration such as 30m")
			}
			list, err := c.ListScheduledMaintenance(ctx)
			if err != nil {
				return nil, nil, err
			}
			var current *apiclient.ScheduledMaintenanceResource
			for i := range list {
				if list[i].ID == pos[0] {
					current = &list[i]
				}
			}
			if current == nil || current.State == maintenanceStateEnded {
				return nil, nil, newValidationError("no running or upcoming maintenance window %q, see \"maintenance list\"", pos[0])
			}
			// An absolute end is sent, so a lost answer cannot extend twice.
			until := current.EndsAt.Add(by)
			w, err := c.ChangeScheduledMaintenance(ctx, pos[0], apiclient.ChangeScheduledMaintenanceRequest{EndsAt: &until, Notify: notify})
			return w, func(out io.Writer) {
				_, _ = fmt.Fprintf(out, "maintenance window %s now ends %s\n", sanitizeServerText(w.ID), w.EndsAt.Format(time.RFC3339))
				if w.Freeze {
					_, _ = fmt.Fprintln(out, "automatic deploys stay held until then too")
				}
				if w.SilenceAlerts != nil && *w.SilenceAlerts {
					_, _ = fmt.Fprintln(out, "alerts stay muted until then too")
				}
				printMaintenanceNotice(out, w.Notice)
			}, err
		},
	}
}

func maintenanceEndCommand() apiCmd {
	var notify bool
	return apiCmd{
		label: "maintenance end",
		usage: maintenanceUsage,
		args:  1,
		setup: func(fs *flag.FlagSet) {
			fs.BoolVar(&notify, "notify", false, "tell the notification channels that maintenance is over")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			w, err := c.EndScheduledMaintenance(ctx, pos[0], notify)
			return w, func(out io.Writer) {
				_, _ = fmt.Fprintf(out, "maintenance window %s ended. Alerts that are still true notify again.\n", sanitizeServerText(w.ID))
				printMaintenanceNotice(out, w.Notice)
			}, err
		},
	}
}

func printMaintenanceNotice(out io.Writer, notice string) {
	switch notice {
	case "sent":
		_, _ = fmt.Fprintln(out, "notice sent")
	case "failed":
		_, _ = fmt.Fprintln(out, "the change is saved, but no notification channel took the notice")
	case "no_channels":
		_, _ = fmt.Fprintln(out, "no notification channel is enabled, so no notice was sent")
	}
}

func maintenanceAlertsCell(w apiclient.ScheduledMaintenanceResource) string {
	switch {
	case w.SilenceAlerts == nil:
		return "-"
	case *w.SilenceAlerts:
		return "quiet"
	default:
		return "on"
	}
}

func printMaintenancePlan(out io.Writer, p apiclient.MaintenancePlan) {
	groups := func(heading string, list []apiclient.MaintenanceKindGroup) {
		if len(list) == 0 {
			return
		}
		_, _ = fmt.Fprintln(out, heading)
		for _, g := range list {
			_, _ = fmt.Fprintf(out, "  %s: %s\n", sanitizeServerText(g.Group), sanitizeServerText(strings.Join(g.Kinds, ", ")))
		}
	}
	groups("Quiet with --silence-alerts:", p.Quiet)
	groups("Still fire, they watch the whole server (muted only with --scope all):", p.SharedFiring)
	groups("Always fire:", p.StillFiring)
	if !p.SilenceAllowed {
		_, _ = fmt.Fprintln(out, "You may not mute alerts for this target, or alerting is not set up.")
	}
	_, _ = fmt.Fprintf(out, "Apps covered: %d\n", len(p.Apps)+p.HiddenApps)
	for _, app := range p.Apps {
		_, _ = fmt.Fprintf(out, "  %s\n", sanitizeServerText(app))
	}
	if p.HiddenApps > 0 {
		_, _ = fmt.Fprintf(out, "  and %d you may not see\n", p.HiddenApps)
	}
	if len(p.Scheduled) == 0 {
		_, _ = fmt.Fprintln(out, "Nothing is scheduled inside the window.")
		return
	}
	_, _ = fmt.Fprintln(out, "Scheduled inside the window (these still run):")
	for _, e := range p.Scheduled {
		what := strings.TrimSpace(strings.Join(e.Targets, ", ") + " " + e.Label)
		_, _ = fmt.Fprintf(out, "  %s  %s  %s\n", e.At.Format(time.RFC3339), sanitizeServerText(e.Kind), sanitizeServerText(what))
		if e.Command != "" {
			_, _ = fmt.Fprintf(out, "      pause it: %s\n", sanitizeServerText(e.Command))
		}
	}
	if p.Truncated {
		_, _ = fmt.Fprintln(out, "Some schedules run more often than listed here.")
	}
}
