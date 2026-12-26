package main

import (
	"context"
	"fmt"
	"io"
)

// runNodesCordon implements "nodes cordon <id>": POST
// /api/v1/nodes/{id}/cordon.
func runNodesCordon(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runNodesSetSchedulable(prog, "cordon", args, stdout, stderr, lookupEnv)
}

// runNodesUncordon implements "nodes uncordon <id>": POST
// /api/v1/nodes/{id}/uncordon, the inverse of runNodesCordon, mirroring
// how handleCordonNode/handleUncordonNode share one file server-side.
func runNodesUncordon(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runNodesSetSchedulable(prog, "uncordon", args, stdout, stderr, lookupEnv)
}

// runNodesSetSchedulable is the shared implementation behind both
// runNodesCordon and runNodesUncordon: same flags, same flow, only the
// verb and the client method called differ.
func runNodesSetSchedulable(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes "+verb, "print the updated node as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesCordonUsage(prog, verb)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "nodes "+verb, "node id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	var node nodeResource
	var err error
	if verb == "cordon" {
		node, err = client.CordonNode(context.Background(), id)
	} else {
		node, err = client.UncordonNode(context.Background(), id)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s node %q: %w", verb, id, err))
	}

	if err := renderResult(stdout, of.Format, of.Query, node, func() {
		_, _ = fmt.Fprintf(stdout, "node %q schedulable: %t\n", id, node.Schedulable)
		if verb == "cordon" {
			_, _ = fmt.Fprintf(stdout, "Allow new placements again with `%[1]s nodes uncordon %[2]s`. Move what runs there with `%[1]s nodes drain %[2]s`.\n", prog, id)
		}
		if verb == "uncordon" {
			_, _ = fmt.Fprintf(stdout, "Apps that a drain moved away do not move back by themselves. Bring them back with `%s nodes undrain %s --bring-back`.\n", prog, id)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func nodesCordonUsage(prog, verb string) string {
	desc := "Marks a node unschedulable for new placements, without evacuating anything already running there."
	if verb == "uncordon" {
		desc = "Puts a cordoned or drained node back in service, so it takes new placements again.\nApps that a drain moved away do not move back by themselves, see nodes undrain --bring-back.\nIt is refused while the server of the node is being deleted."
	}
	return fmt.Sprintf(`Usage:
  %[1]s nodes %[5]s <id> [flags]

%[6]s

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the updated node as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, verb, desc)
}
