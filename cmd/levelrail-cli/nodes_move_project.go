package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesMoveProject implements "nodes move project <id> --to NODE [--dry-run]".
func runNodesMoveProject(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 0145652a2d9e
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes move project", "print the result as JSON", stderr)
	var to string
	var dryRun bool
	var timeout, interval time.Duration
	fs.StringVar(&to, "to", "", "target node id (required)")
	fs.BoolVar(&dryRun, "dry-run", false, "show every move and any refusal, changing nothing")
	fs.DurationVar(&timeout, "timeout", 15*time.Minute, "how long to wait for each move")
	fs.DurationVar(&interval, "poll-interval", 2*time.Second, "how often to poll a move")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, nodesSimpleUsage(prog, "move project <id> --to NODE-ID [--dry-run] [--timeout D] [--poll-interval D]",
			"Moves every database, then every app, of a project to one node, one at a time.\nNothing starts when any of them would be refused, and it stops at the first move that does not succeed.\nRun it again to continue: what is already on the node is left alone."))
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos, ok := requireArgs(fs, stderr, prog, "nodes move project", "a project id", 1)
	if !ok {
		return exitUsage
	}
	if to == "" {
		_, _ = fmt.Fprintf(stderr, "%s: nodes move project needs --to NODE-ID\n", prog)
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	if dryRun {
		return previewProjectMove(ctx, client, pos[0], to, of, jsonOut, stdout, stderr)
	}
	moves := []apiclient.NodeMoveResource{}
	code := exitOK
	for {
		res, err := client.StartProjectNodeMove(ctx, pos[0], to)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("move project %q: %w", pos[0], err))
		}
		if res.Done || res.Move == nil {
			break
		}
		m, err := pollUntil(ctx, timeout, interval, *res.Move, func(ctx context.Context) (apiclient.NodeMoveResource, error) {
			return client.GetNodeMove(ctx, res.Move.ID)
		}, apiclient.NodeMoveResource.Done)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for move %s: %w", res.Move.ID, err))
		}
		moves = append(moves, m)
		// Progress goes to stderr so --json output stays one document.
		_, _ = fmt.Fprintf(stderr, "%s %s: %s, %d left\n", m.Kind, m.Resource, m.Status, res.Remaining)
		if m.Status != "succeeded" {
			code = exitAPIError
			break
		}
		if res.Remaining == 0 {
			break
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, moves, func() {
		if len(moves) == 0 {
			_, _ = fmt.Fprintln(stdout, "nothing to move: everything is already on that node")
		}
		for _, m := range moves {
			printMoveHuman(stdout, m)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return code
}

func previewProjectMove(ctx context.Context, client *apiclient.Client, id, to string, of outputFlags, jsonOut bool, stdout, stderr io.Writer) int {
	p, err := client.PreviewProjectNodeMove(ctx, id, to)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview move of project %q: %w", id, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, p, func() {
		for _, it := range p.Items {
			if it.Preview != nil {
				printMovePreview(stdout, *it.Preview)
				continue
			}
			_, _ = fmt.Fprintf(stdout, "%s %s: already on %s\n", it.Kind, it.Name, nodeLabel(p.NodeID))
		}
		if len(p.Items) == 0 {
			_, _ = fmt.Fprintln(stdout, "the project has no apps or databases")
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if !p.Allowed {
		return exitAPIError
	}
	return exitOK
}
