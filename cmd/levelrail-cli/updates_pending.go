package main

import (
	"context"
	"fmt"
	"io"
	"time"
)

// runUpdatesPending implements "updates pending": the read only update center.
func runUpdatesPending(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: f6fa67867f5e
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "updates pending", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s updates pending\n\nLists every pending update your token can read, with risk and how to undo it. Nothing is applied.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	res, err := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv).GetUpdateCenter(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list pending updates: %w", err))
	}
	return renderUpgradeResult(stdout, stderr, of, res, func() {
		for _, c := range res.Classes {
			checked := ""
			if c.CheckedAt != nil {
				checked = " checked_at=" + c.CheckedAt.UTC().Format(time.RFC3339)
			}
			_, _ = fmt.Fprintf(stdout, "%s: %s (%d pending, %d unknown)%s %s\n", c.Class, c.Status, c.Pending, c.Unknown, checked, c.Note)
			for _, it := range c.Items {
				_, _ = fmt.Fprintf(stdout, "  %s %s -> %s risk=%s undo=%s (%s) %s\n", it.Name, it.Current, it.Target, it.Risk, it.Undo.Kind, it.Undo.Note, it.Link)
			}
		}
	})
}
