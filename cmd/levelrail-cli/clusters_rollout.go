package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
)

// runClustersRollout handles "rollout history|undo <cluster> <app>".
func runClustersRollout(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || (args[0] != "history" && args[0] != "undo") {
		return reportError(stdout, stderr, false, newValidationError("usage: clusters rollout history|undo <cluster> <app> [--revision N --yes]"))
	}
	verb := args[0]
	name, rest := splitClusterName(args[1:])
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, "clusters rollout "+verb, "print the result as JSON to stdout and nothing else", stderr)
	var revision int
	var yes bool
	if verb == "undo" {
		fs.IntVar(&revision, "revision", 0, "revision number from rollout history to return to")
		fs.BoolVar(&yes, "yes", false, "apply the undo; without it nothing changes")
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, rest, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos := fs.Args()
	if name == "" && len(pos) > 0 {
		name, pos = pos[0], pos[1:]
	}
	if name == "" || len(pos) == 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("a cluster name and an app name are required"))
	}
	app := pos[0]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if verb == "history" {
		res, err := client.GetK8sRolloutHistory(context.Background(), name, app)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("clusters rollout history: %w", err))
		}
		return renderClusterOut(stdout, stderr, of, res, func() {
			for _, v := range res.Revisions {
				mark := ""
				if v.Current {
					mark = " (current)"
				}
				_, _ = fmt.Fprintf(stdout, "%d  %s  ready %d  %s%s\n", v.Revision, v.Image, v.ReadyReplicas, v.Created, mark)
			}
		})
	}
	if revision < 1 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--revision must be a revision number from rollout history"))
	}
	if !yes {
		_, _ = fmt.Fprintf(stdout, "preview only, nothing changed. Run %s clusters rollout undo %s %s --revision %s --yes to return to it.\n", prog, name, app, strconv.Itoa(revision))
		return exitOK
	}
	res, err := client.UndoK8sRollout(context.Background(), name, app, revision)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("clusters rollout undo: %w", err))
	}
	return renderClusterOut(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s is going back to revision %d (%s)\n", res.App, res.Revision, res.Image)
	})
}
