package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// apps email is the CLI counterpart of the /api/v1/apps/{name}/email routes.

func runAppsEmail(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: cbe9d1c400d9
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsEmailUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsEmailUsage(prog))
		return exitOK
	case "show":
		return runAppsEmailShow(prog, args[1:], stdout, stderr, lookupEnv)
	case "attach":
		return runAppsEmailAttach(prog, args[1:], stdout, stderr, lookupEnv)
	case "detach":
		return runAppsEmailDetach(prog, args[1:], stdout, stderr, lookupEnv)
	case "test":
		return runAppsEmailTest(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps email subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsEmailUsage(prog))
		return exitUsage
	}
}

func appsEmailUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps email show <app> [flags]                                  show the sending provider attached to an app
  %[1]s apps email attach <app> <provider-id> [--from ADDRESS] [flags]  give <app> the SMTP_* env vars
  %[1]s apps email detach <app> [flags]                                remove the SMTP_* env vars
  %[1]s apps email test <app> [--to ADDRESS] [flags]                   send a test message over the app's settings

Add a provider first with "%[1]s settings email providers".
attach, detach and test need a root account.
Run "%[1]s apps email <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runAppsEmailShow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps email show", "print the attachment as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps email show <app> [flags]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, appName, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps email show", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	result, err := client.GetAppEmail(context.Background(), appName)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("show email of app %q: %w", appName, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, result, func() { printAppEmailHuman(stdout, prog, appName, result) })
}

func runAppsEmailAttach(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps email attach", "print the resulting attachment as JSON to stdout and nothing else", stderr)
	var from string
	fs.StringVar(&from, "from", "", "sender address for SMTP_FROM (default: the provider's)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps email attach <app> <provider-id> [--from ADDRESS] [flags]\n\nInjects SMTP_HOST, SMTP_PORT, SMTP_USERNAME, SMTP_PASSWORD and SMTP_FROM at\nthe app's next container start. The credential is never shown.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	cmd := twoArgCmd{prog: prog, cmdLabel: "apps email attach", argsLabel: "an app name and a provider id"}
	client, appName, providerID, jsonOut, of, exitCode, ok := parseTwoArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, cmd, lookupEnv)
	if !ok {
		return exitCode
	}
	result, err := client.AttachAppEmail(context.Background(), appName, apiclient.AttachAppEmailRequest{ProviderID: providerID, From: from})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("attach email provider to app %q: %w", appName, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, result, func() { printAppEmailHuman(stdout, prog, appName, result) })
}

func runAppsEmailDetach(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps email detach", "print {\"detached\": true} as JSON to stdout on success and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps email detach <app> [flags]\n\nRemoves the SMTP_* env vars from <app>.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, appName, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps email detach", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	if err := client.DetachAppEmail(context.Background(), appName); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("detach email provider from app %q: %w", appName, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, map[string]bool{"detached": true}, func() {
		_, _ = fmt.Fprintf(stdout, "email provider detached from app %q\n", appName)
	})
}

func runAppsEmailTest(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps email test", "print the recipient as JSON to stdout on success and nothing else", stderr)
	var to string
	fs.StringVar(&to, "to", "", "recipient (default: your own account email)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps email test <app> [--to ADDRESS] [flags]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, appName, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps email test", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	result, err := client.TestAppEmail(context.Background(), appName, apiclient.TestAppEmailRequest{To: to})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("send test email for app %q: %w", appName, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, result, func() {
		_, _ = fmt.Fprintf(stdout, "test email sent to %s\n", result.To)
	})
}

func printAppEmailHuman(out io.Writer, prog, app string, r apiclient.AppEmailResource) {
	if !r.Attached {
		_, _ = fmt.Fprintf(out, "no email provider attached\nfind a provider id: %[1]s settings email providers list\nthen: %[1]s apps email attach %[2]s PROVIDER_ID\n", prog, app)
		return
	}
	_, _ = fmt.Fprintf(out, "provider: %s (%s, %s)\nenv:      %s\n", r.ProviderName, r.ProviderID, r.Backend, strings.Join(r.EnvVars, ", "))
}
