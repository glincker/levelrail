package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesAgentRollout shows or controls the staged agent rollout:
// status (default), pause, resume or abort.
func runNodesAgentRollout(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	action := "status"
	if len(args) > 0 && (args[0] == "status" || args[0] == "pause" || args[0] == "resume" || args[0] == "abort") {
		action, args = args[0], args[1:]
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes agent-update rollout "+action, "print the rollout as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s nodes agent-update rollout [status|pause|resume|abort] [flags]\n\nA staged rollout (nodes.agent_update_wave_size or _wave_percent) updates the fleet in waves.\nA wave node that rolls back pauses it. pause holds it, resume continues without the failed\nnode, abort stops it for this version. Nothing here has been proven on real hosts yet.\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 0 {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var (
		r   apiclient.AgentRollout
		err error
	)
	if action == "status" {
		r, err = client.GetAgentRollout(context.Background())
	} else {
		r, err = client.AgentRolloutControl(context.Background(), action)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("agent update rollout %s: %w", action, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, r, func() {
		if r.State == "" {
			_, _ = fmt.Fprintln(stdout, "staged rollout is off (set nodes.agent_update_wave_size or nodes.agent_update_wave_percent)")
			return
		}
		_, _ = fmt.Fprintf(stdout, "%s: wave %d of %d, %d of %d nodes on %s\n", r.State, r.CurrentWave, r.Waves, r.OnTarget, r.Total, r.Target)
		if r.Reason != "" {
			_, _ = fmt.Fprintf(stdout, "reason: %s\n", r.Reason)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
