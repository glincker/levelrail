package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"strings"
)

const (
	envTokenNetworksMax     = "LEVELRAIL_TOKEN_NETWORKS_MAX" //nolint:gosec // an env var name, not a credential
	defaultTokenNetworksMax = 100
	maxTokenIDLen           = 128
	tokenNetworksLockout    = "warning: a wrong list locks this token out; fix it from the dashboard account or token page"
)

// tokenNetworksResult is the stdout JSON shape of show, set and clear.
type tokenNetworksResult struct {
	ID              string   `json:"id"`
	AllowedNetworks []string `json:"allowed_networks"`
	Unrestricted    bool     `json:"unrestricted"`
}

// runTokensNetworks accepts `networks <id> show|set|clear` and `networks show|set|clear <id>`.
func runTokensNetworks(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		_, _ = fmt.Fprint(stdout, tokensNetworksUsage(prog))
		return exitOK
	}
	fs, usernameP, passwordP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := sessionFlagSet(prog, "tokens networks", "print a JSON result object to stdout and nothing else", stderr)
	yesP := fs.Bool("yes", false, "skip the confirmation question")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, tokensNetworksUsage(prog)) }
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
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

	verb, id, rest, ok := splitTokensNetworksArgs(fs.Args())
	if !ok {
		_, _ = fmt.Fprint(stderr, tokensNetworksUsage(prog))
		return exitUsage
	}
	if err := validateTokenID(id); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	var networks []string
	switch verb {
	case "show", "clear":
		if len(rest) > 0 {
			return reportError(stdout, stderr, jsonOut, newValidationError("tokens networks %s takes only a token id", verb))
		}
	case "set":
		var err error
		if networks, err = normalizeNetworkArgs(rest, envIntDefault(lookupEnv, envTokenNetworksMax, defaultTokenNetworksMax)); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}
	if verb != "show" {
		_, _ = fmt.Fprintln(stderr, tokenNetworksLockout)
		question := "restrict token " + id + " to " + strings.Join(networks, ", ")
		if verb == "clear" {
			question = "let token " + id + " be used from any network"
		}
		if err := confirmAction(stdin, stderr, question, *yesP, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}

	ctx := context.Background()
	sc, _, err := loggedInSessionClient(ctx, sessionFlags{*usernameP, *passwordP, *apiURLFlagP, *profileFlagP}, prog, lookupEnv, stdin, stderr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	var current []string
	if verb == "show" {
		tokens, err := sc.ListTokens(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list tokens: %w", err))
		}
		found := false
		for _, t := range tokens {
			if t.ID == id {
				current, found = t.AllowedNetworks, true
				break
			}
		}
		if !found {
			return reportError(stdout, stderr, jsonOut, newValidationError("token %q not found", id))
		}
	} else if current, err = sc.SetTokenNetworks(ctx, id, networks); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s token networks %q: %w", verb, id, err))
	}
	if current == nil {
		current = []string{}
	}
	res := tokenNetworksResult{ID: id, AllowedNetworks: current, Unrestricted: len(current) == 0}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		if res.Unrestricted {
			_, _ = fmt.Fprintf(stdout, "token %s: unrestricted (usable from any network)\n", sanitizeServerText(id))
			return
		}
		clean := make([]string, len(current))
		for i, n := range current {
			clean[i] = sanitizeServerText(n)
		}
		_, _ = fmt.Fprintf(stdout, "token %s: allowed networks %s\n", sanitizeServerText(id), strings.Join(clean, ", "))
	})
}

// splitTokensNetworksArgs finds the verb whether it comes before or after the token id.
func splitTokensNetworksArgs(pos []string) (verb, id string, rest []string, ok bool) {
	isVerb := func(s string) bool { return s == "show" || s == "set" || s == "clear" }
	switch {
	case len(pos) >= 2 && isVerb(pos[0]):
		return pos[0], pos[1], pos[2:], true
	case len(pos) >= 2 && isVerb(pos[1]):
		return pos[1], pos[0], pos[2:], true
	}
	return "", "", nil, false
}

// validateTokenID keeps path characters and control bytes out of the URL path.
func validateTokenID(id string) error {
	if id == "" || len(id) > maxTokenIDLen {
		return newValidationError("token id must be 1 to %d characters", maxTokenIDLen)
	}
	for _, r := range id {
		if r <= ' ' || r >= 0x7f || strings.ContainsRune(`/\?#%.`, r) {
			return newValidationError("token id %q has characters that are not allowed", sanitizeServerText(id))
		}
	}
	return nil
}

// normalizeNetworkArgs checks every entry before any request and returns the deduped canonical list.
func normalizeNetworkArgs(args []string, maxEntries int) ([]string, error) {
	if len(args) == 0 {
		return nil, newValidationError("tokens networks set needs at least one CIDR; use clear to lift the limit")
	}
	seen := make(map[string]bool, len(args))
	out := make([]string, 0, len(args))
	for _, raw := range args {
		entry := strings.TrimSpace(raw)
		var canon string
		if strings.Contains(entry, "/") {
			p, err := netip.ParsePrefix(entry)
			if err != nil || p != p.Masked() {
				return nil, newValidationError("%q is not a valid CIDR with a clean network address", raw)
			}
			canon = p.String()
		} else {
			a, err := netip.ParseAddr(entry)
			if err != nil {
				return nil, newValidationError("%q is not a valid CIDR or address", raw)
			}
			canon = a.String()
		}
		if !seen[canon] {
			seen[canon] = true
			out = append(out, canon)
		}
	}
	if len(out) > maxEntries {
		return nil, newValidationError("at most %d networks are allowed, got %d", maxEntries, len(out))
	}
	return out, nil
}

func tokensNetworksUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s tokens networks <token-id> show [flags]
  %[1]s tokens networks <token-id> set <cidr> [<cidr>...] [--yes] [flags]
  %[1]s tokens networks <token-id> clear [--yes] [flags]

Show or change the networks a token may be used from. Set and clear need a
signed-in session (--username/--password) and ask to confirm unless --yes is
given. A wrong list locks the token out; fix it from the dashboard. Entries are
IPv4 or IPv6 CIDRs or addresses, up to %[2]d (env %[3]s).

Flags:
  --yes                      skip the confirmation question
  --json                     print a JSON result object to stdout and nothing else
  --username, --password     session login (prompted if omitted)
  --api-url, --profile       server and saved profile
`, prog, defaultTokenNetworksMax, envTokenNetworksMax)
}
