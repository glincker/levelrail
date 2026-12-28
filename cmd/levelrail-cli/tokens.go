package main

import (
	"fmt"
	"io"
	"os"
)

// runTokens dispatches create/list/revoke. These routes are session-only, so every subcommand takes --username and --password, not a bearer token.
func runTokens(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, tokensUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, tokensUsage(prog))
		return exitOK
	case "create":
		return runTokensCreate(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "mint":
		return runTokensMint(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "prune":
		return runTokensPrune(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "list", "ls":
		return runTokensList(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "revoke":
		return runTokensRevoke(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "rotate":
		return runTokensRotate(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "sweep":
		return runTokensSweep(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "unused":
		return runTokensUnused(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "networks":
		return runTokensNetworks(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "confirm":
		return runTokensConfirm(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "scrape":
		return runTokensScrape(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "cleanup":
		return runTokensCleanup(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown tokens subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, tokensUsage(prog))
		return exitUsage
	}
}

func tokensUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s tokens create --name NAME --abilities LIST [flags]   mint a new API token
  %[1]s tokens mint --ability NAME --ttl 15m [flags]            mint a short lived token, printed once
  %[1]s tokens list [flags]                                       list tokens (never shows a secret)
  %[1]s tokens ls [--status S] [--groups] [flags]                 same as list, with filters and one row per name
  %[1]s tokens revoke <id>... [flags]                           revoke tokens
  %[1]s tokens revoke --expired|--name N|--kind K [--yes]       revoke many, previews first (needs a sign-in)
  %[1]s tokens prune [--older-than 30d] [--dry-run] [--yes]     delete old revoked and expired tokens (root API token)
  %[1]s tokens rotate <id|name> [flags]                  replace a token, old one works for a grace period
  %[1]s tokens unused [flags]                                     list tokens idle past tokens.unused_alert_days
  %[1]s tokens sweep --unused-days N [--apply]                    revoke tokens idle for N days, previews first (needs a sign-in)
  %[1]s tokens networks <id> show|set|clear [--yes]              show or change the networks a token may be used from
  %[1]s tokens confirm <id> require|off                          make destructive agent tools need a person
  %[1]s tokens scrape [--rotate]                                  create the Prometheus scrape token, print a scrape config
  %[1]s tokens cleanup [--older-than-days N]                   remove old revoked tokens (root API token)

Every subcommand here requires a username and password (prompted if
omitted): these routes are session-only server-side, a bearer token can
never call them, see "%[1]s tokens create -h" for why.

Run "%[1]s tokens <subcommand> -h" for a subcommand's own flags.
`, prog)
}
