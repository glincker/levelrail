package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
	"time"
)

func runDeploymentsCalendar(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 0a59ace223e2
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "deployments calendar", "print the calendar as JSON to stdout and nothing else", stderr)
	from := fs.String("from", "", "start of the range, RFC3339 (default two weeks ago)")
	to := fs.String("to", "", "end of the range, RFC3339 (default two weeks ahead)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s deploys calendar [--from T] [--to T] [--json]\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 0 {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	cal, err := client.GetDeployCalendar(context.Background(), *from, *to)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("deploy calendar: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, cal, func() {
		if len(cal.Events) == 0 {
			_, _ = fmt.Fprintln(stdout, "nothing in this range")
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "START\tEND\tKIND\tAPP\tSTATUS\tTITLE")
		for _, e := range cal.Events {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", e.Start.Format(time.RFC3339), e.End.Format(time.RFC3339),
				e.Kind, dashIfEmpty(e.App), dashIfEmpty(e.Status), dashIfEmpty(e.Title))
		}
		_ = tw.Flush()
	})
}
