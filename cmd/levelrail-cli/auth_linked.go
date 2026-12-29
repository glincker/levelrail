package main

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"
)

// runAuthLinked implements "auth linked": your own linked sign-in providers.
func runAuthLinked(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: e3b59af03c24
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "auth linked", "print the providers as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, authLinkedUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	accounts, err := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv).ListLinkedAccounts(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("linked accounts: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, accounts, func() {
		for _, a := range accounts.Linked {
			note := ""
			if !a.ProviderEnabled {
				note = " (turned off by an admin)"
			}
			if !a.CanUnlink {
				note += " (your only way to sign in)"
			}
			label := a.AccountLabel
			if a.Kind == "saml" {
				label = "SAML " + a.DisplayName
			}
			_, _ = fmt.Fprintf(stdout, "%-12s linked %s  %s%s\n", a.Provider, a.LinkedAt.Format(time.DateOnly), label, note)
		}
		for _, p := range accounts.Available {
			name := ""
			if p.Kind == "saml" {
				name = "  SAML " + p.DisplayName
			}
			_, _ = fmt.Fprintf(stdout, "%-12s not linked%s\n", p.Provider, name)
		}
		if len(accounts.Linked)+len(accounts.Available) == 0 {
			_, _ = fmt.Fprintln(stdout, "no sign-in providers are turned on")
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// runAuthLink implements "auth link <provider>". Consent happens in a browser, so it only opens the page.
func runAuthLink(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "auth link", "print the page address as JSON to stdout and nothing else", stderr)
	printOnly := fs.Bool("print", false, "print the address instead of opening a browser")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, authLinkUsage(prog)) }
	client, provider, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog: prog, cmdLabel: "auth link", argLabel: "provider"}, lookupEnv)
	if !ok {
		return exitCode
	}
	ctx := context.Background()
	if err := checkLinkProvider(ctx, client, prog, provider); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	page := client.PublicURL(ctx) + "/settings/account?" + url.Values{"link": {provider}}.Encode()
	// Structured output is for programs, which never get a browser opened on them.
	structured := jsonOut || strings.TrimSpace(*outputFlagP) != "" || of.Query != ""
	opened := false
	if !*printOnly && !structured && isWebURL(page) {
		if err := openBrowserFunc(ctx, page); err != nil {
			_, _ = fmt.Fprintf(stderr, "could not open a browser: %v\n", err)
		} else {
			opened = true
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, map[string]string{"provider": provider, "url": page}, func() {
		if !opened {
			_, _ = fmt.Fprintln(stdout, page)
		}
		_, _ = fmt.Fprintln(stderr, "The terminal cannot finish a browser consent: sign in to the dashboard there and choose Link.")
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// checkLinkProvider refuses a provider that cannot be linked. When the server's list cannot be
// read (no login yet, or unreachable), only the name is checked and the page reports the rest.
func checkLinkProvider(ctx context.Context, client *Client, prog, provider string) error {
	if !linkableProvider(provider) {
		return newValidationError("unknown provider %q: use google, github, microsoft, oidc or saml:<connection id> (%s auth linked lists what is turned on)", provider, prog)
	}
	accounts, err := client.ListLinkedAccounts(ctx)
	if err != nil {
		return nil
	}
	var on []string
	for _, a := range accounts.Linked {
		if a.ProviderEnabled {
			on = append(on, a.Provider)
		}
	}
	for _, p := range accounts.Available {
		on = append(on, p.Provider)
	}
	if slices.Contains(on, provider) {
		return nil
	}
	if len(on) == 0 {
		return newValidationError("provider %q is turned off, and no other sign-in provider is turned on: ask an administrator", provider)
	}
	return newValidationError("provider %q is turned off: use one of %s", provider, strings.Join(on, ", "))
}

// linkableProvider mirrors the providers the server lets an account link.
func linkableProvider(name string) bool {
	switch name {
	case "google", "github", "microsoft", "oidc":
		return true
	}
	id, ok := strings.CutPrefix(name, "saml:")
	return ok && id != ""
}

func authLinkedUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s auth linked [flags]

Lists your linked sign-in providers, which can be unlinked, and which can
still be linked.

Flags:
`+accountFlagsUsage, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func authLinkUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s auth link <provider> [flags]

Opens the dashboard page where you link a sign-in provider. The terminal
cannot finish a browser consent, so you complete it there.

Flags:
  --print                 print the address instead of opening a browser
`+accountFlagsUsage, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
