package main

import (
	"context"
	"fmt"
	"io"
)

func appsVisualCompareUsage(prog string) string {
	// ref: 00c6dce63a0a
	return fmt.Sprintf(`Usage:
  %[1]s apps visual-compare <name> --from ID [--to ID] [flags]

Compares the stored pictures of two deploys. Without --to, the latest
successful deploy is used. A missing picture is reported, not an error.
%[2]s`, prog, commonFlagsHelp)
}

func runAppsVisualCompare(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps visual-compare", "print the response as JSON to stdout and nothing else", stderr)
	from := fs.String("from", "", "deploy attempt ID to compare from (required)")
	to := fs.String("to", "", "deploy attempt ID to compare to (default: latest successful)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsVisualCompareUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 1 || *from == "" {
		_, _ = fmt.Fprint(stderr, appsVisualCompareUsage(prog))
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.CompareDeployPictures(context.Background(), fs.Arg(0), *from, *to)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("visual compare: %w", err))
	}
	if rerr := renderResult(stdout, of.Format, of.Query, res, func() {
		_, _ = fmt.Fprintf(stdout, "from %s to %s: ", res.From.DeployID, res.To.DeployID)
		switch {
		case res.State == "no_picture":
			_, _ = fmt.Fprintln(stdout, "no picture to compare")
		case res.State != "ok":
			_, _ = fmt.Fprintln(stdout, "pictures are not comparable")
		case res.Changed:
			_, _ = fmt.Fprintf(stdout, "changed %.1f%% in %d area(s)\n", res.ChangedPercent, len(res.Areas))
		default:
			_, _ = fmt.Fprintf(stdout, "no visible change (%.1f%%, threshold %d%%)\n", res.ChangedPercent, res.MinChangePercent)
		}
	}); rerr != nil {
		_, _ = fmt.Fprintln(stderr, rerr)
		return exitCodeForError(rerr)
	}
	return exitOK
}
