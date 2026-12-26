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
  %[1]s alerts routes delete <route-id>
  %[1]s alerts routes preview [--app NAME] [--severity S] [--kind K] [--rule-channel ID]

Routes send matching alerts to extra channels. They are checked by position and
the first match wins unless it has --continue. The --default route applies only
when an alert would otherwise reach no channel. preview sends nothing.
`, prog)
}

func alertRouteCommands() map[string]apiCmd {
	create := apiclient.AlertRoute{Enabled: true}
	var app, severity, kind, ruleChannel string
	var prog string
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
				fs.StringVar(&create.Name, "name", "", "route name")
				fs.StringVar(&create.ChannelID, "channel", "", "notification channel ID")
				fs.StringVar(&create.App, "app", "", "only this app")
				fs.StringVar(&create.ProjectID, "project", "", "only this project")
				fs.StringVar(&create.TeamID, "team", "", "only this team")
				fs.StringVar(&create.Severity, "severity", "", "info, warning or critical")
				fs.StringVar(&create.Kind, "kind", "", "only this rule kind")
				fs.IntVar(&create.Position, "position", 100, "evaluation order, lowest first")
				fs.BoolVar(&create.Continue, "continue", false, "let later routes match too")
				fs.BoolVar(&create.Default, "default", false, "catch alerts that would reach no channel")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.CreateAlertRoute(ctx, create)
				return out, func(w io.Writer) { printAlertRoutes(w, prog, []apiclient.AlertRoute{out}) }, err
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

func printAlertRoutes(out io.Writer, prog string, list []apiclient.AlertRoute) {
	if len(list) == 0 {
		_, _ = fmt.Fprintf(out, "no alert routes\ncreate one: %s alerts routes create --name NAME --channel ID\n", prog)
		return
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tPOS\tNAME\tAPP\tPROJECT\tTEAM\tSEVERITY\tKIND\tCHANNEL\tDEFAULT\tENABLED")
	for _, r := range list {
		_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%t\t%t\n", r.ID, r.Position, r.Name, r.App, r.ProjectID, r.TeamID, r.Severity, r.Kind, r.ChannelID, r.Default, r.Enabled)
	}
	_ = tw.Flush()
}

func printAlertRoutePreview(out io.Writer, p apiclient.AlertRoutePreview) {
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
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
