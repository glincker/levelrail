package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAuthLoginLink mints, lists and revokes one-time dashboard login links.
func runAuthLoginLink(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b930e6a78b6e
	action, id := "", ""
	if len(args) > 0 && (args[0] == "list" || args[0] == "revoke" || args[0] == "create") {
		action, args = args[0], args[1:]
	}
	// "create" is the explicit spelling of the default mint.
	if action == "create" {
		action = ""
	}
	if action == "revoke" && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		id, args = args[0], args[1:]
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, strings.TrimSpace("auth login-link "+action), "print the result as JSON to stdout and nothing else", stderr)
	var (
		user string
		ttl  time.Duration
	)
	if action == "" {
		fs.StringVar(&user, "user", "", "email or user id the link signs in as (default: your own account)")
		fs.DurationVar(&ttl, "ttl", 0, "shorten how long the link stays usable, for example 2m")
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, authLoginLinkUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if (action == "revoke" && id == "") || ttl < 0 || (ttl > 0 && ttl < time.Second) {
		_, _ = fmt.Fprint(stderr, authLoginLinkUsage(prog))
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	var (
		result any
		text   func()
	)
	switch action {
	case "revoke":
		if err := client.RevokeLoginLink(ctx, id); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("revoke login link: %w", err))
		}
		result = map[string]string{"revoked": id}
		text = func() { _, _ = fmt.Fprintf(stdout, "revoked %s\n", id) }
	case "list":
		links, err := client.ListLoginLinks(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list login links: %w", err))
		}
		result = links
		text = func() {
			for _, l := range links {
				_, _ = fmt.Fprintf(stdout, "%s\t%s\texpires %s\n", l.ID, l.Email, l.ExpiresAt.Local().Format(time.RFC3339))
			}
		}
	default:
		created, err := client.MintLoginLink(ctx, apiclient.MintLoginLinkRequest{User: user, TTLSeconds: int(ttl / time.Second)})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("make login link: %w", err))
		}
		created.URL = sessionLinkForClient(created.URL, client.PublicURL(context.Background()))
		result = created
		text = func() {
			// The URL alone goes to stdout so it can be piped.
			_, _ = fmt.Fprintln(stdout, created.URL)
			_, _ = fmt.Fprintf(stderr, "signs in as %s, single use, expires in %s\n", created.Email, time.Duration(created.ExpiresIn)*time.Second)
			if created.Insecure {
				_, _ = fmt.Fprintln(stderr, "warning: the dashboard URL is plain HTTP, the link and session can be read in transit; use HTTPS or an SSH tunnel")
			}
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, result, text); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func authLoginLinkUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s auth login-link [create] [--user <email>] [--ttl 2m]   print a one-time sign-in URL
  %[1]s auth login-link list                          outstanding links
  %[1]s auth login-link revoke <id>                   cancel one

Opening the URL and clicking Sign in starts a dashboard session with that
account's rights, without a password or passkey. A second factor that the
account enrolled is still asked. Requires an instance admin token. On the
server host itself, with no CLI sign-in, run "levelrail login-link" instead.

Flags:
  --user string      email or user id the link signs in as (default: yourself)
  --ttl duration     shorten the lifetime (the server setting is the maximum)
  --token string     API token (default: %[2]s env var, then the credentials file)
  --api-url string   control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string   named credentials profile to read
  --json             print JSON to stdout, nothing else
  --output string    output format: json, ndjson, yaml, table, wide, text or name
  --query string     JMESPath expression to filter the result before printing
  -h, --help         show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
