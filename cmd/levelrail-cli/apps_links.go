package main

import (
	"context"
	"fmt"
	"io"
	"strconv"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsLinksUsage(prog string) string {
	// ref: a5be56b15b82
	return fmt.Sprintf(`Usage:
  %[1]s apps links list <app-name> [flags]
  %[1]s apps links add <app-name> <label> <https-url> [flags]
  %[1]s apps links remove <app-name> <link-id> [flags]

Keeps operator links (runbook, dashboard, status page) with an app.
Only https URLs are accepted. The most links per app is a runtime setting.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read
  --json                  print the result as JSON to stdout, nothing else
  -h, --help              show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// runAppsLinks implements "apps links list|add|remove".
func runAppsLinks(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps links"
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		_, _ = fmt.Fprint(stderr, appsLinksUsage(prog))
		if len(args) == 0 {
			return exitUsage
		}
		return exitOK
	}
	sub, rest := args[0], args[1:]
	want := map[string]int{"list": 1, "add": 3, "remove": 2}[sub]
	if want == 0 {
		_, _ = fmt.Fprintf(stderr, "%s: unknown subcommand %q\n\n%s", label, sub, appsLinksUsage(prog))
		return exitUsage
	}
	label += " " + sub
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsLinksUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, rest, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos, ok := requireArgs(fs, stderr, prog, label, strconv.Itoa(want)+" arguments", want)
	if !ok {
		return exitUsage
	}
	name := pos[0]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res apiclient.AppLinks
	var err error
	switch sub {
	case "add":
		res, err = client.AddAppLink(ctx, name, pos[1], pos[2])
	case "remove":
		id, perr := strconv.ParseInt(pos[1], 10, 64)
		if perr != nil || id <= 0 {
			return reportError(stdout, stderr, jsonOut, newValidationError("%s: link id must be a positive number", label))
		}
		res, err = client.RemoveAppLink(ctx, name, id)
	default:
		res, err = client.ListAppLinks(ctx, name)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s %q: %w", label, name, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		if len(res.Links) == 0 {
			_, _ = fmt.Fprintf(stdout, "app %q has no links\n", name)
			return
		}
		for _, l := range res.Links {
			_, _ = fmt.Fprintf(stdout, "%d  %s  %s\n", l.ID, l.Label, l.URL)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
