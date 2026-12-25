package main

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// runAuthOpen signs this account into the dashboard through a one-time link.
func runAuthOpen(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 27586c4c17d0
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "auth open", "print the sign-in link as JSON to stdout and nothing else", stderr)
	printOnly := fs.Bool("print", false, "print the link instead of opening a browser")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, authOpenUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	link, err := client.MintSignInLink(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("make sign-in link: %w", err))
	}
	link.URL = sessionLinkForClient(link.URL, client.PublicURL(ctx))

	// Structured output is for programs, which never get a browser opened on them.
	structured := jsonOut || strings.TrimSpace(*outputFlagP) != "" || of.Query != ""
	opened := false
	if !*printOnly && !structured && isWebURL(link.URL) {
		if err := openBrowserFunc(ctx, link.URL); err != nil {
			_, _ = fmt.Fprintf(stderr, "could not open a browser: %v\n", err)
		} else {
			opened = true
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, link, func() {
		if opened {
			_, _ = fmt.Fprintf(stdout, "Opened the dashboard in your browser. The link works once, for %d seconds.\n", link.ExpiresIn)
			return
		}
		_, _ = fmt.Fprintln(stdout, link.URL)
		_, _ = fmt.Fprintf(stderr, "Open this link once within %d seconds. Anyone who has it can sign in as this token.\n", link.ExpiresIn)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func isWebURL(u string) bool {
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")
}

func authOpenUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s auth open [flags]

Signs you in to the dashboard from this terminal: makes a one-time,
short-lived link for your own account and opens it in your browser. The
browser session can never do more than the token you use, and ends when
that token is revoked or expires. Agent tokens are refused.

Flags:
  --print                   print the link instead of opening a browser
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the link as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
