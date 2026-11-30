package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesGet implements "nodes get <id>": GET /api/v1/nodes/{id}.
func runNodesGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes get", "print the node as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesGetUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "nodes get", "node id or name")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	node, err := client.GetNode(context.Background(), id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get node %q: %w", id, err))
	}

	if err := renderResult(stdout, of.Format, of.Query, node, func() { printNodeHuman(stdout, node) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func nodesGetUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes get <id|name> [flags]

Shows one node's current state: address, labels and the apps and databases placed on it.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the node as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// windowsNodeLimits is what a Windows node cannot do, from ADR 093
// ("What a Windows node cannot do, stated plainly"). Keep it in step with the dashboard.
var windowsNodeLimits = []string{
	"Linux containers only, run in the Docker Desktop VM",
	"no host network enforcement or build cgroup limits",
	"volume file browsing is not available",
	"the mesh is not available yet",
	"bind mounts are slower than on Linux",
}

// printNodeRuntimeHuman prints the container runtime and, for a Windows
// node, the limits block. The OS and arch line is printNodeCertHuman's.
func printNodeRuntimeHuman(out io.Writer, a *apiclient.NodeAgentResource) {
	if a == nil {
		return
	}
	runtimeKind := a.RuntimeKind
	if runtimeKind == "" {
		runtimeKind = "not reported"
	}
	_, _ = fmt.Fprintf(out, "runtime:                 %s\n", runtimeKind)
	if a.OS != "windows" {
		return
	}
	_, _ = fmt.Fprintln(out, "limits:")
	for _, l := range windowsNodeLimits {
		_, _ = fmt.Fprintf(out, "  - %s\n", l)
	}
}
