package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsReadView serves the app-scoped read verbs that only print what the API returns.
func runAppsReadView(prog, verb, summary string, fetch func(*apiclient.Client, context.Context, string) (json.RawMessage, error), args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 17bfd0f5a8ed
	label := "apps " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the response as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s <name> [flags]\n\n%s\n\nFlags:\n", prog, label, summary)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, label, "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	raw, err := fetch(client, context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s for app %q: %w", verb, name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, raw, func() {
		var buf bytes.Buffer
		if json.Indent(&buf, raw, "", "  ") != nil {
			buf.Write(raw)
		}
		_, _ = fmt.Fprintln(stdout, buf.String())
	})
}

func runAppsAlertHistory(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runAppsReadView(prog, "alert-history", "Lists the alerts that fired for the app, newest first.", (*apiclient.Client).AppAlertHistory, args, stdout, stderr, lookupEnv)
}

func runAppsBuckets(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runAppsReadView(prog, "buckets", "Lists the storage buckets bound to the app.", (*apiclient.Client).AppBuckets, args, stdout, stderr, lookupEnv)
}

func runAppsBadge(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runAppsReadView(prog, "badge", "Shows the app's public status badge settings.", (*apiclient.Client).AppBadgeSettings, args, stdout, stderr, lookupEnv)
}
