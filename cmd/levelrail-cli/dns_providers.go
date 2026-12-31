package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/dnszones"
	"github.com/glincker/levelrail/internal/fielddesc"
)

func dnsProvidersUsage(prog string) string {
	// ref: 8e0dff74f76c
	return fmt.Sprintf(`Usage:
  %[1]s dns providers list                                       supported DNS providers
  %[1]s dns providers help <id>                                  how to create the credential
  %[1]s dns providers validate <id> [--zone Z] [--key-file F]    check the stored (or a given) credential
  %[1]s dns providers test <id> --zone Z                         list zones and probe one zone
  %[1]s dns providers add <id> --key-file F [--force]            validate, then save and enable

Credentials come from a file, or from stdin with --key-file -, never from an argument.
validate, test and add work for the token providers: %[2]s.
`, prog, strings.Join(dnszones.TokenProviders, ", "))
}

// runDNSProviders dispatches "dns providers <verb>".
func runDNSProviders(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, dnsProvidersUsage(prog))
		return exitUsage
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "-h", "--help":
		_, _ = fmt.Fprint(stdout, dnsProvidersUsage(prog))
		return exitOK
	case "list":
		return runDNSProvidersList(prog, rest, stdout, stderr, lookupEnv)
	case "help", "validate", "test", "add":
		if len(rest) == 0 || strings.HasPrefix(rest[0], "-") {
			_, _ = fmt.Fprintf(stderr, "%s: dns providers %s needs a provider id\n\n%s", prog, verb, dnsProvidersUsage(prog))
			return exitUsage
		}
		return runDNSProvidersVerb(prog, verb, rest[0], rest[1:], stdout, stderr, lookupEnv, stdin)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown dns providers verb %q\n\n%s", prog, verb, dnsProvidersUsage(prog))
	return exitUsage
}

func runDNSProvidersList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseDBAccess(prog, "dns providers list", "dns providers list", args, 0, "", stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	return c.result(fielddesc.DNSProviderHelp, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tNAME\tSTATUS\tCREDENTIAL PARTS\tIP ALLOWLIST")
		for _, h := range fielddesc.DNSProviderHelp {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%v\n", h.ID, h.Name, h.Status, strings.Join(h.CredFields, ", "), h.IPAllowlist)
		}
		_ = tw.Flush()
	})
}

func runDNSProvidersVerb(prog, verb, id string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	var zone, keyFile string
	var force bool
	label := "dns providers " + verb
	c, code, ok := parseDBAccess(prog, label, label+" <id> [flags]", args, 0, "", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&zone, "zone", "", "zone id or name to probe records on")
		fs.StringVar(&keyFile, "key-file", "", "file holding the credential, or - for stdin")
		fs.BoolVar(&force, "force", false, "add: save even when validation fails")
	})
	if !ok {
		return code
	}
	if verb == "help" {
		h, found := fielddesc.ProviderHelpFor(id)
		if !found {
			return c.fail(newValidationError("unknown provider %q, run \"%s dns providers list\"", id, prog))
		}
		return c.result(h, func() { printProviderHelp(stdout, h) })
	}
	if !dnszones.IsTokenProvider(id) {
		return c.fail(newValidationError("%s is connected with \"%s domains\" commands, not here; run \"%s dns providers help %s\" for its setup", id, prog, prog, id))
	}
	cred, err := readProviderCredential(keyFile, stdin)
	if err != nil {
		return c.fail(err)
	}
	ctx := context.Background()
	switch verb {
	case "test":
		if zone == "" {
			return c.fail(newValidationError("dns providers test needs --zone"))
		}
		return c.validateAndPrint(ctx, id, apiclient.TestDNSTokenRequest{Zone: zone, Credential: cred})
	case "validate":
		return c.validateAndPrint(ctx, id, apiclient.TestDNSTokenRequest{Zone: zone, Credential: cred})
	}
	// add: a credential is required, validated before anything is stored.
	if cred == "" {
		return c.fail(newValidationError("dns providers add needs --key-file"))
	}
	res, err := c.client.ValidateDNSToken(ctx, id, apiclient.TestDNSTokenRequest{Zone: zone, Credential: cred})
	if err != nil {
		return c.fail(fmt.Errorf("validate %s: %w", id, err))
	}
	if !res.OK && !force {
		_ = c.result(res, func() { printValidation(stdout, res) })
		_, _ = fmt.Fprintln(stderr, "not saved; fix the credential or pass --force")
		return exitCheckFailed
	}
	saved, err := c.client.SetDNSToken(ctx, id, apiclient.UpdateDNSTokenRequest{Enabled: true, Credential: cred})
	if err != nil {
		return c.fail(fmt.Errorf("save %s: %w", id, err))
	}
	return c.result(saved, func() {
		_, _ = fmt.Fprintf(stdout, "saved: %s enabled=%v has_key=%v\n", saved.Provider, saved.Enabled, saved.HasKey)
	})
}

