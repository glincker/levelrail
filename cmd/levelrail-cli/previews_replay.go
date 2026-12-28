package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"
)

func appsPreviewsReplayUsage(prog string) string {
	// ref: 3a99cdc0e97c
	return fmt.Sprintf(`Usage:
  %[1]s apps previews replay <app-name> <pr-number> [flags]

Sends the app's recently captured GET requests to the live app and to the
preview, without visitor credentials, and lists what differs. Start a capture
first. Exits 1 when something differs.
`, prog)
}

func runAppsPreviewsReplay(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps previews replay", "print the comparison as JSON", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPreviewsReplayUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	positional := fs.Args()
	if len(positional) != 2 {
		_, _ = fmt.Fprint(stderr, appsPreviewsReplayUsage(prog))
		return exitUsage
	}
	prNumber, err := strconv.Atoi(positional[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("pr number must be an integer"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.ReplayAgainstPreview(context.Background(), positional[0], prNumber)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("replay against preview of app %q pr #%d: %w", positional[0], prNumber, err))
	}
	code := writeScheduledTaskResult(stdout, stderr, of, res, func() {
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "METHOD\tPATH\tLIVE\tPREVIEW\tMS LIVE\tMS PREVIEW\tDIFFERS")
		for _, i := range res.Items {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%.0f\t%.0f\t%t\n", i.Method, i.Path, i.Live.Status, i.Preview.Status, i.Live.DurationMs, i.Preview.DurationMs, i.Differs)
		}
		_ = tw.Flush()
	})
	if code == exitOK && res.Differs > 0 {
		return exitCheckFailed
	}
	return code
}
