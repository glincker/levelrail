package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/spec"
)

func appsDomainsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps domains list <name> [flags]                 list an app's domains
  %[1]s apps domains add <name> <domain>... [flags]      add one or more domains
  %[1]s apps domains remove <name> <domain>... [flags]   remove one or more domains

add and remove change only the domain list, never any other setting.
A domain already used by another app is refused with the conflicting app named.

--env ENV (an environment id, name or kind such as dev, uat, production)
targets that environment's own domain set instead of the app's default
set. An app routes the set of the environment it is tagged with, falling
back to its default set. "list --env all" shows every environment's set.

Run "%[1]s apps domains <subcommand> -h" for a subcommand's own flags.
`, prog)
}

// runAppsDomains dispatches "apps domains list|add|remove".
func runAppsDomains(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsDomainsUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsDomainsUsage(prog))
		return exitOK
	case "list":
		return runAppsDomainsList(prog, args[1:], stdout, stderr, lookupEnv)
	case "add":
		return runAppsDomainsChange(prog, "add", args[1:], stdout, stderr, lookupEnv)
	case "remove":
		return runAppsDomainsChange(prog, "remove", args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps domains subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsDomainsUsage(prog))
		return exitUsage
	}
}

func runAppsDomainsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps domains list", "print the domains as a JSON array to stdout and nothing else", stderr)
	var envFlag string
	fs.StringVar(&envFlag, "env", "", "show one environment's domain set (id, name or kind), or \"all\"")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps domains list <name> [flags]\n\nFlags:\n", prog))
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps domains list", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	if envFlag != "" {
		return runAppsDomainsListEnvironment(prog, client, name, envFlag, jsonOut, of, stdout, stderr)
	}
	app, err := client.GetApp(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get app %q: %w", name, err))
	}
	domains := app.Domains
	if domains == nil {
		domains = []string{}
	}
	return writeResult(stdout, stderr, of, domains, func() {
		if len(domains) == 0 {
			_, _ = fmt.Fprintf(stdout, "app %q has no domains\n%s", name, domainAddHint(prog, name, ""))
			return
		}
		for _, d := range domains {
			_, _ = fmt.Fprintln(stdout, d)
		}
	})
}

// domainAddHint is the line naming how to add a first domain.
func domainAddHint(prog, name, env string) string {
	cmd := prog + " apps domains add " + shellWord(name) + " <domain>"
	if env != "" {
		cmd += " --env " + shellWord(env)
	}
	return "add one: " + cmd + "\n"
}

type appsDomainsResult struct {
	App     string   `json:"app"`
	Domains []string `json:"domains"`
	Changed bool     `json:"changed"`
	// EnvironmentID is set when --env targeted an environment's own set.
	EnvironmentID string `json:"environment_id,omitempty"`
	// Hints are the DNS and port suggestions for the added domains.
	Hints []apiclient.DomainAddHint `json:"hints,omitempty"`
}

func runAppsDomainsChange(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps domains " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var envFlag, dnsFlag string
	var replace, removeDNS, wait bool
	var timeout, poll time.Duration
	fs.StringVar(&envFlag, "env", "", "change this environment's domain set (id, name or kind) instead of the app's default set")
	if verb == "add" {
		fs.StringVar(&dnsFlag, "dns", "", "automatic DNS record: auto (default), off or preview (shows what would be created)")
		fs.BoolVar(&replace, "replace", false, "overwrite a conflicting A/AAAA/CNAME record instead of reporting it")
		fs.BoolVar(&wait, "wait", false, "print each go-live step and wait until the domain is live")
		fs.DurationVar(&timeout, "timeout", 0, "how long --wait polls before exiting non-zero (default: runtime setting domains.wait_timeout)")
		fs.DurationVar(&poll, "poll", 0, "how often --wait polls (default: runtime setting domains.wait_poll)")
	} else {
		fs.BoolVar(&removeDNS, "remove-dns", false, "also delete the DNS records Levelrail created for these domains")
	}
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s %s <name> <domain>... [flags]\n\nFlags:\n", prog, label))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fs.Args()
	if len(rest) < 2 {
		_, _ = fmt.Fprintf(stderr, "%s: %s requires an app name and at least one domain\n\n", prog, label)
		fs.Usage()
		return exitUsage
	}
	name, wanted := rest[0], normalizeDomains(rest[1:], stderr)

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	req := apiclient.EditDomainsRequest{Add: wanted, Environment: envFlag, DNS: dnsFlag, Replace: replace}
	if verb == "remove" {
		req = apiclient.EditDomainsRequest{Remove: wanted, Environment: envFlag, RemoveDNS: removeDNS}
	}
	edited, err := client.EditAppDomains(context.Background(), name, req)
	if err != nil {
		var apiErr *apiError
		if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusConflict || apiErr.StatusCode == http.StatusBadRequest) {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("cannot %s domains on app %q, nothing was changed: %w", verb, name, err))
		}
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("update domains for app %q: %w", name, err))
	}
	next := edited.Domains
	result := appsDomainsResult{App: name, Domains: next, Changed: edited.Changed, EnvironmentID: edited.EnvironmentID, Hints: edited.Hints}
	code := writeResult(stdout, stderr, of, result, func() {
		if !result.Changed {
			_, _ = fmt.Fprintf(stdout, "no change: app %q domains are already as requested\n", name)
			return
		}
		_, _ = fmt.Fprintf(stdout, "app %q domains: %s\n", name, strings.Join(next, ", "))
		for _, d := range edited.DNSResults {
			_, _ = fmt.Fprintf(stdout, "  dns %s: %s %s\n", d.Domain, d.DNS, d.Message)
		}
		for _, line := range domainHintLines(edited.Hints) {
			_, _ = fmt.Fprintln(stdout, line)
		}
		_, _ = fmt.Fprint(stderr, undoHint(prog, domainUndoArgs(verb, name, envFlag, wanted)...))
	})
	if code != exitOK || !wait || verb != "add" {
		return code
	}
	ctx := context.Background()
	return waitAddedDomains(ctx, client, edited.GoLive, resolveWaitOptions(ctx, client, prog, timeout, poll), stdout, jsonOut)
}

// waitAddedDomains polls every added domain until live; non-zero when any is
// not live within timeout.
func waitAddedDomains(ctx context.Context, client *Client, runs []apiclient.GoLiveResult, opts waitOptions, stdout io.Writer, quiet bool) int {
	code := exitOK
	for _, run := range runs {
		_, _ = fmt.Fprintf(stdout, "%s\n", run.Domain)
		final, err := waitGoLive(ctx, client, run, opts, stdout, quiet)
		if err != nil || final.State != goLiveStateLive {
			code = exitAPIError
		}
	}
	return code
}

// domainUndoArgs is the inverse verb over the same domains and environment.
func domainUndoArgs(verb, name, env string, domains []string) []string {
	inverse := "remove"
	if verb == "remove" {
		inverse = "add"
	}
	out := append([]string{"apps", "domains", inverse, name}, domains...)
	if env != "" {
		out = append(out, "--env", env)
	}
	return out
}

// cleanDomain keeps the hostname of a pasted URL and says so on stderr.
func cleanDomain(typed string, stderr io.Writer) string {
	plain := strings.ToLower(strings.TrimSpace(typed))
	host := spec.HostnameFromInput(plain)
	if host == "" || host == plain {
		return plain
	}
	_, _ = fmt.Fprintf(stderr, "using domain %q (from %q)\n", host, typed)
	return host
}

func normalizeDomains(in []string, stderr io.Writer) []string {
	out := make([]string, 0, len(in))
	for _, d := range in {
		d = cleanDomain(d, stderr)
		if d != "" && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// domainHintLines renders the plain DNS and port lines printed after a domain add.
func domainHintLines(hints []apiclient.DomainAddHint) []string {
	var out []string
	for _, h := range hints {
		if d := h.DNS; d != nil && d.Record != nil && (d.Status == "mismatch" || d.Status == "missing") {
			state := "does not resolve yet"
			if d.Status == "mismatch" {
				state = "points to " + strings.Join(d.Found, ", ")
			}
			out = append(out, fmt.Sprintf("DNS: %s %s, expected %s. Add record: %s %s -> %s",
				h.Domain, state, strings.Join(d.Expected, ", "), d.Record.Type, d.Record.Name, d.Record.Value))
		}
		if p := h.Port; p != nil && !p.Matches {
			out = append(out, fmt.Sprintf("Port: suggest %d (%s), saved port is %d", p.Port, p.Source, p.Saved))
		}
	}
	return out
}
