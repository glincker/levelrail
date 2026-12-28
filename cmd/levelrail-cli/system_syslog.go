package main

import (
	"context"
	"fmt"
	"io"
)

// runSystemSyslog implements "system syslog".
func runSystemSyslog(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 27e35f930a82
	const label = "system syslog"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s system syslog [flags]\n\nShows the LAN syslog receiver. Configure it with the syslog.* runtime settings.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetSyslogStatus(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		state := "off"
		if res.Listening != "" {
			state = "listening on " + res.Listening
		}
		_, _ = fmt.Fprintf(stdout, "%s, %d received, %d dropped by source, %d dropped by rate %s\n", state, res.Received, res.DroppedSource, res.DroppedRate, res.Error)
		for _, s := range res.Senders {
			_, _ = fmt.Fprintf(stdout, "  %s  %s\n", s.Address, s.LastSeen.Format("2006-01-02 15:04:05"))
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
