package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsImageHistory prints the image size of an app's successful deploys.
func runAppsImageHistory(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, t, a, p, j, o, q := apiFlagSet(prog, "apps image-history", "print the history as JSON to stdout and nothing else", stderr)
	limit := fs.Int("limit", 0, "how many deploys to show (default 20)")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps image-history <name> [--limit 20] [flags]\n\nImage size per successful deploy. Deploys with an unknown size are left out.\n\nFlags:\n", prog))
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{t, a, p, j, o, q}, stderr, singleArgCmd{prog, "apps image-history", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	h, err := client.ImageHistory(context.Background(), name, *limit)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("image history of %q: %w", name, err))
	}
	return writeResult(stdout, stderr, of, h, func() { printImageHistory(stdout, h) })
}

func printImageHistory(out io.Writer, h apiclient.ImageHistory) {
	if len(h.Points) == 0 {
		_, _ = fmt.Fprintln(out, "no successful deploy with a known image size")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "DEPLOY\tSTARTED\tSIZE\tCHANGE\tWARNING")
	for _, pt := range h.Points {
		warn := ""
		if pt.Grew {
			warn = fmt.Sprintf("grew %d%% or more", h.WarnPercent)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%.1f MB\t%+.1f MB\t%s\n", pt.DeployID, pt.StartedAt.Format("2006-01-02 15:04"), float64(pt.Bytes)/(1<<20), float64(pt.DeltaBytes)/(1<<20), warn)
	}
	_ = tw.Flush()
}
