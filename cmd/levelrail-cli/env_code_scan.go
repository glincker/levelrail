package main

import (
	"context"
	"fmt"
	"io"
)

func runAppsEnvScanCode(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 73d95b37385b
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps env scan-code", "print the result as JSON", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps env scan-code <name> [flags]\n\nReads the app's repository and lists variables the code reads that are not set, and set ones no file names. Exits non-zero when something is missing.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps env scan-code", "an app name", 1)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.ScanEnvCode(context.Background(), rest[0])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("scan code of %q: %w", rest[0], err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		_, _ = fmt.Fprintf(stdout, "read %d files at %.12s\n", res.Files, res.Commit)
		for _, m := range res.Missing {
			_, _ = fmt.Fprintf(stdout, "missing  %s  (%s:%d)\n", m.Key, m.File, m.Line)
		}
		for _, u := range res.Unused {
			_, _ = fmt.Fprintf(stdout, "unused   %s  (%s)\n", u.Key, u.Kind)
		}
		for _, i := range res.Inherited {
			_, _ = fmt.Fprintf(stdout, "shared   %s  (from the %s)\n", i.Key, i.Source)
		}
		if res.Truncated {
			_, _ = fmt.Fprintln(stdout, "the scan hit its size limit, unused variables are not listed")
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if len(res.Missing) > 0 {
		return exitCheckFailed
	}
	return exitOK
}
