package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/usagecost"
)

// runCostsExport implements "costs export": chargeback rows per group as a table, JSON or CSV.
func runCostsExport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 0538d4592e13
	fs, tokenP, apiP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "costs export", "print the rows as JSON to stdout and nothing else", stderr)
	by := fs.String("by", usagecost.GroupProject, "group by app, project, tag, node or kind")
	period := fs.String("period", "mtd", "mtd, 30d or last_month")
	from := fs.String("from", "", "first day, YYYY-MM-DD (with --to)")
	to := fs.String("to", "", "last day, YYYY-MM-DD (with --from)")
	csvOut := fs.Bool("csv", false, "write CSV instead of a table")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	q := apiclient.CostExploreQuery{GroupBy: *by, Granularity: "daily", Period: *period}
	if *from != "" || *to != "" {
		q.Period, q.From, q.To = "", *from, *to
	}
	res, err := client.ExportCosts(context.Background(), q)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("export costs: %w", err))
	}
	if *csvOut {
		if err := usagecost.WriteExportCSV(stdout, res.Rows); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return exitOK
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(w, "GROUP\tNAME\tTOTAL\tPREVIOUS\tCURRENCY")
		for _, r := range res.Rows {
			_, _ = fmt.Fprintf(w, "%s\t%s\t%.2f\t%.2f\t%s\n", r.Group, r.Label, r.Total, r.Previous, r.Currency)
		}
		_ = w.Flush()
	})
}
