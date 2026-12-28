package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/wellknown"
)

const domainsWellKnownJSONUsage = "print the domain's files as JSON to stdout and nothing else"

func domainsWellKnownUsage(prog string) string {
	// ref: 27dffc5481c7
	return fmt.Sprintf(`Usage:
  %[1]s domains well-known get <app> <domain> [flags]           list the files served on a domain
  %[1]s domains well-known set <app> <domain> <file> [flags]    set one file (--file PATH, or --contact for security.txt)
  %[1]s domains well-known clear <app> <domain> <file> [flags]  stop serving one file

<file> is one of %[2]s. Files are public and served by the ingress
without touching the app, even when the domain has sign-in or maintenance on.
`, prog, strings.Join(wellknown.Kinds(), ", "))
}

func runDomainsWellKnown(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, domainsWellKnownUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, domainsWellKnownUsage(prog))
		return exitOK
	case "get", "set", "clear":
		return runDomainsWellKnownVerb(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown domains well-known subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, domainsWellKnownUsage(prog))
		return exitUsage
	}
}

func runDomainsWellKnownVerb(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	cmd := "domains well-known " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, cmd, domainsWellKnownJSONUsage, stderr)
	var file, policy, expires string
	var days int
	var contacts stringList
	nargs, argsLabel := 2, "an app name and a domain"
	if verb != "get" {
		nargs, argsLabel = 3, "an app name, a domain and a file name"
	}
	if verb == "set" {
		fs.StringVar(&file, "file", "", "path of the file to serve")
		fs.Var(&contacts, "contact", "security.txt contact: email or https URL (repeatable)")
		fs.StringVar(&expires, "expires", "", "security.txt expiry, like 2027-01-31T00:00:00Z")
		fs.IntVar(&days, "expires-days", 180, "security.txt expiry in days from now, when --expires is not set")
		fs.StringVar(&policy, "policy", "", "security.txt policy URL")
	}
	setUsage(fs, stderr, domainsWellKnownUsage(prog)+"\nFlags:\n")

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, cmd, argsLabel, nargs)
	if !ok {
		return exitUsage
	}
	app, domain := rest[0], rest[1]

	var content string
	if verb == "set" {
		var err error
		content, err = wellKnownContent(rest[2], file, contacts, expires, days, policy, time.Now())
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var out apiclient.DomainWellKnownResource
	var err error
	switch verb {
	case "set":
		out, err = client.SetDomainWellKnown(ctx, app, domain, rest[2], content)
	case "clear":
		out, err = client.DeleteDomainWellKnown(ctx, app, domain, rest[2])
	default:
		out, err = client.GetDomainWellKnown(ctx, app, domain)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s for domain %q: %w", cmd, domain, err))
	}
	return writeResult(stdout, stderr, of, out, func() { printDomainWellKnown(stdout, out) })
}

// wellKnownContent reads --file, or writes a security.txt from --contact.
func wellKnownContent(kind, file string, contacts []string, expires string, days int, policy string, now time.Time) (string, error) {
	switch {
	case file != "" && len(contacts) > 0:
		return "", fmt.Errorf("--file and --contact are mutually exclusive")
	case file != "":
		data, err := os.ReadFile(file) //nolint:gosec // operator-supplied local path, the CLI's own documented input
		if err != nil {
			return "", fmt.Errorf("read --file %q: %w", file, err)
		}
		return string(data), nil
	case kind != wellknown.KindSecurityTxt || len(contacts) == 0:
		return "", fmt.Errorf("--file is required (or --contact for %s)", wellknown.KindSecurityTxt)
	}
	at := now.AddDate(0, 0, days)
	if expires != "" {
		parsed, err := time.Parse(time.RFC3339, expires)
		if err != nil {
			return "", fmt.Errorf("--expires must look like 2027-01-31T00:00:00Z")
		}
		at = parsed
	}
	return wellknown.RenderSecurityTxt(wellknown.SecurityTxt{Contacts: contacts, Expires: at, Policy: policy}), nil
}

func printDomainWellKnown(out io.Writer, r apiclient.DomainWellKnownResource) {
	_, _ = fmt.Fprintf(out, "domain: %s\n", r.Domain)
	if len(r.Files) == 0 {
		_, _ = fmt.Fprintln(out, "status: no files set")
		return
	}
	for _, f := range r.Files {
		note := ""
		if f.Expired {
			note = " (expired)"
		} else if f.ExpiresAt != nil {
			note = " (expires " + f.ExpiresAt.Format(time.DateOnly) + ")"
		}
		_, _ = fmt.Fprintf(out, "  %s: %d bytes%s %s\n", f.Kind, len(f.Content), note, f.URL)
	}
}
