package main

import (
	"context"
	"fmt"
	"io"
)

// runNodesPatchSafety implements "nodes patch-safety".
func runNodesPatchSafety(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: a3e68d4ebdad
	const label = "nodes patch-safety"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	enable := fs.Bool("enable", false, "back up this server's databases before every patch run")
	disable := fs.Bool("disable", false, "turn the backup before patching off")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s nodes patch-safety <node-id> [--enable|--disable] [flags]\n\nWhen on, a patch run does not start unless every database backup succeeds.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	if len(args) == 0 || args[0] == "" || args[0][0] == '-' {
		if fs.Parse(args) == nil {
			fs.Usage()
		}
		return exitUsage
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if *enable && *disable {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	res, err := client.GetPatchSafety(ctx, args[0])
	if err == nil && (*enable || *disable) {
		res, err = client.SetPatchSafety(ctx, args[0], *enable)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		_, _ = fmt.Fprintf(stdout, "backup before patching: %t\n", res.Enabled)
		for _, d := range res.Databases {
			note := d.Skipped
			if d.Missing {
				note = "no backup target, a patch run would be blocked"
			}
			_, _ = fmt.Fprintf(stdout, "  %s %s\n", d.Name, note)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
