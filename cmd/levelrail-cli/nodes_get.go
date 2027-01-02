package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/brand"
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
		if local, ok := unrecordedLocalNode(context.Background(), client, id, err); ok {
			node, err = local, nil
		}
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get node %q: %w", id, err))
	}

	return writeResult(stdout, stderr, of, node, func() { printNodeHuman(stdout, prog, node) })
}

// unrecordedLocalNode answers for the control plane server that `nodes list` shows without a node record.
func unrecordedLocalNode(ctx context.Context, client *apiclient.Client, id string, getErr error) (apiclient.NodeResource, bool) {
	var apiErr *apiclient.APIError
	if !errors.As(getErr, &apiErr) || apiErr.StatusCode != http.StatusNotFound {
		return apiclient.NodeResource{}, false
	}
	for _, n := range client.WithLocalNode(ctx, nil) {
		if n.ID == id || id == apiclient.LocalNodeID {
			return n, true
		}
	}
	return apiclient.NodeResource{}, false
}

func nodesGetUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes get <id|name> [flags]

Shows one node's current state: address, labels and the apps and databases placed on it.
The state says what the server is doing, and for a delete that failed what to run next.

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

// runNodesWait implements "nodes wait <id> --for online": polls GET /api/v1/nodes/{id}.
func runNodesWait(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes wait", "print the final node as JSON to stdout and nothing else", stderr)
	waitFor := fs.String("for", "", "condition to wait for: online (required)")
	timeoutFlag := fs.String("timeout", "5m", "give up and exit 6 after this long")
	pollFlag := fs.Duration("poll-interval", opWaitPollInterval, "how often to check the node")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s nodes wait <id|name> --for online [--timeout 5m] [--poll-interval 2s] [--json]\n\nBlocks until the node reports online. Exit 0 online, 5 failed, 6 timed out.\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "nodes wait", "node id or name")
	if !ok {
		return exitUsage
	}
	if *waitFor != "online" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--for must be online, got %q", *waitFor))
	}
	timeout, err := parseOpTimeout(*timeoutFlag)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	// The shared poller treats "succeeded" as done, so online maps onto it.
	node, code, werr := waitForOperation(context.Background(), timeout, *pollFlag, apiclient.NodeResource{ID: id, Status: "pending"},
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
	if err := renderResult(stdout, of.Format, of.Query, node, func() {
		_, _ = fmt.Fprintf(stdout, "node %q: %s\n", id, waitedStatus(node.Status, code))
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if code != exitOK && !jsonOut {
		printNodeWaitNext(stderr, prog, node)
	}
	return code
}

// printNodeWaitNext says where to look when a node did not come online.
func printNodeWaitNext(out io.Writer, prog string, n apiclient.NodeResource) {
	agent := "levelrail-agent"
	if b, err := brand.LoadEmbedded(); err == nil {
		agent = b.AgentName()
	}
	_, _ = fmt.Fprintf(out, "agent logs, on the new server: journalctl -u %[1]s -n 50 (or: docker logs %[1]s)\n", agent)
	if n.StatusReason == nodeReasonEnrolledNeverConnected {
		_, _ = fmt.Fprintf(out, "it enrolled but never connected; get a new join command: %s nodes reenroll-token %s\n", prog, n.ID)
	}
}
