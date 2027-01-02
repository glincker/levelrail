package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsSinceHealthy implements "apps since-healthy <app>".
func runAppsSinceHealthy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 430e41badfae
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps since-healthy", "print the result as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps since-healthy <app-name> [flags]\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	appName, ok := requireOneArg(fs, stderr, prog, "apps since-healthy", "app name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetAppSinceHealthy(context.Background(), appName)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("changes since app %q last worked: %w", appName, err))
	}
	return writeResult(stdout, stderr, of, res, func() {
		printSinceHealthy(stdout, res)
	})
}

func printSinceHealthy(out io.Writer, res apiclient.SinceHealthy) {
	switch res.Basis {
	case "health_record":
		_, _ = fmt.Fprintf(out, "since last healthy: %s\n", res.Since.Format(time.RFC3339))
	case "last_successful_deploy":
		_, _ = fmt.Fprintf(out, "since the last successful deploy (health is not recorded): %s\n", res.Since.Format(time.RFC3339))
	default:
		_, _ = fmt.Fprintln(out, "no healthy time or successful deploy is recorded; showing all recorded changes")
	}
	if len(res.Entries) == 0 {
		_, _ = fmt.Fprintln(out, "no recorded changes")
	} else {
		tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "TIME\tKIND\tCHANGE\tBY")
		for _, e := range res.Entries {
			title := e.Title
			if e.Count > 1 {
				title = fmt.Sprintf("%s (%d times)", title, e.Count)
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", e.At.Format(time.RFC3339), e.Kind, title, e.Actor)
		}
		_ = tw.Flush()
	}
	for _, n := range res.Notes {
		_, _ = fmt.Fprintf(out, "note: %s: %s\n", n.Source, strings.ReplaceAll(n.State, "_", " "))
	}
}
