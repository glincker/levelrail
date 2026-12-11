package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesWake implements "nodes wake <id> [--set-mac MAC] [--broadcast IP] [--clear] [--status]".
func runNodesWake(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: ce8b61777f79
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes wake", "print the wake state as JSON to stdout and nothing else", stderr)
	mac := fs.String("set-mac", "", "save this MAC address as the wake target instead of sending a packet")
	broadcast := fs.String("broadcast", "", "LAN broadcast address to send to, with --set-mac (default 255.255.255.255)")
	clearTarget := fs.Bool("clear", false, "remove the saved wake target")
	status := fs.Bool("status", false, "show the wake target and when the node last came up")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, `Usage:
  %[1]s nodes wake <id> --set-mac aa:bb:cc:dd:ee:ff [--broadcast 192.168.1.255]
  %[1]s nodes wake <id> [--status]
  %[1]s nodes wake <id> --clear

Sends a Wake on LAN packet from the control plane. The control plane must be on the same network as the node.

`, prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "nodes wake", "node id")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	var res apiclient.NodeWakeResource
	var err error
	switch {
	case *clearTarget:
		res, err = client.SetNodeWake(ctx, id, "", "")
	case *mac != "":
		res, err = client.SetNodeWake(ctx, id, *mac, *broadcast)
	case *status:
		res, err = client.GetNodeWake(ctx, id)
	default:
		res, err = client.WakeNode(ctx, id)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("wake node %q: %w", id, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		switch {
		case !res.Configured:
			_, _ = fmt.Fprintf(stdout, "node %q has no wake target\n", id)
		case res.LastWakeAt == "":
			_, _ = fmt.Fprintf(stdout, "node %q wake target %s (never woken)\n", id, res.MAC)
		case res.CameUpAt != "":
			_, _ = fmt.Fprintf(stdout, "node %q woken at %s, came up at %s\n", id, res.LastWakeAt, res.CameUpAt)
		default:
			_, _ = fmt.Fprintf(stdout, "node %q woken at %s, not up yet\n", id, res.LastWakeAt)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
