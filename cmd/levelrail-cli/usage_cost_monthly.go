package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
)

// runUsageCost dispatches "usage cost <verb>".
func runUsageCost(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 770162ae3b86
	if len(args) == 0 || args[0] != "monthly" {
		_, _ = fmt.Fprint(stderr, usageCostUsage(prog))
		return exitUsage
	}
	fs, tokenP, apiP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "usage cost monthly", "print the report as JSON to stdout and nothing else", stderr)
	month := fs.String("month", "", "calendar month YYYY-MM (default: last full month)")
	csv := fs.Bool("csv", false, "print the report as CSV")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenP, apiP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if *csv {
		data, err := client.DownloadCostMonthlyCSV(context.Background(), *month)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("download monthly costs: %w", err))
		}
		_, _ = stdout.Write(data)
		return exitOK
	}
	rep, err := client.GetCostMonthly(context.Background(), *month)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get monthly costs: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, rep, func() {
		_, _ = fmt.Fprintf(stdout, "Month: %s, total %s\n", rep.Month, formatMoney(rep.Total, rep.Currency))
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "PROJECT\tRESOURCE\tCOST")
		for _, p := range rep.Projects {
			_, _ = fmt.Fprintf(tw, "%s\t\t%s\n", p.Project, formatMoney(p.Total, rep.Currency))
			for _, a := range p.Apps {
				_, _ = fmt.Fprintf(tw, "\t%s:%s\t%s\n", a.Kind, a.Name, formatMoney(a.Total, rep.Currency))
			}
		}
		_ = tw.Flush()
	})
}
