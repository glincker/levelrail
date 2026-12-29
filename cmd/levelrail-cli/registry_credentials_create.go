package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/fielddesc"
)

// runRegistryCredentialsCreate implements "registry-credentials create":
// POST /api/v1/registry-credentials. A password is required: read from stdin
// or a prompt when no flag is given, so it stays out of shell history.
func runRegistryCredentialsCreate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "registry-credentials create", "print the created registry credential as JSON to stdout and nothing else", stderr)
	var preset, region string
	descFlags := registerDescriptorFlags(fs, fielddesc.RegistryCredential)
	fs.StringVar(&preset, "preset", "", "mint a self-refreshing login from a connected cloud account: ecr, artifact_registry or acr")
	fs.StringVar(&region, "region", "", "cloud region for --preset (ECR region, Artifact Registry location)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, registryCredentialsCreateUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	name, registryHost, username := *descFlags["name"], *descFlags["registry-host"], *descFlags["username"]
	password, expiresAt := *descFlags["password"], *descFlags["expires-at"]
	if name == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--name is required"))
	}
	if preset == "" && registryHost == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--registry-host is required"))
	}
	if preset == "" && username == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--username is required"))
	}
	if preset == "acr" && registryHost == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--registry-host is required for --preset acr"))
	}
	var expiresAtPtr *time.Time
	if expiresAt != "" {
		parsed, parseErr := time.Parse(time.RFC3339, expiresAt)
		if parseErr != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("--expires-at must be RFC3339: %v", parseErr))
		}
		expiresAtPtr = &parsed
	}

	if preset == "" && password == "" {
		read, err := readNodeProviderProtectedValue(stderr, "Registry password or token: ", "registry password")
		if err != nil || read == "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--password is required: pipe it on stdin or run interactively"))
		}
		password = read
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	created, err := client.CreateRegistryCredential(context.Background(), createRegistryCredentialRequest{
		Name: name, RegistryHost: registryHost, Username: username, Password: password, ExpiresAt: expiresAtPtr, Preset: preset, Region: region,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create registry credential %q: %w", name, err))
	}

	if err := renderResult(stdout, of.Format, of.Query, created, func() {
		_, _ = fmt.Fprintf(stdout, "registry credential %q (id %s, host %s) connected\n", created.Name, created.ID, created.RegistryHost)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	// The login stays saved either way, so a failed test only reports.
	if err := client.TestRegistryCredential(context.Background(), created.ID); err != nil {
		_, _ = fmt.Fprintf(stderr, "warning: saved, but the login test failed: %v\nretest with: %s registry-credentials test %s\n", err, prog, created.ID)
		return exitOK
	}
	_, _ = fmt.Fprintln(stderr, "login test passed")
	return exitOK
}

func registryCredentialsCreateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s registry-credentials create --name NAME --registry-host HOST --username USER [flags]

Connects a new registry credential.

Flags:
  --name string             display name for the registry credential (required)
  --registry-host string    registry hostname, e.g. ghcr.io (required)
  --username string         registry username (required)
  --password string         registry password or token; omit to read it from stdin or a prompt (a flag value is visible in the process list)
  --expires-at string       optional RFC3339 expiry the operator already knows
  --preset string           ecr, artifact_registry or acr: mint and auto-refresh the login from the connected cloud account (no username or password needed)
  --region string           region for --preset; --registry-host overrides the default host
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print the created registry credential as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
