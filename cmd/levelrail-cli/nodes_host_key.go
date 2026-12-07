package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesHostKey implements "nodes host-key <node>" and "nodes host-key accept <node> --fingerprint SHA256:...".
func runNodesHostKey(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 39ae0ee222a2
	accept := len(args) > 0 && args[0] == "accept"
	name := "nodes host-key"
	if accept {
		args = args[1:]
		name = "nodes host-key accept"
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, name, "print the host key status as JSON to stdout and nothing else", stderr)
	fingerprint := fs.String("fingerprint", "", "the pending SHA256 fingerprint you verified on the machine (accept only)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesHostKeyUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, name, "node id")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if accept {
		if strings.TrimSpace(*fingerprint) == "" {
			return usageError(stderr, prog, "nodes host-key accept needs --fingerprint SHA256:... of the pending key")
		}
		res, err := withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.NodeSSHHostKey, error) {
			return client.AcceptNodeSSHHostKey(context.Background(), id, strings.TrimSpace(*fingerprint), p)
		})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("accept host key for node %q: %w", id, err))
		}
		return renderHostKey(stdout, stderr, of, res, func() {
			_, _ = fmt.Fprintf(stdout, "node %s: host key %s is now pinned\n", id, res.Pinned)
		})
	}
	res, err := client.GetNodeSSHHostKey(context.Background(), id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("host key of node %q: %w", id, err))
	}
	return renderHostKey(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "pinned:  %s\n", res.Pinned)
		if res.Mismatch {
			_, _ = fmt.Fprintf(stdout, "pending: %s (%s, connections are refused until accepted)\n", res.Pending, res.PendingType)
			_, _ = fmt.Fprintf(stdout, "verify it on the machine, then run: %s nodes host-key accept %s --fingerprint %s\n", prog, id, res.Pending)
		}
	})
}

func renderHostKey(stdout, stderr io.Writer, of outputFlags, res apiclient.NodeSSHHostKey, text func()) int {
	if err := renderResult(stdout, of.Format, of.Query, res, text); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func nodesHostKeyUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes host-key <node> [flags]
  %[1]s nodes host-key accept <node> --fingerprint SHA256:... [flags]

Shows the pinned ssh host key of a node and any changed key the server
offered since. A changed key is never trusted automatically. Accepting it
needs a root token, your password (and authenticator code) and the exact
pending fingerprint.

Flags:
  --fingerprint string   pending fingerprint to accept
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
