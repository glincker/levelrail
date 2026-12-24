package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// runRegistryCredentialsDelete implements "registry-credentials delete
// <id>": DELETE /api/v1/registry-credentials/{id}.
func runRegistryCredentialsDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "registry-credentials delete", "print {\"deleted\": true} as JSON to stdout on success and nothing else", stderr)
	yes := fs.Bool("yes", false, "delete even when apps use this credential")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, registryCredentialsDeleteUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "registry-credentials delete", "registry credential id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	if !*yes {
		usage, err := client.GetRegistryCredentialUsage(context.Background(), id)
		var apiErr *apiError
		switch {
		case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound:
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete registry credential %q: %w", id, err))
		case err != nil:
			_, _ = fmt.Fprintf(stderr, "%s: warning: could not check which apps use this credential; pass --yes to delete it anyway\n", prog)
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("check usage of registry credential %q: %w", id, err))
		case len(usage.Services) > 0:
			return reportError(stdout, stderr, jsonOut, newValidationError("registry credential %q is used by %d app(s): %s. Their next pull will fail. Pass --yes to delete it anyway", id, len(usage.Services), strings.Join(usage.Services, ", ")))
		}
	}

	if err := client.DeleteRegistryCredential(context.Background(), id); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete registry credential %q: %w", id, err))
	}

	if err := renderResult(stdout, of.Format, of.Query, map[string]bool{"deleted": true}, func() {
		_, _ = fmt.Fprintf(stdout, "registry credential %q disconnected\n", id)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func registryCredentialsDeleteUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s registry-credentials delete <id> [flags]

Disconnects a registry credential. When apps use it, they are listed and
--yes is required: their next image pull fails once it is gone.

Flags:
  --yes                     delete even when apps use it, or usage cannot be checked
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print {"deleted": true} as JSON to stdout on success, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
