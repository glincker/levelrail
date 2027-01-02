package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func domainsAPIKeysUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s domains api-keys status <app> <domain>                 show whether an API key is required
  %[1]s domains api-keys require <app> <domain> [--header H]   require a key on every request
  %[1]s domains api-keys open <app> <domain>                   stop requiring one (keys are kept)
  %[1]s domains api-keys list <app> <domain>                   list keys
  %[1]s domains api-keys create <app> <domain> --name N        create a key (printed once)
  %[1]s domains api-keys rotate <app> <domain> <key-id>        replace a key, the old one works for a grace window
  %[1]s domains api-keys revoke <app> <domain> <key-id>        stop a key at once
  %[1]s domains api-keys usage <app> <domain> <key-id>         daily request counts

While required, requests without a working key are refused, including browser
preflight requests and health checks. Keys are accepted over HTTPS only. The
app's other addresses, published ports and project network are not covered.
`, prog)
}

func runDomainsAPIKeys(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, domainsAPIKeysUsage(prog))
		return exitUsage
	}
	verb, nargs := args[0], 2
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, domainsAPIKeysUsage(prog))
		return exitOK
	case "status", "require", "open", "list", "create":
	case "rotate", "revoke", "usage":
		nargs = 3
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown domains api-keys subcommand %q\n\n%s", prog, verb, domainsAPIKeysUsage(prog))
		return exitUsage
	}

	label := "domains api-keys " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var create apiclient.CreateDomainAPIKeyRequest
	var expires time.Duration
	var header string
	var confirm bool
	graceHours, days := -1, 30
	switch verb {
	case "require":
		fs.StringVar(&header, "header", "", "request header that carries the key (default: X-API-Key)")
		fs.BoolVar(&confirm, "confirm", false, "require a key even though none exists yet, which closes the domain")
	case "create":
		fs.StringVar(&create.Name, "name", "", "key name")
		fs.IntVar(&create.RPM, "rpm", 0, "requests per minute (0 = server default)")
		fs.IntVar(&create.DailyQuota, "daily-quota", 0, "requests per UTC day (0 = unlimited)")
		fs.DurationVar(&expires, "expires-in", 0, "expire the key after this long, for example 720h (default: never)")
	case "rotate":
		fs.IntVar(&graceHours, "grace-hours", -1, "hours the old key keeps working, 0 for none (default: the server's setting)")
	case "usage":
		fs.IntVar(&days, "days", 30, "how many days to report")
	}
	setUsage(fs, stderr, domainsAPIKeysUsage(prog)+"\nFlags:\n")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, label, "an app name, a domain and, for one key, its id", nargs)
	if !ok {
		return exitUsage
	}
	if verb == "create" && create.Name == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--name is required"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx, app, domain := context.Background(), rest[0], rest[1]
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s for domain %q: %w", label, domain, err))
	}
	printCreated := func(k apiclient.CreatedDomainAPIKeyResource) int {
		return writeResult(stdout, stderr, of, k, func() {
			_, _ = fmt.Fprintf(stdout, "key %s (%s)\napi key: %s\nSave it now, it is not shown again.\n", k.Name, k.ID, k.APIKey)
		})
	}

	switch verb {
	case "status", "require", "open":
		var g apiclient.DomainKeyGateResource
		var err error
		if verb == "status" {
			g, err = client.GetDomainKeyGate(ctx, app, domain)
		} else {
			g, err = client.SetDomainKeyGate(ctx, app, domain, apiclient.SetDomainKeyGateRequest{Enabled: verb == "require", HeaderName: header, Confirm: confirm})
		}
		if err != nil {
			return fail(err)
		}
		return writeResult(stdout, stderr, of, g, func() {
			_, _ = fmt.Fprintf(stdout, "domain:       %s\nkey_required: %t\nheader:       %s\nactive_keys:  %d\n", g.Domain, g.Enabled, g.HeaderName, g.ActiveKeys)
			if g.Pending {
				_, _ = fmt.Fprintln(stdout, "edge:         pending, saved but not applied yet")
			}
		})
	case "list":
		keys, err := client.ListDomainAPIKeys(ctx, app, domain)
		if err != nil {
			return fail(err)
		}
		return writeResult(stdout, stderr, of, keys, func() {
			tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "ID\tNAME\tPREFIX\tSTATUS\tRPM\tDAILY\tEXPIRES\tLAST USED\tCREATED BY")
			for _, k := range keys {
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", k.ID, k.Name, k.KeyPrefix, k.Status,
					fmtLimit(k.RPM), fmtLimit(k.DailyQuota), fmtKeyTime(k.ExpiresAt), fmtKeyTime(k.LastUsedAt), orDash(k.CreatedBy))
			}
			_ = tw.Flush()
		})
	case "create":
		if expires > 0 {
			t := time.Now().Add(expires).UTC()
			create.ExpiresAt = &t
		}
		k, err := client.CreateDomainAPIKey(ctx, app, domain, create)
		if err != nil {
			return fail(err)
		}
		return printCreated(k)
	case "rotate":
		var grace *int
		if graceHours >= 0 {
			grace = &graceHours
		}
		k, err := client.RotateDomainAPIKey(ctx, app, domain, rest[2], grace)
		if err != nil {
			return fail(err)
		}
		return printCreated(k)
	case "revoke":
		if err := client.RevokeDomainAPIKey(ctx, app, domain, rest[2]); err != nil {
			return fail(err)
		}
		return writeResult(stdout, stderr, of, map[string]bool{"ok": true}, func() {
			_, _ = fmt.Fprintf(stdout, "key %q revoked\n", rest[2])
		})
	default:
		usage, err := client.GetDomainAPIKeyUsage(ctx, app, domain, rest[2], days)
		if err != nil {
			return fail(err)
		}
		return writeResult(stdout, stderr, of, usage, func() {
			tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "DAY\tALLOWED\tLIMITED")
			for _, u := range usage {
				_, _ = fmt.Fprintf(tw, "%s\t%d\t%d\n", u.Day, u.Allowed, u.Limited)
			}
			_ = tw.Flush()
		})
	}
}
