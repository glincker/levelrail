package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
)

func appsPreviewsResetUsage(prog string) string {
	// ref: 807aa467218d
	return fmt.Sprintf(`Usage:
  %[1]s apps previews reset <app-name> <pr-number> --yes [flags]

Deletes the preview's own databases, then redeploys so they are created and
seeded again. The URL and variables stay. Production data is never touched.
`, prog)
}

func runAppsPreviewsReset(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps previews reset", "print the preview as JSON", stderr)
	yes := fs.Bool("yes", false, "confirm that the preview's data is deleted")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPreviewsResetUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	positional := fs.Args()
	if len(positional) != 2 {
		_, _ = fmt.Fprint(stderr, appsPreviewsResetUsage(prog))
		return exitUsage
	}
	prNumber, err := strconv.Atoi(positional[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("pr number must be an integer"))
	}
	if !*yes {
		return reportError(stdout, stderr, jsonOut, newValidationError("pass --yes to delete the preview's data"))
	}

	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	previews, err := client.ListPreviewEnvironments(ctx, positional[0])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list previews for app %q: %w", positional[0], err))
	}
	for _, p := range previews {
		if p.PRNumber != prNumber {
			continue
		}
		out, err := client.ResetPreviewData(ctx, positional[0], prNumber, p.PreviewAppID)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("reset preview data for app %q pr #%d: %w", positional[0], prNumber, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, out, func() {
			_, _ = fmt.Fprintf(stdout, "data of preview pr #%d is being recreated\n", prNumber)
		})
	}
	return reportError(stdout, stderr, jsonOut, fmt.Errorf("no preview for app %q pr #%d", positional[0], prNumber))
}
