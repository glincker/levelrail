package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func alertsCoverageUsage(prog string) string {
	// ref: 9b8c77a47b93
	return fmt.Sprintf(`Usage:
  %[1]s alerts coverage [--json]

Shows, for each app and database, whether someone is told when it goes down,
crash loops, fails a deploy or a backup, or fills its disk. "covered" reaches
a channel, "silent" has a rule that tells nobody, "off" has no rule and "-"
does not apply. Enable with "apps alerts create", or for databases
"alerts defaults enable <id>" plus "alerts routes create".
`, prog)
}

func alertsCoverageCommand() apiCmd {
	return apiCmd{
		label: "alerts coverage",
		usage: alertsCoverageUsage,
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			cov, err := c.AlertCoverage(ctx)
			return cov, func(w io.Writer) { printAlertCoverage(w, cov) }, err
		},
	}
}

func printAlertCoverage(out io.Writer, cov apiclient.AlertCoverage) {
	if len(cov.Rows) == 0 {
		_, _ = fmt.Fprintln(out, "no apps or databases")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintf(tw, "TYPE\tNAME\t%s\n", strings.ToUpper(strings.Join(cov.Failures, "\t")))
	for _, row := range cov.Rows {
		_, _ = fmt.Fprintf(tw, "%s\t%s", row.Type, row.Name)
		for _, cell := range row.Cells {
			state := cell.State
			if state == "na" {
				state = "-"
			}
			_, _ = fmt.Fprintf(tw, "\t%s", state)
		}
		_, _ = fmt.Fprintln(tw)
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintf(out, "%d silent, %d off\n", cov.Silent, cov.Off)
}
