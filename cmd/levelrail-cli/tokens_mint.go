package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

// runTokensMint is the short form of tokens create for a short lived token: the server refuses a ttl above tokens.max_ttl.
func runTokensMint(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	// ref: a50219fb5f96
	fs, usernameP, passwordP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := sessionFlagSet(prog, "tokens mint", "print the new token resource as JSON to stdout and nothing else", stderr)
	var name, abilityFlag, ttl, scopeTeam, scopeProject string
	fs.StringVar(&abilityFlag, "ability", "", "comma-separated abilities the token gets, each one you hold yourself (required)")
	fs.StringVar(&ttl, "ttl", "15m", "token lifetime such as 15m or 2h, at most the server limit tokens.max_ttl")
	fs.StringVar(&name, "name", "", "token name (default: mint-<ability>)")
	fs.StringVar(&scopeTeam, "scope-team", "", "limit the token to this team")
	fs.StringVar(&scopeProject, "scope-project", "", "limit the token to this project of --scope-team")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, tokensMintUsage(prog)) }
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
	abilities := splitAndTrim(abilityFlag)
	if len(abilities) == 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--ability is required"))
	}
	if name == "" {
		name = "mint-" + strings.Join(abilities, "-")
	}

	ctx := context.Background()
	sessionClient, _, err := loggedInSessionClient(ctx, sessionFlags{*usernameP, *passwordP, *apiURLFlagP, *profileFlagP}, prog, lookupEnv, stdin, stderr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	created, err := sessionClient.CreateToken(ctx, createTokenRequest{Name: name, Abilities: abilities, TTL: ttl, TeamID: scopeTeam, ProjectID: scopeProject})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("mint token %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, outputFlags{format, *queryFlagP}, created, func() {
		_, _ = fmt.Fprintf(stdout, "token %q (id %s) minted, expires %v\n", created.Name, created.ID, created.ExpiresAt)
		_, _ = fmt.Fprintf(stdout, "token value (shown once, not recoverable again): %s\n", created.Token)
	})
}

func tokensMintUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s tokens mint --ability LIST [--ttl 15m] [--scope-team T --scope-project P] [flags]

Mints a short lived token, printed once. It can only carry abilities you hold.
A ttl above the server limit (settings runtime get tokens.max_ttl) is refused.
Needs a live session: --username/--password (prompted if omitted).

Flags:
  --ability string        comma-separated abilities (required)
  --ttl string            lifetime such as 15m or 2h (default 15m)
  --name string           token name (default mint-<ability>)
  --scope-team string     limit the token to this team
  --scope-project string  limit the token to one project of --scope-team
  --username, --password, --api-url, --profile, --json, --output, --query as in "%[1]s tokens create -h"
`, prog)
}
