package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesTransfer implements "nodes transfer".
func runNodesTransfer(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: e2373570abb0
	const label = "nodes transfer"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	allowance := fs.Int64("allowance-gb", -1, "set the monthly allowance in GB, 0 removes it")
	billingDay := fs.Int("billing-day", 1, "day of month the allowance resets, 1 to 28")
	direction := fs.String("direction", "outbound", "what the provider counts: outbound or total")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s nodes transfer <node-id> [flags]\n\nShows the bytes moved this billing period and sets the monthly allowance.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	if len(args) == 0 || args[0] == "" || args[0][0] == '-' {
		fs.Usage()
		return exitUsage
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res apiclient.NodeTransfer
	var err error
	if *allowance >= 0 {
		res, err = client.SetNodeTransfer(ctx, args[0], apiclient.NodeTransferPlan{AllowanceGB: *allowance, BillingDay: *billingDay, Direction: *direction})
	} else {
		res, err = client.GetNodeTransfer(ctx, args[0])
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		_, _ = fmt.Fprintf(stdout, "period:    %s to %s\n", res.PeriodStart.Format("2006-01-02"), res.PeriodEnd.Format("2006-01-02"))
		if !res.Tracked {
			_, _ = fmt.Fprintln(stdout, "no network readings for this server yet")
			return
		}
		_, _ = fmt.Fprintf(stdout, "sent:      %s\nreceived:  %s\nused:      %s (%s)\n",
			formatRecommendationBytes(res.SentBytes), formatRecommendationBytes(res.ReceivedBytes), formatRecommendationBytes(res.UsedBytes), res.Direction)
		if res.ForecastBytes != nil {
			_, _ = fmt.Fprintf(stdout, "forecast:  %s\n", formatRecommendationBytes(*res.ForecastBytes))
		}
		if res.AllowanceGB > 0 {
			_, _ = fmt.Fprintf(stdout, "allowance: %d GB\n", res.AllowanceGB)
		}
		if res.Warn {
			_, _ = fmt.Fprintln(stdout, "warning: near or forecast over the allowance")
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
