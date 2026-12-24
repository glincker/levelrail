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

	if err := client.DeleteNode(context.Background(), id); err != nil {
		code := reportError(stdout, stderr, jsonOut, fmt.Errorf("delete node %q: %w", id, err))
		var apiErr *apiError
		// Other 409s on this route (spread replicas) are not fixed by a drain.
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict && strings.Contains(apiErr.Message, "drain it first") {
			_, _ = fmt.Fprintf(stderr, "run: %s nodes drain %s --wait\n", prog, id)
		}
		return code
	}

	if err := renderResult(stdout, of.Format, of.Query, map[string]bool{"deleted": true}, func() {
		_, _ = fmt.Fprintf(stdout, "node %q deleted\n", id)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func nodesDeleteUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes delete <id> [flags]

Deletes a node. Refused (409) while any service or database is still
placed on it; drain it first with "%[1]s nodes drain <id>".

Flags:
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
