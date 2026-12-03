package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runUsersResetTwoFactor implements "users reset-2fa <id>". The server asks for a step-up first.
func runUsersResetTwoFactor(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 984cc4a9f1b7
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "users reset-2fa", "print the result as JSON to stdout on success and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, usersResetTwoFactorUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "users reset-2fa", "user id")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := withStepUp(stderr, func(p *apiclient.StepUpProof) (map[string]string, error) {
		return map[string]string{"user_id": id, "two_factor": "removed"}, client.ResetUserTwoFactor(context.Background(), id, p)
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("reset two-factor for %q: %w", id, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		_, _ = fmt.Fprintf(stdout, "two-factor authentication removed for user %q; their sessions and trusted browsers were revoked\n", id)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func usersResetTwoFactorUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s users reset-2fa <id> [flags]

Removes the authenticator and recovery codes of a user who lost them. Asks
you to confirm it is you, ends that user's sessions and trusted browsers, and
is audited. Refused for your own account and for a user with a higher role.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the result as JSON to stdout on success, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
