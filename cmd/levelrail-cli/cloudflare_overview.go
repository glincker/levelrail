package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runCloudflareOverview(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 235bb7f3b9e3
	return runAPICmd(prog, cloudflareOverviewCommand(), args, stdout, stderr, lookupEnv)
}

func cloudflareOverviewUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare overview

Shows connection health, open drift by kind, protection posture, expiring certificates and the latest activity.
Sections you may not see are empty.
`, prog)
}

func cloudflareOverviewCommand() apiCmd {
	return apiCmd{label: "cloudflare overview", usage: cloudflareOverviewUsage,
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			out, err := c.GetCloudflareOverview(ctx)
			return out, func(w io.Writer) { printCloudflareOverview(w, out) }, err
		}}
}

func printCloudflareOverview(w io.Writer, o apiclient.CloudflareOverview) {
	_, _ = fmt.Fprintf(w, "health %s, token valid %t, last sync %s\n", o.Health.Status, o.Health.Token.Valid, orDash(derefString(o.Health.LastSyncAt)))
	_, _ = fmt.Fprintf(w, "drift %d (dns %d, tunnel %d, access %d)\n", o.Drift.Total, o.Drift.ByKind.DNS, o.Drift.ByKind.Tunnel, o.Drift.ByKind.Access)
	_, _ = fmt.Fprintf(w, "protect %s, apps open %d, protected %d\n", o.Protect.Posture, o.Protect.AppsOpen, o.Protect.AppsProtected)
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintf(tw, "CERTS EXPIRING WITHIN %d DAYS\tKIND\tEXPIRES\n", o.Certs.WarnDays)
	for _, c := range o.Certs.Expiring {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", c.Hostname, c.Kind, c.ExpiresAt)
	}
	_, _ = fmt.Fprintln(tw, "AT\tBY\tACTION\tTARGET\tRESULT")
	for _, a := range o.Activity {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", a.At, orDash(a.By), a.Action, a.Target, a.Result)
	}
	_ = tw.Flush()
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
