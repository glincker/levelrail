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

func logRulesUsage(prog string) string {
	// ref: 3c41559cc729
	return fmt.Sprintf(`Usage:
  %[1]s alerts log-rules list
  %[1]s alerts log-rules create --name N (--count N | --per-minute R) [match flags] [scope flags]
  %[1]s alerts log-rules preview (--count N | --per-minute R) [match flags] [scope flags]
  %[1]s alerts log-rules delete <id>

Match: --phrase, --regex, --level, --field (repeatable), --window 5m.
Scope: --source app,node,hub,syslog (default app), --app, --project <id>, --tag,
--server, --device (each repeatable). Root only.
`, prog)
}

type logRuleFlags struct {
	name, query, regex, level, source, project, tag, channel, severity string
	count                                                              int
	perMinute                                                          float64
	window, cooldown                                                   time.Duration
	fields, apps, servers, devices                                     stringList
}

func (f *logRuleFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&f.name, "name", "", "rule name")
	fs.StringVar(&f.query, "phrase", "", "full text phrase")
	fs.StringVar(&f.regex, "regex", "", "RE2 pattern on the message")
	fs.StringVar(&f.level, "level", "", "minimum level")
	fs.Var(&f.fields, "field", "structured field filter, repeatable")
	fs.StringVar(&f.source, "source", "app", "comma separated: app, node, hub, syslog")
	fs.Var(&f.apps, "app", "only this app, repeatable")
	fs.StringVar(&f.project, "project", "", "only apps of this project id")
	fs.StringVar(&f.tag, "tag", "", "only apps with this tag")
	fs.Var(&f.servers, "server", "only this server, repeatable")
	fs.Var(&f.devices, "device", "only this syslog sender address, repeatable")
	fs.IntVar(&f.count, "count", 0, "fire when this many lines match inside the window")
	fs.Float64Var(&f.perMinute, "per-minute", 0, "fire when matching lines per minute reach this rate")
	fs.DurationVar(&f.window, "window", 5*time.Minute, "look-back window")
	fs.DurationVar(&f.cooldown, "cooldown", 0, "suppress re-firing for this long")
	fs.StringVar(&f.channel, "channel", "", "notification channel id or name")
	fs.StringVar(&f.severity, "severity", "", "info, warning or critical")
}

func (f *logRuleFlags) request() (apiclient.CreateAlertRuleRequest, error) {
	if (f.count > 0) == (f.perMinute > 0) {
		return apiclient.CreateAlertRuleRequest{}, newValidationError("give exactly one of --count and --per-minute")
	}
	if f.window <= 0 || f.cooldown < 0 {
		return apiclient.CreateAlertRuleRequest{}, newValidationError("--window must be positive and --cooldown not negative")
	}
	cfg := &apiclient.AlertLogRule{
		Query: f.query, Regex: f.regex, Level: f.level, Fields: f.fields,
		Sources:         splitAppList(f.source),
		WindowSeconds:   int(f.window / time.Second),
		CooldownSeconds: int(f.cooldown / time.Second),
	}
	if len(f.apps)+len(f.servers)+len(f.devices) > 0 || f.project != "" || f.tag != "" {
		cfg.Selector = &apiclient.AlertLogSelector{Apps: f.apps, Project: f.project, Tag: f.tag, Servers: f.servers, Devices: f.devices}
	}
	kind := "log_pattern"
	if f.perMinute > 0 {
		kind, cfg.PerMinute = "log_level_rate", f.perMinute
	} else {
		cfg.Count = f.count
	}
	return apiclient.CreateAlertRuleRequest{Name: f.name, Kind: kind, LogRule: cfg, ChannelID: f.channel, Severity: f.severity, Enabled: true}, nil
}

func logRuleCommands() map[string]apiCmd {
	var create, preview logRuleFlags
	return map[string]apiCmd{
		"list": {
			label: "alerts log-rules list",
			usage: logRulesUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				rules, err := c.ListLogAlerts(ctx)
				return rules, func(w io.Writer) {
					for _, r := range rules {
						sources := ""
						if r.LogRule != nil {
							sources = strings.Join(r.LogRule.Sources, ",")
						}
						_, _ = fmt.Fprintf(w, "%s  %s  %s  %s  firing=%t\n", r.ID, r.Name, r.Kind, sources, r.Firing)
					}
				}, err
			},
		},
		"create": {
			label: "alerts log-rules create",
			usage: logRulesUsage,
			setup: create.register,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				if create.name == "" {
					return nil, nil, newValidationError("--name is required")
				}
				req, err := create.request()
				if err != nil {
					return nil, nil, err
				}
				rule, err := c.CreateLogAlert(ctx, req)
				return rule, func(w io.Writer) { _, _ = fmt.Fprintf(w, "created %s rule %s (%s)\n", rule.Kind, rule.Name, rule.ID) }, err
			},
		},
		"preview": {
			label: "alerts log-rules preview",
			usage: logRulesUsage,
			setup: preview.register,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				req, err := preview.request()
				if err != nil {
					return nil, nil, err
				}
				out, err := c.PreviewLogAlert(ctx, req)
				return out, func(w io.Writer) {
					_, _ = fmt.Fprintf(w, "%d matching lines, would have fired %d times since %s\n", out.Matched, out.Fires, out.From.Format(time.RFC3339))
					for _, s := range out.Sources {
						_, _ = fmt.Fprintf(w, "  %s: %d of %d lines\n", s.Source, s.Matched, s.Lines)
					}
					if len(out.Silent) > 0 {
						_, _ = fmt.Fprintf(w, "no lines from: %s\n", strings.Join(out.Silent, ", "))
					}
					if out.Partial {
						_, _ = fmt.Fprintln(w, "partial: not every line or source was read")
					}
				}, err
			},
		},
		"delete": {
			label: "alerts log-rules delete",
			usage: logRulesUsage,
			args:  1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				err := c.DeleteLogAlert(ctx, pos[0])
				return map[string]string{"deleted": pos[0]}, func(w io.Writer) { _, _ = fmt.Fprintf(w, "deleted %s\n", pos[0]) }, err
			},
		},
	}
}
