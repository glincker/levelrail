package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsDeploySearch searches the deploy logs of one app.
func runAppsDeploySearch(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, t, a, p, j, o, q := apiFlagSet(prog, "apps deploy-search", "print the matches as JSON to stdout and nothing else", stderr)
	match := fs.String("match", "", "text to find in deploy logs (required, 2 to 200 characters)")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps deploy-search <name> --match <text> [flags]\n\nSearch the logs of an app's recent deploys. Masked values are never matched.\n\nFlags:\n", prog))
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{t, a, p, j, o, q}, stderr, singleArgCmd{prog, "apps deploy-search", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	res, err := client.SearchDeployLogs(context.Background(), name, *match)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("search deploy logs of %q: %w", name, err))
	}
	return writeResult(stdout, stderr, of, res, func() { printDeploySearch(stdout, res) })
}

func printDeploySearch(out io.Writer, res apiclient.DeployLogSearch) {
	w := termWriter(out)
	if len(res.Matches) == 0 {
		_, _ = fmt.Fprintf(w, "no match in %d deploys\n", res.Searched)
	}
	for _, m := range res.Matches {
		_, _ = fmt.Fprintf(w, "%s %s line %d: %s\n", m.DeployID, m.StartedAt.Format("2006-01-02 15:04"), m.Line, m.Text)
	}
	if res.Truncated {
		_, _ = fmt.Fprintln(w, "results cut short, use a more specific text")
	}
}
