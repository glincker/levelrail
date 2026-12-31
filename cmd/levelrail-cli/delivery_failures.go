package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDeliveryFailures prints why deploys failed over a window.
func runDeliveryFailures(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, t, a, p, j, o, q := apiFlagSet(prog, "delivery-failures", "print the failure reasons as JSON to stdout and nothing else", stderr)
	app := fs.String("app", "", "only this app")
	project := fs.String("project", "", "only the apps of this project id")
	window := fs.String("window", "", "how far back to look, for example 7d or 90d (default 30d)")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s delivery-failures [--app <name> | --project <id>] [--window 30d] [flags]\n\nWhy deploys failed, over the apps you can read.\n\nFlags:\n", prog))
	client, jsonOut, of, exitCode, ok := parseListClient(fs, args, apiFlagPtrs{t, a, p, j, o, q}, prog, stderr, lookupEnv)
	if !ok {
		return exitCode
	}
	if *app != "" && *project != "" {
		return reportError(stdout, stderr, jsonOut, errors.New("use --app or --project, not both"))
	}
	res, err := client.DeliveryFailures(context.Background(), *app, *project, *window)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("delivery failures: %w", err))
	}
	return writeResult(stdout, stderr, of, res, func() { printDeliveryFailures(stdout, res) })
}

func printDeliveryFailures(w io.Writer, res apiclient.DeliveryFailures) {
	_, _ = fmt.Fprintf(w, "%d failed deploys across %d apps in scope since %s\n", res.Total, res.AppsInScope, res.Since.Format("2006-01-02"))
	if res.Truncated {
		_, _ = fmt.Fprintln(w, "Truncated: history exceeds the scan limit, only the newest failures are counted.")
	}
	if len(res.Reasons) == 0 {
		return
	}
	tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "REASON\tCOUNT\tLAST\tAPPS")
	for _, r := range res.Reasons {
		_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\t%s\n", r.Code, r.Count, r.LastAt.Format("2006-01-02 15:04"), strings.Join(r.Apps, ", "))
	}
	_ = tw.Flush()
}
