package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesHardware implements "nodes hardware <id>".
func runNodesHardware(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 6e60ec5b4e07
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes hardware", "print hardware health as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesHardwareUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "nodes hardware", "node id")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	hw, err := client.GetNodeHardware(context.Background(), id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get hardware health for node %q: %w", id, err))
	}
	return renderPatchResult(stdout, stderr, of, hw, func() { _, _ = fmt.Fprint(stdout, formatNodeHardware(hw)) })
}

func formatNodeHardware(h apiclient.NodeHardware) string {
	if !h.Reported {
		return "unknown, the server has not reported hardware\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s\n", h.Status, sanitizeServerText(h.Message))
	if h.Stale {
		fmt.Fprintln(&b, "stale: the last report is old")
	}
	if h.Evidence != "" {
		fmt.Fprintf(&b, "evidence: %s\n", sanitizeServerText(h.Evidence))
	}
	if h.Fix != "" {
		fmt.Fprintf(&b, "fix: %s\n", sanitizeServerText(h.Fix))
	}
	return b.String()
}

// runNodesOSUpdates implements "nodes os-updates <id> [--enabled=BOOL]".
func runNodesOSUpdates(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes os-updates", "print the setting as JSON to stdout and nothing else", stderr)
	enabled := fs.Bool("enabled", false, "allow (--enabled) or refuse (--enabled=false) OS updates from the control plane")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesOSUpdatesUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "nodes os-updates", "node id")
	if !ok {
		return exitUsage
	}
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == "enabled" })

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var (
		out apiclient.NodeOSUpdates
		err error
	)
	if set {
		out, err = client.SetNodeOSUpdates(ctx, id, *enabled)
	} else {
		out, err = client.GetNodeOSUpdates(ctx, id)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("os updates setting for node %q: %w", id, err))
	}
	return renderPatchResult(stdout, stderr, of, out, func() { _, _ = fmt.Fprintln(stdout, formatNodeOSUpdates(out)) })
}

func formatNodeOSUpdates(o apiclient.NodeOSUpdates) string {
	switch {
	case o.Local:
		return "always on: this is the control plane's own host"
	case !o.Enabled:
		return "off"
	case !o.Supported:
		return "on, but the server's agent is not connected or cannot install updates"
	}
	return "on"
}

func nodesHardwareUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes hardware <id> [flags]

Shows one server's hardware health from its last report. Needs the root ability.
`, prog)
}

func nodesOSUpdatesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes os-updates <id> [--enabled=BOOL] [flags]

Shows whether the control plane may install OS updates on a server, or changes
it with --enabled or --enabled=false. Needs the root ability.
`, prog)
}