func (c dbAccessCall) validateAndPrint(ctx context.Context, id string, req apiclient.TestDNSTokenRequest) int {
	res, err := c.client.ValidateDNSToken(ctx, id, req)
	if err != nil {
		return c.fail(fmt.Errorf("validate %s: %w", id, err))
	}
	code := c.result(res, func() { printValidation(c.stdout, res) })
	if code == exitOK && !res.OK {
		return exitCheckFailed
	}
	return code
}

// readProviderCredential reads the credential from a file or stdin; an empty path means use the stored one.
func readProviderCredential(path string, stdin io.Reader) (string, error) {
	switch path {
	case "":
		return "", nil
	case "-":
		raw, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
		if err != nil {
			return "", fmt.Errorf("read credential from stdin: %w", err)
		}
		return strings.TrimSpace(string(raw)), nil
	}
	raw, err := os.ReadFile(path) //nolint:gosec // operator-chosen path to their own credential file
	if err != nil {
		return "", fmt.Errorf("read key file: %w", err)
	}
	return strings.TrimSpace(string(raw)), nil
}

func printProviderHelp(out io.Writer, h fielddesc.ProviderHelp) {
	_, _ = fmt.Fprintf(out, "%s (%s)\n", h.Name, h.ID)
	_, _ = fmt.Fprintf(out, "Status: %s\n", h.Status)
	if h.StatusNote != "" {
		_, _ = fmt.Fprintf(out, "%s\n", h.StatusNote)
	}
	_, _ = fmt.Fprintln(out)
	for i, s := range h.Steps {
		_, _ = fmt.Fprintf(out, "%d. %s\n", i+1, s)
	}
	if len(h.Scopes) > 0 {
		_, _ = fmt.Fprintf(out, "\nScopes: %s\n", strings.Join(h.Scopes, ", "))
	}
	if h.Eligibility != "" {
		_, _ = fmt.Fprintf(out, "\n%s\n", h.Eligibility)
	}
	_, _ = fmt.Fprintf(out, "\nCredential parts: %s\nKey page: %s\nDocs: %s\n", strings.Join(h.CredFields, ", "), h.KeyPageURL, h.DocURL)
}

func printValidation(out io.Writer, r apiclient.DNSTokenTestResult) {
	v := r.Validation
	if v == nil {
		_, _ = fmt.Fprintf(out, "ok=%v %s\n", r.OK, r.Error)
		return
	}
	_, _ = fmt.Fprintf(out, "%s: %s\n%s\n", v.Provider, v.Outcome, v.FixHint)
	if len(v.MissingScopes) > 0 {
		_, _ = fmt.Fprintf(out, "missing: %s\n", strings.Join(v.MissingScopes, ", "))
	}
	if v.OK {
		_, _ = fmt.Fprintf(out, "zones visible: %d\n", v.ZonesVisible)
		for _, z := range v.ZoneNames {
			_, _ = fmt.Fprintf(out, "  %s\n", z)
		}
	}
}
