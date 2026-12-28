package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAttentionHistory implements "attention history".
func runAttentionHistory(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 0ebc178c7188
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "attention history", "print the history as a JSON array", stderr)
	open := fs.Bool("open", false, "only warnings that have not cleared")
	limit := fs.Int("limit", 0, "number of entries (server default when 0)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s attention history [--open] [--limit N]\n\nLists warnings that opened and cleared, how long each lasted and who silenced it.\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	items, err := client.AttentionHistory(context.Background(), *open, *limit)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if err := renderResult(stdout, of.Format, of.Query, items, func() { printAttentionHistory(stdout, items) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printAttentionHistory(out io.Writer, items []apiclient.AttentionHistoryEntry) {
	if len(items) == 0 {
		_, _ = fmt.Fprintln(out, "No warnings recorded.")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "STARTED\tCLEARED\tLASTED\tSEVERITY\tWARNING\tSILENCED BY")
	for _, it := range items {
		cleared := "open"
		if it.ClearedAt != nil {
			cleared = it.ClearedAt.Local().Format("2006-01-02 15:04")
		}
		lasted := (time.Duration(it.DurationSeconds) * time.Second).Round(time.Minute)
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", it.OpenedAt.Local().Format("2006-01-02 15:04"), cleared, lasted, it.Severity, it.Title, orDash(it.SilencedBy))
	}
	_ = tw.Flush()
}
