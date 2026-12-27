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
	wait := fs.Bool("wait", false, "after waking, wait until the node is online")
	timeoutFlag := fs.String("timeout", "5m", "with --wait, give up and exit 6 after this long")
	poll := fs.Duration("poll-interval", opWaitPollInterval, "with --wait, how often to check the node")
	clearTarget := fs.Bool("clear", false, "remove the saved wake target")
	status := fs.Bool("status", false, "show the wake target and when the node last came up")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, `Usage:
  %[1]s nodes wake <id> --set-mac aa:bb:cc:dd:ee:ff [--broadcast 192.168.1.255]
  %[1]s nodes wake <id> [--wait] [--timeout 5m]
  %[1]s nodes wake <id> --status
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
	if *wait && (*clearTarget || *status || *mac != "") {
		return reportError(stdout, stderr, jsonOut, newValidationError("--wait only applies when waking a node"))
	}
	limit, lerr := opWaitLimit(wait, timeoutFlag)
	if lerr != nil {
		return reportError(stdout, stderr, jsonOut, lerr)
	}
	waking := !*clearTarget && !*status && *mac == ""
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	var res apiclient.NodeWakeResource
	var err error
	switch {
	case *clearTarget:
		res, err = client.SetNodeWake(ctx, id, "", "")
	case *mac != "":
		// The PUT replaces the wake target, so keep the broadcast address when not passed.
		if !flagWasSet(fs, "broadcast") {
			cur, gerr := client.GetNodeWake(ctx, id)
			if gerr != nil && !isAPINotFound(gerr) {
				return reportError(stdout, stderr, jsonOut, fmt.Errorf("read wake target of node %q: %w", id, gerr))
			}
			*broadcast = cur.Broadcast
		}
		res, err = client.SetNodeWake(ctx, id, *mac, *broadcast)
	case *status:
		res, err = client.GetNodeWake(ctx, id)
	default:
		res, err = client.WakeNode(ctx, id)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("wake node %q: %w", id, err))
	}
	code, online := exitOK, false
	if *wait {
		var werr error
		_, code, werr = waitForOperation(ctx, limit, *poll, apiclient.NodeResource{ID: id},
			func(n apiclient.NodeResource) string {
				if n.Status == "online" {
					return "succeeded"
				}
				return n.Status
			},
			func(ctx context.Context) (apiclient.NodeResource, bool, error) {
				n, err := client.GetNode(ctx, id)
				return n, err == nil, err
			})
		if werr != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("get node %q: %w", id, werr))
		}
		online = code == exitOK
		if cur, gerr := client.GetNodeWake(ctx, id); gerr == nil {
			res = cur
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		switch {
		case online:
			_, _ = fmt.Fprintf(stdout, "node %q is online\n", id)
		case !res.Configured:
			_, _ = fmt.Fprintf(stdout, "node %q has no wake target\n", id)
		case res.LastWakeAt == "":
			_, _ = fmt.Fprintf(stdout, "node %q wake target %s (never woken)\n", id, res.MAC)
		case res.CameUpAt != "":
			_, _ = fmt.Fprintf(stdout, "node %q woken at %s, came up at %s\n", id, res.LastWakeAt, res.CameUpAt)
		default:
			_, _ = fmt.Fprintf(stdout, "node %q woken at %s, not up yet\n", id, res.LastWakeAt)
		}
		if waking && !online && res.Configured && res.CameUpAt == "" {
			_, _ = fmt.Fprintf(stdout, "Check again with `%s nodes wake %s --status`.\n", prog, id)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return code
}
