package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/placement"
)

const poolNone = "none"

// runNodesBuildPool implements "nodes build-pool <node> <trusted|untrusted|none>", keeping the other labels.
func runNodesBuildPool(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 5ed147469e49
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes build-pool", "print labels as JSON", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesBuildPoolUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "nodes build-pool", "a node id and a pool", 2)
	if !ok {
		return exitUsage
	}
	id, pool := rest[0], rest[1]
	if pool != placement.PoolTrusted && pool != placement.PoolUntrusted && pool != poolNone {
		return reportError(stdout, stderr, jsonOut, newValidationError("pool must be trusted, untrusted or none"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	res, err := client.GetNodeLabels(ctx, id)
	if err == nil {
		if res.Labels == nil {
			res.Labels = map[string]string{}
		}
		if pool == poolNone {
			delete(res.Labels, placement.PoolLabel)
		} else {
			res.Labels[placement.PoolLabel] = pool
		}
		res, err = client.SetNodeLabels(ctx, id, res.Labels)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set pool of node %q: %w", id, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printKV(stdout, res.Labels, "no labels") }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func nodesBuildPoolUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes build-pool <node> <trusted|untrusted|none> [flags]

Sets the pipeline pool of a node (its "pool" label). Once any node is in the
untrusted pool, pipeline runs without secrets (forks, secrets: none) run only
there, and other runs and app builds are never routed to it.
`, prog)
}
