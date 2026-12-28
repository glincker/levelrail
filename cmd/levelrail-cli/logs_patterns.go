package main

import (
	"context"
	"fmt"
	"io"
)

// runLogsPatterns implements "logs patterns".
func runLogsPatterns(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 1b3585fcd80b
	const label = "logs patterns"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	mute := fs.String("mute", "", "silence a pattern id")
	unmute := fs.String("unmute", "", "restore a muted pattern id")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s logs patterns <app> [flags]\n\nLists error patterns first seen after the app's last deploy.\n\nFlags:\n", prog)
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
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	for id, muted := range map[string]bool{*mute: true, *unmute: false} {
		if id == "" {
			continue
		}
		if err := client.MuteLogPattern(ctx, args[0], id, muted); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
	}
	res, err := client.ListNewLogPatterns(ctx, args[0])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		if len(res.Patterns) == 0 {
			_, _ = fmt.Fprintf(stdout, "no new error patterns (%d muted)\n", res.Muted)
		}
		for _, p := range res.Patterns {
			_, _ = fmt.Fprintf(stdout, "%s  %dx  %s\n", p.ID, p.Count, p.Template)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
