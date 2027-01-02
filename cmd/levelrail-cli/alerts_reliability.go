package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func alertsReliabilityUsage(prog string) string {
	// ref: df7e7004b6c9
	return fmt.Sprintf(`Usage:
  %[1]s alerts reliability [--days N] [--json]

Shows, for each app you can read, uptime, deploy success, crash restarts,
alerts fired and restore proofs over the last N days (1 to 90, default 30).
"-" means there is nothing to measure.
`, prog)
}

func alertsReliabilityCommand() apiCmd {
	var days int
	return apiCmd{
		label: "alerts reliability",
		usage: alertsReliabilityUsage,
		setup: func(fs *flag.FlagSet) {
			fs.IntVar(&days, "days", 0, "days to cover (default 30)")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			rep, err := c.ReliabilityReport(ctx, days)
			return rep, func(w io.Writer) { printReliabilityReport(w, rep) }, err
		},
	}
}

func printReliabilityReport(out io.Writer, rep apiclient.ReliabilityReport) {
	if len(rep.Apps) == 0 {
		_, _ = fmt.Fprintln(out, "no apps")
		return
	}
	percent := func(p *float64) string {
		if p == nil {
			return "-"
		}
		return fmt.Sprintf("%.2f%%", *p)
	}
	_, _ = fmt.Fprintf(out, "%s to %s\n", rep.From, rep.To)
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "APP\tUPTIME\tDEPLOYS\tSUCCESS\tRESTARTS\tALERTS\tRESTORE")
	for _, a := range rep.Apps {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%d\t%d\t%s\n",
			a.Name, percent(a.Uptime), a.Deploys, percent(a.DeploySuccess), a.Restarts, a.Alerts, a.RestoreState)
	}
	_ = tw.Flush()
}
