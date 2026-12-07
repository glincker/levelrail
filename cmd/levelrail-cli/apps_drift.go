package main

import (
	"context"
	"fmt"
	"io"
)

func runAppsDrift(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps drift", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps drift <name>\n\nCompares the app's live config with its last successful deploy.\n", prog)
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps drift", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	d, err := client.GetAppDrift(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("drift for app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, d, func() {
		if !d.Drifted {
			_, _ = fmt.Fprintf(stdout, "%s: no drift\n", name)
			return
		}
		_, _ = fmt.Fprintf(stdout, "%s: drifted from deploy %s\n", name, d.BaselineDeployID)
		for _, c := range d.Changes {
			_, _ = fmt.Fprintf(stdout, "  %s: %s -> %s\n", c.Field, c.From, c.To)
		}
		for _, e := range d.EnvChanges {
			_, _ = fmt.Fprintf(stdout, "  env %s: %s\n", e.Key, e.Status)
		}
	})
}
