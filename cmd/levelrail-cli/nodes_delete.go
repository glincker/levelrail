package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// The server refuses with 409 while services or databases are placed on the node; its message is shown as-is.
func runNodesDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes delete", "print {\"deleted\": true} as JSON to stdout on success and nothing else", stderr)
	// Delete never prompts; the flag only keeps scripts written for other destructive commands working.
	fs.Bool("yes", false, "accepted for scripts; nodes delete does not ask for confirmation")
	force := fs.Bool("force", false, "drop pending spread cleanup rows and delete anyway")
	confirm := fs.String("confirm", "", "the node id again, to skip the --force prompt")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesDeleteUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "nodes delete", "node id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	// Read first: the answer must not depend on the record that is about to go.
	provisions, listErr := client.ListNodeProvisions(context.Background())

	printPlacedBeforeDelete(stderr, client, prog, id)

	del := client.DeleteNode
	if *force {
		warning := fmt.Sprintf("This deletes node %q and drops its pending spread cleanup rows.", id)
		if err := confirmTypedValue(id, *confirm, warning, stdinSource, stderr); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		del = client.ForceDeleteNode
	}

	if err := del(context.Background(), id); err != nil {
		code := reportError(stdout, stderr, jsonOut, fmt.Errorf("delete node %q: %w", id, err))
		var apiErr *apiError
		// Other 409s on this route (spread replicas) are not fixed by a drain.
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict && strings.Contains(apiErr.Message, "drain it first") {
			_, _ = fmt.Fprintf(stderr, "run: %s nodes drain %s --wait\n", prog, id)
		}
		if !*force && errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict && strings.Contains(apiErr.Message, "spread cleanup pending") {
			_, _ = fmt.Fprintf(stderr, "to drop the cleanup rows run: %s nodes delete %s --force\n", prog, id)
		}
		return code
	}
	warnServerStillRuns(stderr, prog, id, provisions, listErr, goBackFlags(apiURLFlag, profileFlag))

	return writeResult(stdout, stderr, of, map[string]bool{"deleted": true}, func() {
		_, _ = fmt.Fprintf(stdout, "node %q deleted\n", id)
	})
}

// printPlacedBeforeDelete names what was on the node; a failed read only warns, the delete still goes ahead.
func printPlacedBeforeDelete(stderr io.Writer, client *Client, prog, id string) {
	placed, err := client.ListNodeResources(context.Background(), id)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "warning: could not list what runs on this node; see %s nodes resources %s\n", prog, id)
		return
	}
	if len(placed.Resources) == 0 {
		return
	}
	_, _ = fmt.Fprintf(stderr, "on node %q before delete:\n", id)
	for _, r := range placed.Resources {
		_, _ = fmt.Fprintf(stderr, "  %s %s\n", r.Kind, r.Name)
	}
}

// warnServerStillRuns says that deleting the record did not delete the cloud server.
func warnServerStillRuns(stderr io.Writer, prog, id string, provisions []nodeProvisionResource, listErr error, flags []string) {
	if listErr != nil {
		_, _ = fmt.Fprintf(stderr, "warning: could not check whether a cloud server was created for this node; see %s nodes provisions list\n", prog)
		return
	}
	for _, p := range provisions {
		if p.NodeID == id && p.Status != nodeProvisionDestroyed {
			_, _ = fmt.Fprintf(stderr, "warning: the %s server %s was not deleted, so it still runs and may be billed. To destroy it: %s\n",
				p.Provider, p.Name, quoteArgv(append([]string{prog, "nodes", "provisions", "destroy", p.ID}, flags...)))
		}
	}
}

func nodesDeleteUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes delete <id> [flags]

Deletes a node. Refused (409) while any service or database is still
placed on it; drain it first with "%[1]s nodes drain <id>".
A cloud server is not deleted with it: use "%[1]s nodes retire <id>" for that.

Flags:
  --force                   drop pending spread cleanup rows; asks you to type the node id
  --confirm string          the node id again, to skip the --force prompt
  --yes                     accepted for scripts; this command does not prompt
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print {"deleted": true} as JSON to stdout on success, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
