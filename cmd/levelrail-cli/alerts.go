package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAlerts dispatches the top-level "alerts" tree: silences,
// maintenance windows and history. Per-app rules stay under "apps alerts".
func runAlerts(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 {
		switch args[0] {
		case "silences":
			return dispatchSub(prog, "alerts silences", alertsSilencesUsage, silenceCommands(), args[1:], stdout, stderr, lookupEnv)
		case "silence":
			return runAPICmd(prog, quickSilenceCommand(), args[1:], stdout, stderr, lookupEnv)
		case "test":
			return runAPICmd(prog, testAlertCommand(), args[1:], stdout, stderr, lookupEnv)
		case "maintenance":
			return dispatchSub(prog, "alerts maintenance", alertsMaintenanceUsage, maintenanceCommands(), args[1:], stdout, stderr, lookupEnv)
		case "history":
			return runAPICmd(prog, historyCommand(), args[1:], stdout, stderr, lookupEnv)
		case "explain":
			return runAPICmd(prog, explainCommand(), args[1:], stdout, stderr, lookupEnv)
		case "committer":
			return runAlertsCommitter(prog, args[1:], stdout, stderr, lookupEnv)
		case "inbox":
			return runAlertsInbox(prog, args[1:], stdout, stderr, lookupEnv)
		case "routes":
			return runAlertsRoutes(prog, args[1:], stdout, stderr, lookupEnv)
		case "coverage":
			return runAPICmd(prog, alertsCoverageCommand(), args[1:], stdout, stderr, lookupEnv)
		case "reliability":
			return runAPICmd(prog, alertsReliabilityCommand(), args[1:], stdout, stderr, lookupEnv)
		case "defaults":
			return runAlertsDefaults(prog, args[1:], stdout, stderr, lookupEnv)
		case "tune":
			return runAPICmd(prog, tuneCommand(stderr), args[1:], stdout, stderr, lookupEnv)
		case "backtest":
			return runAPICmd(prog, backtestCommand(), args[1:], stdout, stderr, lookupEnv)
		case "log-rules":
			return dispatchSub(prog, "alerts log-rules", logRulesUsage, logRuleCommands(), args[1:], stdout, stderr, lookupEnv)
		case "digest":
			return runAlertsDigest(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	return dispatchSub(prog, "alerts", alertsUsage, map[string]apiCmd{}, args, stdout, stderr, lookupEnv)
}

func alertsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s alerts silences list|create|delete|extend      mute matching alerts for a while
  %[1]s alerts silence <app> <rule-id> [--for 1h]      silence one rule (quick action)
  %[1]s alerts test <app> <rule-id>                    send one test message through the rule's channel now
  %[1]s alerts committer <app> [--on|--off]            mail the pusher when their deploy fails
  %[1]s alerts maintenance list|create|update|delete   recurring silences (cron + duration + timezone)
  %[1]s alerts history [flags]                         firings and what happened to each notification
  %[1]s alerts explain <deploy-id>                     why a deploy failed, from its timeline (rule-based)
  %[1]s alerts inbox list|count|read|prefs             your alert inbox, read state, routing and daily digest

  %[1]s alerts routes list|create|delete|preview        send matching alerts to extra channels
  %[1]s alerts defaults show|list|enable|disable|reset   the alerts seeded on first boot, and their master switch
  %[1]s alerts coverage                                  who is told when each app or database fails
  %[1]s alerts reliability [--days N]                    uptime, deploys, restarts, alerts and restores per app
  %[1]s alerts digest preview|schedule                   the weekly summary mail
  %[1]s alerts log-rules list|create|preview|delete      log rules over apps, servers, hub and syslog (root)
  %[1]s alerts tune [--days N] [--app NAME] [--apply]    rules that are noisy, muted, silent or without a channel, and a better limit
  %[1]s alerts backtest <app> <rule-id> --threshold X    how often a rule would have fired with another limit

Alert rules themselves live under "%[1]s apps alerts".
Run "%[1]s alerts <subcommand> -h" for its flags.
`, prog)
}

func alertsSilencesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s alerts silences list [--all]
  %[1]s alerts silences create --for DURATION [--rule ID] [--app NAME] [--node NAME] [--kind KIND] [--severity S] [--metric M] [--label k=v] [--reason TEXT]
  %[1]s alerts silences create --dry-run [filters]     count the rules it would cover, save nothing
  %[1]s alerts silences delete <id>
  %[1]s alerts silences extend <id> --for DURATION

A silence keeps matching alerts evaluating and recorded in history but
stops them notifying. Every filter given must match (AND); repeat a
flag to accept any of several values. "delete" ends a silence now and
keeps it in history ("list --all"). "extend" creates a silence with the same
filters and reason that ends that much later, then ends the old one. Silences
owned by maintenance cannot be extended.

You can silence alerts of apps you can change. A silence without --app or
--rule reaches every app, so it needs the root ability.
`, prog)
}

func alertsMaintenanceUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s alerts maintenance list
  %[1]s alerts maintenance create --name NAME --cron "0 3 * * 0" --duration 2h [--tz Europe/Berlin] [--scope all|app|node] [--target NAME]...
  %[1]s alerts maintenance update <id> (same flags as create, plus --disabled)
  %[1]s alerts maintenance delete <id>

--scope all and --scope node reach every app there, so they need the root ability.
`, prog)
}

func silenceCommands() map[string]apiCmd {
	return map[string]apiCmd{"list": silenceListCommand(), "create": silenceCreateCommand(), "delete": silenceDeleteCommand(), "extend": silenceExtendCommand()}
}

func silenceListCommand() apiCmd {
	var all bool
	return apiCmd{
		label: "alerts silences list",
		usage: alertsSilencesUsage,
		setup: func(fs *flag.FlagSet) { fs.BoolVar(&all, "all", false, "include expired silences") },
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			list, err := c.ListAlertSilences(ctx, all)
			return list, func(w io.Writer) { printSilences(w, list) }, err
		},
	}
}

func silenceCreateCommand() apiCmd {
	var (
		rules, apps, nodes, kinds, severities, labels, metrics stringList
		dur, reason                                            string
		dryRun                                                 bool
	)
	return apiCmd{
		label: "alerts silences create",
		usage: alertsSilencesUsage,
		setup: func(fs *flag.FlagSet) {
			fs.Var(&rules, "rule", "match this rule, by id or name (repeatable)")
			fs.Var(&apps, "app", "match alerts of this app (repeatable)")
			fs.Var(&nodes, "node", "match alerts of apps on this node, by name or ID (repeatable)")
			fs.Var(&kinds, "kind", "match this rule kind (repeatable)")
			fs.Var(&severities, "severity", "match info, warning or critical (repeatable)")
			fs.Var(&metrics, "metric", "match threshold rules on this metric (repeatable)")
			fs.Var(&labels, "label", "match a rule label, key=value (repeatable)")
			fs.StringVar(&dur, "for", "", "how long the silence lasts, e.g. 1h, 4h, 24h (required)")
			fs.StringVar(&reason, "reason", "", "why (shown in the dashboard)")
			fs.BoolVar(&dryRun, "dry-run", false, "show what would be covered and save nothing")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			if dur == "" && !dryRun {
				return nil, nil, newValidationError("--for is required, e.g. --for 1h")
			}
			lm, err := labelMap(labels)
			if err != nil {
				return nil, nil, err
			}
			ids, err := resolveRefValues(ctx, c, refAlertRule(apps), "rule", rules, os.Stderr)
			if err != nil {
				return nil, nil, err
			}
			m := apiclient.SilenceMatchers{RuleIDs: ids, Apps: apps, Nodes: nodes, Kinds: kinds, Severities: severities, Labels: lm, Metrics: metrics}
			if dryRun {
				p, err := c.PreviewAlertSilence(ctx, m)
				return p, func(w io.Writer) { printSilencePreview(w, p, len(lm) > 0) }, err
			}
			s, err := c.CreateAlertSilence(ctx, apiclient.CreateSilenceRequest{Matchers: m, Duration: dur, Reason: reason})
			return s, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "silence %s active until %s\n", s.ID, s.EndsAt.Format(time.RFC3339))
			}, err
		},
	}
}

func printSilencePreview(w io.Writer, p apiclient.AlertSilencePreview, labelled bool) {
	_, _ = fmt.Fprintf(w, "covers %d alert rules, nothing was saved\n", p.Rules)
	if p.NeedsRoot {
		_, _ = fmt.Fprintln(w, "needs root: it reaches further than named apps or rules")
	}
	if !p.Allowed {
		_, _ = fmt.Fprintf(w, "you may not create it: %s\n", p.Reason)
	}
	if labelled {
		_, _ = fmt.Fprintln(w, "note: the count ignores --label, the real mute also requires the labels to match")
	}
}

func silenceDeleteCommand() apiCmd {
	return apiCmd{
		label: "alerts silences delete",
		usage: alertsSilencesUsage,
		args:  1,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			s, err := c.ExpireAlertSilence(ctx, pos[0])
			return s, func(w io.Writer) { _, _ = fmt.Fprintf(w, "silence %s expired\n", s.ID) }, err
		},
	}
}

func silenceExtendCommand() apiCmd {
	var dur string
	return apiCmd{
		label: "alerts silences extend",
		usage: alertsSilencesUsage,
		args:  1,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&dur, "for", "", "how much longer the silence lasts, e.g. 1h (required)")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			s, err := extendSilence(ctx, c, pos[0], dur)
			return s, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "silence %s replaced by %s, active until %s\n", pos[0], s.ID, s.EndsAt.Format(time.RFC3339))
			}, err
		},
	}
}

// extendSilence creates the replacement before ending the old one, so alerts stay muted in between.
func extendSilence(ctx context.Context, c *Client, id, dur string) (apiclient.SilenceResource, error) {
	var none apiclient.SilenceResource
	by, err := time.ParseDuration(dur)
	if err != nil || by <= 0 {
		return none, newValidationError("--for is required and must be a positive duration, e.g. --for 1h")
	}
	list, err := c.ListAlertSilences(ctx, false)
	if err != nil {
		return none, err
	}
	i := slices.IndexFunc(list, func(s apiclient.SilenceResource) bool { return s.ID == id })
	if i < 0 {
		return none, newValidationError("no running or scheduled silence %q", id)
	}
	old := list[i]
	if old.Source == "maintenance" || old.Source == "window" {
		return none, newValidationError("silence %s is owned by maintenance, change the maintenance instead", id)
	}
	if !old.CanChange {
		return none, newValidationError("you may not end silence %s, so it cannot be extended", id)
	}
	ends := old.EndsAt.Add(by)
	req := apiclient.CreateSilenceRequest{Matchers: old.Matchers, Reason: old.Reason, EndsAt: &ends}
	if old.StartsAt.After(time.Now()) {
		req.StartsAt = &old.StartsAt
	}
	s, err := c.CreateAlertSilence(ctx, req)
	if err != nil {
		return none, err
	}
	if _, err := c.ExpireAlertSilence(ctx, id); err != nil {
		return s, fmt.Errorf("silence %s was created but %s could not be ended, delete it yourself: %w", s.ID, id, err)
	}
	return s, nil
}

func quickSilenceCommand() apiCmd {
	var dur, reason string
	return apiCmd{
		label: "alerts silence",
		usage: alertsUsage,
		args:  2,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&dur, "for", "1h", "how long to silence the rule, e.g. 1h, 4h, 24h")
			fs.StringVar(&reason, "reason", "", "why")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			s, err := c.SilenceAlertRule(ctx, pos[0], pos[1], dur, reason)
			return s, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "rule %s silenced until %s (silence %s)\n", pos[1], s.EndsAt.Format(time.RFC3339), s.ID)
			}, err
		},
	}
}

func describeMatchers(m apiclient.SilenceMatchers) string {
	var parts []string
	add := func(name string, vals []string) {
		if len(vals) > 0 {
			parts = append(parts, name+"="+strings.Join(vals, "|"))
		}
	}
	add("rule", m.RuleIDs)
	add("app", m.Apps)
	add("node", m.Nodes)
	add("kind", m.Kinds)
	add("severity", m.Severities)
	add("metric", m.Metrics)
	for k, v := range m.Labels {
		parts = append(parts, k+"="+v)
	}
	return strings.Join(parts, " ")
}

// broadMark flags an entry that is not limited to named apps or rules.
func broadMark(broad bool) string {
	if broad {
		return " (broad)"
	}
	return ""
}

func printSilences(out io.Writer, list []apiclient.SilenceResource) {
	if len(list) == 0 {
		_, _ = fmt.Fprintln(out, "no silences")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tSTATUS\tMATCHES\tUNTIL\tBY\tREASON")
	for _, s := range list {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", s.ID, s.Status, describeMatchers(s.Matchers)+broadMark(s.Broad), s.EndsAt.Format(time.RFC3339), orDash(s.CreatedBy), orDash(flattenCell(s.Reason)))
	}
	_ = tw.Flush()
}
