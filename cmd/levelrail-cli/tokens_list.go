package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
	"time"
)

// Token endpoints accept only a session cookie, so this establishes one first.
// Never returns token secrets.
func runTokensList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, usernameP, passwordP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := sessionFlagSet(prog, "tokens list", "print tokens as a JSON array to stdout and nothing else", stderr)
	tokenFlagP := fs.String("token", "", "API token with root ability (skips the password prompt; overrides "+apiTokenEnvHelp+" and the credentials file)")
	qf := bindTokenQueryFlags(fs)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, tokensListUsage(prog)) }

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	jsonOut := *jsonOutP
	format, ferr := resolveOutputFormat(jsonOut, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	of := outputFlags{format, *queryFlagP}

	ctx := context.Background()
	rawQuery, qerr := qf.encode()
	if qerr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, qerr)
		return exitValidation
	}
	if tok := listTokenAuth(*tokenFlagP, *usernameP, *passwordP, *profileFlagP, prog, lookupEnv); tok != "" {
		client := NewClient(resolveAPIURL(*apiURLFlagP, lookupEnv, prog, resolveProfile(*profileFlagP, lookupEnv)), tok)
		if rawQuery != "" {
			return printTokenPage(stdout, stderr, of, qf.groups, func() (json.RawMessage, error) { return client.ListTokensQuery(ctx, rawQuery) })
		}
		raw, err := client.ListTokensRaw(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list tokens: %w", err))
		}
		var tokens []tokenResource
		if err := json.Unmarshal(raw, &tokens); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list tokens: decode: %w", err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, tokens, func() { printTokensTable(stdout, tokens) })
	}
	sessionClient, _, err := loggedInSessionClient(ctx, sessionFlags{*usernameP, *passwordP, *apiURLFlagP, *profileFlagP}, prog, lookupEnv, stdin, stderr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	if rawQuery != "" {
		return printTokenPage(stdout, stderr, of, qf.groups, func() (json.RawMessage, error) { return sessionClient.ListTokensQuery(ctx, rawQuery) })
	}
	tokens, err := sessionClient.ListTokens(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list tokens: %w", err))
	}

	return writeScheduledTaskResult(stdout, stderr, of, tokens, func() { printTokensTable(stdout, tokens) })
}

// listTokenAuth returns the bearer token to list with, or "" to fall back to
// a session login: an explicit --token wins, then a stored token unless the
// caller passed session credentials.
func listTokenAuth(flagToken, username, password, profileFlag, prog string, lookupEnv func(string) (string, bool)) string {
	if flagToken != "" {
		return flagToken
	}
	if username != "" || password != "" {
		return ""
	}
	return resolveToken("", lookupEnv, prog, resolveProfile(profileFlag, lookupEnv))
}

// printTokensTable prints a compact, aligned table of tokens, never a
// secret value, the same printAppsTable/printDatabasesTable shape
// output.go's own helpers already establish for other list commands.
func printTokensTable(out io.Writer, tokens []tokenResource) {
	if len(tokens) == 0 {
		_, _ = fmt.Fprintln(out, "no tokens")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tAGENT\tACCESS\tABILITIES\tCREATED\tEXPIRES\tREVOKED")
	for _, t := range tokens {
		revoked := "no"
		if t.RevokedAt != nil {
			revoked = "yes"
		} else if t.RevokesAt != nil {
			revoked = "on " + t.RevokesAt.Local().Format("2006-01-02")
		}
		agent := "-"
		if t.Agent != nil {
			agent = t.Agent.Name
		}
		access := t.Access
		if access == "" {
			access = "-"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%v\t%s\t%s\t%s\n", t.ID, t.Name, agent, access, t.Abilities, t.CreatedAt.Format("2006-01-02T15:04:05Z07:00"), expiryLabel(t, time.Now(), defaultExpiryWarnWindow), revoked)
	}
	_ = tw.Flush()
}

func tokensListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s tokens list [flags]
  %[1]s tokens ls [flags]

"ls" is the same command. Lists every API token (never a secret value). Authenticates with a stored
or --token API token holding root, else a session login (--username/--password,
prompted if omitted).

Flags:
  --status string            active, expiring, expired or revoked
  --name string              exact token name
  --q string                 name contains this text
  --ability string           holds this ability
  --kind string              emergency, agent, system or user
  --sort string              name, created, last_used or expires
  --order string             asc or desc
  --limit int                most rows to print (the server caps it)
  --groups                   one row per name with counts instead of one per token
  --token string             API token with root ability (skips the password prompt)
  --username string          admin username (prompted if omitted)
  --password string          admin password (prompted without echo if omitted)
  --api-url string             control plane base URL (default: %[2]s env var, then %[3]s)
  --profile string             named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                          print tokens as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiURLEnvHelp, defaultAPIURL)
}
