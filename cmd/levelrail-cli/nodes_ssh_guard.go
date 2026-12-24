package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runNodesSSHGuard(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: e8db97d5af29
	// A separate flag set keeps --dry-run and --yes off the single-server form.
	if wantsEveryNode(args) {
		return runNodesSSHGuardEvery(prog, args, stdout, stderr, lookupEnv)
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes ssh-guard", "print the state as JSON", stderr)
	all := fs.Bool("all", false, "remove every block (unblock)")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, nodesSimpleUsage(prog, "ssh-guard <node> on | off | status | unblock <ip>|--all | allow <cidr> | disallow <cidr>",
			"--every-node status|on [--allow CIDR] [--dry-run] [--yes] covers every server you can see, one at a time.\nBlocks source addresses that fail SSH login too often on a Linux node. Off removes the blocks it added.\nThresholds are runtime settings (ssh_guard.*)."))
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos := fs.Args()
	want := map[string]int{"on": 2, "off": 2, "status": 2, "unblock": 3, "allow": 3, "disallow": 3}
	if len(pos) >= 2 && pos[1] == "unblock" && *all {
		want["unblock"] = 2
	}
	if len(pos) < 2 || want[pos[1]] != len(pos) || (*all && pos[1] != "unblock") {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	id, verb := pos[0], pos[1]
	var res apiclient.SSHGuard
	var err error
	switch verb {
	case "status":
		res, err = client.GetSSHGuard(ctx, id)
	case "on", "off":
		res, err = client.SetSSHGuard(ctx, id, verb == "on")
	case "unblock":
		if *all {
			res, err = client.UnblockAllSSHGuard(ctx, id)
		} else {
			res, err = client.UnblockSSHGuard(ctx, id, pos[2])
		}
	default:
		res, err = client.AllowSSHGuard(ctx, id, pos[2], verb == "allow")
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("ssh guard %s on node %q: %w", verb, id, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printSSHGuard(stdout, res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printSSHGuard(out io.Writer, g apiclient.SSHGuard) {
	state := "off"
	if g.Enabled {
		state = "on"
	}
	_, _ = fmt.Fprintf(out, "SSH guard: %s\n", state)
	if !g.Supported {
		_, _ = fmt.Fprintf(out, "unavailable: %s\n", g.Reason)
	}
	_, _ = fmt.Fprintf(out, "blocks after %d failures in %ds for %ds, at most %d\n", g.MaxFailures, g.WindowSeconds, g.BlockSeconds, g.MaxBlocks)
	if len(g.Allowlist) > 0 {
		_, _ = fmt.Fprintf(out, "allowlist: %s\n", strings.Join(g.Allowlist, ", "))
	}
	for _, b := range g.Blocks {
		_, _ = fmt.Fprintf(out, "blocked %-39s %ds left\n", b.IP, b.RemainingSeconds)
	}
}
