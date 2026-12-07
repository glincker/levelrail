package main

import (
	"context"
	"fmt"
	"io"
)

// runDRRunbook implements "control-plane runbook": GET /api/v1/control-plane/runbook.
func runDRRunbook(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, urlP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "control-plane runbook", "print the runbook as JSON to stdout and nothing else", stderr)
	ptrs := apiFlagPtrs{tokenP, urlP, profileP, jsonP, outP, queryP}
	client, jsonOut, of, code, ok := drClient(prog, fs, args, ptrs, stderr, lookupEnv)
	if !ok {
		return code
	}
	rb, err := client.DRRunbook(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get runbook: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, rb, func() { _, _ = fmt.Fprint(stdout, rb.Markdown) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
