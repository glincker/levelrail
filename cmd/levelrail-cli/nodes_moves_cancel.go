package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesMovesCancel implements "nodes moves cancel <move-id> [--wait]".
func runNodesMovesCancel(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 9b97d89b0da2
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes moves cancel", "print the move as JSON", stderr)
	var wait bool
	var timeout, interval time.Duration
	fs.BoolVar(&wait, "wait", false, "wait until the source serves again")
	fs.DurationVar(&timeout, "timeout", 15*time.Minute, "how long --wait waits")
	fs.DurationVar(&interval, "poll-interval", 2*time.Second, "how often --wait polls")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, nodesSimpleUsage(prog, "moves cancel <move-id> [--wait] [--timeout D] [--poll-interval D]",
			"Cancels a running move and starts the app or database on its source node again.\nRefused once the new copy is taking over. Canceling a move that belongs to a drain also ends the drain."))
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos, ok := requireArgs(fs, stderr, prog, "nodes moves cancel", "a move id", 1)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	m, err := client.CancelNodeMove(ctx, pos[0])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("cancel move %q: %w", pos[0], err))
	}
	if wait {
		m, err = pollUntil(ctx, timeout, interval, m, func(ctx context.Context) (apiclient.NodeMoveResource, error) {
			return client.GetNodeMove(ctx, m.ID)
		}, apiclient.NodeMoveResource.Done)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for move %s: %w", m.ID, err))
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, m, func() { printMoveHuman(stdout, m) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if m.Status == "failed" {
		return exitAPIError
	}
	return exitOK
}
