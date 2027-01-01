package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsPreviewsReplayUsage(prog string) string {
	// ref: 3a99cdc0e97c
	return fmt.Sprintf(`Usage:
  %[1]s apps previews replay <app-name> <pr-number> [flags]

Sends the app's recently captured GET requests to the live app and to the
preview, without visitor credentials, and gives a verdict: same, different or
inconclusive. Start a capture first. Exits 1 unless the verdict is same.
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
	code := writeResult(stdout, stderr, of, res, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "METHOD\tPATH\tLIVE\tPREVIEW\tMS LIVE\tMS PREVIEW\tRESULT")
		for _, i := range res.Items {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%.0f\t%.0f\t%s\n", i.Method, i.Path, i.Live.Status, i.Preview.Status, i.Live.DurationMs, i.Preview.DurationMs, previewReplayResult(res.Verdict, i))
		}
		_ = tw.Flush()
		for _, i := range res.Items {
			for _, key := range i.ShapeAdded {
				_, _ = fmt.Fprintf(stdout, "%s %s + %s\n", i.Method, i.Path, key)
			}
			for _, key := range i.ShapeRemoved {
				_, _ = fmt.Fprintf(stdout, "%s %s - %s\n", i.Method, i.Path, key)
			}
		}
		if res.Verdict != "" {
			c := res.Counts
			_, _ = fmt.Fprintf(stdout, "%s: %d replayed, %d differ, of %d eligible (%d captured, %d compared)\n",
				res.Verdict, c.Replayed, c.Differs, c.Eligible, c.Captured, c.Compared)
		}
	})
	if code == exitOK && (res.Differs > 0 || res.Verdict == "inconclusive") {
		return exitCheckFailed
	}
	return code
}

func previewReplayResult(verdict string, i apiclient.PreviewReplayItem) string {
	switch {
	case i.Differs && len(i.Reasons) > 0:
		return strings.Join(i.Reasons, ",")
	case i.Differs:
		return "differs"
	case verdict != "" && !i.Compared:
		return "not compared"
	case i.Slower:
		return "same, slower"
	}
	return "same"
}
