package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAuthRecovery shows whether the account can get back in, and sends a test email to your own address.
func runAuthRecovery(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: c1fb82e38e89
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, authRecoveryUsage(prog))
		return exitUsage
	}
	verb, rest := args[0], args[1:]
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, authRecoveryUsage(prog))
		return exitOK
	case "status":
	case "test-email":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown auth recovery subcommand %q\n\n", prog, verb)
		_, _ = fmt.Fprint(stderr, authRecoveryUsage(prog))
		return exitUsage
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "auth recovery "+verb, "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, authRecoveryUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, rest, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	var (
		result any
		text   func()
	)
	if verb == "status" {
		st, err := client.GetRecoveryStatus(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("get recovery status: %w", err))
		}
		result, text = st, func() { printRecoveryStatus(stdout, st) }
	} else {
		res, err := withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.RecoveryTestResult, error) {
			return client.SendRecoveryTestEmail(ctx, p)
		})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("send recovery test email: %w", err))
		}
		result, text = res, func() { _, _ = fmt.Fprintf(stdout, "test email sent to %s\n", res.To) }
	}
	if err := renderResult(stdout, of.Format, of.Query, result, text); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printRecoveryStatus(out io.Writer, st apiclient.RecoveryStatus) {
	_, _ = fmt.Fprintf(out, "recovery level: %s\n", st.Level)
	for _, p := range st.Paths {
		line := fmt.Sprintf("  %-26s %s", p.ID, p.State)
		if p.Fix != "" {
			line += " (fix: " + p.Fix + ")"
		}
		_, _ = fmt.Fprintln(out, line)
	}
}

func authRecoveryUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s auth recovery status [flags]       which ways back into your account work
  %[1]s auth recovery test-email [flags]   send a test email to your own address (asks for your password)

The level is safe, at risk or exposed. test-email needs an instance admin
token that belongs to a user and proves that recovery email is delivered.

Flags:
  --token string     API token (default: %[2]s env var, then the credentials file)
  --api-url string   control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string   named credentials profile to read
  --json             print JSON to stdout, nothing else
  --output string    output format: json, ndjson, yaml, table, wide, text or name
  --query string     JMESPath expression to filter the result before printing
  -h, --help         show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
