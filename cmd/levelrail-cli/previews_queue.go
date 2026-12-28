package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
)

func appsPreviewsQueueUsage(prog string) string {
	// ref: 166223fac268
	return fmt.Sprintf(`Usage:
  %[1]s apps previews queue <app-name> [flags]

Lists the pull requests waiting for a preview slot, in start order. Turn the
queue on with "apps previews settings <app> --on-limit queue".
`, prog)
}

func runAppsPreviewsQueue(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps previews queue", "print the queue as a JSON array", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPreviewsQueueUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	appName, ok := requireOneArg(fs, stderr, prog, "apps previews queue", "app name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	queue, err := client.ListPreviewQueue(context.Background(), appName)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview queue for app %q: %w", appName, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, queue, func() {
		if len(queue) == 0 {
			_, _ = fmt.Fprintln(stdout, "no pull requests are waiting")
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "POSITION\tPR\tBRANCH\tQUEUED AT")
		for _, e := range queue {
			_, _ = fmt.Fprintf(tw, "%d\t#%d\t%s\t%s\n", e.Position, e.PRNumber, e.Branch, e.QueuedAt)
		}
		_ = tw.Flush()
	})
}
