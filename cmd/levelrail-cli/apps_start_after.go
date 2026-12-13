package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsStartAfterUsage(prog string) string {
	// ref: e9614701e345
	return fmt.Sprintf(`Usage:
  %[1]s apps start-after <app-name> [flags]
  %[1]s apps start-after <app-name> --set app:NAME,database:NAME [flags]
  %[1]s apps start-after <app-name> --clear [flags]

An app that starts after another app or database waits for it to be ready
when it is not already running, for example after a server reboot. The wait
is bounded by the apps.start_after_timeout setting, then it starts anyway.

Flags:
  --set string            comma separated app:NAME and database:NAME entries
  --clear                 remove every entry
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read
  --json                  print the result as JSON to stdout, nothing else
  -h, --help              show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// runAppsStartAfter implements "apps start-after".
func runAppsStartAfter(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps start-after"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var set string
	var clearFlag bool
	fs.StringVar(&set, "set", "", "comma separated app:NAME and database:NAME entries")
	fs.BoolVar(&clearFlag, "clear", false, "remove every entry")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsStartAfterUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, label, "app name")
	if !ok {
		return exitUsage
	}
	set = strings.TrimSpace(set)
	if clearFlag && set != "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s: use --set or --clear, not both", label))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res apiclient.AppStartAfter
	var err error
	switch {
	case clearFlag:
		res, err = client.SetAppStartAfter(ctx, name, nil)
	case set != "":
		res, err = client.SetAppStartAfter(ctx, name, strings.Split(set, ","))
	default:
		res, err = client.GetAppStartAfter(ctx, name)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s %q: %w", label, name, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		if len(res.StartAfter) == 0 {
			_, _ = fmt.Fprintf(stdout, "app %q does not wait for anything\n", name)
			return
		}
		_, _ = fmt.Fprintf(stdout, "app %q starts after (waits up to %ds):\n", name, res.TimeoutSeconds)
		for _, e := range res.StartAfter {
			_, _ = fmt.Fprintf(stdout, "  %s  %s\n", e.Ref, e.State)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// runAppsStartOrder implements "apps start-order".
func runAppsStartOrder(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps start-order"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps start-order [flags]\n\nPrints the boot order built from every start-after list, one stage per line.\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetStartOrder(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		for i, stage := range res.Stages {
			_, _ = fmt.Fprintf(stdout, "%d  %s\n", i+1, strings.Join(stage, "  "))
		}
	})
}
