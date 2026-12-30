package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAlertsRoutes(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: d329cbdd6e27
	return dispatchSub(prog, "alerts routes", alertsRoutesUsage, alertRouteCommands(), args, stdout, stderr, lookupEnv)
}

func alertsRoutesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s alerts routes list
  %[1]s alerts routes create --name NAME --channel ID [--app NAME | --project ID | --team ID] [--severity S] [--kind K] [--position N] [--continue] [--default]
  %[1]s alerts routes update <route-id> [any create flag] [--enabled=BOOL]
  %[1]s alerts routes delete <route-id>
  %[1]s alerts routes preview [--app NAME] [--severity S] [--kind K] [--rule-channel ID]

Routes send matching alerts to extra channels. They are checked by position and
the first match wins unless it has --continue. The --default route applies only
when an alert would otherwise reach no channel. update changes only the flags
you pass. preview sends nothing.
`, prog)
}

func alertRouteCommands() map[string]apiCmd {
	create := apiclient.AlertRoute{Enabled: true}
	var app, severity, kind, ruleChannel string
	var prog string
	var edit apiclient.AlertRoute
	var editFlags *flag.FlagSet
	return map[string]apiCmd{
		"list": {label: "alerts routes list", usage: alertsRoutesUsage,
			// The flag set is named "<prog> <label>", the only place run can learn the program name.
			setup: func(fs *flag.FlagSet) { prog = strings.TrimSuffix(fs.Name(), " alerts routes list") },
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				list, err := c.ListAlertRoutes(ctx)
				return list, func(w io.Writer) { printAlertRoutes(w, prog, list) }, err
			}},
		"create": {label: "alerts routes create", usage: alertsRoutesUsage,
			setup: func(fs *flag.FlagSet) {
				prog = strings.TrimSuffix(fs.Name(), " alerts routes create")
				alertRouteFlags(fs, &create, 100)
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.CreateAlertRoute(ctx, create)
				return out, func(w io.Writer) { printAlertRoutes(w, prog, []apiclient.AlertRoute{out}) }, err
			}},
		"update": {label: "alerts routes update", usage: alertsRoutesUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				prog, editFlags = strings.TrimSuffix(fs.Name(), " alerts routes update"), fs
				alertRouteFlags(fs, &edit, 0)
				fs.BoolVar(&edit.Enabled, "enabled", true, "false keeps the route but stops it matching")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := updateAlertRoute(ctx, c, pos[0], edit, editFlags)
				if err != nil {
					return nil, nil, err
				}
				words := []string{"alerts", "routes", "preview"}
				if out.App != "" {
					words = append(words, "--app", out.App)
				}
				next := nextCommand(prog, words...)
				return withNext{out, next}, func(w io.Writer) {
					printAlertRoutes(w, prog, []apiclient.AlertRoute{out})
					printNext(w, next)
				}, nil
			}},
		"delete": {label: "alerts routes delete", usage: alertsRoutesUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				err := c.DeleteAlertRoute(ctx, pos[0])
				return map[string]string{"deleted": pos[0]}, func(w io.Writer) { _, _ = fmt.Fprintln(w, "deleted", pos[0]) }, err
			}},
		"preview": {label: "alerts routes preview", usage: alertsRoutesUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&app, "app", "", "app the alert is about; empty previews a platform alert")
				fs.StringVar(&severity, "severity", "", "info, warning or critical")
				fs.StringVar(&kind, "kind", "", "rule kind")
				fs.StringVar(&ruleChannel, "rule-channel", "", "the rule's own channel ID, if it has one")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				p, err := c.PreviewAlertRoutes(ctx, app, severity, kind, ruleChannel)
				return p, func(w io.Writer) { printAlertRoutePreview(w, p) }, err
			}},
	}
}

func alertRouteFlags(fs *flag.FlagSet, r *apiclient.AlertRoute, position int) {
	fs.StringVar(&r.Name, "name", "", "route name")
	fs.StringVar(&r.ChannelID, "channel", "", "notification channel ID")
	fs.StringVar(&r.App, "app", "", "only this app")
	fs.StringVar(&r.ProjectID, "project", "", "only this project")
	fs.StringVar(&r.TeamID, "team", "", "only this team")
	fs.StringVar(&r.Severity, "severity", "", "info, warning or critical")
	fs.StringVar(&r.Kind, "kind", "", "only this rule kind")
	fs.IntVar(&r.Position, "position", position, "evaluation order, lowest first")
	fs.BoolVar(&r.Continue, "continue", false, "let later routes match too")
	fs.BoolVar(&r.Default, "default", false, "catch alerts that would reach no channel")
}

// updateAlertRoute applies only the flags that were passed, because the PUT
// replaces the whole route.
func updateAlertRoute(ctx context.Context, c *Client, id string, edit apiclient.AlertRoute, fs *flag.FlagSet) (apiclient.AlertRoute, error) {
	var none apiclient.AlertRoute
	list, err := c.ListAlertRoutes(ctx)
	if err != nil {
		return none, err
	}
	for _, r := range list {
		if r.ID != id {
			continue
		}
		changed := false
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "name":
				r.Name = edit.Name
			case "channel":
				r.ChannelID = edit.ChannelID
			case "app":
				r.App = edit.App
			case "project":
				r.ProjectID = edit.ProjectID
			case "team":
				r.TeamID = edit.TeamID
			case "severity":
				r.Severity = edit.Severity
			case "kind":
				r.Kind = edit.Kind
			case "position":
				r.Position = edit.Position
			case "continue":
				r.Continue = edit.Continue
			case "default":
				r.Default = edit.Default
			case "enabled":
				r.Enabled = edit.Enabled
			default:
				return
			}
			changed = true
		})
		if !changed {
			return none, newValidationError("nothing to change: pass at least one of the create flags or --enabled")
		}
		return c.UpdateAlertRoute(ctx, id, r)
	}
	return none, newValidationError("alert route %q not found", id)
}

func printAlertRoutes(out io.Writer, prog string, list []apiclient.AlertRoute) {
	if len(list) == 0 {
		_, _ = fmt.Fprintf(out, "no alert routes\ncreate one: %s alerts routes create --name NAME --channel ID\n", prog)
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tPOS\tNAME\tAPP\tPROJECT\tTEAM\tSEVERITY\tKIND\tCHANNEL\tDEFAULT\tENABLED")
	for _, r := range list {
		_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%t\t%t\n", r.ID, r.Position, r.Name, r.App, r.ProjectID, r.TeamID, r.Severity, r.Kind, r.ChannelID, r.Default, r.Enabled)
	}
	_ = tw.Flush()
}

func printAlertRoutePreview(out io.Writer, p apiclient.AlertRoutePreview) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SENDS\tROUTE\tCHANNEL\tREASON")
	for _, e := range p.Deliver {
		_, _ = fmt.Fprintf(tw, "yes\t%s\t%s\t%s\n", e.RouteName, e.ChannelName, e.Reason)
	}
	for _, e := range p.Skipped {
		_, _ = fmt.Fprintf(tw, "no\t%s\t%s\t%s\n", e.RouteName, e.ChannelID, e.Reason)
	}
	_ = tw.Flush()
	if p.InboxOnly {
		_, _ = fmt.Fprintln(out, "no channel receives this alert: it only appears in the inbox and history")
	}
}
