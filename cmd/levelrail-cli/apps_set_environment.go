package main

import (
	"context"
	"fmt"
	"io"
)

// runAppsSetEnvironment implements "apps set-environment": PUT /api/v1/apps/{name}/environment.
func runAppsSetEnvironment(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps set-environment", "print the updated app as JSON to stdout and nothing else", stderr)
	var confirm bool
	bindConfirmFlag(fs, &confirm, "confirm tagging an app into a protected environment; omit to be prompted interactively if needed")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsSetEnvironmentUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest, ok := requireArgs(fs, stderr, prog, "apps set-environment", "an app name and an environment id", 2)
	if !ok {
		return exitUsage
	}
	name, environmentID := rest[0], rest[1]

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := confirmProtectedEnvironment(confirm, stdin, stderr, func(confirm bool) (deployTriggerResult, error) {
		return client.SetAppEnvironmentConfirmed(context.Background(), name, environmentID, confirm)
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set environment for app %q: %w", name, err))
	}

	return writeAppEnvironmentResult(stdout, stderr, of, prog, name, res,
		fmt.Sprintf("app %q tagged with environment %q", name, environmentID))
}

// writeAppEnvironmentResult never reports done while the move still waits for approval.
func writeAppEnvironmentResult(stdout, stderr io.Writer, of outputFlags, prog, name string, res deployTriggerResult, done string) int {
	if res.PendingApproval != nil {
		return writeResult(stdout, stderr, of, res, func() {
			writeMovePending(stdout, prog, name, res.PendingApproval.ID)
		})
	}
	var updated appResource
	if res.AppResource != nil {
		updated = *res.AppResource
	}
	return writeResult(stdout, stderr, of, updated, func() {
		_, _ = fmt.Fprintln(stdout, done)
	})
}

func appsSetEnvironmentUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps set-environment <name> <environment-id> [flags]

Tags an app with an environment (create one first via "%[1]s apps
environments create"). If the environment is protected, this fails unless
--confirm is set or you type "yes" at the interactive prompt.

Flags:
  --confirm                  confirm tagging into a protected environment, skipping the interactive prompt
  --yes, -y                  same as --confirm
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the updated app as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// runAppsClearEnvironment implements "apps clear-environment <name>":
// PUT /api/v1/apps/{name}/environment with an empty environment_id.
func runAppsClearEnvironment(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps clear-environment", "print the updated app as JSON to stdout and nothing else", stderr)
	var confirm bool
	bindConfirmFlag(fs, &confirm, "confirm untagging an app from a protected environment; omit to be prompted interactively if needed")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsClearEnvironmentUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	name, ok := requireOneArg(fs, stderr, prog, "apps clear-environment", "app name")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := confirmProtectedEnvironment(confirm, stdin, stderr, func(confirm bool) (deployTriggerResult, error) {
		return client.SetAppEnvironmentConfirmed(context.Background(), name, "", confirm)
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("clear environment for app %q: %w", name, err))
	}

	return writeAppEnvironmentResult(stdout, stderr, of, prog, name, res,
		fmt.Sprintf("app %q untagged from its environment", name))
}

func appsClearEnvironmentUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps clear-environment <name> [flags]

Removes an app's environment tag. If the environment is protected, this fails
unless --confirm is set or you type "yes" at the interactive prompt.

Flags:
  --confirm                  confirm leaving a protected environment, skipping the interactive prompt
  --yes, -y                  same as --confirm
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the updated app as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
