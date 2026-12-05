package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runSecurityEncryption implements "security encryption". It only reads and prints.
func runSecurityEncryption(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 65cba0216529
	client, fs, jsonOut, of, code, ok := securityCommand(prog, "security encryption", "print the report as JSON to stdout and nothing else", args, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	if fs.NArg() != 0 {
		_, _ = fmt.Fprintf(stderr, "%s: security encryption takes no arguments\n", prog)
		return exitUsage
	}
	rep, err := client.GetSecurityEncryption(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("security encryption: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, rep, func() { printEncryption(stdout, rep) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printEncryption(w io.Writer, rep apiclient.EncryptionReport) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "PATH\tITEM\tSTATE\tREASON")
	for _, s := range rep.Sections {
		for _, r := range s.Rows {
			item := strings.TrimSpace(r.Name + " " + r.Aspect)
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", s.ID, item, strings.ReplaceAll(r.State, "_", " "), r.Reason)
		}
		if s.Total > len(s.Rows) {
			_, _ = fmt.Fprintf(tw, "%s\t(%d more not shown)\t\t\n", s.ID, s.Total-len(s.Rows))
		}
	}
	_ = tw.Flush()
	seen := map[string]bool{}
	for _, s := range rep.Sections {
		for _, r := range s.Rows {
			if r.HowTo == "" || seen[r.HowTo] {
				continue
			}
			if len(seen) == 0 {
				_, _ = fmt.Fprintln(w, "\nHow to turn protection on:")
			}
			seen[r.HowTo] = true
			_, _ = fmt.Fprintf(w, "  %s: %s\n", s.ID, r.HowTo)
		}
	}
}
