package main

import (
	"context"
	"fmt"
	"io"
)

// runAppsAgentContext prints the secret free markdown a coding agent needs to work on one app.
func runAppsAgentContext(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 7407289296a3
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, "apps agent-context", "print the context as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps agent-context <name> [flags]\n\nPrints how the app builds, its variable names (never values), domains, last\nfailed deploy and safe commands, ready to paste into a coding agent.\n", prog)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, stderr, singleArgCmd{prog, "apps agent-context", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	res, err := client.GetAgentContext(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("agent context for app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { _, _ = io.WriteString(stdout, res.Markdown) })
}
