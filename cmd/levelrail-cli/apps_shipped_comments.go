package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsShippedComments shows or changes the "it is live" comments of one app.
func runAppsShippedComments(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 16bf81baa21b
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "apps shipped-comments", "print the setting as JSON to stdout and nothing else", stderr)
	enable := fs.Bool("enable", false, "comment on merged pull requests when they go live")
	disable := fs.Bool("disable", false, "stop commenting")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps shipped-comments <app> [--enable|--disable] [--json]\n", prog)
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, stderr, singleArgCmd{prog, "apps shipped-comments", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	if *enable && *disable {
		return reportError(stdout, stderr, jsonOut, newValidationError("--enable and --disable cannot be combined"))
	}
	var res apiclient.ShippedComments
	var err error
	if *enable || *disable {
		res, err = client.SetShippedComments(context.Background(), name, *enable)
	} else {
		res, err = client.GetShippedComments(context.Background(), name)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("shipped comments for app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		state := "off"
		if res.Enabled {
			state = "on"
		}
		_, _ = fmt.Fprintf(stdout, "shipped comments for %s: %s\n", name, state)
	})
}
