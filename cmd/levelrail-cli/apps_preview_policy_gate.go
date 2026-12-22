package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsPreviewPolicy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 6d04c824eb78
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsPreviewPolicyUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsPreviewPolicyUsage(prog))
		return exitOK
	case "reveal-gate-password":
		return runPreviewGatePassword(prog, args[1:], stdout, stderr, lookupEnv, true)
	case "rotate-gate-password":
		return runPreviewGatePassword(prog, args[1:], stdout, stderr, lookupEnv, false)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps preview-policy subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsPreviewPolicyUsage(prog))
		return exitUsage
	}
}

func appsPreviewPolicyUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps preview-policy reveal-gate-password <app> [flags]   print the generated preview password (asks for your password)
  %[1]s apps preview-policy rotate-gate-password <app> [flags]   generate a new preview password and push it to running previews

Previews are protected by basic auth. A generated password can be revealed
on request; a password an operator set is never readable. Both actions
need a token with the right ability plus your password typed at the prompt,
and every one is audited without the value.
`, prog)
}

// printKeptGateDomains names the hosts a preview password change skipped.
func printKeptGateDomains(out io.Writer, domains []string) {
	if len(domains) > 0 {
		_, _ = fmt.Fprintf(out, "These domains have their own password and were not changed: %s\n", strings.Join(domains, ", "))
	}
}

func runPreviewGatePassword(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), reveal bool) int {
	verb := "rotate-gate-password"
	if reveal {
		verb = "reveal-gate-password"
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps preview-policy "+verb, "print the result as JSON", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPreviewPolicyUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	app, ok := requireOneArg(fs, stderr, prog, "apps preview-policy "+verb, "app name")
	if !ok {
		return exitUsage
	}
	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if reveal {
		res, err := withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.PreviewGateReveal, error) {
			return client.RevealPreviewGatePassword(ctx, app, p)
		})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("reveal preview password for app %q: %w", app, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, res, func() {
			_, _ = fmt.Fprintln(stderr, "This password opens every preview of the app. Do not paste it into logs or tickets.")
			_, _ = fmt.Fprintf(stdout, "username: %s\npassword: %s\n", res.Username, res.Password)
		})
	}
	res, err := withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.PreviewGateRotation, error) {
		return client.RotatePreviewGatePassword(ctx, app, p)
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("rotate preview password for app %q: %w", app, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "rotated the preview password for %s, %d running previews updated\n", app, res.PreviewsUpdated)
		for _, d := range res.FailedDomains {
			_, _ = fmt.Fprintf(stderr, "%s still has the old password until its next deploy\n", d)
		}
		printKeptGateDomains(stdout, res.KeptDomains)
	})
}
