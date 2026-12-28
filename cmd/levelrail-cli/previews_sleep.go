package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsPreviewsIdleUsage(prog string) string {
	// ref: 5a9cc30192ed
	return fmt.Sprintf(`Usage:
  %[1]s apps previews idle <app-name> [flags]

Shows which previews are asleep and the memory that saves. Set how long a
preview may be idle with "apps previews settings <app> --idle-sleep-minutes N".
`, prog)
}

func runAppsPreviewsIdle(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps previews idle", "print the report as JSON", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPreviewsIdleUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	appName, ok := requireOneArg(fs, stderr, prog, "apps previews idle", "app name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	report, err := client.GetPreviewIdleReport(context.Background(), appName)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview idle report for app %q: %w", appName, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, report, func() { printPreviewIdleReport(stdout, report) })
}

func printPreviewIdleReport(w io.Writer, r apiclient.PreviewIdleReport) {
	_, _ = fmt.Fprintf(w, "sleep after %d idle minutes, %d asleep, %d MiB freed\n", r.IdleSleepMinutes, r.Asleep, r.FreedBytes>>20)
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "PR\tSTATE\tFREED MIB")
	for _, p := range r.Previews {
		state := "awake"
		if p.Asleep {
			state = "asleep"
		}
		_, _ = fmt.Fprintf(tw, "#%d\t%s\t%d\n", p.PRNumber, state, p.FreedBytes>>20)
	}
	_ = tw.Flush()
}
