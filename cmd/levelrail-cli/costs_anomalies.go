package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runCostsAnomalies implements "costs anomalies": days whose cost jumped over the trailing baseline.
func runCostsAnomalies(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 28205896c0a5
	fs, tokenP, apiP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "costs anomalies", "print the anomalies as JSON to stdout and nothing else", stderr)
	days := fs.Int("days", 1, "how many recent days to check, 1 to 30")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.ListCostAnomalies(context.Background(), *days)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list cost anomalies: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printCostAnomalies(stdout, res) })
}

func printCostAnomalies(out io.Writer, res apiclient.CostAnomalies) {
	if len(res.Anomalies) == 0 {
		_, _ = fmt.Fprintf(out, "no cost anomalies in the last %d day(s) (alert at %.1fx the %d day median, minimum %s)\n", res.Days, res.Multiplier, res.BaselineDays, formatMoney(res.MinAmount, res.Currency))
		return
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "DAY\tAPP\tTODAY\tUSUAL\tRATIO\tTOP DRIVER")
	for _, a := range res.Anomalies {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%.1fx\t%s (+%.2f)\n", a.Day, a.Key, formatMoney(a.Today, res.Currency), formatMoney(a.Baseline, res.Currency), a.Ratio, a.Driver, a.DriverDelta)
	}
	_ = w.Flush()
}
