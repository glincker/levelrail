package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/attention"
)

// Full replace; with neither password flag the stored one is kept.
func runRegistryCredentialsUpdate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "registry-credentials update", "print the updated registry credential as JSON to stdout and nothing else", stderr)
	var name, registryHost, username, password, expiresAt string
	fs.StringVar(&name, "name", "", "display name for the registry credential (required)")
	fs.StringVar(&registryHost, "registry-host", "", "registry hostname, e.g. ghcr.io (required)")
	fs.StringVar(&username, "username", "", "registry username (required)")
	fs.StringVar(&password, "password", "", "new registry password or token; omit to keep the existing one (required when the registry address changes)")
	var passwordStdin bool
	fs.BoolVar(&passwordStdin, "password-stdin", false, "read the new password from stdin or a prompt")
	fs.StringVar(&expiresAt, "expires-at", "", "optional RFC3339 expiry the operator already knows; omit to keep it, pass an empty value to clear it")
	var redeploy redeployFlags
	redeploy.register(fs)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, registryCredentialsUpdateUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "registry-credentials update", "registry credential id")
	if !ok {
		return exitUsage
	}

	if name == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--name is required"))
	}
	if registryHost == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--registry-host is required"))
	}
	if username == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--username is required"))
	}
	var expiresAtPtr *time.Time
	if expiresAt != "" {
		parsed, parseErr := time.Parse(time.RFC3339, expiresAt)
		if parseErr != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("--expires-at must be RFC3339: %v", parseErr))
		}
		expiresAtPtr = &parsed
	}

	if err := redeploy.validate(); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	if passwordStdin && !redeploy.dryRun {
		if password != "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("use --password or --password-stdin, not both"))
		}
		read, err := readNodeProviderProtectedValue(stderr, "New registry password or token: ", "registry password")
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		if read == "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--password-stdin read an empty password"))
		}
		password = read
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	if redeploy.dryRun {
		results, err := redeployAfterLoginFix(ctx, client, prog, id, redeploy, stderr)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		if err := renderResult(stdout, of.Format, of.Query, results, func() {
			_, _ = fmt.Fprintln(stdout, "dry run: nothing changed")
		}); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return redeployExitCode(results)
	}

	if !flagWasSet(fs, "expires-at") {
		stored, gerr := client.GetRegistryCredential(context.Background(), id)
		if gerr != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read registry credential %q: %w", id, gerr))
		}
		expiresAtPtr = stored.ExpiresAt
	}

	updated, err := client.UpdateRegistryCredential(context.Background(), id, updateRegistryCredentialRequest{
		Name: name, RegistryHost: registryHost, Username: username, Password: password, ExpiresAt: expiresAtPtr,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("update registry credential %q: %w", id, err))
	}

	line := fmt.Sprintf("registry credential %q (id %s) updated\n", updated.Name, updated.ID)
	hint := fmt.Sprintf("%s registry-credentials update %s --name %s --registry-host %s --username %s --redeploy-failed",
		prog, attention.ShellArg(id), attention.ShellArg(name), attention.ShellArg(registryHost), attention.ShellArg(username))
	return finishRegistryLoginChange(ctx, client, prog, id, hint, line, updated, redeploy,
		cliOutput{stdout: stdout, stderr: stderr, format: of.Format, query: of.Query, json: jsonOut})
}

func registryCredentialsUpdateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s registry-credentials update <id> --name NAME --registry-host HOST --username USER [flags]

Updates a registry credential's name/registry host/username/expiry. Add
--password-stdin (or --password) to rotate its stored password in the same call; omit it to
leave the password unchanged, except that changing the registry host, scheme
or port requires it. Omit --expires-at to keep a previously-set
expiry, or pass an empty value to clear it.

Flags:
  --name string             display name for the registry credential (required)
  --registry-host string    registry hostname, e.g. ghcr.io (required)
  --username string         registry username (required)
  --password string         new registry password or token, omit to keep it (required if the address changes)
  --password-stdin          read the new password from stdin or a prompt
  --expires-at string       optional RFC3339 expiry, omit to keep it
  --redeploy-failed         test the login, then redeploy the apps whose deploy failed on it
  --yes                     with --redeploy-failed: do not ask before redeploying
  --dry-run                 with --redeploy-failed: list the apps and change nothing
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print the updated registry credential as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
